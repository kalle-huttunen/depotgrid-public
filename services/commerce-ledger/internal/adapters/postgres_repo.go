package adapters

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	depotgridv1 "depotgrid/gen/go/depotgrid/v1"
	"depotgrid/pkg/idempotency"
	"depotgrid/pkg/outbox"
	"depotgrid/pkg/telemetry"
	"depotgrid/services/commerce-ledger/internal/domain"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/protobuf/proto"
)

// PostgresLedgerRepo executes atomic checkout, ledger, idempotency, and outbox transactions.
type PostgresLedgerRepo struct {
	pool *pgxpool.Pool
}

// NewPostgresLedgerRepo wraps a pgxpool.Pool.
func NewPostgresLedgerRepo(pool *pgxpool.Pool) *PostgresLedgerRepo {
	return &PostgresLedgerRepo{pool: pool}
}

// ExecuteAtomicCheckout runs idempotency checks, payment settlement, balanced ledger writes,
// and transactional outbox enqueue. External card PSP captures execute outside any DB transaction
// so PostgreSQL row locks and pool connections are never held across network I/O.
func (r *PostgresLedgerRepo) ExecuteAtomicCheckout(
	ctx context.Context,
	reqHash string,
	plan domain.OrderReceipt,
	capturePSP func(context.Context) (string, error),
) (domain.OrderReceipt, error) {
	if plan.PaymentMethod == domain.PaymentWallet {
		return r.executeWalletCheckout(ctx, reqHash, plan)
	}
	return r.executeExternalPSPCheckout(ctx, reqHash, plan, capturePSP)
}

func (r *PostgresLedgerRepo) executeWalletCheckout(
	ctx context.Context,
	reqHash string,
	plan domain.OrderReceipt,
) (domain.OrderReceipt, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return domain.OrderReceipt{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	replay, storedBody, err := idempotency.BeginTx(ctx, tx, plan.AccountID, plan.IdempotencyKey, reqHash)
	if err != nil {
		return domain.OrderReceipt{}, err
	}
	if replay {
		var prev domain.OrderReceipt
		if err := json.Unmarshal(storedBody, &prev); err != nil {
			return domain.OrderReceipt{}, fmt.Errorf("decode idempotent receipt: %w", err)
		}
		prev.IdempotentReplay = true
		if err := tx.Commit(ctx); err != nil {
			return domain.OrderReceipt{}, err
		}
		return prev, nil
	}

	const lockAcctSQL = `
SELECT currency_code, wallet_balance_cents
  FROM accounts
 WHERE id = $1
   FOR UPDATE`
	var acctCurrency string
	var walletBalance int64
	if err := tx.QueryRow(ctx, lockAcctSQL, plan.AccountID).Scan(&acctCurrency, &walletBalance); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.OrderReceipt{}, domain.ErrAccountNotFound
		}
		return domain.OrderReceipt{}, err
	}
	if walletBalance < plan.TotalCents {
		return domain.OrderReceipt{}, domain.ErrInsufficientWallet
	}
	const deductSQL = `UPDATE accounts SET wallet_balance_cents = wallet_balance_cents - $2 WHERE id = $1`
	if _, err := tx.Exec(ctx, deductSQL, plan.AccountID, plan.TotalCents); err != nil {
		return domain.OrderReceipt{}, err
	}
	plan.PSPReference = "wallet_internal_" + plan.OrderID

	if err := r.persistCommittedOrderTx(ctx, tx, plan); err != nil {
		return domain.OrderReceipt{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.OrderReceipt{}, fmt.Errorf("commit checkout transaction: %w", err)
	}
	return plan, nil
}

func (r *PostgresLedgerRepo) executeExternalPSPCheckout(
	ctx context.Context,
	reqHash string,
	plan domain.OrderReceipt,
	capturePSP func(context.Context) (string, error),
) (domain.OrderReceipt, error) {
	replay, storedBody, err := idempotency.ReservePool(ctx, r.pool, plan.AccountID, plan.IdempotencyKey, reqHash)
	if err != nil {
		return domain.OrderReceipt{}, err
	}
	if replay {
		var prev domain.OrderReceipt
		if err := json.Unmarshal(storedBody, &prev); err != nil {
			return domain.OrderReceipt{}, fmt.Errorf("decode idempotent receipt: %w", err)
		}
		prev.IdempotentReplay = true
		return prev, nil
	}

	var exists int
	if err := r.pool.QueryRow(ctx, `SELECT 1 FROM accounts WHERE id = $1`, plan.AccountID).Scan(&exists); err != nil {
		idempotency.AbortPool(ctx, r.pool, plan.AccountID, plan.IdempotencyKey)
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.OrderReceipt{}, domain.ErrAccountNotFound
		}
		return domain.OrderReceipt{}, err
	}

	pspRef, pspErr := capturePSP(ctx)
	if pspErr != nil {
		idempotency.AbortPool(ctx, r.pool, plan.AccountID, plan.IdempotencyKey)
		return domain.OrderReceipt{}, pspErr
	}
	plan.PSPReference = pspRef

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		idempotency.AbortPool(ctx, r.pool, plan.AccountID, plan.IdempotencyKey)
		return domain.OrderReceipt{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if err := r.persistCommittedOrderTx(ctx, tx, plan); err != nil {
		return domain.OrderReceipt{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.OrderReceipt{}, fmt.Errorf("commit card checkout transaction: %w", err)
	}
	return plan, nil
}

func (r *PostgresLedgerRepo) persistCommittedOrderTx(ctx context.Context, tx pgx.Tx, plan domain.OrderReceipt) error {
	const insertOrderSQL = `
INSERT INTO orders (id, account_id, status, currency_code, subtotal_cents, discount_cents, total_cents, payment_method, psp_reference, idempotency_key)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`
	if _, err := tx.Exec(ctx, insertOrderSQL,
		plan.OrderID, plan.AccountID, plan.Status, plan.CurrencyCode,
		plan.SubtotalCents, plan.DiscountCents, plan.TotalCents,
		plan.PaymentMethod, plan.PSPReference, plan.IdempotencyKey,
	); err != nil {
		return fmt.Errorf("insert order: %w", err)
	}

	gameIDs := make([]string, 0, len(plan.Items))
	for _, it := range plan.Items {
		gameIDs = append(gameIDs, it.GameID)
		const itemSQL = `
INSERT INTO order_items (order_id, game_id, slug, title, unit_price_cents, discount_percent, final_price_cents)
VALUES ($1, $2, $3, $4, $5, $6, $7)`
		if _, err := tx.Exec(ctx, itemSQL,
			plan.OrderID, it.GameID, it.Slug, it.Title, it.UnitPriceCents, it.DiscountPercent, it.FinalPriceCents,
		); err != nil {
			return fmt.Errorf("insert order item: %w", err)
		}
	}

	txID := "tx-" + plan.OrderID
	for _, line := range plan.LedgerEntries {
		const ledgerSQL = `
INSERT INTO ledger_entries (transaction_id, order_id, ledger_account, currency_code, debit_cents, credit_cents)
VALUES ($1, $2, $3, $4, $5, $6)`
		if _, err := tx.Exec(ctx, ledgerSQL,
			txID, plan.OrderID, line.LedgerAccount, line.CurrencyCode, line.DebitCents, line.CreditCents,
		); err != nil {
			return fmt.Errorf("insert ledger entry: %w", err)
		}
	}

	evID, err := idempotency.NewUUID()
	if err != nil {
		return err
	}
	hdr := make(http.Header)
	telemetry.InjectTraceHeaders(ctx, hdr)
	traceparent := hdr.Get("Traceparent")

	evProto := &depotgridv1.OrderCompletedEvent{
		EventId:          evID,
		OrderId:          plan.OrderID,
		AccountId:        plan.AccountID,
		GameIds:          gameIDs,
		CurrencyCode:     plan.CurrencyCode,
		TotalCents:       plan.TotalCents,
		OccurredAtUnixMs: plan.CreatedAtUnixMs,
		Traceparent:      traceparent,
	}
	payload, err := proto.Marshal(evProto)
	if err != nil {
		return fmt.Errorf("marshal order event: %w", err)
	}
	if err := outbox.EnqueueTx(ctx, tx, outbox.Event{
		ID:            evID,
		AggregateType: "order",
		AggregateID:   plan.OrderID,
		Subject:       outbox.SubjectOrders,
		Payload:       payload,
		Traceparent:   traceparent,
	}); err != nil {
		return fmt.Errorf("enqueue outbox event: %w", err)
	}

	receiptBytes, err := json.Marshal(plan)
	if err != nil {
		return err
	}
	return idempotency.CompleteTx(ctx, tx, plan.AccountID, plan.IdempotencyKey, receiptBytes)
}

// GetOrder loads a committed order receipt and its ledger entries.
func (r *PostgresLedgerRepo) GetOrder(ctx context.Context, accountID, orderID string) (domain.OrderReceipt, error) {
	const ordSQL = `
SELECT id, account_id, status, currency_code, subtotal_cents, discount_cents, total_cents,
       payment_method, psp_reference, idempotency_key, created_at
  FROM orders
 WHERE id = $1 AND account_id = $2`
	var rec domain.OrderReceipt
	var createdAt time.Time
	err := r.pool.QueryRow(ctx, ordSQL, orderID, accountID).Scan(
		&rec.OrderID, &rec.AccountID, &rec.Status, &rec.CurrencyCode,
		&rec.SubtotalCents, &rec.DiscountCents, &rec.TotalCents,
		&rec.PaymentMethod, &rec.PSPReference, &rec.IdempotencyKey, &createdAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.OrderReceipt{}, domain.ErrOrderNotFound
		}
		return domain.OrderReceipt{}, err
	}
	rec.CreatedAtUnixMs = createdAt.UnixMilli()

	const itemsSQL = `
SELECT game_id, slug, title, unit_price_cents, discount_percent, final_price_cents
  FROM order_items
 WHERE order_id = $1
 ORDER BY slug ASC`
	iRows, err := r.pool.Query(ctx, itemsSQL, orderID)
	if err != nil {
		return domain.OrderReceipt{}, err
	}
	for iRows.Next() {
		var it domain.PricedItem
		it.CurrencyCode = rec.CurrencyCode
		if scanErr := iRows.Scan(&it.GameID, &it.Slug, &it.Title, &it.UnitPriceCents, &it.DiscountPercent, &it.FinalPriceCents); scanErr != nil {
			iRows.Close()
			return domain.OrderReceipt{}, scanErr
		}
		rec.Items = append(rec.Items, it)
	}
	iRows.Close()

	const ledSQL = `
SELECT ledger_account, currency_code, debit_cents, credit_cents
  FROM ledger_entries
 WHERE order_id = $1
 ORDER BY id ASC`
	lRows, err := r.pool.Query(ctx, ledSQL, orderID)
	if err != nil {
		return domain.OrderReceipt{}, err
	}
	for lRows.Next() {
		var ll domain.LedgerLine
		if scanErr := lRows.Scan(&ll.LedgerAccount, &ll.CurrencyCode, &ll.DebitCents, &ll.CreditCents); scanErr != nil {
			lRows.Close()
			return domain.OrderReceipt{}, scanErr
		}
		rec.LedgerEntries = append(rec.LedgerEntries, ll)
	}
	lRows.Close()
	return rec, nil
}

// GetWallet loads buyer wallet balance.
func (r *PostgresLedgerRepo) GetWallet(ctx context.Context, accountID string) (domain.WalletAccount, error) {
	const q = `SELECT id, handle, region_code, currency_code, wallet_balance_cents FROM accounts WHERE id = $1`
	var w domain.WalletAccount
	if err := r.pool.QueryRow(ctx, q, accountID).Scan(&w.AccountID, &w.Handle, &w.RegionCode, &w.CurrencyCode, &w.BalanceCents); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.WalletAccount{}, domain.ErrAccountNotFound
		}
		return domain.WalletAccount{}, err
	}
	return w, nil
}

// CreditDemoWallet adds funds idempotently and records a balanced wallet top-up ledger transaction.
func (r *PostgresLedgerRepo) CreditDemoWallet(ctx context.Context, accountID, idemKey string, amountCents int64) (domain.WalletAccount, error) {
	if amountCents <= 0 || amountCents > 500000 {
		return domain.WalletAccount{}, domain.ErrInvalidCheckout
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return domain.WalletAccount{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	reqHash := idempotency.HashRequest("credit", accountID, fmt.Sprintf("%d", amountCents))
	replay, _, err := idempotency.BeginTx(ctx, tx, accountID, idemKey, reqHash)
	if err != nil {
		return domain.WalletAccount{}, err
	}
	if !replay {
		const updSQL = `
UPDATE accounts
   SET wallet_balance_cents = wallet_balance_cents + $2
 WHERE id = $1
 RETURNING handle, region_code, currency_code, wallet_balance_cents`
		var w domain.WalletAccount
		w.AccountID = accountID
		if err := tx.QueryRow(ctx, updSQL, accountID, amountCents).Scan(&w.Handle, &w.RegionCode, &w.CurrencyCode, &w.BalanceCents); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return domain.WalletAccount{}, domain.ErrAccountNotFound
			}
			return domain.WalletAccount{}, err
		}
		txID := "tx-topup-" + idemKey
		const ledSQL = `
INSERT INTO ledger_entries (transaction_id, order_id, ledger_account, currency_code, debit_cents, credit_cents)
VALUES ($1, NULL, 'psp_clearing', $2, $3, 0),
       ($1, NULL, 'buyer_wallet_liability', $2, 0, $3)`
		if _, err := tx.Exec(ctx, ledSQL, txID, w.CurrencyCode, amountCents); err != nil {
			return domain.WalletAccount{}, err
		}
		b, _ := json.Marshal(w)
		if err := idempotency.CompleteTx(ctx, tx, accountID, idemKey, b); err != nil {
			return domain.WalletAccount{}, err
		}
		if err := tx.Commit(ctx); err != nil {
			return domain.WalletAccount{}, err
		}
		return w, nil
	}
	_ = tx.Commit(ctx)
	return r.GetWallet(ctx, accountID)
}
