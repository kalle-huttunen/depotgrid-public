package domain

import (
	"errors"
	"strings"
	"time"
)

const (
	PaymentWallet        = "wallet"
	PaymentSimulatedCard = "simulated_card"

	AccountBuyerWallet   = "buyer_wallet"
	AccountPSPClearing   = "psp_clearing"
	AccountPlatformFee   = "platform_fee"
	AccountStudioPayable = "studio_payable"
)

var (
	// ErrInvalidCheckout indicates missing or inconsistent checkout parameters.
	ErrInvalidCheckout = errors.New("invalid checkout parameters")
	// ErrInsufficientWallet indicates wallet_balance_cents is lower than order total.
	ErrInsufficientWallet = errors.New("insufficient wallet balance")
	// ErrPSPCaptureFailed indicates the payment processor rejected or faulted capture.
	ErrPSPCaptureFailed = errors.New("payment capture failed at psp")
	// ErrOrderNotFound indicates the requested order does not exist for the account.
	ErrOrderNotFound = errors.New("order not found")
	// ErrAccountNotFound indicates the buyer account does not exist.
	ErrAccountNotFound = errors.New("account not found")
)

// PricedItem carries authoritative catalog price data for one cart item.
type PricedItem struct {
	GameID          string `json:"game_id"`
	Slug            string `json:"slug"`
	Title           string `json:"title"`
	CurrencyCode    string `json:"currency_code"`
	UnitPriceCents  int64  `json:"unit_price_cents"`
	DiscountPercent int32  `json:"discount_percent"`
	FinalPriceCents int64  `json:"final_price_cents"`
}

// LedgerLine represents one debit or credit leg of a balanced double-entry transaction.
type LedgerLine struct {
	LedgerAccount string `json:"ledger_account"`
	CurrencyCode  string `json:"currency_code"`
	DebitCents    int64  `json:"debit_cents"`
	CreditCents   int64  `json:"credit_cents"`
}

// OrderReceipt is the immutable financial record stored in orders and idempotency_keys.
type OrderReceipt struct {
	OrderID          string       `json:"order_id"`
	AccountID        string       `json:"account_id"`
	Status           string       `json:"status"`
	CurrencyCode     string       `json:"currency_code"`
	SubtotalCents    int64        `json:"subtotal_cents"`
	DiscountCents    int64        `json:"discount_cents"`
	TotalCents       int64        `json:"total_cents"`
	PaymentMethod    string       `json:"payment_method"`
	PSPReference     string       `json:"psp_reference"`
	IdempotencyKey   string       `json:"idempotency_key"`
	IdempotentReplay bool         `json:"idempotent_replay"`
	CreatedAtUnixMs  int64        `json:"created_at_unix_ms"`
	Items            []PricedItem `json:"items"`
	LedgerEntries    []LedgerLine `json:"ledger_entries"`
}

// WalletAccount represents a buyer wallet balance in integer minor units.
type WalletAccount struct {
	AccountID    string
	Handle       string
	RegionCode   string
	CurrencyCode string
	BalanceCents int64
}

// BuildCheckoutPlan computes integer minor-unit order totals and exact double-entry ledger lines.
func BuildCheckoutPlan(
	orderID, accountID, idempotencyKey, paymentMethod string,
	items []PricedItem,
	applyBundlePreview bool,
	now time.Time,
) (OrderReceipt, error) {
	if strings.TrimSpace(accountID) == "" || strings.TrimSpace(idempotencyKey) == "" || len(items) == 0 {
		return OrderReceipt{}, ErrInvalidCheckout
	}
	method := strings.ToLower(strings.TrimSpace(paymentMethod))
	if method != PaymentWallet && method != PaymentSimulatedCard {
		return OrderReceipt{}, ErrInvalidCheckout
	}

	currency := items[0].CurrencyCode
	if currency == "" {
		return OrderReceipt{}, ErrInvalidCheckout
	}

	var subtotal, total int64
	resolvedItems := make([]PricedItem, len(items))
	for i, it := range items {
		if it.CurrencyCode != currency || it.UnitPriceCents < 0 || it.FinalPriceCents <= 0 {
			return OrderReceipt{}, ErrInvalidCheckout
		}
		finalItem := it.FinalPriceCents
		if applyBundlePreview && len(items) >= 2 {
			finalItem = (finalItem * 90) / 100
			if finalItem <= 0 {
				finalItem = 1
			}
		}
		cp := it
		cp.FinalPriceCents = finalItem
		resolvedItems[i] = cp
		subtotal += it.UnitPriceCents
		total += finalItem
	}

	discount := subtotal - total
	if discount < 0 {
		discount = 0
	}

	debitAccount := AccountPSPClearing
	if method == PaymentWallet {
		debitAccount = AccountBuyerWallet
	}
	platformFee := (total * 12) / 100
	studioPayable := total - platformFee

	var lines []LedgerLine
	lines = append(lines, LedgerLine{
		LedgerAccount: debitAccount,
		CurrencyCode:  currency,
		DebitCents:    total,
		CreditCents:   0,
	})
	if platformFee > 0 {
		lines = append(lines, LedgerLine{
			LedgerAccount: AccountPlatformFee,
			CurrencyCode:  currency,
			DebitCents:    0,
			CreditCents:   platformFee,
		})
	}
	lines = append(lines, LedgerLine{
		LedgerAccount: AccountStudioPayable,
		CurrencyCode:  currency,
		DebitCents:    0,
		CreditCents:   studioPayable,
	})

	return OrderReceipt{
		OrderID:         orderID,
		AccountID:       accountID,
		Status:          "PAID",
		CurrencyCode:    currency,
		SubtotalCents:   subtotal,
		DiscountCents:   discount,
		TotalCents:      total,
		PaymentMethod:   method,
		IdempotencyKey:  idempotencyKey,
		CreatedAtUnixMs: now.UTC().UnixMilli(),
		Items:           resolvedItems,
		LedgerEntries:   lines,
	}, nil
}
