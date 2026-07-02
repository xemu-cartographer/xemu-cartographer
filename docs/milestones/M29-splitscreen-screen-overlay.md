# M29 — Split-screen screen overlay (on-capture, per-viewport)

> **Status:** In progress (mock-verified; live-rig safe-zone tuning pending a play session)
> **Started:** 2026-07-01
> **Completed:** —
> **Depends on:** [M25 — OBS spectator overlays](M25-obs-overlays.md) (overlay feed + token + mock lifecycle), `feat/splitscreen-viewports` (per-player local-player → viewport mapping, merged to `main`), [M10 — Overlay revamp](M10-overlay-revamp.md) (overlay-token auth)

## Goal

Ship the **on-capture** OBS overlay: a transparent, **hard 4:3** browser source that lays directly over the Xbox video capture and annotates the live gameplay per split-screen viewport. This is **distinct** from the scoreboard / status / player-card surfaces (chrome anchored on a 16:9 spectator scene). Where those describe the match beside the video, this one sits **on** it — mapping 1:1 onto the capture so each local player's data (a clean gamertag nameplate, health/shields, score, weapon/ammo) lands **inside that player's on-screen region**, in a corner clear of the reticle. It's split-screen-aware up to 4 players and repositions itself from the live feed — nothing about the count is hard-coded.

The value-add over the game's own HUD: split-screen CE/H2 never labels _who is who_. This overlay puts the **gamertag** on each viewport (themed by that player's armor colour / team), which is what a stream viewer actually needs.

## Scope

**In:**

- New transparent overlay page `/overlays/[instance]/screen/` on the shipped M10 overlay-token contract (same `?token=` / `?mock=1` as the other overlays).
- A **hard 4:3, edge-to-edge** canvas (no outer margin) that maps 1:1 onto a 4:3 OBS browser source over the capture; optional `?fit=contain` letterboxes a locked 4:3 box for a non-4:3 source.
- **Split-screen-aware** per-viewport placement, **fully data-driven**: reads the live local player count (`is_local` players) + each player's `local_index` and computes the normalized viewport rect client-side (1p full; 2p top/bottom; 3–4p quadrants), anchoring each plate in its region's **outer corner** (away from both the shared seams and the centre reticle).
- Lightweight per-viewport data element (this task's **own** — no dependency on the standalone player-card component): gamertag, shield+health bars, score, current weapon + ammo, grenade count, overshield/camo pips, dead/respawn state — themed by team colour (team games) or CE armor colour (FFA).
- **Profile avatar in the nameplate** (M28-parallel refinement): a compact identity image pulled **from PocketBase** — the render-on-change avatar cached on the gamertag's PB record (`gamertags.avatar`), NOT a client render each tick. Backend: `internal/emblem` renders the owner's H2 emblem as a self-contained SVG (masks inlined as data URIs — pixel parity with the editor preview) or a CE armor-colour monogram; the `gamertag_avatar` hook regenerates it whenever a CE/H2 profile or the tag changes; the anonymous `GET /api/public/avatars/{gamertag}` route resolves tag → file for the token-only OBS page. No profile → the plate's generic initial-monogram fallback.
- **The team-colour rule** (CE + H2): in TEAM games all teammates share the team armor colour, so colour signals AFFILIATION only (the accent stripe) — identity comes from the avatar + gamertag, and the name stays neutral white. In FFA, each player's own armour colour is distinct, so the name wears it. The nameplate branches on team-vs-FFA.
- A tailored **mock mode** for this surface: `?mock=1&players=N` (N = 1..4) renders an N-seat local FFA with distinct armour colours + per-seat avatar marks; `&mode=team` stages a team game (2p = 1v1, 3–4p = seat pairs) to preview the shared-colour rule.
- Registered in the `/studio/` stream-asset hub (a 4:3 source, the first non-16:9 asset).

**Out (deferred):**

- **H2** split-screen — the overlay is game-agnostic and will work the moment the H2 scraper emits `is_local` / `local_index` (M20); no code change expected beyond an optional armour-palette swap.
- Live-rig **safe-zone calibration** — the exact per-corner inset that clears CE's in-game HUD + real capture overscan (see below).
- Mirroring plate content toward the right edge for right-anchored quadrants (cosmetic; plates currently keep a uniform left-accent, left-aligned layout).

## Architecture

- **Pure view-model builder** — [`sveltekit/src/lib/utils/overlay-viewports.ts`](../../sveltekit/src/lib/utils/overlay-viewports.ts): `buildViewports(game, tick)` joins the roster (identity, `local_index`, best-effort score) with the latest tick (alive / health / shields / weapon+ammo) into one `ViewportPlayer` per local seat, each carrying its normalized `rect` + outer-corner `anchor`. IO-free and fully unit-tested ([`overlay-viewports.test.ts`](../../sveltekit/src/lib/utils/overlay-viewports.test.ts)), same convention as `overlay-view.ts`.
  - `localViewport(count, localIndex)` mirrors [`internal/scraper/viewport.go`](../../internal/scraper/viewport.go) exactly (normalized 0..1, top-left origin). **The wire does not carry the rect** (it's computed in-process on the Go side but not serialised to v2), so the overlay recomputes it from the local player count + `local_index` — which is why it's game-agnostic and needs no wire change.
  - `playerColor(team, armor, isTeamGame, palette?)` themes by team colour (team games) or the CE armour palette (`CE_COLORS` from `emblem.ts`) for FFA; `palette` is injectable so H2 passes `H2_COLORS`.
- **Render page** — [`/overlays/[instance]/screen/`](../../sveltekit/src/routes/overlays/[instance]/screen/): a `position:fixed; inset:0` stage (edge-to-edge, no padding). Each viewport is an absolutely-positioned `.region` (a CSS **size container**), so its plate scales with the region via `cqmin` (quadrant plates auto-shrink vs a full-screen plate). Reuses `createOverlayFeed` (live path, classes `game`/`tick`) and the standard transparent-canvas `<svelte:head>` treatment; `/overlays/` is already in `HIDDEN_LAYOUT_PATHS`.
- **Mock** — this surface's own `mockScreenGame(n)` / `mockScreenTick(n)` (in the same module), because the shared `overlay-mock.ts` stages a 4v4 system-link match (2 locals + 6 network) — right for the scoreboard, wrong for an on-capture split-screen demo. Mock avatars are self-contained data-URI marks (`mockAvatarDataURI`), since a data-URI `<img>` can't reach the mask assets and the live path serves the PB-cached file anyway.
- **Registry** — a `screen` entry + a `SOURCE_4X3` aspect in [`stream-assets.ts`](../../sveltekit/src/lib/config/stream-assets.ts).
- **Cached avatar pipeline (backend)** — [`internal/emblem`](../../internal/emblem/emblem.go) (pure SVG renderer: H2 emblem with base64-inlined masks, byte-faithful port of `emblem-art.ts`; CE monogram fallback; palettes mirrored from `emblem.ts`), the `gamertags.avatar` file field ([schema/gamertags.go](../../internal/pocketbase/schema/gamertags.go), not Protected — cosmetic + must be anonymously fetchable), the render-on-change hook ([hooks/gamertag_avatar.go](../../internal/pocketbase/hooks/gamertag_avatar.go) — profile create/update + tag create/rename triggers, never fails the triggering save), and the anonymous resolver ([routes/avatars](../../internal/pocketbase/routes/avatars/) — `GET /api/public/avatars/{gamertag}` → 302 to the file). Unit + integration tested (`internal/emblem`, `hooks/gamertag_avatar_test.go`); live-smoked end-to-end (profile create → cascade → anonymous fetch → `<img>` rasterization check).

## Data-driven now vs. live-rig verification

**Data-driven / working now (mock-verified end-to-end):**

- The **layout** — count, each seat's region, and its anchor corner — is derived entirely from the live `is_local` / `local_index` fields (runtime-verified on `feat/splitscreen-viewports`: port 1 = top, port 2 = bottom for 2p; quadrants for 4p). Nothing about the player count is hard-coded; add/drop a local player and the overlay re-lays-out.
- Nameplate (gamertag), health/shield bars, current weapon + ammo, grenades, overshield/camo, dead/respawn, and colour theming all render from the verified parts of the feed.
- 1:1 canvas mapping: fractional viewport positions line up with the capture as long as the browser source's on-screen box matches the capture's.

**Needs a live rig to finalize:**

- **Exact per-viewport safe-zone insets.** The plate inset is data-driven via `?safe=` (default 4%) but the _right_ value — one that clears CE's own in-game HUD (shield bar, weapon/ammo, motion sensor) and any capture-card overscan — must be eyeballed against a real capture. The overlay ships a `?debug=1` mode (region outlines + a centre reticle marker) to make this tuning quick.
- Confirmation that the CE HUD corners the overlay hugs don't collide with the game's own elements at each split-screen count.

## How to test

**Mock (no backend, fastest):**

1. `task dev` (or just the Vite frontend).
2. Open `…/overlays/demo/screen/?mock=1&players=1`, `…&players=2`, `…&players=4`. Each shows the matching layout with themed per-viewport plates (incl. per-seat avatar marks). Add `&mode=team` for the team-game colour rule, `&debug=1` for region outlines + reticles, `&safe=8` to widen the inset, `&scale=1.4` to enlarge plates.

**Live (OBS):**

1. Mint a token at `/overlays/manage/` for the instance; open the studio hub `/studio/` and copy the **Screen overlay** OBS URL (or use `…/overlays/<instance>/screen/?token=<jwt>`).
2. OBS → Sources → **Browser**. Paste the URL. **Set the source to 4:3** (e.g. **1440×1080**), not the 16:9 default.
3. Position/scale the browser source so its box exactly matches your Xbox game-capture source (same transform). The overlay's viewport regions then line up 1:1 with the split-screen.
4. Tune `?safe=` if a plate clips or overlaps CE's HUD.

## Actions

- [x] Pure `buildViewports` + `localViewport` + `anchorFor` + `playerColor` builder (IO-free) + unit tests
- [x] `/overlays/[instance]/screen/` render page — hard 4:3, edge-to-edge, transparent, per-viewport plates
- [x] Tailored `?mock=1&players=N` split-screen mock (1..4 seats, distinct armour colours)
- [x] `?safe=` / `?fit=` / `?debug=` / `?scale=` knobs
- [x] Registered in `stream-assets.ts` (`SOURCE_4X3`)
- [x] `pnpm check` / `lint` / `test` / `build` green; headless composite renders at 1p / 2p / 4p over a mock 4:3 split-screen background
- [x] PB-cached profile avatar in the nameplate: `internal/emblem` renderer + `gamertags.avatar` field + `gamertag_avatar` render-on-change hook + anonymous `/api/public/avatars/{gamertag}` + `<img>`-with-monogram-fallback plate spot (mock data-URI avatars in previews)
- [x] Team-vs-FFA identity rule: shared team accent = affiliation, neutral name + avatar/tag identity in team games; armour-coloured name in FFA; `?mode=team` mock
- [x] Go: build/vet green; `internal/emblem` + hook integration tests; live smoke (profile → cascade → anonymous fetch → `<img>` rasterization)
- [ ] Live-rig pass: finalize per-viewport safe-zone insets against CE's HUD + real capture overscan
- [ ] H2 split-screen once its scraper emits `local_index` (M20) — expected: register + optional palette swap only

## Verification

- `pnpm check` (0 errors/warnings), `pnpm lint` (clean), `pnpm test` (285 — geometry, anchors, theming, builder join, mock all covered), `pnpm build` (adapter-static; dynamic `[instance]` via SPA fallback) — all green.
- Headless (Playwright) composite renders of `…/screen/?mock=1&players={1,2,4}` layered over a mock 4:3 split-screen gameplay background: plates land in the correct region and outer corner at every count, clear of the centre reticle, themed per seat, transparent compositing confirmed (no console errors). Screenshots in [`assets/M29/`](assets/M29/).
- **Pending:** the live-rig safe-zone pass.

## Log

_Append-only. Never edit past entries; add a new dated line._

- 2026-07-01: created — `/overlays/[instance]/screen/` on-capture split-screen overlay on the M25 feed + M10 token contract; pure viewport builder (mirrors `viewport.go`), tailored 1–4p mock, 4:3 studio asset; mock-verified end-to-end (check/lint/test/build + headless 1p/2p/4p composites). Live-rig safe-zone tuning + H2 outstanding. Note: M28 is `feat/broadcast-graphics` (standalone scoreboard/player-card scene elements) — a sibling branch; this overlay deliberately shares none of its components.
- 2026-07-01 (later): nameplate refinements per Stewart — (1) PB-cached profile avatar in each plate (`internal/emblem` server-side render of the H2 emblem / CE monogram, `gamertags.avatar` render-on-change hook, anonymous `/api/public/avatars/{gamertag}`; generic initial fallback when no profile); (2) team-vs-FFA colour rule (team colour = affiliation only, identity = avatar + gamertag; FFA names wear the armour colour). Go build/vet/tests + pnpm suite green (290); live-smoked the full avatar chain incl. `<img>` rasterization of the mask-inlined SVG; screenshots refreshed + new 4p team-mode shot. Pre-existing flaky `overlaytoken` TestVerify_Tampered noted (padding-bit tamper; untouched by this branch) — flagged for a separate fix.
