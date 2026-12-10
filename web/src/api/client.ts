import type {
  CatalogBrowseView,
  GameDetailView,
  HopRecord,
  LibraryView,
  OrderReceipt,
  TelemetrySnapshot,
  WalletInfo,
} from "./types";

export interface HeaderObservation {
  track?: string;
  revision?: string;
  pod?: string;
  schemaPhase?: string;
  shedWidgets?: string[];
  cacheOutcome?: string;
  traceId?: string;
  hops?: HopRecord[];
  bundlePricingActive?: boolean;
}

type TelemetryObserver = (obs: HeaderObservation) => void;

let activeObserver: TelemetryObserver | null = null;

export function registerHeaderObserver(fn: TelemetryObserver | null): void {
  activeObserver = fn;
}

async function apiFetch<T>(
  path: string,
  insidersCohort: boolean,
  init?: RequestInit,
): Promise<T> {
  const headers = new Headers(init?.headers);
  if (!headers.has("Accept")) {
    headers.set("Accept", "application/json");
  }
  if (insidersCohort) {
    headers.set("X-Depot-Preview-Group", "insiders");
  }

  const res = await fetch(path, { ...init, headers });
  const rawShed = res.headers.get("X-Depot-Shed-Flags") ?? "";
  const shedWidgets =
    rawShed === "" || rawShed === "none"
      ? []
      : rawShed.split(",").filter((x) => x.length > 0);

  if (!res.ok) {
    let errMsg = `HTTP ${res.status}`;
    try {
      const errBody = (await res.json()) as { error?: string };
      if (errBody.error) {
        errMsg = errBody.error;
      }
    } catch {
      // keep status message
    }
    throw new Error(errMsg);
  }

  const data = (await res.json()) as T;
  if (activeObserver) {
    const record = data as Record<string, unknown>;
    const hops = Array.isArray(record.hops)
      ? (record.hops as HopRecord[])
      : undefined;
    const bundleFlag =
      typeof record.bundle_pricing_active === "boolean"
        ? record.bundle_pricing_active
        : undefined;

    activeObserver({
      track: res.headers.get("X-Depot-Track") ?? undefined,
      revision: res.headers.get("X-Depot-Revision") ?? undefined,
      pod: res.headers.get("X-Depot-Pod") ?? undefined,
      schemaPhase: res.headers.get("X-Depot-Schema-Phase") ?? undefined,
      cacheOutcome: res.headers.get("X-Depot-Cache") ?? undefined,
      traceId: res.headers.get("X-Depot-Trace-Id") ?? undefined,
      shedWidgets,
      hops,
      bundlePricingActive: bundleFlag,
    });
  }
  return data;
}

export function fetchCatalog(
  params: {
    region?: string;
    q?: string;
    genre?: string;
    onSale?: boolean;
  },
  insidersCohort: boolean,
): Promise<CatalogBrowseView> {
  const sp = new URLSearchParams();
  sp.set("region", params.region ?? "EU");
  if (params.q) sp.set("q", params.q);
  if (params.genre) sp.set("genre", params.genre);
  if (params.onSale) sp.set("on_sale", "true");
  return apiFetch<CatalogBrowseView>(`/api/v1/games?${sp.toString()}`, insidersCohort);
}

export function fetchGameDetail(
  slug: string,
  region: string,
  insidersCohort: boolean,
): Promise<GameDetailView> {
  return apiFetch<GameDetailView>(
    `/api/v1/games/${encodeURIComponent(slug)}?region=${encodeURIComponent(region)}`,
    insidersCohort,
  );
}

export function fetchWallet(
  accountId = "acct-player-01",
  insidersCohort = false,
): Promise<{ wallet: WalletInfo; hops: HopRecord[] }> {
  return apiFetch<{ wallet: WalletInfo; hops: HopRecord[] }>(
    `/api/v1/wallet?account_id=${encodeURIComponent(accountId)}`,
    insidersCohort,
  );
}

export function creditDemoWallet(
  amountCents = 5000,
  accountId = "acct-player-01",
  insidersCohort = false,
): Promise<{ wallet: WalletInfo; hops: HopRecord[] }> {
  return apiFetch<{ wallet: WalletInfo; hops: HopRecord[] }>(
    "/api/v1/wallet/credit",
    insidersCohort,
    {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({
        account_id: accountId,
        amount_cents: amountCents,
      }),
    },
  );
}

export function submitCheckout(
  input: {
    accountId: string;
    idempotencyKey: string;
    regionCode: string;
    paymentMethod: "wallet" | "simulated_card";
    gameIds: string[];
  },
  insidersCohort: boolean,
): Promise<{ receipt: OrderReceipt; hops: HopRecord[] }> {
  return apiFetch<{ receipt: OrderReceipt; hops: HopRecord[] }>(
    "/api/v1/checkout",
    insidersCohort,
    {
      method: "POST",
      headers: {
        "Content-Type": "application/json",
        "Idempotency-Key": input.idempotencyKey,
      },
      body: JSON.stringify({
        account_id: input.accountId,
        idempotency_key: input.idempotencyKey,
        region_code: input.regionCode,
        payment_method: input.paymentMethod,
        items: input.gameIds.map((id) => ({ game_id: id })),
      }),
    },
  );
}

export function fetchLibrary(
  accountId = "acct-player-01",
  region = "EU",
  insidersCohort = false,
): Promise<LibraryView> {
  return apiFetch<LibraryView>(
    `/api/v1/library?account_id=${encodeURIComponent(accountId)}&region=${encodeURIComponent(region)}`,
    insidersCohort,
  );
}

export function fetchTelemetrySnapshot(): Promise<TelemetrySnapshot> {
  return apiFetch<TelemetrySnapshot>("/api/v1/telemetry", false);
}
