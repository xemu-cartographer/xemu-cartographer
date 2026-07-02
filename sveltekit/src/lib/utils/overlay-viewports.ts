// Split-screen SCREEN overlay — pure view-model builder + geometry + theming.
//
// This surface composites DIRECTLY over the Xbox 4:3 game capture in OBS and
// annotates each on-screen split-screen viewport with a themed nameplate
// (gamertag, health/shields, score, weapon/ammo). It is DISTINCT from the
// standalone scoreboard / player-card scene elements: those are anchored chrome
// on a spectator scene, whereas this one maps 1:1 onto the capture and drops
// each local player's data INSIDE their own region of the frame.
//
// Kept IO-free (no socket, no Svelte) so it unit-tests without a feed — same
// convention as overlay-view.ts.
//
// SPLIT-SCREEN GEOMETRY mirrors internal/scraper/viewport.go (`LocalViewport`):
// normalized 0..1, top-left origin.
//   1p      → full screen.
//   2p      → HORIZONTAL top/bottom halves (retail CE/H2 behaviour, not L/R).
//             RUNTIME-VERIFIED on feat/splitscreen-viewports: controller port 1
//             = top, port 2 = bottom.
//   3p / 4p → row-major quadrants (0 TL, 1 TR, 2 BL, 3 BR). At 3p the engine
//             leaves the bottom-right quadrant unused.
// The wire does NOT carry the rect (see scraper-v2 `GameRosterPlayer` — the
// `viewport` field is computed in-process but not serialised to v2). The engine's
// local player COUNT plus each local player's `local_index` fully determine it,
// so we recompute it client-side here. This keeps the overlay working the moment
// a game's scraper emits `is_local` / `local_index` — i.e. CE today, H2 the day
// its split-screen scraper lands, with no wire change.

import type { GamePayload, TickPayloadV2, TickWeaponV2 } from '$lib/types/scraper-v2';
import { CE_COLORS, type PaletteColor } from '$lib/utils/emblem';
import { prettify, teamMeta } from '$lib/utils/overlay-view';

// =============================================================================
// Geometry
// =============================================================================

export interface ViewportRect {
	/** All normalized 0..1, top-left origin — a fraction of the 4:3 canvas. */
	x: number;
	y: number;
	w: number;
	h: number;
}

/** Normalized viewport rectangle for a local player, given the engine's total
 * local split-screen count and this player's `local_index`. Mirrors
 * internal/scraper/viewport.go exactly. Returns null for out-of-range inputs. */
export function localViewport(count: number, localIndex: number): ViewportRect | null {
	if (localIndex < 0 || count < 1 || count > 4 || localIndex >= count) return null;
	if (count === 1) return { x: 0, y: 0, w: 1, h: 1 };
	if (count === 2) {
		return localIndex === 0 ? { x: 0, y: 0, w: 1, h: 0.5 } : { x: 0, y: 0.5, w: 1, h: 0.5 };
	}
	// 3 or 4: row-major quadrants.
	const col = localIndex % 2;
	const row = Math.floor(localIndex / 2);
	return { x: col * 0.5, y: row * 0.5, w: 0.5, h: 0.5 };
}

export type AnchorH = 'left' | 'right';
export type AnchorV = 'top' | 'bottom';
export interface Anchor {
	h: AnchorH;
	v: AnchorV;
}

/** Which corner of its region a player's plate hugs. We pick the OUTER corner —
 * the one against the screen edge — so plates sit away from BOTH the shared
 * split seams and each viewport's centre reticle. Full-width/height regions
 * (1p, the 2p halves) default to the left; full-height defaults to the bottom
 * (classic HUD corner). */
export function anchorFor(rect: ViewportRect): Anchor {
	const EPS = 0.001;
	// Right column only when the region starts at/after the mid-line and is a half.
	const rightHalf = rect.x >= 0.5 - EPS && rect.w <= 0.5 + EPS;
	// Top row only when the region ends at/before the mid-line.
	const topHalf = rect.y + rect.h <= 0.5 + EPS;
	return { h: rightHalf ? 'right' : 'left', v: topHalf ? 'top' : 'bottom' };
}

// =============================================================================
// Theming
// =============================================================================

export interface PlayerColor {
	hex: string;
	label: string;
}

/** Accent colour + label for a player. Team games theme by TEAM (the
 * competitive convention — teammates share a colour); FFA themes by the
 * player's own ARMOUR colour so each split-screen seat is visually distinct.
 * `palette` is injectable so H2 can pass its own armour palette (game-agnostic);
 * defaults to Halo: CE. */
export function playerColor(
	team: number,
	armorColor: number,
	isTeamGame: boolean,
	palette: PaletteColor[] = CE_COLORS
): PlayerColor {
	if (isTeamGame) {
		const m = teamMeta(team);
		return { hex: m.color, label: m.name };
	}
	const len = palette.length;
	const i = ((Math.trunc(armorColor) % len) + len) % len;
	return { hex: palette[i].hex, label: palette[i].name };
}

// =============================================================================
// View model
// =============================================================================

/** The currently-selected weapon for a tick player, or null if unarmed. */
function selectedWeapon(t: TickPayloadV2['players'][number] | null): TickWeaponV2 | null {
	if (!t || !Array.isArray(t.weapons) || t.weapons.length === 0) return null;
	return t.weapons.find((w) => w.slot === t.selected_weapon_slot) ?? t.weapons[0];
}

export interface ViewportPlayer {
	index: number;
	/** Split-screen seat 0..3 — the slot the region is computed from. */
	localIndex: number;
	/** Normalized region of the 4:3 canvas this player occupies. */
	rect: ViewportRect;
	/** Outer corner the plate hugs within the region. */
	anchor: Anchor;
	name: string;
	team: number;
	/** Accent hex (team colour for team games, armour colour for FFA). */
	color: string;
	colorLabel: string;

	// Live (tick) — only meaningful when the VM's `hasTick` is true.
	alive: boolean;
	/** Whole seconds until respawn (respawn_in_ticks ÷ 30), else null. */
	respawnSeconds: number | null;
	/** 0..1 engine body_vitality fraction. */
	health: number;
	/** 0..1 for the bar (raw can exceed 1 with overshield). */
	shields: number;
	hasOvershield: boolean;
	hasCamo: boolean;

	// Weapon (tick)
	/** Prettified weapon name ("Sniper Rifle"), or '' when unarmed. */
	weapon: string;
	ammoMag: number | null;
	ammoPack: number | null;
	frags: number;
	plasmas: number;

	// Roster stats (best-effort — flagged by the VM's `hasScores`).
	score: number;
	kills: number;
	deaths: number;
	assists: number;
}

export interface ScreenOverlayVM {
	/** Local split-screen count (1..4); 0 when there are no local players. */
	count: number;
	isTeamGame: boolean;
	/** True once a tick payload has arrived — gates health bars / alive dimming. */
	hasTick: boolean;
	/** True when any local player's K/D/A/score is non-zero (mirrors the
	 * scoreboard's best-effort gate). */
	hasScores: boolean;
	phase: string;
	/** One entry per local seat, ordered by local_index. */
	players: ViewportPlayer[];
}

export interface BuildViewportsOptions {
	/** Armour palette for FFA theming. Defaults to Halo: CE. */
	palette?: PaletteColor[];
}

/** Project the live `game` roster + latest `tick` into per-viewport render data.
 * Only LOCAL split-screen players (is_local === true) get a viewport — network
 * players on other consoles are the scoreboard's job, not this on-capture
 * overlay. Degrades cleanly: no game / no locals → empty VM; no tick → plates
 * with identity + roster stats but no live bars. */
export function buildViewports(
	game: GamePayload | null | undefined,
	tick: TickPayloadV2 | null | undefined,
	opts: BuildViewportsOptions = {}
): ScreenOverlayVM {
	const palette = opts.palette ?? CE_COLORS;
	const empty: ScreenOverlayVM = {
		count: 0,
		isTeamGame: game?.config?.is_team_game === true,
		hasTick: false,
		hasScores: false,
		phase: game?.phase ?? 'idle',
		players: []
	};
	if (!game || !Array.isArray(game.players)) return empty;

	// Local seats, sorted by seat index. Named-only guards against a half-filled
	// roster slot leaking an empty plate.
	const locals = game.players
		.filter((p) => p.is_local === true && (p.name ?? '').trim().length > 0)
		.sort((a, b) => (a.local_index ?? 0) - (b.local_index ?? 0));
	if (locals.length === 0) return empty;

	const count = Math.min(4, locals.length);
	const isTeamGame = game.config?.is_team_game === true;

	const tickByIndex = new Map<number, TickPayloadV2['players'][number]>();
	if (tick?.players) for (const tp of tick.players) tickByIndex.set(tp.index, tp);
	const hasTick = tick != null && Array.isArray(tick.players);

	const players: ViewportPlayer[] = locals.map((p, arrayPos) => {
		// Trust local_index as the seat when it's in range, else fall back to the
		// player's position among the sorted locals (defensive against a
		// non-contiguous local_index).
		const li = p.local_index;
		const slot = li != null && li >= 0 && li < count ? li : arrayPos;
		const rect = localViewport(count, slot) ?? { x: 0, y: 0, w: 1, h: 1 };
		const t = tickByIndex.get(p.index) ?? null;
		const wpn = selectedWeapon(t);
		const col = playerColor(p.team, p.armor_color, isTeamGame, palette);
		const clamp01 = (n: number) => (n < 0 ? 0 : n > 1 ? 1 : n);
		return {
			index: p.index,
			localIndex: slot,
			rect,
			anchor: anchorFor(rect),
			name: p.name,
			team: p.team,
			color: col.hex,
			colorLabel: col.label,
			alive: t ? t.alive : true,
			respawnSeconds: t?.respawn_in_ticks != null ? Math.ceil(t.respawn_in_ticks / 30) : null,
			health: t ? clamp01(t.health) : 0,
			shields: t ? clamp01(t.shields) : 0,
			hasOvershield: t?.has_overshield ?? false,
			hasCamo: t?.has_camo ?? false,
			weapon: wpn ? prettify(wpn.tag) : '',
			ammoMag: wpn ? wpn.ammo_mag : null,
			ammoPack: wpn ? wpn.ammo_pack : null,
			frags: t?.frags ?? 0,
			plasmas: t?.plasmas ?? 0,
			score: p.score ?? 0,
			kills: p.kills ?? 0,
			deaths: p.deaths ?? 0,
			assists: p.assists ?? 0
		};
	});

	const hasScores = players.some(
		(p) => p.score !== 0 || p.kills !== 0 || p.deaths !== 0 || p.assists !== 0
	);

	return { count, isTeamGame, hasTick, hasScores, phase: game.phase ?? 'idle', players };
}

// =============================================================================
// Mock preview data (?mock=1&players=N) — split-screen FFA on one console.
//
// The shared overlay-mock.ts stages a 4v4 system-link Team Slayer (2 locals + 6
// network) — right for the spectator scoreboard, wrong for an on-capture
// split-screen overlay, which is about the N LOCAL seats on a single console.
// So this surface ships its own believable mock: a 1–4 player FFA rumble with
// distinct armour colours, wobbling vitals and creeping scores, so 1p / 2p / 4p
// previews each show data landing in the right region — themed per seat.
// =============================================================================

const MOCK_NAMES = ['Stewball', 'gravemind', 'Noble Six', 'TartarusX'];
/** Distinct, high-contrast CE armour indices per seat: Red, Blue, Green, Yellow. */
const MOCK_ARMOR = [2, 3, 6, 5];
const MOCK_WEAPONS = [
	'weapons\\pistol\\pistol',
	'weapons\\assault rifle\\assault rifle',
	'weapons\\sniper rifle\\sniper rifle',
	'weapons\\plasma rifle\\plasma rifle'
];
/** mag / pack per seat weapon; plasma has no magazine (null → charge weapon). */
const MOCK_AMMO: Array<{ mag: number | null; pack: number | null }> = [
	{ mag: 12, pack: 48 },
	{ mag: 60, pack: 240 },
	{ mag: 4, pack: 24 },
	{ mag: null, pack: null }
];
const MOCK_BASE_HEALTH = [0.85, 0.55, 1, 0];
const MOCK_BASE_SHIELDS = [1, 0.4, 1, 0];

function mockCount(n: number): number {
	if (!Number.isFinite(n)) return 2;
	return Math.min(4, Math.max(1, Math.trunc(n)));
}

const clampFrac = (n: number) => (n < 0 ? 0 : n > 1 ? 1 : n);

/** Mock `game` payload for an N-player local FFA. */
export function mockScreenGame(players: number, frame = 0): GamePayload {
	const count = mockCount(players);
	const seats = Array.from({ length: count }, (_, i) => i);
	return {
		phase: 'live',
		started_at: '2026-07-01T02:00:00Z',
		last_read_at: '2026-07-01T02:08:30Z',
		engine_tick: 14400 + frame * 6,
		iterations: 1,
		config: {
			gametype: 'slayer',
			variant_name: 'Rumble Pit',
			is_team_game: false,
			score_limit: 25,
			time_limit_ticks: 0
		},
		team_scores: [],
		players: seats.map((i) => ({
			index: i,
			name: MOCK_NAMES[i],
			team: i, // FFA — each seat its own team index (unused for theming)
			armor_color: MOCK_ARMOR[i],
			score: 8 + i * 2 + Math.floor(frame / 40),
			kills: 8 + i * 2 + (i === 0 ? Math.floor(frame / 40) : 0),
			deaths: 5 + i,
			assists: 2 + i,
			ctf_score: 0,
			team_kills: 0,
			suicides: 0,
			kill_streak: i === 0 ? 3 : 0,
			multikill: 0,
			shots_fired: 0,
			shots_hit: 0,
			is_local: true,
			local_index: i,
			machine_index: 0,
			controller_index: i
		})),
		machines: [{ index: 0, name: 'XEMU-LOCAL', is_local: true }],
		network: null
	};
}

/** Mock `tick` payload matching mockScreenGame — wobbling vitals, per-seat
 * weapon/ammo, and (at seat 3) a dead/respawning state so the preview exercises
 * every plate branch. */
export function mockScreenTick(players: number, frame = 0): TickPayloadV2 {
	const count = mockCount(players);
	const seats = Array.from({ length: count }, (_, i) => i);
	return {
		players: seats.map((i) => {
			const wobble = Math.sin((frame + i * 3) / 6) * 0.1;
			const dead = MOCK_BASE_HEALTH[i] === 0;
			const alive = !dead;
			return {
				index: i,
				alive,
				respawn_in_ticks: dead ? Math.max(0, 90 - (frame % 120)) : null,
				pos: { x: 0, y: 0, z: 0 },
				vel: { x: 0, y: 0, z: 0 },
				aim: { x: 1, y: 0, z: 0 },
				zoom_level: 0,
				crouch_scale: 0,
				health: alive ? clampFrac(MOCK_BASE_HEALTH[i] + wobble) : 0,
				shields: alive ? clampFrac(MOCK_BASE_SHIELDS[i] + wobble) : 0,
				max_health: 75,
				max_shields: 75,
				has_camo: i === 0 && frame % 80 < 30,
				has_overshield: i === 2,
				frags: 2,
				plasmas: i % 2,
				selected_weapon_slot: 0,
				biped_tag: 'characters\\cyborg\\cyborg',
				actions: {
					crouching: false,
					jumping: false,
					firing: frame % 20 < 6 && i % 2 === 0,
					flashlight: false,
					throwing_grenade: false,
					meleeing: false,
					using: false
				},
				weapons: [
					{
						slot: 0,
						tag: MOCK_WEAPONS[i],
						object_id: 1000 + i,
						ammo_mag:
							MOCK_AMMO[i].mag == null ? null : Math.max(0, MOCK_AMMO[i].mag! - (frame % 8)),
						ammo_pack: MOCK_AMMO[i].pack,
						charge: MOCK_AMMO[i].mag == null ? clampFrac(1 - (frame % 100) / 100) : null,
						heat: 0,
						reloading: false
					}
				]
			};
		}),
		power_items: [],
		ctf_flags: [],
		game_globals: {
			map_loaded: 1,
			active: 1,
			game_loading_in_progress: 0,
			precache_map_status: 1,
			stored_global_random: 0
		},
		locals: []
	};
}
