import React, { createContext, useCallback, useContext, useEffect, useState } from "react";
import { fetchTelemetrySnapshot, fetchWallet, registerHeaderObserver } from "./client";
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
  cart: CartEntry[];
  addToCart: (game: GameSummary) => void;
  removeFromCart: (gameId: string) => void;
  clearCart: () => void;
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
  breaker_states: {
    recommendations: false,
    reviews: false,
    activity_feed: false,
    player_counts: false,
  },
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
  });
  const [streamStatus, setStreamStatus] = useState<StreamStatus>(
    disableSSE ? "LIVE" : "CONNECTING",
  );
  const [insidersCohort, setInsidersCohort] = useState(false);
  const [region, setRegion] = useState("EU");
  const [wallet, setWallet] = useState<WalletInfo | null>(null);
  const [cart, setCart] = useState<CartEntry[]>([]);

  const refreshWallet = useCallback(async () => {
    try {
      const res = await fetchWallet("acct-player-01", insidersCohort);
      setWallet(res.wallet);
    } catch {
      // Wallet endpoint optional during unit tests
    }
  }, [insidersCohort]);

  useEffect(() => {
    registerHeaderObserver((obs) => {
      setSnapshot((prev) => ({
        ...prev,
        track: obs.track ?? prev.track,
        revision: obs.revision ?? prev.revision,
        pod: obs.pod ?? prev.pod,
        schema_phase: obs.schemaPhase ?? prev.schema_phase,
        cache_outcome: obs.cacheOutcome ?? prev.cache_outcome,
        trace_id: obs.traceId ?? prev.trace_id,
        shed_widgets: obs.shedWidgets ?? prev.shed_widgets,
        hops: obs.hops ?? prev.hops,
        bundle_pricing_active:
          obs.bundlePricingActive ?? prev.bundle_pricing_active,
        updated_at_unix_ms: Date.now(),
      }));
    });
    return () => registerHeaderObserver(null);
  }, []);

  useEffect(() => {
    if (disableSSE) return;

    void fetchTelemetrySnapshot()
      .then((snap) => setSnapshot((prev) => ({ ...prev, ...snap })))
      .catch(() => undefined);
    void refreshWallet();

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
          hops: incoming.hops.length > 0 ? incoming.hops : prev.hops,
        }));
        setStreamStatus("LIVE");
      } catch {
        // ignore malformed frame
      }
    });
    return () => es.close();
  }, [disableSSE, refreshWallet]);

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
