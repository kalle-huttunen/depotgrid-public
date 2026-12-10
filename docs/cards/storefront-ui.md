# Card: Storefront React 19 UI, Procedural Covers, and Platform Telemetry Bar

## Purpose and Pillar Alignment

Provides a lean, strict-TypeScript game storefront vertical slice paired with a live Platform Telemetry Bar and expandable Hop Inspector drawer so reviewers visually observe Blue/Green tracks, Canary weights, OpenFeature dark-launch cohorts, load-shedding circuit breakers, and OpenTelemetry `trace_id` correlation in real time (Pillar 1: Blue/Green & OpenFeature; Pillar 5: In-App SRE Visibility).

## Owned Files and Interfaces

- Build and config: `web/package.json`, `web/tsconfig.json` (`strict: true`, `noUncheckedIndexedAccess: true`), `web/vite.config.ts` (`:5203` dev, `:5204` e2e)
- API and SSE provider: `web/src/api/{client.ts,telemetry.tsx,types.ts}`
- Telemetry chrome: `web/src/components/telemetry/{PlatformTelemetryBar.tsx,HopInspectorDrawer.tsx}`
- Catalog chrome: `web/src/components/catalog/{ProceduralCover.tsx,FlashSaleBanner.tsx,GameCard.tsx,ShedWidgetSlot.tsx}`
- Four primary views: `web/src/pages/{StorefrontPage.tsx,GameDetailPage.tsx,CheckoutPage.tsx,LibraryPage.tsx}`
- Unit tests: `web/src/__tests__/*.test.tsx`

## Data and Invariants

- File-size and type discipline: every `.ts` and `.tsx` source file obeys `scripts/check-file-size.sh` (`<= 500` lines, target `~250`) with zero `any` casts.
- Isolated SSE lifecycle: `TelemetryProvider` manages the single `EventSource` connection to `/api/v1/telemetry/stream` and captures `X-Depot-*` headers from `client.ts` responses, keeping page components stateless regarding SSE reconnection.
- Copyright-clean visuals and coherent storefront journeys: `ProceduralCover.tsx` renders deterministic geometric SVG cover art derived from `game.cover_seed` (`useId()`-isolated gradients, zero duplicated card titles). Switching region automatically reprices items in the cart, owned titles switch from purchase buttons to `"In Library"` links, the top bar exposes a `+50` demo wallet top-up control, Insiders carts with 2+ items preview the `-10%` dark-launch bundle discount before checkout, and `LibraryPage` renders status-colored Ed25519 keyring pills alongside seeded FastCDC builds for all 8 titles.
- Reviewer controls in `PlatformTelemetryBar`: displays active track chip (`BLUE` / `GREEN` / `CANARY`), serving pod and version, `SCHEMA_PHASE`, last `X-Depot-Trace-Id` copy button, four live breaker pills (`recs`, `reviews`, `activity`, `players`), an `Insiders` cohort toggle injecting `X-Depot-Preview-Group: insiders` to demonstrate OpenFeature dark-launch targeting without redeployment, and an accessible `[Hops]` toggle (`aria-expanded`) opening `HopInspectorDrawer`.

## Failure Modes and Drain Behavior

- Tripped enrichment breaker: `ShedWidgetSlot.tsx` renders a calm inline notice (`Temporarily paused during peak sale traffic`) without layout shift while pricing and `[Buy Now]` remain interactive.
- SSE stream disconnect during Blue/Green cutover: `TelemetryProvider` transitions its status chip to `RECONNECTING`, reconnects automatically via standard `EventSource` backoff against the newly promoted Green ReplicaSet, and updates the track badge from `BLUE` to `GREEN`.
- Duplicate click / network retry on `CheckoutPage`: reuses the active cart's client-generated `Idempotency-Key` UUID (and offers a `[Simulate Duplicate Retry]` button) so reviewers verify single-debit idempotency and inspect balanced double-entry ledger lines on the receipt.

## OTel Telemetry and Hop Headers

- Consumes `X-Depot-Track`, `X-Depot-Revision`, `X-Depot-Pod`, `X-Depot-Schema-Phase`, `X-Depot-Shed-Flags`, `X-Depot-Cache`, `X-Depot-Trace-Id`, and response `hops[]` records.

## Verification Commands

```bash
./scripts/check-file-size.sh
cd web && npm run lint && npm test && npm run build
```
