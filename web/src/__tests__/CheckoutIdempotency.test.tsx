import { useEffect } from "react";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { afterEach, describe, expect, it, vi } from "vitest";
import { TelemetryProvider, useTelemetry } from "../api/telemetry";
import { CheckoutPage } from "../pages/CheckoutPage";

function SeedCart({ children }: { children: React.ReactNode }) {
  const { addToCart } = useTelemetry();
  useEffect(() => {
    addToCart({
      id: "game-karelian-signal",
      slug: "karelian-signal",
      title: "Karelian Signal",
      price: { currency_code: "EUR", final_price_cents: 1799 },
    });
  }, [addToCart]);
  return <>{children}</>;
}

describe("CheckoutPage idempotency and balanced ledger receipt", () => {
  afterEach(() => {
    vi.restoreAllMocks();
  });

  it("reuses the exact Idempotency-Key on duplicate retry and displays balanced ledger legs", async () => {
    const observedKeys: string[] = [];
    let callCount = 0;

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input, init) => {
      const url = typeof input === "string" ? input : input.toString();
      if (url.startsWith("/api/v1/wallet")) {
        return new Response(
          JSON.stringify({ wallet: { account_id: "acct-player-01", currency_code: "EUR", balance_cents: 10701 }, hops: [] }),
          { status: 200, headers: { "Content-Type": "application/json" } },
        );
      }

      callCount += 1;
      const hdrs = new Headers(init?.headers);
      const key = hdrs.get("Idempotency-Key") ?? "";
      observedKeys.push(key);

      return new Response(
        JSON.stringify({
          receipt: {
            order_id: "ord-9001",
            account_id: "acct-player-01",
            status: "PAID",
            currency_code: "EUR",
            subtotal_cents: 2999,
            discount_cents: 1200,
            total_cents: 1799,
            payment_method: "wallet",
            idempotency_key: key,
            idempotent_replay: callCount > 1,
            ledger_entries: [
              { ledger_account: "buyer_wallet", currency_code: "EUR", debit_cents: 1799, credit_cents: 0 },
              { ledger_account: "platform_fee", currency_code: "EUR", debit_cents: 0, credit_cents: 215 },
              { ledger_account: "studio_payable", currency_code: "EUR", debit_cents: 0, credit_cents: 1584 },
            ],
          },
          hops: [],
        }),
        { status: 200, headers: { "Content-Type": "application/json" } },
      );
    });

    render(
      <MemoryRouter>
        <TelemetryProvider disableSSE>
          <SeedCart>
            <CheckoutPage />
          </SeedCart>
        </TelemetryProvider>
      </MemoryRouter>,
    );

    const submitBtn = await screen.findByTestId("submit-checkout-button");
    fireEvent.click(submitBtn);

    await waitFor(() => {
      expect(screen.getByTestId("ledger-receipt-card")).toBeInTheDocument();
    });
    expect(screen.getByTestId("idempotent-replay-badge")).toHaveTextContent("INITIAL COMMIT");

    fireEvent.click(screen.getByTestId("simulate-duplicate-retry-button"));

    await waitFor(() => {
      expect(screen.getByTestId("idempotent-replay-badge")).toHaveTextContent(
        "IDEMPOTENT REPLAY (0 EXTRA DEBITS)",
      );
    });
    expect(observedKeys).toHaveLength(2);
    expect(observedKeys[0]).toBe(observedKeys[1]);
  });
});
