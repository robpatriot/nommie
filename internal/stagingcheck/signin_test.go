//go:build staging

package stagingcheck

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"net/http"
	"sync"
	"testing"
	"time"
)

// Criterion 18.
func TestSignInThroughTheSite(t *testing.T) {
	s := sharedSession(t)
	if !hasSessionCookie(s.jar) {
		t.Fatalf("the jar holds no %s cookie", sessionCookie)
	}
	status, _, reply, err := getMe(t.Context(), s.client)
	if err != nil {
		t.Fatal(err)
	}
	if status != http.StatusOK {
		t.Fatalf("GetMe with the session = %d, want 200", status)
	}
	if reply.User.DisplayName != s.name {
		t.Fatalf("displayName = %q, want %q", reply.User.DisplayName, s.name)
	}
}

type firstMessage struct {
	status int
	flag   byte
	body   []byte
	err    error
}

// Criterion 17: WatchUser delivers its first message within two seconds and
// the stream stays open.
func TestWatchUserStreamsWithoutDelay(t *testing.T) {
	s := sharedSession(t)
	ctx, cancel := context.WithCancel(t.Context())
	var wg sync.WaitGroup
	result := make(chan firstMessage, 1)
	wg.Add(1)
	go func() {
		defer wg.Done()
		var m firstMessage
		defer func() { result <- m }()
		env := []byte{0, 0, 0, 0, 2, '{', '}'}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, siteURL+watchUserPath, bytes.NewReader(env))
		if err != nil {
			m.err = err
			return
		}
		req.Header.Set("Content-Type", "application/connect+json")
		req.Header.Set("Connect-Protocol-Version", "1")
		sendCompatibility(req)
		client := newClient(s.jar)
		client.Timeout = 0
		resp, err := client.Do(req)
		if err != nil {
			m.err = err
			return
		}
		defer func() { _ = resp.Body.Close() }()
		m.status = resp.StatusCode
		var head [5]byte
		if _, err := io.ReadFull(resp.Body, head[:]); err != nil {
			m.err = err
			return
		}
		m.flag = head[0]
		m.body = make([]byte, binary.BigEndian.Uint32(head[1:]))
		_, m.err = io.ReadFull(resp.Body, m.body)
	}()

	var m firstMessage
	select {
	case m = <-result:
	case <-time.After(2 * time.Second):
		cancel()
		wg.Wait()
		t.Fatal("no first message within two seconds")
	}
	cancel()
	wg.Wait()

	if m.err != nil {
		t.Fatalf("reading the first message: %v", m.err)
	}
	if m.status != http.StatusOK {
		t.Fatalf("status = %d, want 200", m.status)
	}
	if m.flag != 0 {
		t.Fatalf("first envelope flag = %#x, want a message (0x00), not the end of the stream", m.flag)
	}
	if !json.Valid(m.body) {
		t.Fatalf("first message is not JSON: %q", m.body)
	}
}
