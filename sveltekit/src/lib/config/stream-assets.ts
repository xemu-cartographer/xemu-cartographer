// Stream-assets registry — the single source of truth for the /studio/ hub.
//
// Each entry maps one browser-source stream asset (an OBS overlay or a full
// spectator scene) to its route, preview behaviour, and aspect. The hub reads
// this list to render the gallery: a live ?mock=1 preview + a one-click "copy
// OBS URL" (scoped overlay token) per asset.
//
// ADDING AN ASSET = a route + an entry here, nothing else:
//   1. Build the render page. Transparent OBS overlays live under
//      /overlays/[instance]/<x>/ so they inherit the chrome-hiding +
//      transparent-background treatment (the /overlays/ prefix is in
//      HIDDEN_LAYOUT_PATHS). Drive it from createOverlayFeed so ?mock=1 works.
//   2. Append a StreamAsset below. The hub picks it up automatically.
// See docs/STREAM-ASSETS.md.

import {
	ClockIcon,
	GaugeIcon,
	LayoutGridIcon,
	LayoutListIcon,
	MapIcon,
	BoxIcon,
	SkullIcon,
	UsersIcon
} from '@lucide/svelte';
import type { Component } from 'svelte';

/** OBS source kind. `overlay` = transparent, composited over the game capture;
 * `scene` = an opaque full-frame spectator surface (its own background). */
export type AssetKind = 'overlay' | 'scene';

export interface AssetAspect {
	w: number;
	h: number;
	/** Human-readable badge, e.g. "1920×1080 · 16:9". */
	label: string;
}

export interface StreamAsset {
	id: string;
	name: string;
	description: string;
	icon: Component;
	kind: AssetKind;
	/** Route path (no origin, no query) for an instance. Always trailing-slash. */
	path: (instance: string) => string;
	/** Whether ?mock=1 renders a meaningful, game-free preview. */
	preview: boolean;
	aspect: AssetAspect;
	/** Short OBS placement/sizing hint shown on the card. */
	obsHint: string;
	/** Whether the live OBS URL carries a scoped overlay token (the default).
	 * `false` for legacy surfaces that authenticate with a user JWT instead — the
	 * hub then offers a plain URL and skips the mint requirement. */
	tokenScoped?: boolean;
	/** Optional per-asset note (e.g. live-verification caveats). */
	note?: string;
}

/** Standard 1080p browser source — every asset today is a 16:9 source (overlays
 * anchor within the canvas; scenes fill it). Kept as a shared constant so the
 * common case is one token and a future odd-sized asset just sets its own. */
const SOURCE_1080P: AssetAspect = { w: 16, h: 9, label: '1920×1080 · 16:9' };

/** 4:3 browser source — the native Xbox output aspect. The split-screen screen
 * overlay composites 1:1 over the game capture, so its source must be 4:3 (not
 * the 16:9 default) for the viewport regions to line up with the capture. */
const SOURCE_4X3: AssetAspect = { w: 4, h: 3, label: '1440×1080 · 4:3' };

/** Instance name used for every mock preview — matches overlay-mock's
 * MOCK_INSTANCE. Any name works in mock mode (the URL instance is ignored). */
export const MOCK_INSTANCE = 'demo';

export const STREAM_ASSETS: StreamAsset[] = [
	{
		id: 'scoreboard',
		name: 'Scoreboard',
		description:
			'Full roster grouped by team — names, alive/dead, health + shield bars, K/D/A and team scores. The primary overlay.',
		icon: LayoutListIcon,
		kind: 'overlay',
		path: (i) => `/overlays/${i}/`,
		preview: true,
		aspect: SOURCE_1080P,
		obsHint: 'Transparent · anchor top-left'
	},
	{
		id: 'status-strip',
		name: 'Match-status strip',
		description:
			'Compact top bar: phase (LIVE/SETUP/IDLE), team scores, gametype/variant, map, and score limit.',
		icon: GaugeIcon,
		kind: 'overlay',
		path: (i) => `/overlays/${i}/status/`,
		preview: true,
		aspect: SOURCE_1080P,
		obsHint: 'Transparent · anchor top-center'
	},
	{
		id: 'timer',
		name: 'Game timer',
		description:
			'A match clock — elapsed time from the engine tick, or counting down to the time limit when the gametype sets one. Plus gametype + score-to.',
		icon: ClockIcon,
		kind: 'overlay',
		path: (i) => `/overlays/${i}/timer/`,
		preview: true,
		aspect: SOURCE_1080P,
		obsHint: 'Transparent · anchor top-center'
	},
	{
		id: 'killfeed',
		name: 'Kill feed',
		description:
			'A rolling stream of recent kills — killer ✕ victim with the weapon, betrayals flagged, suicides and falls called out. Driven by the live event feed.',
		icon: SkullIcon,
		kind: 'overlay',
		path: (i) => `/overlays/${i}/killfeed/`,
		preview: true,
		aspect: SOURCE_1080P,
		obsHint: 'Transparent · anchor top-right'
	},
	{
		id: 'screen',
		name: 'Screen overlay (split-screen)',
		description:
			'Composites directly OVER the game capture. Reads the live local player count + each seat’s viewport and drops a themed nameplate (profile avatar, gamertag, health/shields, score, weapon/ammo) into every split-screen region — 1p full, 2p top/bottom, 3–4p quadrants. Auto-repositions from the feed. Team games colour by team (identity via emblem avatar + tag); FFA colours per player.',
		icon: LayoutGridIcon,
		kind: 'overlay',
		path: (i) => `/overlays/${i}/screen/`,
		preview: true,
		aspect: SOURCE_4X3,
		obsHint: 'Transparent · 4:3 · align 1:1 over the capture',
		note: 'Set the OBS browser source to 4:3 (e.g. 1440×1080) and match its transform to the game capture. Per-viewport safe-zones are data-driven now (?safe=) but the exact insets need live-rig tuning against CE’s in-game HUD. Game-agnostic: works for H2 split-screen once its scraper emits local_index.'
	},
	{
		id: 'players',
		name: 'Players (split-screen)',
		description:
			'Per-player cards for the local (split-screen) seats on one console — weapon, ammo, powerups, grenades. Legacy surface; uses a user JWT.',
		icon: UsersIcon,
		kind: 'overlay',
		path: () => `/overlays/players/`,
		preview: true,
		aspect: SOURCE_1080P,
		obsHint: 'Transparent · anchor top-left',
		tokenScoped: false,
		note: 'Predates the overlay token — authenticates with a user JWT, not a scoped overlay token. Superseded by the scoreboard for the OBS path.'
	},
	{
		id: 'visualizer-2d',
		name: '2D visualizer',
		description:
			'Top-down live map — player dots with health/shield rings, items, vehicles, projectiles, spawns. A spectator/observer scene.',
		icon: MapIcon,
		kind: 'scene',
		path: (i) => `/visualizer/${i}/`,
		preview: true,
		aspect: SOURCE_1080P,
		obsHint: 'Opaque scene · full 1920×1080'
	},
	{
		id: 'visualizer-3d',
		name: '3D visualizer',
		description:
			'Live markers over the real map BSP mesh (Blood Gulch today). A 3D spectator scene fed by the same WS feed.',
		icon: BoxIcon,
		kind: 'scene',
		path: (i) => `/visualizer3d/${i}/`,
		preview: true,
		aspect: SOURCE_1080P,
		obsHint: 'Opaque scene · full 1920×1080'
	}
];

export function assetById(id: string): StreamAsset | undefined {
	return STREAM_ASSETS.find((a) => a.id === id);
}

/** Mock-preview path for an asset (relative — same-origin). Renders without a
 * game or token via ?mock=1. */
export function mockPath(asset: StreamAsset, scale?: number): string {
	const base = asset.path(MOCK_INSTANCE);
	return scale && scale !== 1 ? `${base}?mock=1&scale=${scale}` : `${base}?mock=1`;
}

/** Absolute live OBS URL for an asset. Token-scoped assets (the default) carry
 * the scoped overlay token; legacy JWT surfaces get a plain URL. */
export function liveURL(
	origin: string,
	asset: StreamAsset,
	instance: string,
	token: string
): string {
	if (asset.tokenScoped === false) return `${origin}${asset.path(instance)}`;
	return `${origin}${asset.path(instance)}?token=${encodeURIComponent(token)}`;
}

/** Absolute mock URL for an asset (for "open preview in new tab"). */
export function mockURL(origin: string, asset: StreamAsset): string {
	return `${origin}${mockPath(asset)}`;
}
