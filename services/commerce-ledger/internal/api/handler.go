package api

import (
	"context"
	"errors"
	"time"

	depotgridv1 "depotgrid/gen/go/depotgrid/v1"
	"depotgrid/gen/go/depotgrid/v1/depotgridv1connect"
	"depotgrid/pkg/idempotency"
	"depotgrid/services/commerce-ledger/internal/app"
	"depotgrid/services/commerce-ledger/internal/domain"

	"connectrpc.com/connect"
)

const checkoutTimeout = 5 * time.Second

// Handler exposes CommerceService over Connect-RPC.
type Handler struct {
	depotgridv1connect.UnimplementedCommerceServiceHandler
	svc *app.Service
}

// NewHandler creates a Connect-RPC handler for CommerceService.
func NewHandler(svc *app.Service) *Handler {
	return &Handler{svc: svc}
}

func (h *Handler) Checkout(ctx context.Context, req *connect.Request[depotgridv1.CheckoutRequest]) (*connect.Response[depotgridv1.CheckoutResponse], error) {
	cCtx, cancel := context.WithTimeout(ctx, checkoutTimeout)
	defer cancel()

	gameIDs := make([]string, 0, len(req.Msg.GetItems()))
	for _, it := range req.Msg.GetItems() {
		if it.GetGameId() != "" {
			gameIDs = append(gameIDs, it.GetGameId())
		}
	}

	receipt, err := h.svc.Checkout(cCtx, app.CheckoutInput{
		AccountID:          req.Msg.GetAccountId(),
		IdempotencyKey:     req.Msg.GetIdempotencyKey(),
		RegionCode:         req.Msg.GetRegionCode(),
		PaymentMethod:      req.Msg.GetPaymentMethod(),
		GameIDs:            gameIDs,
		ApplyBundlePreview: req.Msg.GetApplyBundlePreview(),
	})
	if err != nil {
		return nil, mapCommerceError(err)
	}
	return connect.NewResponse(&depotgridv1.CheckoutResponse{
		Receipt: toProtoReceipt(receipt),
	}), nil
}

func (h *Handler) GetOrder(ctx context.Context, req *connect.Request[depotgridv1.GetOrderRequest]) (*connect.Response[depotgridv1.GetOrderResponse], error) {
	cCtx, cancel := context.WithTimeout(ctx, checkoutTimeout)
	defer cancel()

	receipt, err := h.svc.GetOrder(cCtx, req.Msg.GetAccountId(), req.Msg.GetOrderId())
	if err != nil {
		return nil, mapCommerceError(err)
	}
	return connect.NewResponse(&depotgridv1.GetOrderResponse{
		Receipt: toProtoReceipt(receipt),
	}), nil
}

func (h *Handler) GetWalletBalance(ctx context.Context, req *connect.Request[depotgridv1.GetWalletBalanceRequest]) (*connect.Response[depotgridv1.GetWalletBalanceResponse], error) {
	cCtx, cancel := context.WithTimeout(ctx, checkoutTimeout)
	defer cancel()

	w, err := h.svc.GetWalletBalance(cCtx, req.Msg.GetAccountId())
	if err != nil {
		return nil, mapCommerceError(err)
	}
	return connect.NewResponse(&depotgridv1.GetWalletBalanceResponse{
		AccountId:    w.AccountID,
		Handle:       w.Handle,
		RegionCode:   w.RegionCode,
		CurrencyCode: w.CurrencyCode,
		BalanceCents: w.BalanceCents,
	}), nil
}

func (h *Handler) CreditDemoWallet(ctx context.Context, req *connect.Request[depotgridv1.CreditDemoWalletRequest]) (*connect.Response[depotgridv1.CreditDemoWalletResponse], error) {
	cCtx, cancel := context.WithTimeout(ctx, checkoutTimeout)
	defer cancel()

	w, err := h.svc.CreditDemoWallet(cCtx, req.Msg.GetAccountId(), req.Msg.GetIdempotencyKey(), req.Msg.GetAmountCents())
	if err != nil {
		return nil, mapCommerceError(err)
	}
	return connect.NewResponse(&depotgridv1.CreditDemoWalletResponse{
		AccountId:    w.AccountID,
		CurrencyCode: w.CurrencyCode,
		BalanceCents: w.BalanceCents,
	}), nil
}

func toProtoReceipt(r domain.OrderReceipt) *depotgridv1.OrderReceipt {
	items := make([]*depotgridv1.OrderItemReceipt, 0, len(r.Items))
	for _, it := range r.Items {
		items = append(items, &depotgridv1.OrderItemReceipt{
			GameId:          it.GameID,
			Slug:            it.Slug,
			Title:           it.Title,
			UnitPriceCents:  it.UnitPriceCents,
			DiscountPercent: it.DiscountPercent,
			FinalPriceCents: it.FinalPriceCents,
		})
	}
	lines := make([]*depotgridv1.LedgerLine, 0, len(r.LedgerEntries))
	for _, l := range r.LedgerEntries {
		lines = append(lines, &depotgridv1.LedgerLine{
			LedgerAccount: l.LedgerAccount,
			CurrencyCode:  l.CurrencyCode,
			DebitCents:    l.DebitCents,
			CreditCents:   l.CreditCents,
		})
	}
	return &depotgridv1.OrderReceipt{
		OrderId:          r.OrderID,
		AccountId:        r.AccountID,
		Status:           r.Status,
		CurrencyCode:     r.CurrencyCode,
		SubtotalCents:    r.SubtotalCents,
		DiscountCents:    r.DiscountCents,
		TotalCents:       r.TotalCents,
		PaymentMethod:    r.PaymentMethod,
		PspReference:     r.PSPReference,
		IdempotencyKey:   r.IdempotencyKey,
		IdempotentReplay: r.IdempotentReplay,
		CreatedAtUnixMs:  r.CreatedAtUnixMs,
		Items:            items,
		LedgerEntries:    lines,
	}
}

func mapCommerceError(err error) error {
	switch {
	case errors.Is(err, domain.ErrInvalidCheckout):
		return connect.NewError(connect.CodeInvalidArgument, err)
	case errors.Is(err, domain.ErrInsufficientWallet):
		return connect.NewError(connect.CodeFailedPrecondition, err)
	case errors.Is(err, idempotency.ErrPayloadMismatch):
		return connect.NewError(connect.CodeAlreadyExists, err)
	case errors.Is(err, idempotency.ErrInProgress):
		return connect.NewError(connect.CodeAborted, err)
	case errors.Is(err, domain.ErrOrderNotFound), errors.Is(err, domain.ErrAccountNotFound):
		return connect.NewError(connect.CodeNotFound, err)
	case errors.Is(err, domain.ErrPSPCaptureFailed):
		return connect.NewError(connect.CodeUnavailable, err)
	default:
		return connect.NewError(connect.CodeInternal, err)
	}
}
