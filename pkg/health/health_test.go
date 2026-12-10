package health

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestSeparatedProbesKeepLivenessGreenWhenDatabaseHiccups(t *testing.T) {
	var dbHealthy atomic.Bool
	dbHealthy.Store(true)

	coord := NewCoordinator(func(context.Context) error {
		if !dbHealthy.Load() {
			return errors.New("postgres temporary timeout")
		}
		return nil
	})

	mux := http.NewServeMux()
	coord.RegisterHandlers(mux)

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/health/startup", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 before MarkStarted, got %d", rec.Code)
	}

	coord.MarkStarted()

	// Simulate transient downstream DB outage: /health/ready must turn 503 while /health/live stays 200.
	dbHealthy.Store(false)

	liveRec := httptest.NewRecorder()
	mux.ServeHTTP(liveRec, httptest.NewRequest(http.MethodGet, "/health/live", nil))
	if liveRec.Code != http.StatusOK {
		t.Fatalf("expected liveness 200 during DB outage, got %d", liveRec.Code)
	}

	readyRec := httptest.NewRecorder()
	mux.ServeHTTP(readyRec, httptest.NewRequest(http.MethodGet, "/health/ready", nil))
	if readyRec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected readiness 503 during DB outage, got %d", readyRec.Code)
	}
}

func TestGracefulDrainFlipsReadinessAndCompletesInFlightRequest(t *testing.T) {
	coord := NewCoordinator(nil)
	coord.MarkStarted()

	inFlightEntered := make(chan struct{})
	allowFinish := make(chan struct{})

	mux := http.NewServeMux()
	coord.RegisterHandlers(mux)
	mux.HandleFunc("/checkout", func(w http.ResponseWriter, _ *http.Request) {
		close(inFlightEntered)
		<-allowFinish
		w.WriteHeader(http.StatusOK)
	})

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()

	srv := &http.Server{Addr: addr, Handler: mux}
	ctx, cancel := context.WithCancel(context.Background())

	doneCh := make(chan error, 1)
	go func() {
		doneCh <- coord.ServeWithGracefulDrain(ctx, srv, 25*time.Millisecond, 2*time.Second, nil)
	}()

	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		resp, reqErr := http.Get("http://" + addr + "/health/ready")
		if reqErr == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				break
			}
		}
		time.Sleep(10 * time.Millisecond)
	}

	reqResult := make(chan int, 1)
	go func() {
		resp, reqErr := http.Get("http://" + addr + "/checkout")
		if reqErr != nil {
			reqResult <- 0
			return
		}
		_ = resp.Body.Close()
		reqResult <- resp.StatusCode
	}()

	<-inFlightEntered
	cancel()

	time.Sleep(5 * time.Millisecond)
	if !coord.IsDraining() {
		t.Fatalf("expected coordinator draining state after SIGTERM cancel")
	}

	close(allowFinish)
	if code := <-reqResult; code != http.StatusOK {
		t.Fatalf("expected in-flight checkout to complete with 200 during drain, got %d", code)
	}
	if err := <-doneCh; err != nil {
		t.Fatalf("ServeWithGracefulDrain returned error: %v", err)
	}
}
