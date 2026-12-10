import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { TelemetryProvider } from "../api/telemetry";
import { PlatformTelemetryBar } from "../components/telemetry/PlatformTelemetryBar";

describe("PlatformTelemetryBar", () => {
  it("displays rollout track, tripped breakers, OpenFeature toggle, and expandable Hop Inspector", () => {
    render(
      <TelemetryProvider
        disableSSE
        seedSnapshot={{
          track: "green",
          revision: "v1.2.0",
          pod: "web-bff-7c9d",
          schema_phase: "expand-004",
          trace_id: "4bf92f3577b34da6a3ce929d0e0e4736",
          cache_outcome: "COALESCED",
          shed_widgets: ["activity_feed", "player_counts"],
          hops: [
            {
              service: "web-bff",
              version: "v1.2.0",
              track: "green",
              pod: "web-bff-7c9d",
              schema_phase: "expand-004",
              cache: "COALESCED",
              latency_ms: 1.85,
            },
            {
              service: "catalog-pricing",
              version: "v1.1.0",
              track: "stable",
              pod: "catalog-6b4f",
              schema_phase: "expand-004",
              latency_ms: 4.2,
            },
          ],
        }}
      >
        <PlatformTelemetryBar />
      </TelemetryProvider>,
    );

    expect(screen.getByTestId("telemetry-track-badge")).toHaveTextContent("TRACK: green");
    expect(screen.getByTestId("breaker-pill-activity_feed")).toHaveTextContent("TRIPPED activity");
    expect(screen.getByTestId("breaker-pill-reviews")).toHaveTextContent("OK reviews");

    const hopsBtn = screen.getByTestId("toggle-hops-button");
    expect(hopsBtn).toHaveAttribute("aria-expanded", "false");
    fireEvent.click(hopsBtn);
    expect(hopsBtn).toHaveAttribute("aria-expanded", "true");
    expect(screen.getByTestId("hop-inspector-drawer")).toHaveTextContent(
      "4bf92f3577b34da6a3ce929d0e0e4736",
    );
    expect(screen.getByTestId("hop-inspector-drawer")).toHaveTextContent("catalog-pricing");
  });
});
