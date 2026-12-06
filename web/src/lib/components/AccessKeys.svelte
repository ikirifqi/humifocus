<script lang="ts">
	import { onMount } from 'svelte';
	import { app, type AccessKey, type Result } from '#lib/app.svelte.js';

	let keys = $state<AccessKey[] | null>(null);
	let name = $state('');
	let busy = $state(false);
	let error = $state('');
	/** The key just made and its secret, shown this once. */
	let created = $state<{ name: string; secret: string } | null>(null);
	let copied = $state(false);
	/** The key awaiting confirmation to revoke. */
	let revoking = $state<string | null>(null);

	const endpoint = $derived(typeof location === 'undefined' ? '/mcp' : location.origin + '/mcp');

	function describe(result: Exclude<Result<unknown>, { kind: 'ok' }>) {
		if (result.kind === 'network') return 'Could not reach the server. Check your connection.';
		if (result.kind === 'http' && result.code === 'too_many_keys')
			return 'This account already has the most keys allowed. Revoke one first.';
		return 'Something went wrong. Please try again.';
	}

	async function load() {
		const result = await app.listKeys();
		if (result.kind === 'ok') keys = result.data.keys;
		else error = describe(result);
	}

	async function create(ev: SubmitEvent) {
		ev.preventDefault();
		const trimmed = name.trim();
		if (!trimmed || busy) return;
		busy = true;
		error = '';
		const result = await app.createKey(trimmed);
		busy = false;
		if (result.kind !== 'ok') {
			error = describe(result);
			return;
		}
		created = { name: result.data.key.name, secret: result.data.secret };
		copied = false;
		name = '';
		keys = [...(keys ?? []), result.data.key];
	}

	async function revoke(id: string) {
		busy = true;
		error = '';
		const result = await app.deleteKey(id);
		busy = false;
		revoking = null;
		if (result.kind === 'ok' || (result.kind === 'http' && result.status === 404)) {
			keys = (keys ?? []).filter((k) => k.id !== id);
		} else error = describe(result);
	}

	async function copy(text: string) {
		try {
			await navigator.clipboard.writeText(text);
			copied = true;
		} catch {
			copied = false;
		}
	}

	function formatDate(at: number) {
		return new Date(at).toLocaleDateString(undefined, {
			year: 'numeric',
			month: 'short',
			day: 'numeric'
		});
	}

	onMount(() => void load());
</script>

<section class="card">
	<div class="eyebrow">MCP access</div>
	<p class="note">
		Let an MCP client such as Claude or Codex read your projects and daily metrics, notes included.
		A key can only read this account; it cannot start, stop or change anything. Connect the client
		to <code>{endpoint}</code> with the key as a bearer token.
	</p>

	{#if created}
		<div class="secret" role="status">
			<span class="label">Key for {created.name}. Copy it now: it is not shown again.</span>
			<div class="secret-row">
				<code class="secret-value">{created.secret}</code>
				<button class="btn btn-ghost small" onclick={() => copy(created!.secret)}
					>{copied ? 'Copied' : 'Copy'}</button
				>
			</div>
			<button class="btn btn-ghost small done" onclick={() => (created = null)}>Done</button>
		</div>
	{/if}

	{#if keys?.length}
		<ul>
			{#each keys as k (k.id)}
				<li>
					<div class="key">
						<span class="key-name">{k.name}</span>
						<span class="key-meta"
							>Created {formatDate(k.createdAt)} · {k.lastUsedAt
								? 'last used ' + formatDate(k.lastUsedAt)
								: 'never used'}</span
						>
					</div>
					{#if revoking === k.id}
						<div class="choices">
							<button class="btn btn-ghost small" onclick={() => (revoking = null)}>Keep</button>
							<button
								class="btn small danger"
								disabled={busy || !app.online}
								onclick={() => revoke(k.id)}>Revoke</button
							>
						</div>
					{:else}
						<button
							class="btn btn-ghost small"
							disabled={busy || !app.online}
							onclick={() => (revoking = k.id)}
							aria-label="Revoke {k.name}">Revoke</button
						>
					{/if}
				</li>
			{/each}
		</ul>
	{:else if keys}
		<p class="note">No keys yet.</p>
	{/if}

	<form onsubmit={create}>
		<input
			class="field"
			bind:value={name}
			maxlength="100"
			placeholder="Name, such as Claude on my laptop"
			aria-label="Key name"
		/>
		<button class="btn btn-primary" disabled={busy || !app.online || !name.trim()}
			>Create key</button
		>
	</form>

	{#if error}
		<p class="error" role="alert">{error}</p>
	{/if}
</section>

<style>
	.card {
		display: flex;
		flex-direction: column;
		gap: 18px;
		padding: 20px;
		border-radius: 16px;
		border: 1px solid var(--line);
		background: var(--bg2);
	}

	.note,
	.error {
		margin: 0;
		font-size: 13px;
		color: var(--fg2);
		line-height: 1.5;
	}

	.error {
		color: var(--danger);
	}

	code {
		font-family: var(--mono);
		font-size: 12px;
		overflow-wrap: anywhere;
	}

	ul {
		margin: 0;
		padding: 0;
		list-style: none;
		display: flex;
		flex-direction: column;
		gap: 10px;
	}

	li {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 12px;
		flex-wrap: wrap;
	}

	.key {
		display: flex;
		flex-direction: column;
		gap: 2px;
		min-width: 0;
	}

	.key-name {
		font-size: 14px;
		font-weight: 500;
		overflow-wrap: anywhere;
	}

	.key-meta,
	.label {
		font-size: 12px;
		color: var(--fg2);
	}

	.secret {
		display: flex;
		flex-direction: column;
		gap: 8px;
		padding: 12px;
		border-radius: 12px;
		border: 1px solid var(--accent);
	}

	.secret-row {
		display: flex;
		align-items: center;
		gap: 8px;
	}

	.secret-value {
		flex: 1;
		min-width: 0;
		user-select: all;
	}

	.done {
		align-self: flex-end;
	}

	form {
		display: flex;
		gap: 10px;
		flex-wrap: wrap;
	}

	.field {
		flex: 1;
		min-width: 200px;
		padding: 10px 12px;
		font-size: 14px;
	}

	.choices {
		display: flex;
		gap: 6px;
	}

	.small {
		padding: 0 12px;
		min-height: 34px;
		height: 34px;
		font-size: 13px;
	}

	.danger {
		border: none;
		background: var(--danger);
		color: white;
		font-weight: 600;
	}
</style>
