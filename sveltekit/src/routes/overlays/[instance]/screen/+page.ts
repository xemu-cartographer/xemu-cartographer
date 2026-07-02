import type { PageLoad } from './$types';

// Split-screen SCREEN overlay — the transparent, 4:3 canvas that composites
// DIRECTLY over the Xbox game capture in OBS (as opposed to the scoreboard /
// status surfaces, which anchor chrome within a 16:9 spectator scene). Same
// dynamic-instance / overlay-token contract as the other overlays: the M10
// token in ?token= is the credential, validated by the WS handshake, so the
// page loads anonymously. Never prerendered (instance unknown at build).
export const prerender = false;

function parseScale(raw: string | null): number {
	const n = Number(raw);
	if (!Number.isFinite(n) || n <= 0) return 1;
	return Math.min(3, Math.max(0.5, n));
}

/** Mock split-screen seat count (1..4). Ignored on the live path (the real
 * local player count drives the layout). Defaults to 2 when absent — note
 * Number(null) is 0, not NaN, so the empty case must be checked explicitly. */
function parsePlayers(raw: string | null): number {
	if (raw == null || raw === '') return 2;
	const n = Number(raw);
	if (!Number.isFinite(n)) return 2;
	return Math.min(4, Math.max(1, Math.trunc(n)));
}

/** Safe-zone inset (% of each region, keeping plates clear of OBS crop/overscan
 * and the game's own HUD). Tunable per live rig — see the M29 doc. Defaults to
 * 4; the empty case must be checked explicitly since Number(null) === 0. */
function parseSafe(raw: string | null): number {
	if (raw == null || raw === '') return 4;
	const n = Number(raw);
	if (!Number.isFinite(n)) return 4;
	return Math.min(20, Math.max(0, n));
}

export const load: PageLoad = async ({ params, url, parent }) => {
	await parent();
	const mockParam = url.searchParams.get('mock');
	const fit = url.searchParams.get('fit') === 'contain' ? 'contain' : 'fill';
	return {
		instance: params.instance,
		token: url.searchParams.get('token') ?? '',
		mock: mockParam === '1' || mockParam === 'true',
		scale: parseScale(url.searchParams.get('scale')),
		players: parsePlayers(url.searchParams.get('players')),
		/** Mock-only: `mode=team` stages a team game (shared team colours,
		 * identity via avatar + gamertag) instead of the default FFA rumble. */
		team: url.searchParams.get('mode') === 'team',
		safe: parseSafe(url.searchParams.get('safe')),
		fit: fit as 'fill' | 'contain',
		debug: url.searchParams.get('debug') === '1'
	};
};
