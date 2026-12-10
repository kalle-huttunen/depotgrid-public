import React, { createContext, useCallback, useContext, useEffect, useState } from "react";
import {
  creditDemoWallet,
  fetchCatalog,
  fetchLibrary,
  fetchTelemetrySnapshot,
  fetchWallet,
  registerHeaderObserver,
} from "./client";
import type { GameSummary, TelemetrySnapshot, WalletInfo } from "./types";

export type StreamStatus = "CONNECTING" | "LIVE" | "RECONNECTING";

export interface CartEntry {
  id: string;
  slug: string;
  title: string;
  finalPriceCents: number;
  currencyCode: string;
}

interface TelemetryContextValue {
  snapshot: TelemetrySnapshot;
  streamStatus: StreamStatus;
  insidersCohort: boolean;
  setInsidersCohort: (enabled: boolean) => void;
  region: string;
  setRegion: (region: string) => void;
  wallet: WalletInfo | null;
  refreshWallet: () => Promise<void>;
  topUpWallet: () => Promise<void>;
  ownedGameIds: Set<string>;
  markOwnedGames: (gameIds: string[]) => void;
  cart: CartEntry[];
  addToCart: (game: GameSummary) => void;
  removeFromCart: (gameId: string) => void;
  clearCart: () => void;
}

const ALL_BREAKER_KEYS = [
  "recommendations",
  "reviews",
  "activity_feed",
  "player_counts",
] as const;

function breakerStatesFromShed(shedWidgets: string[]): Record<string, boolean> {
  const shedSet = new Set(shedWidgets);
  const out: Record<string, boolean> = {};
  for (const key of ALL_BREAKER_KEYS) {
    out[key] = shedSet.has(key);
  }
  return out;
}

const initialSnapshot: TelemetrySnapshot = {
  track: "blue",
  revision: "v1.1.0",
  pod: "web-bff-init",
  schema_phase: "expand-004",
  trace_id: "",
  cache_outcome: "IDLE",
  bundle_pricing_active: false,
  shed_widgets: [],
  breaker_states: breakerStatesFromShed([]),
  hops: [],
  updated_at_unix_ms: 0,
};

const TelemetryContext = createContext<TelemetryContextValue | null>(null);

export function TelemetryProvider({
  children,
  disableSSE = false,
  seedSnapshot,
}: {
  children: React.ReactNode;
  disableSSE?: boolean;
  seedSnapshot?: Partial<TelemetrySnapshot>;
}) {
  const [snapshot, setSnapshot] = useState<TelemetrySnapshot>({
    ...initialSnapshot,
    ...seedSnapshot,
    breaker_states:
      seedSnapshot?.breaker_states ??
      breakerStatesFromShed(seedSnapshot?.shed_widgets ?? []),
  });
  const [streamStatus, setStreamStatus] = useState<StreamStatus>(
    disableSSE ? "LIVE" : "CONNECTING",
  );
  const [insidersCohort, setInsidersCohort] = useState(false);
  const [region, setRegion] = useState("EU");
  const [wallet, setWallet] = useState<WalletInfo | null>(null);
  const [ownedGameIds, setOwnedGameIds] = useState<Set<string>>(() => new Set());
  const [cart, setCart] = useState<CartEntry[]>([]);

  const refreshWallet = useCallback(async () => {
    try {
      const res = await fetchWallet("acct-player-01", insidersCohort);
      setWallet(res.wallet);
    } catch {
      // Wallet endpoint optional during unit tests
    }
  }, [insidersCohort]);

  const topUpWallet = useCallback(async () => {
    try {
      const res = await creditDemoWallet(5000, "acct-player-01", insidersCohort);
      setWallet(res.wallet);
    } catch {
      // Ignore transient errors in header top-up action
    }
  }, [insidersCohort]);

  const markOwnedGames = useCallback((gameIds: string[]) => {
    if (gameIds.length === 0) return;
    setOwnedGameIds((prev) => {
      const next = new Set(prev);
      for (const id of gameIds) {
        next.add(id);
      }
      return next;
    });
  }, []);

  useEffect(() => {
    registerHeaderObserver((obs) => {
      setSnapshot((prev) => {
        const nextShed = obs.shedWidgets ?? prev.shed_widgets;
        return {
          ...prev,
          track: obs.track ?? prev.track,
          revision: obs.revision ?? prev.revision,
          pod: obs.pod ?? prev.pod,
          schema_phase: obs.schemaPhase ?? prev.schema_phase,
          cache_outcome: obs.cacheOutcome ?? prev.cache_outcome,
          trace_id: obs.traceId ?? prev.trace_id,
          shed_widgets: nextShed,
          breaker_states: obs.shedWidgets
            ? breakerStatesFromShed(obs.shedWidgets)
            : prev.breaker_states,
          hops: obs.hops ?? prev.hops,
          bundle_pricing_active:
            obs.bundlePricingActive ?? prev.bundle_pricing_active,
          updated_at_unix_ms: Date.now(),
        };
      });
    });
    return () => registerHeaderObserver(null);
  }, []);

  useEffect(() => {
    if (disableSSE) return;

    void fetchTelemetrySnapshot()
      .then((snap) => setSnapshot((prev) => ({ ...prev, ...snap })))
      .catch(() => undefined);
    void refreshWallet();
    void fetchLibrary("acct-player-01", region, insidersCohort)
      .then((lib) => {
        setOwnedGameIds(new Set(lib.items.map((it) => it.game_id)));
      })
      .catch(() => undefined);

    if (typeof EventSource === "undefined") {
      return;
    }

    const es = new EventSource("/api/v1/telemetry/stream");
    es.onopen = () => setStreamStatus("LIVE");
    es.onerror = () => setStreamStatus("RECONNECTING");
    es.addEventListener("telemetry", (ev: MessageEvent<string>) => {
      try {
        const incoming = JSON.parse(ev.data) as TelemetrySnapshot;
        setSnapshot((prev) => ({
          ...prev,
          ...incoming,
          breaker_states: breakerStatesFromShed(incoming.shed_widgets ?? []),
          hops: incoming.hops.length > 0 ? incoming.hops : prev.hops,
        }));
        setStreamStatus("LIVE");
      } catch {
        // ignore malformed frame
      }
    });
    return () => es.close();
  }, [disableSSE, refreshWallet, region, insidersCohort]);

  // Re-price active cart items automatically when the buyer switches pricing regions (EU / US / GB).
  useEffect(() => {
    if (disableSSE || cart.length === 0) return;
    let cancelled = false;
    fetchCatalog({ region }, insidersCohort)
      .then((cat) => {
        if (cancelled) return;
        const byId = new Map(cat.games.map((g) => [g.id, g]));
        setCart((prev) =>
          prev.map((entry) => {
            const match = byId.get(entry.id);
            if (!match?.price) return entry;
            return {
              ...entry,
              finalPriceCents: match.price.final_price_cents ?? entry.finalPriceCents,
              currencyCode: match.price.currency_code ?? entry.currencyCode,
            };
          }),
        );
      })
      .catch(() => undefined);
    return () => {
      cancelled = true;
    };
  }, [region, insidersCohort, disableSSE, cart.length]);

  const addToCart = useCallback((game: GameSummary) => {
    setCart((prev) => {
      if (prev.some((x) => x.id === game.id)) return prev;
      return [
        ...prev,
        {
          id: game.id,
          slug: game.slug,
          title: game.title,
          finalPriceCents: game.price?.final_price_cents ?? 0,
          currencyCode: game.price?.currency_code ?? "EUR",
        },
      ];
    });
  }, []);

  const removeFromCart = useCallback((gameId: string) => {
    setCart((prev) => prev.filter((x) => x.id !== gameId));
  }, []);

  const clearCart = useCallback(() => setCart([]), []);

  return (
    <TelemetryContext.Provider
      value={{
        snapshot,
        streamStatus,
        insidersCohort,
        setInsidersCohort,
        region,
        setRegion,
        wallet,
        refreshWallet,
        topUpWallet,
        ownedGameIds,
        markOwnedGames,
        cart,
        addToCart,
        removeFromCart,
        clearCart,
      }}
    >
      {children}
    </TelemetryContext.Provider>
  );
}

export function useTelemetry(): TelemetryContextValue {
  const ctx = useContext(TelemetryContext);
  if (!ctx) {
    throw new Error("useTelemetry must be used within TelemetryProvider");
  }
  return ctx;
}
