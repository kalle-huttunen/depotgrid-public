package adapters

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	depotgridv1 "depotgrid/gen/go/depotgrid/v1"
	"depotgrid/pkg/outbox"

	"github.com/nats-io/nats.go"
	"github.com/prometheus/client_golang/prometheus"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	"google.golang.org/protobuf/proto"
)

// EntitlementGranter persists entitlements from OrderCompleted events.
type EntitlementGranter interface {
	GrantEntitlementsIdempotent(ctx context.Context, accountID, orderID string, gameIDs []string) error
}

// OrderConsumer consumes commerce.order.completed.v1 and routes poison pills to commerce.order.dlq.v1.
type OrderConsumer struct {
	js           nats.JetStreamContext
	granter      EntitlementGranter
	logger       *slog.Logger
	maxDeliver   int
	consumerName string
	deliverNew   bool
	dlqTotal     *prometheus.CounterVec
	grantLag     *prometheus.HistogramVec
	track        string
}

// NewOrderConsumer registers metrics and constructs the durable JetStream consumer runner.
func NewOrderConsumer(
	js nats.JetStreamContext,
	granter EntitlementGranter,
	logger *slog.Logger,
	reg prometheus.Registerer,
	track string,
	maxDeliver int,
) *OrderConsumer {
	if maxDeliver <= 0 {
		maxDeliver = 4
	}
	dlqTotal := prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "depot_dlq_messages_total",
		Help: "Poison-pill or retry-exhausted NATS messages routed to DLQ.",
	}, []string{"subject", "reason"})
	grantLag := prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "depot_entitlement_grant_lag_seconds",
		Help:    "Elapsed seconds between order commit and depot license grant.",
		Buckets: []float64{0.05, 0.1, 0.25, 0.5, 1.0, 2.5, 5.0, 10.0},
	}, []string{"track"})
	reg.MustRegister(dlqTotal, grantLag)

	return &OrderConsumer{
		js:           js,
		granter:      granter,
		logger:       logger,
		maxDeliver:   maxDeliver,
		consumerName: "depot-entitlement-grant",
		dlqTotal:     dlqTotal,
		grantLag:     grantLag,
		track:        track,
	}
}

// WithIsolatedConsumer overrides the durable consumer name for isolated multi-tenant integration tests.
func (c *OrderConsumer) WithIsolatedConsumer(name string) *OrderConsumer {
	if name != "" {
		c.consumerName = name
		c.deliverNew = true
	}
	return c
}

// Start pulls messages from commerce.order.completed.v1 until ctx cancels.
func (c *OrderConsumer) Start(ctx context.Context) error {
	if err := outbox.EnsureJetStreamStreams(c.js); err != nil {
		return err
	}
	opts := []nats.SubOpt{
		nats.BindStream(outbox.StreamOrders),
		nats.MaxDeliver(c.maxDeliver + 2),
		nats.AckWait(10 * time.Second),
	}
	if c.deliverNew {
		opts = append(opts, nats.DeliverNew())
	}
	sub, err := c.js.PullSubscribe(
		outbox.SubjectOrders,
		c.consumerName,
		opts...,
	)
	if err != nil {
		return fmt.Errorf("pull subscribe %s: %w", outbox.SubjectOrders, err)
	}

	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			default:
			}
			msgs, fetchErr := sub.Fetch(10, nats.MaxWait(500*time.Millisecond))
			if fetchErr != nil {
				continue
			}
			for _, m := range msgs {
				c.handleMessage(ctx, m)
			}
		}
	}()
	return nil
}

func (c *OrderConsumer) handleMessage(ctx context.Context, m *nats.Msg) {
	attempt := 1
	if meta, err := m.Metadata(); err == nil && meta != nil {
		attempt = int(meta.NumDelivered)
	}

	traceparent := m.Header.Get(outbox.HeaderTraceparent)
	msgID := m.Header.Get(nats.MsgIdHdr)

	hdr := make(http.Header)
	if traceparent != "" {
		hdr.Set("Traceparent", traceparent)
	}
	mCtx := otel.GetTextMapPropagator().Extract(ctx, propagation.HeaderCarrier(hdr))
	mCtx, span := otel.Tracer("depot-service").Start(mCtx, "consume.OrderCompleted")
	defer span.End()

	err := c.decodeAndGrant(mCtx, m.Data)
	switch outbox.EvaluateConsumerOutcome(err, attempt, c.maxDeliver) {
	case outbox.DecisionAck:
		_ = m.Ack()
	case outbox.DecisionRetry:
		c.logger.WarnContext(mCtx, "transient entitlement grant error, retrying", slog.Int("attempt", attempt), slog.String("err", err.Error()))
		_ = m.NakWithDelay(time.Duration(attempt) * 500 * time.Millisecond)
	case outbox.DecisionDeadLetter:
		reason := "max_deliver_exceeded"
		if err != nil {
			reason = err.Error()
		}
		if dlqErr := outbox.ForwardToDLQ(mCtx, c.js, outbox.SubjectDLQ, msgID, traceparent, reason, m.Data); dlqErr != nil {
			c.logger.ErrorContext(mCtx, "failed forwarding poison pill to DLQ", slog.String("err", dlqErr.Error()))
			_ = m.NakWithDelay(time.Second)
			return
		}
		c.dlqTotal.WithLabelValues(outbox.SubjectOrders, "poison_or_exhausted").Inc()
		c.logger.WarnContext(mCtx, "isolated message into commerce.order.dlq.v1", slog.String("msg_id", msgID), slog.String("reason", reason))
		_ = m.Ack()
	}
}

func (c *OrderConsumer) decodeAndGrant(ctx context.Context, raw []byte) error {
	if len(raw) == 0 {
		return fmt.Errorf("empty event payload: %w", outbox.ErrPoisonPill)
	}
	var ev depotgridv1.OrderCompletedEvent
	if err := proto.Unmarshal(raw, &ev); err != nil {
		return fmt.Errorf("corrupt protobuf payload (%w): %w", err, outbox.ErrPoisonPill)
	}
	if ev.GetAccountId() == "" || ev.GetOrderId() == "" || len(ev.GetGameIds()) == 0 {
		return fmt.Errorf("missing required order fields (order=%q account=%q): %w", ev.GetOrderId(), ev.GetAccountId(), outbox.ErrPoisonPill)
	}

	if err := c.granter.GrantEntitlementsIdempotent(ctx, ev.GetAccountId(), ev.GetOrderId(), ev.GetGameIds()); err != nil {
		return err
	}
	if ev.GetOccurredAtUnixMs() > 0 {
		lag := time.Since(time.UnixMilli(ev.GetOccurredAtUnixMs())).Seconds()
		if lag >= 0 {
			c.grantLag.WithLabelValues(c.track).Observe(lag)
		}
	}
	return nil
}
