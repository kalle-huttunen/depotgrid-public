import http from "k6/http";
import { check, sleep } from "k6";
import { Counter, Rate } from "k6/metrics";

const canarySeen = new Counter("depotgrid_canary_responses");
const stableSeen = new Counter("depotgrid_stable_responses");
const globalCheckoutSuccess = new Rate("depotgrid_checkout_http_ok");

export const options = {
  vus: Number(__ENV.K6_VUS || 8),
  duration: __ENV.K6_DURATION || "35s",
  thresholds: {
    http_req_duration: ["p(95)<400"],
  },
};

const baseUrl = __ENV.BASE_URL || "http://127.0.0.1:8580";

export default function () {
  const idemKey = `k6-canary-${__VU}-${__ITER}-${Date.now()}`;
  const payload = JSON.stringify({
    account_id: "acct-player-01",
    region_code: "EU",
    payment_method: "simulated_card",
    items: [{ game_id: "game-karelian-signal" }],
  });

  const res = http.post(`${baseUrl}/api/v1/checkout`, payload, {
    headers: {
      "Content-Type": "application/json",
      "Idempotency-Key": idemKey,
      "X-Depot-Scenario": "canary-checkout",
    },
  });

  let downstreamTrack = res.headers["X-Depot-Track"] || "";
  if (res.status === 200) {
    try {
      const body = res.json();
      if (body && Array.isArray(body.hops)) {
        for (const hop of body.hops) {
          if (hop.service === "commerce-ledger" && hop.track) {
            downstreamTrack = hop.track;
          }
        }
      }
    } catch (_) {
      // ignore parse fallback
    }
  }

  if (downstreamTrack === "canary") {
    canarySeen.add(1);
  } else {
    stableSeen.add(1);
  }

  const ok = check(res, {
    "status is 200 or injected 502/500 canary fault": (r) =>
      r.status === 200 || r.status === 500 || r.status === 502,
  });
  globalCheckoutSuccess.add(res.status === 200 && ok);
  sleep(0.15);
}
