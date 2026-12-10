export interface Studio {
  id?: string;
  slug?: string;
  display_name?: string;
  country_code?: string;
}

export interface RegionalPrice {
  region_code?: string;
  currency_code?: string;
  base_price_cents?: number;
  discount_percent?: number;
  final_price_cents?: number;
  campaign_name?: string;
}

export interface GameSummary {
  id: string;
  slug: string;
  title: string;
  tagline?: string;
  genres?: string[];
  cover_seed?: string;
  studio?: Studio;
  price?: RegionalPrice;
}

export interface GameDetail extends GameSummary {
  description?: string;
  released_at_unix_ms?: number;
}

export interface RecommendationItem {
  slug: string;
  title: string;
  tagline?: string;
  cover_seed?: string;
  final_price_cents?: number;
  currency_code?: string;
}

export interface ReviewsSummary {
  positive_ratings?: number;
  total_ratings?: number;
  positive_percent?: number;
  headline?: string;
}

export interface ActivityItem {
  id: string;
  kind?: string;
  summary: string;
  published_at_unix_ms?: number;
}

export interface HopRecord {
  service: string;
  version: string;
  track: string;
  pod: string;
  schema_phase: string;
  cache?: string;
  latency_ms: number;
  trace_id?: string;
}

export interface SigningKeySummary {
  key_id: string;
  status: string;
}

export interface TelemetrySnapshot {
  track: string;
  revision: string;
  pod: string;
  schema_phase: string;
  trace_id: string;
  cache_outcome: string;
  bundle_pricing_active: boolean;
  shed_widgets: string[];
  breaker_states: Record<string, boolean>;
  signing_keys?: SigningKeySummary[];
  hops: HopRecord[];
  updated_at_unix_ms: number;
}

export interface CatalogBrowseView {
  games: GameSummary[];
  active_campaign_banner: string;
  bundle_pricing_active: boolean;
  cache_outcome: string;
  shed_widgets: string[];
  hops: HopRecord[];
}

export interface GameDetailView {
  game: GameDetail;
  bundle_pricing_active: boolean;
  recommendations?: RecommendationItem[];
  reviews?: ReviewsSummary;
  activity_feed?: ActivityItem[];
  player_counts?: {
    current_players?: number;
    peak_24h_players?: number;
  };
  shed_widgets: string[];
  cache_outcome: string;
  hops: HopRecord[];
}

export interface OrderItemReceipt {
  game_id: string;
  slug: string;
  title: string;
  unit_price_cents?: number;
  discount_percent?: number;
  final_price_cents?: number;
}

export interface LedgerLine {
  ledger_account: string;
  currency_code?: string;
  debit_cents?: number;
  credit_cents?: number;
}

export interface OrderReceipt {
  order_id: string;
  account_id: string;
  status: string;
  currency_code?: string;
  subtotal_cents?: number;
  discount_cents?: number;
  total_cents?: number;
  payment_method: string;
  psp_reference?: string;
  idempotency_key: string;
  idempotent_replay?: boolean;
  created_at_unix_ms?: number;
  items?: OrderItemReceipt[];
  ledger_entries?: LedgerLine[];
}

export interface WalletInfo {
  account_id: string;
  handle?: string;
  region_code?: string;
  currency_code?: string;
  balance_cents?: number;
}

export interface LibraryEntryView {
  game_id: string;
  slug: string;
  title: string;
  cover_seed: string;
  studio_name: string;
  source_order_id: string;
  granted_at_unix_ms: number;
  latest_build_version: string;
  latest_signing_key_id: string;
  latest_total_bytes: number;
  latest_chunk_count: number;
  depotctl_command: string;
}

export interface LibraryView {
  account_id: string;
  items: LibraryEntryView[];
  signing_keys: SigningKeySummary[];
  hops: HopRecord[];
}

export function formatMoney(cents: number | undefined, currency = "EUR"): string {
  const safeCents = cents ?? 0;
  const amount = (safeCents / 100).toFixed(2);
  return `${currency} ${amount}`;
}
