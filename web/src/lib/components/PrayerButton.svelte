<script lang="ts">
	import { app } from '#lib/app.svelte.js';
	import PrayerDialog from '#lib/components/PrayerDialog.svelte';
	import { pad } from '#lib/format.js';
	import { findPlace, nextPrayer } from '#lib/prayer.js';

	let open = $state(false);

	const place = $derived(findPlace(app.city));
	const next = $derived(nextPrayer(app.now, place));
	const nextIn = $derived.by(() => {
		const m = Math.round((next?.inHours ?? 0) * 60);
		return m >= 60 ? Math.floor(m / 60) + 'h ' + pad(m % 60) + 'm' : m + 'm';
	});
</script>

<button class="prayer" onclick={() => (open = true)} title="Monthly prayer timetable">
	<svg
		width="16"
		height="16"
		viewBox="0 0 24 24"
		fill="none"
		stroke="currentColor"
		stroke-width="1.6"
		stroke-linecap="round"
		stroke-linejoin="round"><path d="M20 14.5A8 8 0 0 1 9.5 4a8 8 0 1 0 10.5 10.5z"></path></svg
	>
	<span class="prayer-text">
		{#if next}
			<span class="prayer-name">{next.name} <span class="prayer-in">in {nextIn}</span></span>
			<span class="prayer-at">{next.at} · {place.name}</span>
		{:else}
			<span class="prayer-name">Prayer times</span>
			<span class="prayer-at">{place.name}</span>
		{/if}
	</span>
</button>

<PrayerDialog bind:open />

<style>
	.prayer {
		display: flex;
		align-items: center;
		gap: 10px;
		padding: 0 14px 0 12px;
		height: 44px;
		border-radius: 12px;
		border: 1px solid var(--line);
		background: var(--bg2);
		color: var(--fg);
		cursor: pointer;
		text-align: left;
	}

	.prayer:hover {
		border-color: var(--fg3);
	}

	.prayer svg {
		color: var(--accent);
		flex-shrink: 0;
	}

	.prayer-text {
		display: flex;
		flex-direction: column;
		line-height: 1.2;
	}

	.prayer-name {
		font-size: 13px;
		font-weight: 600;
	}

	.prayer-in {
		font-weight: 400;
		color: var(--fg2);
	}

	.prayer-at {
		font-size: 11px;
		color: var(--fg3);
		font-family: var(--mono);
	}
</style>
