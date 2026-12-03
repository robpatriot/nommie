// Command server is the Nommie backend.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
)

const (
	listenAddr        = "localhost:8080"
	readHeaderTimeout = 10 * time.Second
	shutdownTimeout   = 10 * time.Second
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	// Restore default signal handling once shutdown starts, so a second
	// signal ends the process at once.
	context.AfterFunc(ctx, stop)

	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	ln, err := net.Listen("tcp", listenAddr)
	if err != nil {
		log.Error("listening", "addr", listenAddr, "error", err)
		os.Exit(1)
	}
	if err := run(ctx, log, ln); err != nil {
		log.Error("server stopped", "error", err)
		os.Exit(1)
	}
}

// run serves on ln until ctx is cancelled, then shuts down within
// shutdownTimeout. It closes ln.
func run(ctx context.Context, log *slog.Logger, ln net.Listener) error {
	srv := &http.Server{Handler: newHandler(), ReadHeaderTimeout: readHeaderTimeout}
	served := make(chan error, 1)
	go func() { served <- srv.Serve(ln) }()
	log.Info("listening", "addr", ln.Addr().String())

	select {
	case err := <-served:
		return fmt.Errorf("serving: %w", err)
	case <-ctx.Done():
	}

	// The parent context is already cancelled; the deadline must outlive it.
	shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), shutdownTimeout)
	defer cancel()
	shutdownErr := srv.Shutdown(shutdownCtx)
	if err := <-served; !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("serving: %w", err)
	}
	if shutdownErr != nil {
		return fmt.Errorf("shutting down: %w", shutdownErr)
	}
	return nil
}

func newHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", handleLiveness)
	return mux
}

// handleLiveness answers whenever the process can serve HTTP. It checks no
// dependency, so a database outage never gets the process restarted.
func handleLiveness(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}
