import { useMemo, useState } from "react";
import { Link } from "react-router-dom";
import { CheckCircle2, CreditCard, RefreshCw, Trash2, Wallet } from "lucide-react";
import { submitCheckout } from "../api/client";
import { useTelemetry } from "../api/telemetry";
import { formatMoney, type OrderReceipt } from "../api/types";

function makeClientIdempotencyKey(): string {
  if (typeof crypto !== "undefined" && typeof crypto.randomUUID === "function") {
    return crypto.randomUUID();
  }
  return `idem-${Date.now()}-${Math.floor(Math.random() * 100000)}`;
}

export function CheckoutPage() {
  const {
    cart,
    removeFromCart,
    clearCart,
    region,
    insidersCohort,
    wallet,
    refreshWallet,
  } = useTelemetry();

  const [paymentMethod, setPaymentMethod] = useState<"wallet" | "simulated_card">("wallet");
  const [idempotencyKey, setIdempotencyKey] = useState<string>(() => makeClientIdempotencyKey());
  const [lastPurchasedGameIds, setLastPurchasedGameIds] = useState<string[]>([]);
  const [receipt, setReceipt] = useState<OrderReceipt | null>(null);
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const cartTotalCents = useMemo(
    () => cart.reduce((acc, item) => acc + item.finalPriceCents, 0),
    [cart],
  );
  const currency = cart[0]?.currencyCode ?? wallet?.currency_code ?? "EUR";

  async function runCheckout(gameIdsToSubmit: string[], keyToUse: string, clearAfter: boolean) {
    if (gameIdsToSubmit.length === 0) return;
    setSubmitting(true);
    setError(null);
    try {
      const res = await submitCheckout(
        {
          accountId: "acct-player-01",
          idempotencyKey: keyToUse,
          regionCode: region,
          paymentMethod,
          gameIds: gameIdsToSubmit,
        },
        insidersCohort,
      );
      setReceipt(res.receipt);
      setLastPurchasedGameIds(gameIdsToSubmit);
      if (clearAfter) {
        clearCart();
      }
      await refreshWallet();
    } catch (err: unknown) {
      setError(err instanceof Error ? err.message : "Checkout failed");
    } finally {
      setSubmitting(false);
    }
  }

  const debitTotal = (receipt?.ledger_entries ?? []).reduce(
    (sum, l) => sum + (l.debit_cents ?? 0),
    0,
  );
  const creditTotal = (receipt?.ledger_entries ?? []).reduce(
    (sum, l) => sum + (l.credit_cents ?? 0),
    0,
  );

  return (
    <div className="grid grid-cols-1 gap-6 lg:grid-cols-2">
      <section className="space-y-4 rounded-xl border border-slate-800 bg-slate-900/70 p-6">
        <div className="flex items-center justify-between">
          <h1 className="text-xl font-bold text-white">Idempotent Commerce Checkout</h1>
          <button
            type="button"
            onClick={() => {
              setIdempotencyKey(makeClientIdempotencyKey());
              setReceipt(null);
            }}
            className="rounded border border-slate-700 bg-slate-800 px-2.5 py-1 font-mono text-xs text-slate-300 hover:border-slate-500"
          >
            New Idempotency-Key
          </button>
        </div>

        <div className="rounded border border-slate-800 bg-slate-950 p-3 font-mono text-xs">
          <span className="text-slate-400">Active Idempotency-Key: </span>
          <code data-testid="active-idempotency-key" className="text-cyan-300">
            {idempotencyKey}
          </code>
        </div>

        {cart.length === 0 ? (
          <div className="rounded border border-slate-800 bg-slate-950/60 p-4 text-sm text-slate-400">
            Cart is empty.{" "}
            <Link to="/" className="text-cyan-300 underline">
              Browse Storefront
            </Link>{" "}
            to add games, or replay the committed receipt on the right.
          </div>
        ) : (
          <ul className="divide-y divide-slate-800 rounded border border-slate-800 bg-slate-950/50">
            {cart.map((item) => (
              <li key={item.id} className="flex items-center justify-between px-4 py-3 text-sm">
                <span className="font-medium text-slate-100">{item.title}</span>
                <div className="flex items-center gap-3 font-mono">
                  <span>{formatMoney(item.finalPriceCents, item.currencyCode)}</span>
                  <button
                    type="button"
                    aria-label={`Remove ${item.title}`}
                    onClick={() => removeFromCart(item.id)}
                    className="text-slate-500 hover:text-rose-400"
                  >
                    <Trash2 className="h-4 w-4" />
                  </button>
                </div>
              </li>
            ))}
          </ul>
        )}

        <div className="grid grid-cols-2 gap-3 text-xs">
          <button
            type="button"
            onClick={() => setPaymentMethod("wallet")}
            className={`flex items-center gap-2 rounded-lg border p-3 text-left ${
              paymentMethod === "wallet"
                ? "border-cyan-500 bg-cyan-950/40 text-cyan-200"
                : "border-slate-800 bg-slate-950 text-slate-400"
            }`}
          >
            <Wallet className="h-4 w-4 shrink-0" />
            <div>
              <div className="font-semibold">Buyer Wallet</div>
              <div className="font-mono text-[11px]">
                Balance: {formatMoney(wallet?.balance_cents, wallet?.currency_code ?? "EUR")}
              </div>
            </div>
          </button>

          <button
            type="button"
            onClick={() => setPaymentMethod("simulated_card")}
            className={`flex items-center gap-2 rounded-lg border p-3 text-left ${
              paymentMethod === "simulated_card"
                ? "border-cyan-500 bg-cyan-950/40 text-cyan-200"
                : "border-slate-800 bg-slate-950 text-slate-400"
            }`}
          >
            <CreditCard className="h-4 w-4 shrink-0" />
            <div>
              <div className="font-semibold">Simulated Card PSP</div>
              <div className="font-mono text-[11px]">Canary fault hook aware</div>
            </div>
          </button>
        </div>

        {error && (
          <div className="rounded border border-rose-500/40 bg-rose-950/30 p-3 text-xs text-rose-200">
            {error}
          </div>
        )}

        <div className="flex items-center justify-between border-t border-slate-800 pt-4">
          <div className="font-mono text-sm">
            Cart Subtotal:{" "}
            <strong className="text-white">{formatMoney(cartTotalCents, currency)}</strong>
          </div>

          <button
            type="button"
            data-testid="submit-checkout-button"
            disabled={submitting || cart.length === 0}
            onClick={() =>
              void runCheckout(
                cart.map((c) => c.id),
                idempotencyKey,
                true,
              )
            }
            className="rounded-lg bg-cyan-500 px-5 py-2.5 text-sm font-bold text-slate-950 hover:bg-cyan-400 disabled:opacity-40"
          >
            {submitting ? "Committing Ledger..." : "Commit Atomic Purchase"}
          </button>
        </div>
      </section>

      <section className="space-y-4 rounded-xl border border-slate-800 bg-slate-900/70 p-6">
        <h2 className="text-xl font-bold text-white">Double-Entry PostgreSQL Ledger Receipt</h2>

        {!receipt ? (
          <p className="text-sm text-slate-400">
            Submit a checkout to inspect the atomic PostgreSQL order commit, balanced debit/credit ledger legs, and transactional NATS outbox handoff.
          </p>
        ) : (
          <div data-testid="ledger-receipt-card" className="space-y-4 text-xs">
            <div className="flex flex-wrap items-center justify-between gap-2 rounded border border-emerald-500/30 bg-emerald-950/25 p-3">
              <div className="flex items-center gap-2 text-emerald-300">
                <CheckCircle2 className="h-4 w-4" />
                <span className="font-semibold">
                  Order {receipt.order_id} · {receipt.status}
                </span>
              </div>
              <span
                data-testid="idempotent-replay-badge"
                className={`rounded px-2 py-0.5 font-mono ${
                  receipt.idempotent_replay
                    ? "bg-amber-500/20 text-amber-300"
                    : "bg-emerald-500/20 text-emerald-300"
                }`}
              >
                {receipt.idempotent_replay ? "IDEMPOTENT REPLAY (0 EXTRA DEBITS)" : "INITIAL COMMIT"}
              </span>
            </div>

            <div className="overflow-x-auto rounded border border-slate-800 bg-slate-950 font-mono">
              <table className="w-full text-left">
                <thead className="border-b border-slate-800 bg-slate-900 text-slate-400">
                  <tr>
                    <th className="px-3 py-2">Ledger Account</th>
                    <th className="px-3 py-2 text-right">Debit</th>
                    <th className="px-3 py-2 text-right">Credit</th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-slate-800/80">
                  {(receipt.ledger_entries ?? []).map((line, i) => (
                    <tr key={`${line.ledger_account}-${i}`}>
                      <td className="px-3 py-2 text-cyan-300">{line.ledger_account}</td>
                      <td className="px-3 py-2 text-right">
                        {formatMoney(line.debit_cents, line.currency_code ?? receipt.currency_code)}
                      </td>
                      <td className="px-3 py-2 text-right">
                        {formatMoney(line.credit_cents, line.currency_code ?? receipt.currency_code)}
                      </td>
                    </tr>
                  ))}
                  <tr className="bg-slate-900/70 font-bold text-emerald-300">
                    <td className="px-3 py-2">SUM (trg_ledger_transaction_balanced)</td>
                    <td className="px-3 py-2 text-right">
                      {formatMoney(debitTotal, receipt.currency_code)}
                    </td>
                    <td className="px-3 py-2 text-right">
                      {formatMoney(creditTotal, receipt.currency_code)}
                    </td>
                  </tr>
                </tbody>
              </table>
            </div>

            <div className="flex flex-wrap items-center justify-between gap-2 pt-2">
              <button
                type="button"
                data-testid="simulate-duplicate-retry-button"
                disabled={submitting || lastPurchasedGameIds.length === 0}
                onClick={() => void runCheckout(lastPurchasedGameIds, receipt.idempotency_key, false)}
                className="inline-flex items-center gap-1.5 rounded border border-amber-500/40 bg-amber-500/15 px-3 py-2 font-semibold text-amber-200 hover:bg-amber-500/25"
              >
                <RefreshCw className="h-3.5 w-3.5" />
                Simulate Duplicate Retry (Same Idempotency-Key)
              </button>

              <Link
                to="/library"
                className="rounded bg-slate-800 px-3 py-2 font-semibold text-cyan-300 hover:bg-slate-700"
              >
                View Granted License in Library →
              </Link>
            </div>
          </div>
        )}
      </section>
    </div>
  );
}
