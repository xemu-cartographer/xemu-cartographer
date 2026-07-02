<script lang="ts">
	import { onMount, onDestroy } from 'svelte';
	import { createOverlayFeed } from '$lib/stores/overlay-feed.svelte';
	import {
		buildViewports,
		mockAvatarFor,
		mockScreenGame,
		mockScreenTick
	} from '$lib/utils/overlay-viewports';
	import { apiBaseURL } from '$lib/utils/api-base';
	import type { PageData } from './$types';

	let { data }: { data: PageData } = $props();

	const feed = createOverlayFeed();
	let frame = $state(0);
	let mockTimer: ReturnType<typeof setInterval> | null = null;

	// Avatar sources: live resolves the gamertag against the PB-cached
	// render-on-change avatar (the /api/public/avatars route 302s to the file);
	// mock supplies self-contained data-URI marks. Either way the <img> below
	// is the single render path — a load error flips to the monogram fallback.
	const liveAvatarFor = (name: string) =>
		`${apiBaseURL()}/api/public/avatars/${encodeURIComponent(name)}`;

	// Per-player-index "avatar failed to load" flags (unknown tag / no profile /
	// server missing). Reset when the roster identity changes so a mid-match
	// join retries its fetch.
	let avatarFailed = $state<Record<number, boolean>>({});

	// Live path reads the WS feed; mock path drives a local frame counter so
	// vitals wobble and scores creep (the preview looks alive) with no socket.
	const game = $derived(data.mock ? mockScreenGame(data.players, frame, data.team) : feed.game);
	const tick = $derived(data.mock ? mockScreenTick(data.players, frame) : feed.tick);
	const vm = $derived(
		buildViewports(game, tick, { avatarFor: data.mock ? mockAvatarFor : liveAvatarFor })
	);

	// Clear the failure flags whenever the roster IDENTITY changes (not every
	// tick — the derived string only propagates on value change), so a new
	// player in a seat retries the avatar fetch.
	const rosterKey = $derived(vm.players.map((p) => `${p.index}:${p.name}`).join('|'));
	$effect(() => {
		void rosterKey;
		avatarFailed = {};
	});

	onMount(() => {
		if (data.mock) {
			mockTimer = setInterval(() => (frame += 1), 200);
			return;
		}
		feed.start({
			instance: data.instance,
			token: data.token,
			mock: false,
			// game = roster identity + local_index + best-effort scores;
			// tick = alive / health / shields / weapon + ammo.
			classes: ['game', 'tick']
		});
	});
	onDestroy(() => {
		if (mockTimer !== null) clearInterval(mockTimer);
		feed.stop();
	});

	function ammoLabel(mag: number | null, pack: number | null): string {
		if (mag == null && pack == null) return '';
		if (mag == null) return pack != null ? `${pack}` : '';
		if (pack == null) return `${mag}`;
		return `${mag} / ${pack}`;
	}
</script>

<svelte:head>
	<!-- OBS browser source: fully transparent canvas, no scrollbars. Neutralise
	     the theme's body background-image + ::before/::after decorations so they
	     never composite into the game capture. -->
	<style>
		html,
		body {
			background: transparent !important;
			background-image: none !important;
			overflow: hidden !important;
			margin: 0 !important;
		}
		body::before,
		body::after {
			display: none !important;
			content: none !important;
		}
	</style>
</svelte:head>

<!-- HARD 4:3 stage. `fill` (default) is edge-to-edge with NO outer margin so it
     maps 1:1 onto a 4:3 OBS browser source sat over the capture; `?fit=contain`
     letterboxes a locked 4:3 box for a non-4:3 source. -->
<div
	class="stage {data.fit}"
	class:debug={data.debug}
	style="--scale: {data.scale}; --safe-pct: {data.safe}%"
>
	{#if feed.missingToken}
		<div class="hint">
			No overlay token — mint one at <code>/overlays/manage/</code> or append
			<code>?mock=1</code>.
		</div>
	{:else}
		{#each vm.players as p (p.index)}
			<div
				class="region"
				style="left: {p.rect.x * 100}%; top: {p.rect.y * 100}%; width: {p.rect.w * 100}%; height: {p
					.rect.h * 100}%"
			>
				{#if data.debug}
					<span class="reticle"></span>
					<span class="rlabel">P{p.localIndex + 1} · {p.anchor.v}-{p.anchor.h}</span>
				{/if}

				<div
					class="plate a-{p.anchor.v} a-{p.anchor.h}"
					class:dead={vm.hasTick && !p.alive}
					style="--accent: {p.color}"
				>
					<div class="name-row">
						{#if p.avatar && !avatarFailed[p.index]}
							<!-- The PB-cached profile avatar (or a mock data URI). A failed
							     load (no profile / unknown tag) flips to the monogram. -->
							<img
								class="avatar"
								src={p.avatar}
								alt=""
								draggable="false"
								onerror={() => (avatarFailed[p.index] = true)}
							/>
						{:else}
							<span class="avatar mono" aria-hidden="true">
								{p.name.trim().slice(0, 1).toUpperCase() || '?'}
							</span>
						{/if}
						<span class="pname" style="color: {p.nameColor}">{p.name}</span>
						<span class="pips">
							{#if p.hasOvershield}<span class="pip os" title="Overshield">OS</span>{/if}
							{#if p.hasCamo}<span class="pip camo" title="Camo">C</span>{/if}
						</span>
						<span class="score" class:muted={!vm.hasScores}>{vm.hasScores ? p.score : '—'}</span>
					</div>

					{#if vm.hasTick}
						<div class="bars">
							<div class="bar">
								<span
									class="fill shield"
									class:over={p.hasOvershield}
									style="width: {p.shields * 100}%"
								></span>
							</div>
							<div class="bar">
								<span class="fill health" style="width: {p.health * 100}%"></span>
							</div>
						</div>

						{#if !p.alive}
							<div class="respawn">
								RESPAWN{p.respawnSeconds != null ? ` ${p.respawnSeconds}s` : ''}
							</div>
						{:else if p.weapon}
							<div class="wpn-row">
								<span class="wpn">{p.weapon}</span>
								{#if ammoLabel(p.ammoMag, p.ammoPack)}
									<span class="ammo">{ammoLabel(p.ammoMag, p.ammoPack)}</span>
								{/if}
								{#if p.frags > 0}<span class="nade" title="Frag grenades">▲{p.frags}</span>{/if}
							</div>
						{/if}
					{/if}
				</div>
			</div>
		{/each}

		{#if data.mock}<div class="mock-badge">MOCK · {vm.count}P</div>{/if}
	{/if}
</div>

<style>
	.stage {
		position: fixed;
		color: #fff;
		font-family: 'Rajdhani', 'Inter', system-ui, sans-serif;
		pointer-events: none;
		overflow: hidden;
	}
	/* Edge-to-edge over a 4:3 source — no margin, maps 1:1 onto the capture. */
	.stage.fill {
		inset: 0;
	}
	/* Locked 4:3 box centred in a non-4:3 source (opt-in). Margins are transparent. */
	.stage.contain {
		inset: 0;
		margin: auto;
		aspect-ratio: 4 / 3;
		max-width: 100vw;
		max-height: 100vh;
	}

	.hint {
		position: absolute;
		top: 1rem;
		left: 1rem;
		background: rgba(8, 10, 16, 0.78);
		border: 1px solid rgba(255, 255, 255, 0.12);
		padding: 0.55rem 1rem;
		border-radius: 0.5rem;
		font-size: 0.9rem;
		text-shadow: 0 1px 2px rgba(0, 0, 0, 0.9);
	}
	.hint code {
		font-family: 'JetBrains Mono', monospace;
		font-size: 0.82em;
		background: rgba(255, 255, 255, 0.1);
		padding: 0.05em 0.35em;
		border-radius: 0.25rem;
	}

	/* Each local player's slice of the 4:3 frame. A size container so the plate
	   inside scales with the region — quadrant plates auto-shrink vs a full 1p
	   plate — via cqmin units (1cqmin = 1% of the region's short side). */
	.region {
		position: absolute;
		container-type: size;
	}

	.plate {
		position: absolute;
		/* One knob drives the whole plate: text + padding are em, so the plate
		   scales with its region (font is cqmin — % of the region's short side)
		   and the ?scale= multiplier. clamp keeps quadrant text legible and caps
		   the full-screen size. */
		font-size: calc(clamp(0.72rem, 3cqmin, 2.2rem) * var(--scale, 1));
		display: flex;
		flex-direction: column;
		gap: 0.24em;
		min-width: 9em;
		max-width: 17em;
		padding: 0.34em 0.6em 0.42em;
		background: rgba(6, 8, 14, 0.62);
		border-left: 0.28em solid var(--accent);
		border-radius: 0.35em;
		backdrop-filter: blur(1.5px);
		box-shadow: 0 0.1em 0.5em rgba(0, 0, 0, 0.5);
		transition: opacity 0.25s;
	}
	.plate.dead {
		opacity: 0.5;
	}

	/* Corner anchoring — safe-zone inset as a % of the region (top/bottom of its
	   height, left/right of its width). Set as a ready-made percentage token so
	   there's no var-in-calc (which silently drops to top:auto in some engines). */
	.a-top {
		top: var(--safe-pct, 4%);
	}
	.a-bottom {
		bottom: var(--safe-pct, 4%);
	}
	.a-left {
		left: var(--safe-pct, 4%);
	}
	.a-right {
		right: var(--safe-pct, 4%);
	}

	.name-row {
		display: flex;
		/* center (not baseline): the row mixes the avatar box with text. */
		align-items: center;
		gap: 0.4em;
	}
	/* Compact identity avatar — the PB-cached profile render (emblem/monogram
	   SVG) or the generic-initial fallback. Sized in em so it scales with the
	   plate/region. */
	.avatar {
		width: 1.55em;
		height: 1.55em;
		flex-shrink: 0;
		border-radius: 0.22em;
		background: rgba(255, 255, 255, 0.08);
		box-shadow: 0 0 0 1px rgba(255, 255, 255, 0.18) inset;
		object-fit: cover;
	}
	.avatar.mono {
		display: grid;
		place-items: center;
		/* no font-size override — width/height are em-based, so changing the
		   font here would shrink the box relative to the <img> variant. */
		font-weight: 700;
		line-height: 1;
		color: #e6ebf2;
		background: rgba(255, 255, 255, 0.12);
	}
	.pname {
		font-weight: 700;
		font-size: 1.08em;
		letter-spacing: 0.01em;
		max-width: 10em;
		white-space: nowrap;
		overflow: hidden;
		text-overflow: ellipsis;
		/* colour is inline per player: armour hex in FFA (identity), neutral
		   white in team games (colour = affiliation only, on the accent bar). */
		text-shadow:
			0 0.06em 0.12em rgba(0, 0, 0, 0.95),
			0 0 0.4em rgba(0, 0, 0, 0.6);
	}
	.pips {
		display: inline-flex;
		gap: 0.18em;
	}
	.pip {
		font-size: 0.6em;
		font-weight: 700;
		line-height: 1;
		padding: 0.18em 0.3em;
		border-radius: 0.25em;
	}
	.pip.os {
		background: rgba(255, 214, 102, 0.9);
		color: #2a1c00;
	}
	.pip.camo {
		background: rgba(120, 200, 255, 0.75);
		color: #021018;
	}
	.score {
		margin-left: auto;
		font-size: 1.2em;
		font-weight: 700;
		font-variant-numeric: tabular-nums;
		line-height: 1;
		text-shadow: 0 0.06em 0.12em rgba(0, 0, 0, 0.95);
	}
	.score.muted {
		opacity: 0.4;
	}

	.bars {
		display: flex;
		flex-direction: column;
		gap: 0.14em;
	}
	.bar {
		height: 0.34em;
		background: rgba(255, 255, 255, 0.14);
		border-radius: 999px;
		overflow: hidden;
	}
	.fill {
		display: block;
		height: 100%;
		transition: width 0.12s linear;
	}
	.fill.shield {
		background: linear-gradient(90deg, #5cc8ff, #3a7bff);
	}
	.fill.shield.over {
		background: linear-gradient(90deg, #ffe27a, #ffb43a);
	}
	.fill.health {
		background: linear-gradient(90deg, #ff5470, #ff8a5c);
	}

	.wpn-row {
		display: flex;
		align-items: baseline;
		gap: 0.5em;
		font-size: 0.74em;
		opacity: 0.9;
		text-shadow: 0 0.06em 0.12em rgba(0, 0, 0, 0.95);
	}
	.wpn {
		text-transform: uppercase;
		letter-spacing: 0.05em;
		white-space: nowrap;
		overflow: hidden;
		text-overflow: ellipsis;
		max-width: 9em;
	}
	.ammo {
		margin-left: auto;
		font-variant-numeric: tabular-nums;
		font-weight: 700;
	}
	.nade {
		font-variant-numeric: tabular-nums;
		opacity: 0.85;
	}
	.respawn {
		font-size: 0.74em;
		font-weight: 700;
		letter-spacing: 0.08em;
		color: #ffd166;
		text-shadow: 0 0.06em 0.12em rgba(0, 0, 0, 0.95);
	}

	.mock-badge {
		position: absolute;
		top: 0.5rem;
		left: 50%;
		transform: translateX(-50%);
		font-size: 0.62rem;
		font-weight: 700;
		letter-spacing: 0.14em;
		background: rgba(224, 163, 46, 0.9);
		color: #1a1300;
		padding: 0.12rem 0.5rem;
		border-radius: 0.25rem;
	}

	/* Debug: outline each region + a centre "reticle" marker so the safe corners
	   are obvious when tuning ?safe= on a live rig. */
	.stage.debug .region {
		outline: 1px dashed rgba(255, 255, 255, 0.35);
		outline-offset: -1px;
	}
	.reticle {
		position: absolute;
		top: 50%;
		left: 50%;
		width: 1.4cqmin;
		height: 1.4cqmin;
		transform: translate(-50%, -50%);
		border: 1px solid rgba(255, 255, 255, 0.6);
		border-radius: 50%;
	}
	.rlabel {
		position: absolute;
		top: 0.4rem;
		left: 50%;
		transform: translateX(-50%);
		font-size: 0.62rem;
		letter-spacing: 0.08em;
		opacity: 0.7;
		text-shadow: 0 1px 2px rgba(0, 0, 0, 0.9);
	}
</style>
