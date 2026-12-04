// Command server is the throwaway backend for the streaming spike.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"sync"
	"syscall"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"

	spikev1 "github.com/robpatriot/nommie/spike/gen/spike/v1"
	"github.com/robpatriot/nommie/spike/gen/spike/v1/spikev1connect"
)

type hub struct {
	mu       sync.Mutex
	versions map[string]uint64
	subs     map[string]map[chan struct{}]struct{}
	// stopping is closed when shutdown begins, so open streams end cleanly.
	stopping  chan struct{}
	heartbeat time.Duration
	log       *slog.Logger
}

func (h *hub) version(topic string) uint64 {
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, ok := h.versions[topic]; !ok {
		// Start from the clock so versions keep rising across restarts.
		h.versions[topic] = uint64(time.Now().UnixMilli())
	}
	return h.versions[topic]
}

func (h *hub) subscribe(topic string) (chan struct{}, func()) {
	ch := make(chan struct{}, 1)
	h.mu.Lock()
	if h.subs[topic] == nil {
		h.subs[topic] = map[chan struct{}]struct{}{}
	}
	h.subs[topic][ch] = struct{}{}
	h.mu.Unlock()
	return ch, func() {
		h.mu.Lock()
		delete(h.subs[topic], ch)
		h.mu.Unlock()
	}
}

func (h *hub) Bump(_ context.Context, req *spikev1.BumpRequest) (*spikev1.BumpResponse, error) {
	topic := req.GetTopic()
	h.version(topic)
	h.mu.Lock()
	h.versions[topic]++
	v := h.versions[topic]
	for ch := range h.subs[topic] {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
	h.mu.Unlock()
	return &spikev1.BumpResponse{Version: v}, nil
}

func (h *hub) Watch(ctx context.Context, req *spikev1.WatchRequest, stream spikev1connect.SpikeServiceWatchServerStream) error {
	topic := req.GetTopic()
	// Subscribe before reading the version, so a bump in between is not missed.
	changed, unsubscribe := h.subscribe(topic)
	defer unsubscribe()
	h.log.Info("stream open", "topic", topic, "last_version", req.GetLastVersion())
	defer h.log.Info("stream closed", "topic", topic)

	sendSnapshot := func() error {
		return stream.Send(&spikev1.WatchResponse{Kind: &spikev1.WatchResponse_Snapshot{
			Snapshot: &spikev1.Snapshot{Version: h.version(topic), SentUnixMs: time.Now().UnixMilli()},
		}})
	}
	if err := sendSnapshot(); err != nil {
		return err
	}
	tick := time.NewTicker(h.heartbeat)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-h.stopping:
			return nil
		case <-changed:
			if err := sendSnapshot(); err != nil {
				return err
			}
		case <-tick.C:
			err := stream.Send(&spikev1.WatchResponse{Kind: &spikev1.WatchResponse_Heartbeat{
				Heartbeat: &spikev1.Heartbeat{Version: h.version(topic), SentUnixMs: time.Now().UnixMilli()},
			}})
			if err != nil {
				return err
			}
		}
	}
}

func main() {
	log := slog.New(slog.NewTextHandler(os.Stdout, nil))
	heartbeatMS, _ := strconv.Atoi(os.Getenv("HEARTBEAT_MS"))
	if heartbeatMS <= 0 {
		heartbeatMS = 2000
	}
	h := &hub{
		versions:  map[string]uint64{},
		subs:      map[string]map[chan struct{}]struct{}{},
		stopping:  make(chan struct{}),
		heartbeat: time.Duration(heartbeatMS) * time.Millisecond,
		log:       log,
	}

	mux := http.NewServeMux()
	server := connect.NewServer()
	spikev1connect.RegisterSpikeServiceHandler(server, h)
	connecthttp.Mount(mux, server)
	srv := &http.Server{Addr: ":8081", Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	// Accept cleartext HTTP/2 as well, so Caddy can be tried with either.
	srv.Protocols = new(http.Protocols)
	srv.Protocols.SetHTTP1(true)
	srv.Protocols.SetUnencryptedHTTP2(true)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		log.Info("shutting down")
		close(h.stopping)
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
	}()

	log.Info("listening", "addr", srv.Addr, "heartbeat", h.heartbeat.String())
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Error("serving", "error", err)
		os.Exit(1)
	}
	// Give Shutdown a moment to finish draining before the process exits.
	time.Sleep(200 * time.Millisecond)
}
