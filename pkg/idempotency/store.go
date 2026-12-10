package idempotency

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

const (
	StatusInProgress = "IN_PROGRESS"
	StatusCompleted  = "COMPLETED"
)

var (
	// ErrPayloadMismatch indicates an Idempotency-Key was reused with altered request fields.
	ErrPayloadMismatch = errors.New("idempotency key reused with a different request payload")
	// ErrInProgress indicates a concurrent transaction holds an unfinished non-tx memory lock.
	ErrInProgress = errors.New("idempotency key execution already in progress")
)

// Record represents a stored idempotency state.
type Record struct {
	Scope         string
	Key           string
	RequestSHA256 string
	Status        string
	ResponseJSON  []byte
}

// HashRequest computes a deterministic SHA-256 digest over canonical request fields.
func HashRequest(parts ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x1f")))
	return hex.EncodeToString(sum[:])
}

// NewUUID generates an RFC 4122 v4 UUID using crypto/rand without external dependencies.
func NewUUID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("crypto/rand uuid: %w", err)
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16]), nil
}

// BeginTx locks (scope, key) inside tx. When already completed with matching requestHash,
// replay=true and storedResponse holds the previous JSON payload.
func BeginTx(ctx context.Context, tx pgx.Tx, scope, key, requestHash string) (replay bool, storedResponse []byte, err error) {
	const insertSQL = `
INSERT INTO idempotency_keys (scope, idempotency_key, request_sha256, status)
VALUES ($1, $2, $3, 'IN_PROGRESS')
ON CONFLICT (scope, idempotency_key) DO NOTHING`
	if _, err = tx.Exec(ctx, insertSQL, scope, key, requestHash); err != nil {
		return false, nil, err
	}

	const selectSQL = `
SELECT request_sha256, status, COALESCE(response_json, 'null'::jsonb)
  FROM idempotency_keys
 WHERE scope = $1 AND idempotency_key = $2
   FOR UPDATE`
	var storedHash, status string
	var body []byte
	if err = tx.QueryRow(ctx, selectSQL, scope, key).Scan(&storedHash, &status, &body); err != nil {
		return false, nil, err
	}
	if storedHash != requestHash {
		return false, nil, ErrPayloadMismatch
	}
	if status == StatusCompleted {
		return true, body, nil
	}
	return false, nil, nil
}

// CompleteTx persists the serialized JSON receipt for (scope, key) inside tx.
func CompleteTx(ctx context.Context, tx pgx.Tx, scope, key string, responseJSON []byte) error {
	const updateSQL = `
UPDATE idempotency_keys
   SET status = 'COMPLETED',
       response_json = $3::jsonb,
       updated_at = NOW()
 WHERE scope = $1 AND idempotency_key = $2`
	_, err := tx.Exec(ctx, updateSQL, scope, key, string(responseJSON))
	return err
}

// DBPool captures the minimal Exec/QueryRow methods required for non-transactional idempotency reservation.
type DBPool interface {
	Exec(ctx context.Context, sql string, arguments ...any) (pgconn.CommandTag, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// ReservePool claims an IN_PROGRESS idempotency key in a single autocommit statement so external I/O
// (such as card PSP capture) never holds an open PostgreSQL transaction or FOR UPDATE row lock.
func ReservePool(ctx context.Context, db DBPool, scope, key, requestHash string) (replay bool, storedResponse []byte, err error) {
	const claimSQL = `
INSERT INTO idempotency_keys (scope, idempotency_key, request_sha256, status)
VALUES ($1, $2, $3, 'IN_PROGRESS')
ON CONFLICT (scope, idempotency_key) DO UPDATE
   SET updated_at = NOW()
 WHERE idempotency_keys.status = 'IN_PROGRESS'
   AND idempotency_keys.request_sha256 = EXCLUDED.request_sha256
   AND idempotency_keys.updated_at < NOW() - INTERVAL '30 seconds'`
	tag, err := db.Exec(ctx, claimSQL, scope, key, requestHash)
	if err != nil {
		return false, nil, err
	}
	if tag.RowsAffected() == 1 {
		return false, nil, nil
	}

	const checkSQL = `
SELECT request_sha256, status, COALESCE(response_json, 'null'::jsonb)
  FROM idempotency_keys
 WHERE scope = $1 AND idempotency_key = $2`
	var storedHash, status string
	var body []byte
	if err := db.QueryRow(ctx, checkSQL, scope, key).Scan(&storedHash, &status, &body); err != nil {
		return false, nil, err
	}
	if storedHash != requestHash {
		return false, nil, ErrPayloadMismatch
	}
	if status == StatusCompleted {
		return true, body, nil
	}
	return false, nil, ErrInProgress
}

// AbortPool clears an unfinished IN_PROGRESS reservation when external I/O fails so client retries can proceed.
func AbortPool(ctx context.Context, db DBPool, scope, key string) {
	const delSQL = `DELETE FROM idempotency_keys WHERE scope = $1 AND idempotency_key = $2 AND status = 'IN_PROGRESS'`
	_, _ = db.Exec(ctx, delSQL, scope, key)
}

// MemoryStore provides an in-memory equivalent for fast unit tests without PostgreSQL.
type MemoryStore struct {
	mu      sync.Mutex
	records map[string]Record
}

// NewMemoryStore creates an in-memory idempotency guard.
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{records: make(map[string]Record)}
}

// Begin checks or reserves (scope, key) in memory.
func (m *MemoryStore) Begin(scope, key, requestHash string) (bool, []byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	composite := scope + ":" + key
	if rec, ok := m.records[composite]; ok {
		if rec.RequestSHA256 != requestHash {
			return false, nil, ErrPayloadMismatch
		}
		if rec.Status == StatusCompleted {
			cp := append([]byte(nil), rec.ResponseJSON...)
			return true, cp, nil
		}
		return false, nil, ErrInProgress
	}
	m.records[composite] = Record{
		Scope:         scope,
		Key:           key,
		RequestSHA256: requestHash,
		Status:        StatusInProgress,
	}
	return false, nil, nil
}

// Complete marks (scope, key) completed with responseJSON.
func (m *MemoryStore) Complete(scope, key string, responseJSON []byte) {
	m.mu.Lock()
	defer m.mu.Unlock()
	composite := scope + ":" + key
	rec := m.records[composite]
	rec.Status = StatusCompleted
	rec.ResponseJSON = append([]byte(nil), responseJSON...)
	m.records[composite] = rec
}

// Abort removes an in-progress reservation on rolled-back failures.
func (m *MemoryStore) Abort(scope, key string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	composite := scope + ":" + key
	if rec, ok := m.records[composite]; ok && rec.Status == StatusInProgress {
		delete(m.records, composite)
	}
}
