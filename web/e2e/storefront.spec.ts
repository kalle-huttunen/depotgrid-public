import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { expect, test } from "@playwright/test";

const here = path.dirname(fileURLToPath(import.meta.url));
const repoRoot = path.resolve(here, "../..");
const screenshotsDir = path.resolve(repoRoot, "docs/screenshots");

function resolveOperatorCode(): string {
  if (process.env.DEPOT_OPERATOR_CODE) {
    return process.env.DEPOT_OPERATOR_CODE.trim();
  }
  try {
    const raw = fs.readFileSync(path.join(repoRoot, ".local-cluster/operator.code"), "utf8").trim();
    if (raw) return raw;
  } catch {
    // fall back to local compose default
  }
  return "local-dev-operator";
}

const operatorHeaders = { "X-Depot-Operator-Code": resolveOperatorCode() };

test("end-to-end storefront, shedding telemetry, idempotent ledger checkout, and depot library", async ({
  page,
  request,
}) => {
  // Ensure clean shedding state before test starts.
  await request.post("/api/v1/operator/flags", {
    headers: operatorHeaders,
    data: { key: "shed.activity_feed", value: "false" },
  });
  await request.post("/api/v1/operator/flags", {
    headers: operatorHeaders,
    data: { key: "shed.player_counts", value: "false" },
  });

  // 1. Storefront browse + OpenFeature Insiders toggle + Hop Inspector drawer
  await page.goto("/");
  await expect(page.getByText("Karelian Signal").first()).toBeVisible();

  await page.getByRole("button", { name: /OpenFeature Insiders:/i }).click();
  await expect(page.getByTestId("bundle-preview-banner")).toBeVisible();

  await page.getByTestId("toggle-hops-button").click();
  await expect(page.getByTestId("hop-inspector-drawer")).toContainText("web-bff");
  await expect(page.getByTestId("hop-inspector-drawer")).toContainText("catalog-pricing");

  await page.screenshot({
    path: path.join(screenshotsDir, "storefront-telemetry.png"),
    fullPage: false,
  });

  // 2. Game Detail with graceful circuit-breaker load shedding active on two secondary widgets
  await request.post("/api/v1/operator/flags", {
    headers: operatorHeaders,
    data: { key: "shed.activity_feed", value: "true" },
  });
  await request.post("/api/v1/operator/flags", {
    headers: operatorHeaders,
    data: { key: "shed.player_counts", value: "true" },
  });

  try {
    await page.goto("/games/karelian-signal");
    await expect(page.getByRole("heading", { name: "Karelian Signal" })).toBeVisible();
    await expect(page.getByTestId("shed-placeholder-activity_feed")).toBeVisible();
    await expect(page.getByTestId("shed-placeholder-player_counts")).toBeVisible();
    await expect(page.getByTestId("breaker-pill-activity_feed")).toContainText("TRIPPED");
    await expect(page.getByTestId("buy-now-button")).toBeEnabled();

    await page.screenshot({
      path: path.join(screenshotsDir, "game-detail-shedding.png"),
      fullPage: false,
    });
  } finally {
    await request.post("/api/v1/operator/flags", {
      headers: operatorHeaders,
      data: { key: "shed.activity_feed", value: "false" },
    });
    await request.post("/api/v1/operator/flags", {
      headers: operatorHeaders,
      data: { key: "shed.player_counts", value: "false" },
    });
  }

  // 3. Atomic double-entry checkout + idempotent duplicate retry demonstration
  await page.getByTestId("buy-now-button").click();
  await expect(page).toHaveURL(/\/checkout$/);

  await page.getByTestId("submit-checkout-button").click();
  await expect(page.getByTestId("ledger-receipt-card")).toBeVisible();
  await expect(page.getByTestId("breaker-pill-activity_feed")).toContainText("OK");
  await expect(page.getByTestId("idempotent-replay-badge")).toContainText("INITIAL COMMIT");

  await page.getByTestId("simulate-duplicate-retry-button").click();
  await expect(page.getByTestId("idempotent-replay-badge")).toContainText(
    "IDEMPOTENT REPLAY (0 EXTRA DEBITS)",
  );
  await expect(page.getByTestId("ledger-receipt-card")).toContainText("buyer_wallet");
  await expect(page.getByTestId("ledger-receipt-card")).toContainText("studio_payable");

  await page.screenshot({
    path: path.join(screenshotsDir, "checkout-ledger-receipt.png"),
    fullPage: false,
  });

  // 4. Async NATS JetStream license grant visible in Owned Game Depot Library
  await expect
    .poll(
      async () => {
        const res = await request.get("/api/v1/library?account_id=acct-player-01");
        const body = await res.text();
        return body.includes("karelian-signal");
      },
      { timeout: 10_000 },
    )
    .toBeTruthy();

  await page.goto("/library");
  await expect(page.getByTestId("library-card-karelian-signal")).toBeVisible();
  await expect(page.getByTestId("library-card-karelian-signal")).toContainText("Build 1.4.2");
  await expect(page.getByTestId("library-card-frostline-express")).toBeVisible();
  await expect(page.getByTestId("breaker-pill-activity_feed")).toContainText("OK");
  await expect(page.getByText(/depotctl sync/i).first()).toBeVisible();

  await page.screenshot({
    path: path.join(screenshotsDir, "library-depotctl.png"),
    fullPage: false,
  });
});
