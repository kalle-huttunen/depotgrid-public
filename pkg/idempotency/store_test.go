package idempotency

import (
	"errors"
	"testing"
)

func TestMemoryStoreReplayAndPayloadMismatch(t *testing.T) {
	store := NewMemoryStore()
	h1 := HashRequest("acct-1", "EU", "wallet", "game-karelian-signal")
	h2 := HashRequest("acct-1", "EU", "wallet", "game-orbital-salvage")

	replay, body, err := store.Begin("acct-1", "idem-001", h1)
	if err != nil || replay || body != nil {
		t.Fatalf("expected fresh reservation, got replay=%v err=%v", replay, err)
	}

	store.Complete("acct-1", "idem-001", []byte(`{"order_id":"ord-100"}`))

	replay, body, err = store.Begin("acct-1", "idem-001", h1)
	if err != nil || !replay || string(body) != `{"order_id":"ord-100"}` {
		t.Fatalf("expected idempotent replay, got replay=%v body=%s err=%v", replay, string(body), err)
	}

	_, _, err = store.Begin("acct-1", "idem-001", h2)
	if !errors.Is(err, ErrPayloadMismatch) {
		t.Fatalf("expected ErrPayloadMismatch, got %v", err)
	}
}
