import { render, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { describe, expect, it } from "vitest";
import { TelemetryProvider } from "../api/telemetry";
import { GameDetailPage } from "../pages/GameDetailPage";

describe("GameDetailPage graceful load shedding", () => {
  it("renders degraded-mode placeholders for shed widgets while keeping checkout actionable", () => {
    render(
      <MemoryRouter>
        <TelemetryProvider disableSSE>
          <GameDetailPage
            initialView={{
              game: {
                id: "game-karelian-signal",
                slug: "karelian-signal",
                title: "Karelian Signal",
                description: "Sub-zero shortwave telemetry defense.",
                genres: ["Survival", "Tactical"],
                cover_seed: "aurora-teal-01",
                studio: { display_name: "Northwind Foundry" },
                price: {
                  region_code: "EU",
                  currency_code: "EUR",
                  base_price_cents: 2999,
                  discount_percent: 40,
                  final_price_cents: 1799,
                },
              },
              bundle_pricing_active: false,
              reviews: {
                positive_ratings: 412,
                total_ratings: 438,
                positive_percent: 94,
                headline: "Overwhelmingly Positive",
              },
              recommendations: [],
              shed_widgets: ["activity_feed", "player_counts"],
              cache_outcome: "HIT",
              hops: [],
            }}
          />
        </TelemetryProvider>
      </MemoryRouter>,
    );

    expect(screen.getByRole("heading", { name: "Karelian Signal" })).toBeInTheDocument();
    expect(screen.getByTestId("buy-now-button")).toBeEnabled();
    expect(screen.getByTestId("shed-placeholder-activity_feed")).toHaveTextContent(
      "Temporarily paused during high sale traffic",
    );
    expect(screen.getByTestId("shed-placeholder-player_counts")).toBeInTheDocument();
    expect(screen.queryByTestId("shed-placeholder-reviews")).not.toBeInTheDocument();
  });
});
