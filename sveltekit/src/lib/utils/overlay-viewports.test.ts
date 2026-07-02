import { describe, it, expect } from 'vitest';
import {
	localViewport,
	anchorFor,
	playerColor,
	buildViewports,
	mockAvatarDataURI,
	mockAvatarFor,
	mockScreenGame,
	mockScreenTick,
	type ViewportRect
} from './overlay-viewports';
import { teamMeta } from './overlay-view';
import { CE_COLORS, H2_COLORS } from './emblem';
import type { GamePayload, TickPayloadV2, TickWeaponV2 } from '$lib/types/scraper-v2';

// --- factories (only the read fields need realism) --------------------------

function rp(over: Partial<GamePayload['players'][number]>): GamePayload['players'][number] {
	return {
		index: 0,
		name: 'P',
		team: 0,
		armor_color: 0,
		score: 0,
		kills: 0,
		deaths: 0,
		assists: 0,
		ctf_score: 0,
		team_kills: 0,
		suicides: 0,
		kill_streak: 0,
		multikill: 0,
		shots_fired: 0,
		shots_hit: 0,
		is_local: null,
		local_index: null,
		machine_index: null,
		controller_index: null,
		...over
	};
}

function wpn(over: Partial<TickWeaponV2>): TickWeaponV2 {
	return {
		slot: 0,
		tag: '',
		object_id: 0,
		ammo_mag: null,
		ammo_pack: null,
		charge: null,
		heat: 0,
		reloading: false,
		...over
	};
}

function tp(over: Partial<TickPayloadV2['players'][number]>): TickPayloadV2['players'][number] {
	return {
		index: 0,
		alive: true,
		respawn_in_ticks: null,
		pos: { x: 0, y: 0, z: 0 },
		vel: { x: 0, y: 0, z: 0 },
		aim: { x: 0, y: 0, z: 0 },
		zoom_level: 0,
		crouch_scale: 0,
		health: 1,
		shields: 1,
		max_health: 75,
		max_shields: 75,
		has_camo: false,
		has_overshield: false,
		frags: 0,
		plasmas: 0,
		selected_weapon_slot: 0,
		biped_tag: '',
		actions: {
			crouching: false,
			jumping: false,
			firing: false,
			flashlight: false,
			throwing_grenade: false,
			meleeing: false,
			using: false
		},
		weapons: [],
		...over
	};
}

function game(over: Partial<GamePayload>): GamePayload {
	return {
		phase: 'live',
		started_at: '',
		last_read_at: '',
		engine_tick: 0,
		iterations: 0,
		config: null,
		team_scores: [],
		players: [],
		machines: [],
		network: null,
		...over
	};
}

function tick(players: TickPayloadV2['players']): TickPayloadV2 {
	return {
		players,
		power_items: [],
		ctf_flags: [],
		game_globals: null,
		locals: []
	};
}

// ============================================================================
// localViewport — mirrors internal/scraper/viewport.go
// ============================================================================

describe('localViewport', () => {
	it('1p is full screen', () => {
		expect(localViewport(1, 0)).toEqual({ x: 0, y: 0, w: 1, h: 1 });
	});

	it('2p is horizontal top/bottom halves (port 1 = top, port 2 = bottom)', () => {
		expect(localViewport(2, 0)).toEqual({ x: 0, y: 0, w: 1, h: 0.5 });
		expect(localViewport(2, 1)).toEqual({ x: 0, y: 0.5, w: 1, h: 0.5 });
	});

	it('3p uses TL / TR / BL quadrants (4th unused)', () => {
		expect(localViewport(3, 0)).toEqual({ x: 0, y: 0, w: 0.5, h: 0.5 });
		expect(localViewport(3, 1)).toEqual({ x: 0.5, y: 0, w: 0.5, h: 0.5 });
		expect(localViewport(3, 2)).toEqual({ x: 0, y: 0.5, w: 0.5, h: 0.5 });
	});

	it('4p is row-major quadrants', () => {
		expect(localViewport(4, 0)).toEqual({ x: 0, y: 0, w: 0.5, h: 0.5 });
		expect(localViewport(4, 1)).toEqual({ x: 0.5, y: 0, w: 0.5, h: 0.5 });
		expect(localViewport(4, 2)).toEqual({ x: 0, y: 0.5, w: 0.5, h: 0.5 });
		expect(localViewport(4, 3)).toEqual({ x: 0.5, y: 0.5, w: 0.5, h: 0.5 });
	});

	it('rejects out-of-range inputs', () => {
		expect(localViewport(0, 0)).toBeNull();
		expect(localViewport(5, 0)).toBeNull();
		expect(localViewport(2, -1)).toBeNull();
		expect(localViewport(3, 3)).toBeNull(); // idx >= count
	});
});

// ============================================================================
// anchorFor — outer corner of each region
// ============================================================================

describe('anchorFor', () => {
	const full: ViewportRect = { x: 0, y: 0, w: 1, h: 1 };
	const top: ViewportRect = { x: 0, y: 0, w: 1, h: 0.5 };
	const bottom: ViewportRect = { x: 0, y: 0.5, w: 1, h: 0.5 };
	const tl: ViewportRect = { x: 0, y: 0, w: 0.5, h: 0.5 };
	const tr: ViewportRect = { x: 0.5, y: 0, w: 0.5, h: 0.5 };
	const bl: ViewportRect = { x: 0, y: 0.5, w: 0.5, h: 0.5 };
	const br: ViewportRect = { x: 0.5, y: 0.5, w: 0.5, h: 0.5 };

	it('full screen anchors bottom-left', () => {
		expect(anchorFor(full)).toEqual({ v: 'bottom', h: 'left' });
	});
	it('2p halves anchor left, on their own edge', () => {
		expect(anchorFor(top)).toEqual({ v: 'top', h: 'left' });
		expect(anchorFor(bottom)).toEqual({ v: 'bottom', h: 'left' });
	});
	it('quadrants anchor to their outer corner', () => {
		expect(anchorFor(tl)).toEqual({ v: 'top', h: 'left' });
		expect(anchorFor(tr)).toEqual({ v: 'top', h: 'right' });
		expect(anchorFor(bl)).toEqual({ v: 'bottom', h: 'left' });
		expect(anchorFor(br)).toEqual({ v: 'bottom', h: 'right' });
	});
});

// ============================================================================
// playerColor — team vs armour theming
// ============================================================================

describe('playerColor', () => {
	it('team games theme by team colour', () => {
		expect(playerColor(0, 5, true)).toEqual({ hex: teamMeta(0).color, label: teamMeta(0).name });
		expect(playerColor(1, 5, true).hex).toBe(teamMeta(1).color);
	});

	it('FFA themes by CE armour colour by default', () => {
		// CE index 2 = Red.
		expect(playerColor(0, 2, false)).toEqual({ hex: CE_COLORS[2].hex, label: 'Red' });
		// CE index 3 = Blue.
		expect(playerColor(0, 3, false).hex).toBe(CE_COLORS[3].hex);
	});

	it('FFA wraps armour indices out of palette range', () => {
		expect(playerColor(0, CE_COLORS.length + 2, false).hex).toBe(CE_COLORS[2].hex);
		expect(playerColor(0, -1, false).hex).toBe(CE_COLORS[CE_COLORS.length - 1].hex);
	});

	it('accepts an injected palette (game-agnostic, e.g. H2)', () => {
		// CE[1] = Black, H2[1] = Steel — different, so the palette choice shows.
		expect(playerColor(0, 1, false).hex).toBe(CE_COLORS[1].hex);
		expect(playerColor(0, 1, false, H2_COLORS).hex).toBe(H2_COLORS[1].hex);
	});
});

// ============================================================================
// buildViewports
// ============================================================================

describe('buildViewports', () => {
	it('degrades to an empty VM with no game / no locals', () => {
		expect(buildViewports(null, null).count).toBe(0);
		expect(buildViewports(undefined, undefined).players).toEqual([]);
		const noLocals = game({ players: [rp({ index: 0, name: 'net', is_local: false })] });
		expect(buildViewports(noLocals, null).count).toBe(0);
	});

	it('includes only local players and computes their region', () => {
		const g = game({
			players: [
				rp({ index: 0, name: 'A', is_local: true, local_index: 0 }),
				rp({ index: 1, name: 'B', is_local: true, local_index: 1 }),
				rp({ index: 9, name: 'NET', is_local: false })
			]
		});
		const vm = buildViewports(g, null);
		expect(vm.count).toBe(2);
		expect(vm.players.map((p) => p.name)).toEqual(['A', 'B']);
		expect(vm.players[0].rect).toEqual({ x: 0, y: 0, w: 1, h: 0.5 }); // top
		expect(vm.players[1].rect).toEqual({ x: 0, y: 0.5, w: 1, h: 0.5 }); // bottom
		expect(vm.players[0].anchor).toEqual({ v: 'top', h: 'left' });
	});

	it('orders seats by local_index regardless of roster order', () => {
		const g = game({
			players: [
				rp({ index: 5, name: 'seat1', is_local: true, local_index: 1 }),
				rp({ index: 4, name: 'seat0', is_local: true, local_index: 0 })
			]
		});
		const vm = buildViewports(g, null);
		expect(vm.players.map((p) => p.localIndex)).toEqual([0, 1]);
		expect(vm.players.map((p) => p.name)).toEqual(['seat0', 'seat1']);
	});

	it('clamps the layout to 4 seats', () => {
		const g = game({
			players: Array.from({ length: 5 }, (_, i) =>
				rp({ index: i, name: `S${i}`, is_local: true, local_index: i })
			)
		});
		expect(buildViewports(g, null).count).toBe(4);
	});

	it('joins the tick for live vitals + weapon/ammo', () => {
		const g = game({
			config: { gametype: 'slayer', is_team_game: false, score_limit: 25, time_limit_ticks: 0 },
			players: [rp({ index: 3, name: 'Chief', is_local: true, local_index: 0, armor_color: 2 })]
		});
		const t = tick([
			tp({
				index: 3,
				alive: true,
				health: 0.5,
				shields: 0.25,
				has_overshield: true,
				selected_weapon_slot: 1,
				weapons: [
					wpn({ slot: 0, tag: 'weapons\\pistol\\pistol', ammo_mag: 12, ammo_pack: 48 }),
					wpn({ slot: 1, tag: 'weapons\\sniper rifle\\sniper rifle', ammo_mag: 4, ammo_pack: 24 })
				]
			})
		]);
		const vm = buildViewports(g, t);
		expect(vm.hasTick).toBe(true);
		const p = vm.players[0];
		expect(p.health).toBe(0.5);
		expect(p.shields).toBe(0.25);
		expect(p.hasOvershield).toBe(true);
		// selected_weapon_slot=1 → sniper
		expect(p.weapon).toBe('Sniper Rifle');
		expect(p.ammoMag).toBe(4);
		expect(p.ammoPack).toBe(24);
		// FFA → armour colour (CE index 2 = Red).
		expect(p.color).toBe(CE_COLORS[2].hex);
	});

	it('converts respawn ticks to whole seconds (÷30, ceil)', () => {
		const g = game({ players: [rp({ index: 0, is_local: true, local_index: 0 })] });
		const t = tick([tp({ index: 0, alive: false, respawn_in_ticks: 61 })]);
		const p = buildViewports(g, t).players[0];
		expect(p.alive).toBe(false);
		expect(p.respawnSeconds).toBe(3); // ceil(61/30)
	});

	it('flags hasScores only when a local has non-zero stats', () => {
		const zero = game({ players: [rp({ index: 0, is_local: true, local_index: 0, score: 0 })] });
		expect(buildViewports(zero, null).hasScores).toBe(false);
		const scored = game({ players: [rp({ index: 0, is_local: true, local_index: 0, score: 7 })] });
		expect(buildViewports(scored, null).hasScores).toBe(true);
	});

	it('themes by team colour in a team game', () => {
		const g = game({
			config: { gametype: 'ctf', is_team_game: true, score_limit: 3, time_limit_ticks: 0 },
			players: [
				rp({ index: 0, name: 'A', team: 1, is_local: true, local_index: 0, armor_color: 5 })
			]
		});
		const vm = buildViewports(g, null);
		expect(vm.isTeamGame).toBe(true);
		expect(vm.players[0].color).toBe(teamMeta(1).color);
	});

	it('team games: colour is affiliation only — the name stays neutral', () => {
		// Two teammates share the accent (team colour); their names are the same
		// neutral white, NOT armour-coloured — identity rides on avatar + tag.
		const g = game({
			config: { gametype: 'slayer', is_team_game: true, score_limit: 50, time_limit_ticks: 0 },
			players: [
				rp({ index: 0, name: 'A', team: 0, is_local: true, local_index: 0, armor_color: 2 }),
				rp({ index: 1, name: 'B', team: 0, is_local: true, local_index: 1, armor_color: 5 })
			]
		});
		const vm = buildViewports(g, null);
		expect(vm.players[0].color).toBe(vm.players[1].color); // shared affiliation
		expect(vm.players[0].nameColor).toBe('#f5f7fa');
		expect(vm.players[1].nameColor).toBe('#f5f7fa');
	});

	it('FFA: the armour colour is the identity — name wears it', () => {
		const g = game({
			players: [rp({ index: 0, name: 'A', is_local: true, local_index: 0, armor_color: 2 })]
		});
		const p = buildViewports(g, null).players[0];
		expect(p.nameColor).toBe(CE_COLORS[2].hex);
		expect(p.nameColor).toBe(p.color); // identity == accent in FFA
	});

	it('plumbs avatarFor through to each player; defaults to null', () => {
		const g = game({
			players: [
				rp({ index: 0, name: 'A', is_local: true, local_index: 0 }),
				rp({ index: 1, name: 'B', is_local: true, local_index: 1 })
			]
		});
		const withAvatars = buildViewports(g, null, {
			avatarFor: (name) => (name === 'A' ? `url:${name}` : null)
		});
		expect(withAvatars.players[0].avatar).toBe('url:A');
		expect(withAvatars.players[1].avatar).toBeNull(); // resolver miss → fallback
		expect(buildViewports(g, null).players[0].avatar).toBeNull(); // no resolver
	});

	it('has no tick vitals when no tick has arrived', () => {
		const g = game({ players: [rp({ index: 0, is_local: true, local_index: 0 })] });
		const vm = buildViewports(g, null);
		expect(vm.hasTick).toBe(false);
		expect(vm.players[0].health).toBe(0);
	});
});

// ============================================================================
// mock preview data
// ============================================================================

describe('mock screen data', () => {
	it('generates N local FFA seats with distinct armour colours', () => {
		const g = mockScreenGame(4);
		expect(g.players).toHaveLength(4);
		expect(g.config?.is_team_game).toBe(false);
		expect(g.players.every((p) => p.is_local === true)).toBe(true);
		expect(g.players.map((p) => p.local_index)).toEqual([0, 1, 2, 3]);
		const colors = new Set(g.players.map((p) => p.armor_color));
		expect(colors.size).toBe(4); // all distinct
	});

	it('clamps the seat count to 1..4', () => {
		expect(mockScreenGame(0).players).toHaveLength(1);
		expect(mockScreenGame(9).players).toHaveLength(4);
		expect(mockScreenTick(9).players).toHaveLength(4);
	});

	it('mock game + tick feed the builder into a full 4-seat VM', () => {
		const vm = buildViewports(mockScreenGame(4, 10), mockScreenTick(4, 10));
		expect(vm.count).toBe(4);
		expect(vm.hasTick).toBe(true);
		expect(vm.players.map((p) => p.rect)).toEqual([
			{ x: 0, y: 0, w: 0.5, h: 0.5 },
			{ x: 0.5, y: 0, w: 0.5, h: 0.5 },
			{ x: 0, y: 0.5, w: 0.5, h: 0.5 },
			{ x: 0.5, y: 0.5, w: 0.5, h: 0.5 }
		]);
		// seat 3 is the scripted dead/respawning seat.
		expect(vm.players[3].alive).toBe(false);
		// seat 2 carries the overshield.
		expect(vm.players[2].hasOvershield).toBe(true);
	});

	it('team mode stages 2v2 (4p) and 1v1 (2p) with shared team accents', () => {
		const g4 = mockScreenGame(4, 0, true);
		expect(g4.config?.is_team_game).toBe(true);
		expect(g4.players.map((p) => p.team)).toEqual([0, 0, 1, 1]);
		expect(g4.team_scores).toHaveLength(2);
		expect(mockScreenGame(2, 0, true).players.map((p) => p.team)).toEqual([0, 1]);

		const vm = buildViewports(g4, null);
		expect(vm.players[0].color).toBe(vm.players[1].color); // teammates share
		expect(vm.players[0].color).not.toBe(vm.players[2].color); // teams differ
		expect(vm.players.every((p) => p.nameColor === '#f5f7fa')).toBe(true);
	});

	it('mock avatars are self-contained data URIs, distinct per seat', () => {
		const uris = [0, 1, 2, 3].map((i) => mockAvatarDataURI(i));
		expect(new Set(uris).size).toBe(4);
		for (const u of uris) expect(u.startsWith('data:image/svg+xml,')).toBe(true);
		// mockAvatarFor resolves the mock roster names; unknown names miss.
		expect(mockAvatarFor('Stewball')).toBe(uris[0]);
		expect(mockAvatarFor('nobody')).toBeNull();
	});
});
