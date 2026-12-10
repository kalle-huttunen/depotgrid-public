import http from "k6/http";
import { check, sleep } from "k6";
import { Counter, Rate } from "k6/metrics";

const shedResponses = new Counter("depotgrid_shed_responses");
const checkoutAvailability = new Rate("depotgrid_flash_checkout_ok");
const catalogAvailability = new Rate("depotgrid_flash_catalog_ok");

export const options = {
  scenarios: {
    catalog_stampede: {
      executor: "constant-vus",
      exec: "browseCatalog",
      vus: Number(__ENV.STAMPEDE_VUS || 24),
      duration: __ENV.STAMPEDE_DURATION || "25s",
    },
    checkout_stream: {
      executor: "constant-vus",
      exec: "purchaseDuringSale",
      vus: Number(__ENV.CHECKOUT_VUS || 4),
      duration: __ENV.STAMPEDE_DURATION || "25s",
    },
  },
  thresholds: {
    depotgrid_flash_catalog_ok: ["rate>0.995"],
    depotgrid_flash_checkout_ok: ["rate==1.0"],
  },
};

const baseUrl = __ENV.BASE_URL || "http://127.0.0.1:8580";
const slugs = [
  "karelian-signal",
  "ironveil-tactics",
  "orbital-salvage",
  "frostline-express",
];

export function browseCatalog() {
  const slug = slugs[(__VU + __ITER) % slugs.length];
  const res = http.get(`${baseUrl}/api/v1/games/${slug}?region=EU`, {
    headers: { "X-Depot-Scenario": "flash-sale-browse" },
  });

  const shedHdr = res.headers["X-Depot-Shed-Flags"] || "none";
  if (shedHdr !== "none" && shedHdr !== "") {
    shedResponses.add(1);
  }

  const ok = check(res, {
    "catalog detail 200": (r) => r.status === 200,
  });
  catalogAvailability.add(ok);
  sleep(0.05);
}

export function purchaseDuringSale() {
  const idemKey = `k6-sale-${__VU}-${__ITER}-${Date.now()}`;
  const payload = JSON.stringify({
    account_id: "acct-player-01",
    region_code: "EU",
    payment_method: "simulated_card",
    items: [{ game_id: "game-ironveil-tactics" }],
  });

  // Retry once with identical Idempotency-Key on transient pod-kill socket reset
  let res = http.post(`${baseUrl}/api/v1/checkout`, payload, {
    headers: {
      "Content-Type": "application/json",
      "Idempotency-Key": idemKey,
      "X-Depot-Scenario": "flash-sale-checkout",
    },
  });
  if (res.status !== 200) {
    sleep(0.2);
    res = http.post(`${baseUrl}/api/v1/checkout`, payload, {
      headers: {
        "Content-Type": "application/json",
        "Idempotency-Key": idemKey,
        "X-Depot-Scenario": "flash-sale-checkout-retry",
      },
    });
  }

  const ok = check(res, {
    "checkout succeeded under flash sale and pod disruption": (r) => r.status === 200,
  });
  checkoutAvailability.add(ok);
  sleep(0.35);
}
