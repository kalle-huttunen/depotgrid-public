package outbox

import (
	"errors"
	"fmt"
	"testing"
)

func TestEvaluateConsumerOutcomeIsolatesPoisonPillsAndExhaustedRetries(t *testing.T) {
	if got := EvaluateConsumerOutcome(nil, 1, 4); got != DecisionAck {
		t.Fatalf("expected DecisionAck on nil error, got %v", got)
	}

	poisonErr := fmt.Errorf("unmarshal order event: %w", ErrPoisonPill)
	if got := EvaluateConsumerOutcome(poisonErr, 1, 4); got != DecisionDeadLetter {
		t.Fatalf("expected DecisionDeadLetter on attempt 1 for poison pill, got %v", got)
	}

	transientErr := errors.New("temporary postgres connection reset")
	if got := EvaluateConsumerOutcome(transientErr, 2, 4); got != DecisionRetry {
		t.Fatalf("expected DecisionRetry before maxDeliver, got %v", got)
	}
	if got := EvaluateConsumerOutcome(transientErr, 4, 4); got != DecisionDeadLetter {
		t.Fatalf("expected DecisionDeadLetter when deliveryAttempt reaches maxDeliver, got %v", got)
	}
}
