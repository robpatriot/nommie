package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"connectrpc.com/connect"

	nommiev1 "github.com/robpatriot/nommie/internal/gen/nommie/v1"
)

// These tests serve in-memory connections, whose deadlines follow the
// bubble's clock, so that ten seconds pass without being waited for.

// arrival is how long a request may take to arrive, and closing what the
// HTTP server may then take to close the connection.
const (
	arrival = 10 * time.Second
	closing = time.Second
)

// A pipeListener accepts the server's end of each connection dialled.
type pipeListener struct {
	conns  chan net.Conn
	closed chan struct{}
}

func (l *pipeListener) Accept() (net.Conn, error) {
	select {
	case conn := <-l.conns:
		return conn, nil
	case <-l.closed:
		return nil, net.ErrClosed
	}
}

func (l *pipeListener) Close() error   { close(l.closed); return nil }
func (l *pipeListener) Addr() net.Addr { return pipeAddr{} }

func (l *pipeListener) dial() net.Conn {
	client, server := net.Pipe()
	l.conns <- server
	return client
}

type pipeAddr struct{}

func (pipeAddr) Network() string { return "pipe" }
func (pipeAddr) String() string  { return "pipe" }

// serving runs serve with the handler for the API's paths, in a bubble, and
// gives test the listener to dial. It fails if serve then ends in an error.
func serving(t *testing.T, api http.Handler, test func(t *testing.T, ln *pipeListener)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		ln := &pipeListener{conns: make(chan net.Conn), closed: make(chan struct{})}
		log := slog.New(slog.DiscardHandler)
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan error, 1)
		go func() {
			done <- serve(ctx, log, ln, newHandler(log, fakeDB{}, "development", api), func() {}, finishNothing)
		}()
		test(t, ln)
		cancel()
		if err := <-done; err != nil {
			t.Errorf("serve returned %v", err)
		}
	})
}

// trickle writes the text to the connection, then one space a second for as
// long as the connection takes them, which is what the function returned
// waits for.
func trickle(conn net.Conn, text string) (wait func()) {
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		_, err := io.WriteString(conn, text)
		for err == nil {
			time.Sleep(time.Second)
			_, err = io.WriteString(conn, " ")
		}
	}()
	return func() { <-ended }
}

func echoNothing(context.Context, *connect.Request[nommiev1.GetMeRequest]) (*connect.Response[nommiev1.GetMeResponse], error) {
	return connect.NewResponse(&nommiev1.GetMeResponse{}), nil
}

func TestABodyThatArrivesTooLateIsRefusedAndItsConnectionClosed(t *testing.T) {
	const path = "/api/test.Service/Call"
	ran := errors.New("the handler ran")
	for _, tt := range []struct {
		name        string
		contentType string
		handler     http.Handler
		body        string
		// failure reads the error out of the answer's body.
		failure func(t *testing.T, body []byte) json.RawMessage
	}{
		{
			name:        "a unary call",
			contentType: "application/json",
			handler:     connect.NewUnaryHandler(path, echoNothing),
			body:        "{",
			failure:     func(_ *testing.T, body []byte) json.RawMessage { return body },
		},
		{
			name:        "a stream's request",
			contentType: "application/connect+json",
			handler: connect.NewServerStreamHandler(path, func(context.Context, *connect.Request[nommiev1.GetMeRequest], *connect.ServerStream[nommiev1.GetMeResponse]) error {
				return ran
			}),
			// The envelope of a message of 100 bytes, and its first.
			body: "\x00\x00\x00\x00\x64{",
			failure: func(t *testing.T, body []byte) json.RawMessage {
				t.Helper()
				const envelope = 5
				var end struct {
					Error json.RawMessage `json:"error"`
				}
				if len(body) < envelope {
					t.Fatalf("the stream answered %q, want an envelope", body)
				}
				if err := json.Unmarshal(body[envelope:], &end); err != nil {
					t.Fatalf("reading the stream's end: %v", err)
				}
				return end.Error
			},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			serving(t, tt.handler, func(t *testing.T, ln *pipeListener) {
				conn := ln.dial()
				begun := time.Now()
				wait := trickle(conn, "POST "+path+" HTTP/1.1\r\nHost: test\r\nContent-Type: "+tt.contentType+
					"\r\nConnect-Protocol-Version: 1\r\nContent-Length: 105\r\n\r\n"+tt.body)

				reader := bufio.NewReader(conn)
				res, err := http.ReadResponse(reader, nil)
				if err != nil {
					t.Fatalf("reading the answer: %v", err)
				}
				if took := time.Since(begun); took != arrival {
					t.Errorf("answered after %v, want %v", took, arrival)
				}
				body, err := io.ReadAll(res.Body)
				if err != nil {
					t.Fatalf("reading the answer's body: %v", err)
				}
				_ = res.Body.Close()
				var failure struct {
					Code    string            `json:"code"`
					Details []json.RawMessage `json:"details"`
				}
				if err := json.Unmarshal(tt.failure(t, body), &failure); err != nil {
					t.Fatalf("the answer %q holds no error: %v", body, err)
				}
				if failure.Code != connect.CodeDeadlineExceeded.String() || len(failure.Details) != 0 {
					t.Errorf("answered %+v, want deadline_exceeded with no detail", failure)
				}

				if _, err := reader.ReadByte(); !errors.Is(err, io.EOF) {
					t.Errorf("after the answer the connection gave %v, want it closed", err)
				}
				if took := time.Since(begun); took > arrival+closing {
					t.Errorf("the connection closed after %v", took)
				}
				_ = conn.Close()
				wait()
			})
		})
	}
}

func TestHeadersThatArriveTooLateCloseTheConnection(t *testing.T) {
	unreached := http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("the handler ran") })
	serving(t, unreached, func(t *testing.T, ln *pipeListener) {
		conn := ln.dial()
		begun := time.Now()
		wait := trickle(conn, "POST /api/x HTTP/1.1\r\nHost: test\r\nX-Slow: ")
		// Whatever is answered, the connection ends.
		_, _ = io.Copy(io.Discard, conn)
		if took := time.Since(begun); took < arrival || took > arrival+closing {
			t.Errorf("the connection closed after %v, want %v", took, arrival)
		}
		_ = conn.Close()
		wait()
	})
}

// A stream whose request arrived in time outlives the limit on its arrival,
// still sends, and learns at once that its caller has gone.
func TestAStreamOutlivesTheLimitOnItsRequest(t *testing.T) {
	const path = "/api/test.Service/Watch"
	const between = 3 * arrival
	gone := make(chan time.Time, 1)
	stream := connect.NewServerStreamHandler(path, func(ctx context.Context, _ *connect.Request[nommiev1.GetMeRequest], out *connect.ServerStream[nommiev1.GetMeResponse]) error {
		for range 3 {
			if err := out.Send(&nommiev1.GetMeResponse{}); err != nil {
				return err
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(between):
			}
		}
		<-ctx.Done()
		gone <- time.Now()
		return ctx.Err()
	})
	serving(t, stream, func(t *testing.T, ln *pipeListener) {
		conn := ln.dial()
		const body = "\x00\x00\x00\x00\x02{}"
		wrote := make(chan error, 1)
		go func() {
			_, err := io.WriteString(conn, "POST "+path+" HTTP/1.1\r\nHost: test\r\nContent-Type: application/connect+json"+
				"\r\nConnect-Protocol-Version: 1\r\nContent-Length: 7\r\n\r\n"+body)
			wrote <- err
		}()
		res, err := http.ReadResponse(bufio.NewReader(conn), nil)
		if err != nil {
			t.Fatalf("opening the stream: %v", err)
		}
		if err := <-wrote; err != nil {
			t.Fatalf("sending the request: %v", err)
		}
		for i := range 3 {
			// Each message is empty, "{}" in an envelope.
			message := make([]byte, len(body))
			if _, err := io.ReadFull(res.Body, message); err != nil {
				t.Fatalf("message %d: %v", i, err)
			}
			if !strings.HasSuffix(string(message), "{}") {
				t.Fatalf("message %d is %q", i, message)
			}
		}
		time.Sleep(2 * between)
		left := time.Now()
		_ = conn.Close()
		if after := (<-gone).Sub(left); after != 0 {
			t.Errorf("the stream learnt that its caller had gone after %v, want at once", after)
		}
	})
}
