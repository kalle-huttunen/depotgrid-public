import { act, useEffect } from "react";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { afterEach, describe, expect, it, vi } from "vitest";
import { fetchCatalog } from "../api/client";
import { TelemetryProvider, useTelemetry } from "../api/telemetry";
import { PlatformTelemetryBar } from "../components/telemetry/PlatformTelemetryBar";
import { CheckoutPage } from "../pages/CheckoutPage";
import { LibraryPage } from "../pages/LibraryPage";

function SeedTwoBundleItems({ children }: { children: React.ReactNode }) {
  const { addToCart, setInsidersCohort } = useTelemetry();
  useEffect(() => {
    setInsidersCohort(true);
    addToCart({
      id: "game-karelian-signal",
      slug: "karelian-signal",
      title: "Karelian Signal",
      price: { currency_code: "EUR", final_price_cents: 1799 },
    });
    addToCart({
      id: "game-orbital-salvage",
      slug: "orbital-salvage",
      title: "Orbital Salvage",
      price: { currency_code: "EUR", final_price_cents: 1249 },
    });
  }, [addToCart, setInsidersCohort]);
  return <>{children}</>;
}

describe("Storefront telemetry clearing, bundle checkout preview, and depot library states", () => {
  afterEach(() => {
    vi.restoreAllMocks();
  });

  it("clears stuck TRIPPED breaker pills when fresh HTTP response headers report no shed widgets", async () => {
    vi.spyOn(globalThis, "fetch").mockResolvedValue(
      new Response(
        JSON.stringify({
          games: [],
          active_campaign_banner: "Autumn Engine Sale",
          bundle_pricing_active: false,
          cache_outcome: "HIT",
          shed_widgets: [],
          hops: [],
        }),
        {
          status: 200,
          headers: {
            "Content-Type": "application/json",
            "X-Depot-Shed-Flags": "none",
          },
        },
      ),
    );

    render(
      <TelemetryProvider
        disableSSE
        seedSnapshot={{
          shed_widgets: ["recommendations"],
          breaker_states: {
            recommendations: true,
            reviews: false,
            activity_feed: false,
            player_counts: false,
          },
        }}
      >
        <PlatformTelemetryBar />
      </TelemetryProvider>,
    );

    expect(screen.getByTestId("breaker-pill-recommendations")).toHaveTextContent("TRIPPED recs");
    await act(async () => {
      await fetchCatalog({ region: "EU" }, false);
    });
    await waitFor(() => {
      expect(screen.getByTestId("breaker-pill-recommendations")).toHaveTextContent("OK recs");
    });
  });

  it("displays OpenFeature Insiders 10% bundle discount preview and aria-pressed payment toggles", () => {
    render(
      <MemoryRouter>
        <TelemetryProvider disableSSE>
          <SeedTwoBundleItems>
            <CheckoutPage />
          </SeedTwoBundleItems>
        </TelemetryProvider>
      </MemoryRouter>,
    );

    expect(screen.getByText(/OpenFeature Insiders 2\+ Bundle \(-10%\)/i)).toBeInTheDocument();
    expect(screen.getByText("-EUR 3.04")).toBeInTheDocument();
    expect(screen.getByText("EUR 27.44")).toBeInTheDocument();

    const walletBtn = screen.getByRole("button", { name: /Buyer Wallet/i });
    const cardBtn = screen.getByRole("button", { name: /Simulated Card PSP/i });
    expect(walletBtn).toHaveAttribute("aria-pressed", "true");
    expect(cardBtn).toHaveAttribute("aria-pressed", "false");
    fireEvent.click(cardBtn);
    expect(cardBtn).toHaveAttribute("aria-pressed", "true");
  });

  it("renders status-colored keyring pills and explicit awaiting-build state for unpublished games", async () => {
    vi.spyOn(globalThis, "fetch").mockResolvedValue(
      new Response(
        JSON.stringify({
          account_id: "acct-player-01",
          signing_keys: [
            { key_id: "k1", status: "retired" },
            { key_id: "k2", status: "active" },
          ],
          items: [
            {
              game_id: "game-unseeded",
              slug: "unseeded-proto",
              title: "Unseeded Prototype",
              cover_seed: "proto-01",
              studio_name: "Northwind Foundry",
              source_order_id: "ord-100",
              granted_at_unix_ms: 1765324800000,
              latest_build_version: "",
              latest_signing_key_id: "",
              latest_total_bytes: 0,
              latest_chunk_count: 0,
              depotctl_command: "",
            },
          ],
          hops: [],
        }),
        { status: 200, headers: { "Content-Type": "application/json" } },
      ),
    );

    render(
      <MemoryRouter>
        <TelemetryProvider disableSSE>
          <LibraryPage />
        </TelemetryProvider>
      </MemoryRouter>,
    );

    await waitFor(() => {
      expect(screen.getByText("Awaiting studio build upload")).toBeInTheDocument();
    });
    expect(screen.queryByText(/depotctl sync/i)).not.toBeInTheDocument();
    expect(screen.getByTestId("keyring-pill-k1").className).toContain("text-slate-400");
    expect(screen.getByTestId("keyring-pill-k2").className).toContain("text-emerald-300");
  });
});
