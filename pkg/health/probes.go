package health

import (
	"context"
	"errors"
	"net/http"
	"sync/atomic"
	"time"
)

// ReadyCheckFunc validates whether a service can currently accept live traffic.
type ReadyCheckFunc func(ctx context.Context) error

// Coordinator manages separated Kubernetes startup, liveness, and readiness state
// alongside graceful SIGTERM pre-drain endpoint propagation.
type Coordinator struct {
	started    atomic.Bool
	draining   atomic.Bool
	readyCheck ReadyCheckFunc
}

// NewCoordinator constructs a probe coordinator with an optional readiness check.
func NewCoordinator(readyCheck ReadyCheckFunc) *Coordinator {
	return &Coordinator{readyCheck: readyCheck}
}

// MarkStarted signals that service initialization completed and /health/startup may pass.
func (c *Coordinator) MarkStarted() {
	c.started.Store(true)
}

// BeginDrain flips /health/ready to 503 immediately on SIGTERM prior to socket shutdown.
func (c *Coordinator) BeginDrain() {
	c.draining.Store(true)
}

// IsDraining reports whether graceful termination has started.
func (c *Coordinator) IsDraining() bool {
	return c.draining.Load()
}

// RegisterHandlers mounts /health/startup, /health/live, and /health/ready on mux.
func (c *Coordinator) RegisterHandlers(mux *http.ServeMux) {
	mux.HandleFunc("/health/startup", c.handleStartup)
	mux.HandleFunc("/health/live", c.handleLive)
	mux.HandleFunc("/health/ready", c.handleReady)
}

func (c *Coordinator) handleStartup(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if !c.started.Load() {
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte(`{"status":"starting"}`))
		return
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(`{"status":"started"}`))
}

// handleLive verifies local process responsiveness only and never touches backing stores.
func (c *Coordinator) handleLive(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(`{"status":"alive"}`))
}

func (c *Coordinator) handleReady(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if !c.started.Load() || c.draining.Load() {
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte(`{"status":"draining_or_unstarted"}`))
		return
	}
	if c.readyCheck != nil {
		ctx, cancel := context.WithTimeout(r.Context(), 500*time.Millisecond)
		defer cancel()
		if err := c.readyCheck(ctx); err != nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"status":"dependency_unready"}`))
			return
		}
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(`{"status":"ready"}`))
}

// ServeWithGracefulDrain runs srv until ctx cancels, then fails /health/ready for preWait
// so Envoy removes the endpoint before draining active HTTP requests and background workers.
func (c *Coordinator) ServeWithGracefulDrain(
	ctx context.Context,
	srv *http.Server,
	preWait time.Duration,
	shutdownTimeout time.Duration,
	onShutdown func(context.Context) error,
) error {
	errCh := make(chan error, 1)
	go func() {
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
			return
		}
		errCh <- nil
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
	}

	c.BeginDrain()
	if preWait > 0 {
		time.Sleep(preWait)
	}

	drainCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()

	srvErr := srv.Shutdown(drainCtx)
	var hookErr error
	if onShutdown != nil {
		hookErr = onShutdown(drainCtx)
	}
	if srvErr != nil {
		return srvErr
	}
	if hookErr != nil {
		return hookErr
	}
	return <-errCh
}
