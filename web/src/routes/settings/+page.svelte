<script lang="ts">
	import { onMount } from 'svelte';
	import { resolve } from '$app/paths';
	import { app, type Release, type ReleaseCheck, type Result } from '#lib/app.svelte.js';
	import AccessKeys from '#lib/components/AccessKeys.svelte';

	let release = $state<Release | null>(null);
	let check = $state<ReleaseCheck | null>(null);
	let error = $state('');
	let busy = $state<'' | 'loading' | 'checking' | 'updating' | 'restarting'>('loading');
	let message = $state('');

	const ERRORS: Record<string, string> = {
		updates_disabled: 'Updating from the app is disabled on this server.',
		release_unavailable: 'Could not reach the release registry. Try again later.',
		update_in_progress: 'An update is already being installed.',
		up_to_date: 'HumiFocus is already up to date.',
		update_failed: 'The update could not be installed. The current version keeps running.'
	};

	function describe(result: Exclude<Result<unknown>, { kind: 'ok' }>) {
		if (result.kind === 'network') return 'Could not reach the server. Check your connection.';
		if (result.kind === 'http')
			return ERRORS[result.code] ?? 'Something went wrong. Please try again.';
		return 'Something went wrong. Please try again.';
	}

	async function load() {
		const result = await app.getRelease();
		if (result.kind === 'ok') {
			release = result.data;
			check = result.data.last_check;
		} else error = describe(result);
		busy = '';
	}

	async function checkForUpdates() {
		busy = 'checking';
		error = '';
		message = '';
		const result = await app.checkRelease();
		if (result.kind === 'ok') {
			check = result.data;
			if (!result.data.update_available) message = 'HumiFocus is up to date.';
		} else error = describe(result);
		busy = '';
	}

	async function update() {
		if (!check?.update_available) return;
		busy = 'updating';
		error = '';
		message = '';
		const result = await app.updateRelease();
		if (result.kind !== 'ok') {
			error = describe(result);
			busy = '';
			return;
		}
		const { version } = result.data;
		busy = 'restarting';
		message = `Restarting on ${version}…`;
		const restarted = await app.waitForRestart(version);
		if (restarted) {
			release = restarted;
			check = null;
			message = `Updated to ${version}.`;
		} else {
			error = `The server did not come back on ${version}. Check that it is running.`;
			message = '';
		}
		busy = '';
	}

	function formatChecked(at: number) {
		return new Date(at).toLocaleString(undefined, {
			month: 'short',
			day: 'numeric',
			hour: '2-digit',
			minute: '2-digit'
		});
	}

	onMount(() => void load());
</script>

<div class="screen">
	<header>
		<a class="icon-btn" href={resolve('/')} aria-label="Back">
			<svg
				width="18"
				height="18"
				viewBox="0 0 24 24"
				fill="none"
				stroke="currentColor"
				stroke-width="1.6"
				stroke-linecap="round"
				stroke-linejoin="round"><path d="M15 5l-7 7 7 7"></path></svg
			>
		</a>
		<h1>Settings</h1>
	</header>

	<section class="card">
		<div class="eyebrow">Version</div>
		{#if release}
			<div class="facts">
				<div class="fact">
					<span class="label">Running</span>
					<span class="value">{release.version}</span>
				</div>
				<div class="fact">
					<span class="label">Platform</span>
					<span class="value">{release.os}/{release.arch}</span>
				</div>
				{#if release.enabled}
					<div class="fact">
						<span class="label">Last check</span>
						<span class="value">
							{#if check}
								{formatChecked(check.checked_at)} · latest {check.latest_version}
							{:else}
								Not checked yet
							{/if}
						</span>
					</div>
				{/if}
			</div>

			{#if release.enabled}
				<div class="actions">
					<button
						class="btn btn-ghost"
						disabled={busy !== '' || !app.online}
						onclick={checkForUpdates}
					>
						{busy === 'checking' ? 'Checking…' : 'Check for updates'}
					</button>
					{#if check?.update_available && busy !== 'restarting'}
						<button class="btn btn-primary" disabled={busy !== '' || !app.online} onclick={update}>
							{busy === 'updating' ? 'Installing…' : `Update to ${check.latest_version}`}
						</button>
					{/if}
				</div>
			{:else}
				<p class="note">
					Updating from the app is disabled because <code>HUMIFOCUS_DEVREPO_READ_KEY</code> is not set
					on the server.
				</p>
			{/if}
		{:else if busy === 'loading'}
			<p class="note">Loading…</p>
		{/if}

		{#if message}
			<p class="status" role="status">{message}</p>
		{/if}
		{#if error}
			<p class="error" role="alert">{error}</p>
		{/if}
	</section>

	<AccessKeys />
</div>

<style>
	.screen {
		min-height: 100dvh;
		padding: clamp(16px, 3vw, 32px);
		display: flex;
		flex-direction: column;
		gap: 32px;
		max-width: 720px;
		margin: 0 auto;
	}

	header {
		display: flex;
		align-items: center;
		gap: 14px;
	}

	h1 {
		margin: 0;
		font-size: 22px;
		font-weight: 500;
		letter-spacing: -0.01em;
	}

	.card {
		display: flex;
		flex-direction: column;
		gap: 18px;
		padding: 20px;
		border-radius: 16px;
		border: 1px solid var(--line);
		background: var(--bg2);
	}

	.facts {
		display: flex;
		flex-direction: column;
		gap: 10px;
	}

	.fact {
		display: flex;
		justify-content: space-between;
		gap: 16px;
		flex-wrap: wrap;
	}

	.label {
		font-size: 13px;
		color: var(--fg2);
	}

	.value {
		font-family: var(--mono);
		font-size: 13px;
	}

	.actions {
		display: flex;
		gap: 10px;
		flex-wrap: wrap;
	}

	.note,
	.status,
	.error {
		margin: 0;
		font-size: 13px;
		color: var(--fg2);
	}

	.error {
		color: var(--danger);
	}

	code {
		font-family: var(--mono);
		font-size: 12px;
	}
</style>
