package outbox

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/nats-io/nats.go"
)

const (
	StreamOrders  = "COMMERCE_ORDERS"
	SubjectOrders = "commerce.order.completed.v1"
	StreamDLQ     = "COMMERCE_DLQ"
	SubjectDLQ    = "commerce.order.dlq.v1"

	HeaderFailureReason = "X-Depot-Failure-Reason"
	HeaderOriginalMsgID = "X-Depot-Original-Msg-Id"
	HeaderTraceparent   = "traceparent"
)

// ErrPoisonPill marks a message as permanently unprocessable so it moves straight to DLQ.
var ErrPoisonPill = errors.New("poison pill message")

// Event represents a transactional outbox row committed alongside domain mutations.
type Event struct {
	ID            string
	AggregateType string
	AggregateID   string
	Subject       string
	Payload       []byte
	Traceparent   string
}

// Publisher abstracts message publication for NATS JetStream and unit tests.
type Publisher interface {
	PublishOutbox(ctx context.Context, ev Event) error
}

// EnqueueTx inserts an unpublished event into outbox_events inside tx.
func EnqueueTx(ctx context.Context, tx pgx.Tx, ev Event) error {
	const q = `
INSERT INTO outbox_events (id, aggregate_type, aggregate_id, subject, payload, traceparent)
VALUES ($1, $2, $3, $4, $5, $6)`
	_, err := tx.Exec(ctx, q, ev.ID, ev.AggregateType, ev.AggregateID, ev.Subject, ev.Payload, ev.Traceparent)
	return err
}

// EnsureJetStreamStreams creates the durable order and DLQ streams idempotently.
func EnsureJetStreamStreams(js nats.JetStreamContext) error {
	streams := []nats.StreamConfig{
		{
			Name:       StreamOrders,
			Subjects:   []string{SubjectOrders},
			Storage:    nats.FileStorage,
			Duplicates: 10 * time.Minute,
		},
		{
			Name:     StreamDLQ,
			Subjects: []string{SubjectDLQ},
			Storage:  nats.FileStorage,
		},
	}
	for i := range streams {
		cfg := streams[i]
		if _, err := js.StreamInfo(cfg.Name); err != nil {
			if _, addErr := js.AddStream(&cfg); addErr != nil {
				return fmt.Errorf("create stream %s: %w", cfg.Name, addErr)
			}
		}
	}
	return nil
}

// JetStreamPublisher publishes outbox events with Nats-Msg-Id broker deduplication.
type JetStreamPublisher struct {
	js nats.JetStreamContext
}

// NewJetStreamPublisher wraps a JetStreamContext.
func NewJetStreamPublisher(js nats.JetStreamContext) *JetStreamPublisher {
	return &JetStreamPublisher{js: js}
}

// PublishOutbox publishes ev to NATS JetStream with deduplication ID and W3C traceparent.
func (p *JetStreamPublisher) PublishOutbox(ctx context.Context, ev Event) error {
	msg := nats.NewMsg(ev.Subject)
	msg.Data = ev.Payload
	msg.Header.Set(nats.MsgIdHdr, ev.ID)
	if ev.Traceparent != "" {
		msg.Header.Set(HeaderTraceparent, ev.Traceparent)
	}
	_, err := p.js.PublishMsg(msg, nats.Context(ctx))
	return err
}

// Poller drains unpublished outbox_events rows in bounded batches.
type Poller struct {
	pool      *pgxpool.Pool
	publisher Publisher
	batchSize int
}

// NewPoller constructs a PostgreSQL outbox publisher worker.
func NewPoller(pool *pgxpool.Pool, publisher Publisher, batchSize int) *Poller {
	if batchSize <= 0 {
		batchSize = 50
	}
	return &Poller{pool: pool, publisher: publisher, batchSize: batchSize}
}

// FlushBatch locks and publishes one batch of pending outbox events.
func (p *Poller) FlushBatch(ctx context.Context) (int, error) {
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	const selectSQL = `
SELECT id, aggregate_type, aggregate_id, subject, payload, traceparent
  FROM outbox_events
 WHERE published_at IS NULL
 ORDER BY created_at ASC
 LIMIT $1
   FOR UPDATE SKIP LOCKED`
	rows, err := tx.Query(ctx, selectSQL, p.batchSize)
	if err != nil {
		return 0, err
	}
	var batch []Event
	for rows.Next() {
		var ev Event
		if scanErr := rows.Scan(&ev.ID, &ev.AggregateType, &ev.AggregateID, &ev.Subject, &ev.Payload, &ev.Traceparent); scanErr != nil {
			rows.Close()
			return 0, scanErr
		}
		batch = append(batch, ev)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}

	publishedCount := 0
	for _, ev := range batch {
		if pubErr := p.publisher.PublishOutbox(ctx, ev); pubErr != nil {
			const errSQL = `
UPDATE outbox_events
   SET publish_attempts = publish_attempts + 1,
       last_error = $2
 WHERE id = $1`
			_, _ = tx.Exec(ctx, errSQL, ev.ID, pubErr.Error())
			continue
		}
		const okSQL = `
UPDATE outbox_events
   SET published_at = NOW(),
       publish_attempts = publish_attempts + 1,
       last_error = ''
 WHERE id = $1`
		if _, execErr := tx.Exec(ctx, okSQL, ev.ID); execErr != nil {
			return publishedCount, execErr
		}
		publishedCount++
	}

	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	return publishedCount, nil
}

// OldestUnpushedAgeSeconds returns the lag of the oldest unpublished outbox row.
func (p *Poller) OldestUnpushedAgeSeconds(ctx context.Context) (float64, error) {
	const q = `
SELECT COALESCE(EXTRACT(EPOCH FROM (NOW() - MIN(created_at))), 0)
  FROM outbox_events
 WHERE published_at IS NULL`
	var lag float64
	err := p.pool.QueryRow(ctx, q).Scan(&lag)
	return lag, err
}

// DecideDeliveryAction evaluates a consumer handler error and determines whether to Ack,
// Nak with backoff, or forward the message to the Dead-Letter Queue so later messages proceed.
type DeliveryDecision int

const (
	DecisionAck DeliveryDecision = iota
	DecisionRetry
	DecisionDeadLetter
)

// EvaluateConsumerOutcome classifies handler errors against ErrPoisonPill and maxDeliver.
func EvaluateConsumerOutcome(err error, deliveryAttempt, maxDeliver int) DeliveryDecision {
	if err == nil {
		return DecisionAck
	}
	if maxDeliver <= 0 {
		maxDeliver = 4
	}
	if errors.Is(err, ErrPoisonPill) || deliveryAttempt >= maxDeliver {
		return DecisionDeadLetter
	}
	return DecisionRetry
}

// ForwardToDLQ publishes rawData onto dlqSubject carrying failure diagnostics.
func ForwardToDLQ(ctx context.Context, js nats.JetStreamContext, dlqSubject, originalMsgID, traceparent, reason string, rawData []byte) error {
	msg := nats.NewMsg(dlqSubject)
	msg.Data = rawData
	msg.Header.Set(HeaderFailureReason, reason)
	if originalMsgID != "" {
		msg.Header.Set(HeaderOriginalMsgID, originalMsgID)
	}
	if traceparent != "" {
		msg.Header.Set(HeaderTraceparent, traceparent)
	}
	_, err := js.PublishMsg(msg, nats.Context(ctx))
	return err
}
