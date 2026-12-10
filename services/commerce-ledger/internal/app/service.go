package app

import (
	"context"
	"errors"
	"sort"
	"strconv"
	"strings"
	"time"

	"depotgrid/pkg/idempotency"
	"depotgrid/services/commerce-ledger/internal/domain"
)

// PriceResolver resolves regional game prices for a cart.
type PriceResolver interface {
	ResolveCartPrices(ctx context.Context, gameIDs []string, regionCode string) ([]domain.PricedItem, error)
}

// PSPClient captures external card payments.
type PSPClient interface {
	Capture(ctx context.Context, idempotencyKey string, amountCents int64, currency string) (string, error)
}

// LedgerRepository executes atomic PostgreSQL checkout and wallet operations.
type LedgerRepository interface {
	ExecuteAtomicCheckout(ctx context.Context, reqHash string, plan domain.OrderReceipt, capturePSP func(context.Context) (string, error)) (domain.OrderReceipt, error)
	GetOrder(ctx context.Context, accountID, orderID string) (domain.OrderReceipt, error)
	GetWallet(ctx context.Context, accountID string) (domain.WalletAccount, error)
	CreditDemoWallet(ctx context.Context, accountID, idemKey string, amountCents int64) (domain.WalletAccount, error)
}

// CheckoutMetrics records domain-level checkout SLI observations.
type CheckoutMetrics interface {
	ObserveCheckout(status, paymentMethod string, elapsed time.Duration)
}

// CheckoutInput carries validated checkout request fields.
type CheckoutInput struct {
	AccountID          string
	IdempotencyKey     string
	RegionCode         string
	PaymentMethod      string
	GameIDs            []string
	ApplyBundlePreview bool
}

// Service orchestrates idempotent checkouts and double-entry accounting.
type Service struct {
	repo    LedgerRepository
	pricer  PriceResolver
	psp     PSPClient
	metrics CheckoutMetrics
}

// NewService constructs a commerce application service.
func NewService(repo LedgerRepository, pricer PriceResolver, psp PSPClient, metrics CheckoutMetrics) *Service {
	return &Service{repo: repo, pricer: pricer, psp: psp, metrics: metrics}
}

// Checkout executes an idempotent order purchase.
func (s *Service) Checkout(ctx context.Context, in CheckoutInput) (domain.OrderReceipt, error) {
	start := time.Now()
	if strings.TrimSpace(in.AccountID) == "" || strings.TrimSpace(in.IdempotencyKey) == "" || len(in.GameIDs) == 0 {
		return domain.OrderReceipt{}, domain.ErrInvalidCheckout
	}

	sortedIDs := append([]string(nil), in.GameIDs...)
	sort.Strings(sortedIDs)
	region := strings.ToUpper(strings.TrimSpace(in.RegionCode))
	if region == "" {
		region = "EU"
	}

	priced, err := s.pricer.ResolveCartPrices(ctx, sortedIDs, region)
	if err != nil {
		s.record("error", in.PaymentMethod, time.Since(start))
		return domain.OrderReceipt{}, err
	}

	uid, err := idempotency.NewUUID()
	if err != nil {
		s.record("error", in.PaymentMethod, time.Since(start))
		return domain.OrderReceipt{}, err
	}
	orderID := "ord-" + strings.ReplaceAll(uid[:12], "-", "")

	plan, err := domain.BuildCheckoutPlan(
		orderID,
		in.AccountID,
		in.IdempotencyKey,
		in.PaymentMethod,
		priced,
		in.ApplyBundlePreview,
		time.Now().UTC(),
	)
	if err != nil {
		return domain.OrderReceipt{}, err
	}

	hashParts := append([]string{
		in.AccountID,
		region,
		plan.PaymentMethod,
		strconv.FormatBool(in.ApplyBundlePreview),
	}, sortedIDs...)
	reqHash := idempotency.HashRequest(hashParts...)

	receipt, err := s.repo.ExecuteAtomicCheckout(ctx, reqHash, plan, func(cCtx context.Context) (string, error) {
		return s.psp.Capture(cCtx, in.IdempotencyKey, plan.TotalCents, plan.CurrencyCode)
	})
	if err != nil {
		status := "error"
		if errors.Is(err, domain.ErrInsufficientWallet) ||
			errors.Is(err, domain.ErrInvalidCheckout) ||
			errors.Is(err, idempotency.ErrPayloadMismatch) ||
			errors.Is(err, idempotency.ErrInProgress) {
			status = "client_rejected"
		}
		s.record(status, plan.PaymentMethod, time.Since(start))
		return domain.OrderReceipt{}, err
	}

	s.record("ok", plan.PaymentMethod, time.Since(start))
	return receipt, nil
}

func (s *Service) GetOrder(ctx context.Context, accountID, orderID string) (domain.OrderReceipt, error) {
	if strings.TrimSpace(accountID) == "" || strings.TrimSpace(orderID) == "" {
		return domain.OrderReceipt{}, domain.ErrInvalidCheckout
	}
	return s.repo.GetOrder(ctx, accountID, orderID)
}

func (s *Service) GetWalletBalance(ctx context.Context, accountID string) (domain.WalletAccount, error) {
	if strings.TrimSpace(accountID) == "" {
		return domain.WalletAccount{}, domain.ErrInvalidCheckout
	}
	return s.repo.GetWallet(ctx, accountID)
}

func (s *Service) CreditDemoWallet(ctx context.Context, accountID, idemKey string, amountCents int64) (domain.WalletAccount, error) {
	if strings.TrimSpace(accountID) == "" || strings.TrimSpace(idemKey) == "" {
		return domain.WalletAccount{}, domain.ErrInvalidCheckout
	}
	return s.repo.CreditDemoWallet(ctx, accountID, idemKey, amountCents)
}

func (s *Service) record(status, method string, elapsed time.Duration) {
	if s.metrics != nil {
		s.metrics.ObserveCheckout(status, method, elapsed)
	}
}
