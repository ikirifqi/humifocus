<script lang="ts">
	import { app } from '#lib/app.svelte.js';
	import { clickOutside } from '#lib/click-outside.js';

	let open = $state(false);
	let newList = $state('');
	/** The draft of a new item per checklist id. */
	let drafts = $state<Record<string, string>>({});
	let renaming = $state<{ id: string; name: string } | null>(null);
	let editing = $state<{ id: string; text: string } | null>(null);
	/** The checklist awaiting confirmation to remove. */
	let deleting = $state<string | null>(null);

	const checklists = $derived(app.plan?.checklists ?? []);
	const left = $derived(checklists.reduce((n, c) => n + c.items.filter((i) => !i.done).length, 0));
	const canWrite = $derived(app.online && !!app.user);

	function close() {
		open = false;
		renaming = null;
		editing = null;
		deleting = null;
	}

	function createList(ev: SubmitEvent) {
		ev.preventDefault();
		const name = newList.trim();
		if (!name || !canWrite) return;
		app.createChecklist(name);
		newList = '';
	}

	function addItem(ev: SubmitEvent, id: string) {
		ev.preventDefault();
		const text = (drafts[id] ?? '').trim();
		if (!text || !canWrite) return;
		app.addItem(id, text);
		drafts[id] = '';
	}

	function rename(ev: SubmitEvent) {
		ev.preventDefault();
		const name = renaming?.name.trim();
		if (renaming && name && canWrite) app.renameChecklist(renaming.id, name);
		renaming = null;
	}

	function edit(ev: SubmitEvent) {
		ev.preventDefault();
		const text = editing?.text.trim();
		if (editing && text && canWrite) app.editItem(editing.id, text);
		editing = null;
	}
</script>

<div class="anchor" {@attach clickOutside(close)}>
	<button
		class="btn btn-ghost"
		onclick={() => (open ? close() : (open = true))}
		aria-expanded={open}
	>
		Today's plan{#if left}<span class="count">{left}</span>{/if}
	</button>
	{#if open}
		<div class="popover panel">
			<div class="head">
				<span class="eyebrow">My Today's Plan</span>
				<span class="hint"
					>{app.timer
						? 'Ticking an item adds it as a note.'
						: 'Start the timer to turn ticked items into notes.'}</span
				>
			</div>
			{#each checklists as list (list.id)}
				<section>
					{#if renaming?.id === list.id}
						<form class="inline" onsubmit={rename}>
							<!-- the form opens on an explicit click, so focus belongs in its input -->
							<!-- svelte-ignore a11y_autofocus -->
							<input
								class="field"
								bind:value={renaming.name}
								autofocus
								maxlength="200"
								aria-label="Checklist name"
							/>
							<button type="button" class="btn btn-ghost small" onclick={() => (renaming = null)}
								>Cancel</button
							>
							<button type="submit" class="btn btn-primary small" disabled={!canWrite}>Save</button>
						</form>
					{:else if deleting === list.id}
						<div class="inline">
							<span class="ask">Remove “{list.name}”? Its notes stay.</span>
							<button class="btn btn-ghost small" onclick={() => (deleting = null)}>Keep</button>
							<button
								class="btn small danger"
								disabled={!canWrite}
								onclick={() => {
									app.deleteChecklist(list.id);
									deleting = null;
								}}>Remove</button
							>
						</div>
					{:else}
						<div class="title">
							<h3>{list.name}</h3>
							<button
								class="icon"
								onclick={() => (renaming = { id: list.id, name: list.name })}
								aria-label="Rename checklist: {list.name}"
							>
								<svg
									width="14"
									height="14"
									viewBox="0 0 24 24"
									fill="none"
									stroke="currentColor"
									stroke-width="1.6"
									stroke-linecap="round"
									stroke-linejoin="round"
									><path d="M4 20h4l10-10-4-4L4 16v4z"></path><path d="M12.5 7.5l4 4"></path></svg
								>
							</button>
							<button
								class="icon delete"
								onclick={() => (deleting = list.id)}
								aria-label="Remove checklist: {list.name}"
							>
								<svg
									width="14"
									height="14"
									viewBox="0 0 24 24"
									fill="none"
									stroke="currentColor"
									stroke-width="1.6"
									stroke-linecap="round"
									stroke-linejoin="round"
									><path d="M5 7h14M10 11v6M14 11v6M6 7l1 13h10l1-13M9 7V4h6v3"></path></svg
								>
							</button>
						</div>
					{/if}
					<ul>
						{#each list.items as item (item.id)}
							<li>
								{#if editing?.id === item.id}
									<form class="inline" onsubmit={edit}>
										<!-- the form opens on an explicit click, so focus belongs in its input -->
										<!-- svelte-ignore a11y_autofocus -->
										<input
											class="field"
											bind:value={editing.text}
											autofocus
											maxlength="140"
											aria-label="Item"
										/>
										<button
											type="button"
											class="btn btn-ghost small"
											onclick={() => (editing = null)}>Cancel</button
										>
										<button type="submit" class="btn btn-primary small" disabled={!canWrite}
											>Save</button
										>
									</form>
								{:else}
									<label class:done={item.done}>
										<input
											type="checkbox"
											checked={item.done}
											disabled={!app.canAct}
											onchange={(ev) => app.tickItem(item.id, ev.currentTarget.checked)}
										/>
										<span>{item.text}</span>
									</label>
									<button
										class="icon"
										onclick={() => (editing = { id: item.id, text: item.text })}
										aria-label="Edit item: {item.text}"
									>
										<svg
											width="14"
											height="14"
											viewBox="0 0 24 24"
											fill="none"
											stroke="currentColor"
											stroke-width="1.6"
											stroke-linecap="round"
											stroke-linejoin="round"
											><path d="M4 20h4l10-10-4-4L4 16v4z"></path><path d="M12.5 7.5l4 4"
											></path></svg
										>
									</button>
									<button
										class="icon delete"
										disabled={!canWrite}
										onclick={() => app.removeItem(item.id)}
										aria-label="Remove item: {item.text}"
									>
										<svg
											width="14"
											height="14"
											viewBox="0 0 24 24"
											fill="none"
											stroke="currentColor"
											stroke-width="1.8"
											stroke-linecap="round"><path d="M6 6l12 12M18 6L6 18"></path></svg
										>
									</button>
								{/if}
							</li>
						{/each}
					</ul>
					<form class="inline" onsubmit={(ev) => addItem(ev, list.id)}>
						<input
							class="field"
							bind:value={() => drafts[list.id] ?? '', (v) => (drafts[list.id] = v)}
							placeholder="Add an item"
							maxlength="140"
							aria-label="New item for {list.name}"
						/>
						<button type="submit" class="btn btn-ghost small" disabled={!canWrite}>Add</button>
					</form>
				</section>
			{/each}
			<form class="inline new" onsubmit={createList}>
				<input
					class="field"
					bind:value={newList}
					placeholder={checklists.length ? 'Another checklist' : 'Name a checklist for today'}
					maxlength="200"
					aria-label="New checklist name"
				/>
				<button type="submit" class="btn btn-primary small" disabled={!canWrite}>Create</button>
			</form>
		</div>
	{/if}
</div>

<style>
	.anchor {
		position: relative;
	}

	.anchor > .btn {
		padding: 13px 22px;
		min-height: 48px;
		font-size: 15px;
	}

	.count {
		font-family: var(--mono);
		font-size: 12px;
		color: var(--fg2);
		background: var(--accent2);
		border-radius: 999px;
		padding: 2px 8px;
	}

	.panel {
		position: absolute;
		bottom: calc(100% + 10px);
		left: 50%;
		transform: translateX(-50%);
		width: min(380px, calc(100vw - 32px));
		max-height: min(460px, 70dvh);
		overflow-y: auto;
		padding: 14px 16px;
		border-radius: 14px;
		display: flex;
		flex-direction: column;
		gap: 14px;
		z-index: 5;
		text-align: left;
	}

	.head {
		display: flex;
		flex-direction: column;
		gap: 2px;
	}

	.hint {
		font-size: 12px;
		color: var(--fg3);
	}

	section {
		display: flex;
		flex-direction: column;
		gap: 6px;
		padding-top: 10px;
		border-top: 1px solid var(--line);
	}

	.title {
		display: flex;
		align-items: center;
		gap: 2px;
	}

	h3 {
		flex: 1;
		min-width: 0;
		margin: 0;
		font-size: 14px;
		font-weight: 600;
		overflow-wrap: anywhere;
	}

	ul {
		margin: 0;
		padding: 0;
		list-style: none;
		display: flex;
		flex-direction: column;
		gap: 2px;
	}

	li {
		display: flex;
		align-items: center;
		gap: 2px;
	}

	label {
		flex: 1;
		min-width: 0;
		display: flex;
		align-items: flex-start;
		gap: 10px;
		padding: 6px 0;
		font-size: 14px;
		line-height: 1.4;
		cursor: pointer;
	}

	label span {
		overflow-wrap: anywhere;
	}

	label input {
		margin: 3px 0 0;
		width: 16px;
		height: 16px;
		flex-shrink: 0;
		accent-color: var(--fg2);
	}

	label.done span {
		color: var(--fg3);
		text-decoration: line-through;
	}

	.icon {
		width: 30px;
		height: 30px;
		flex-shrink: 0;
		border-radius: 8px;
		border: 1px solid transparent;
		background: transparent;
		color: var(--fg3);
		display: flex;
		align-items: center;
		justify-content: center;
		cursor: pointer;
	}

	.icon:hover:not(:disabled) {
		color: var(--fg);
		border-color: var(--line);
	}

	.icon.delete:hover:not(:disabled) {
		color: var(--danger);
	}

	.inline {
		display: flex;
		align-items: center;
		gap: 6px;
	}

	.inline .field {
		flex: 1;
		min-width: 0;
		padding: 8px 10px;
		font-size: 14px;
	}

	.new {
		padding-top: 10px;
		border-top: 1px solid var(--line);
	}

	.ask {
		flex: 1;
		font-size: 12px;
		color: var(--fg2);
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

	.danger:hover {
		opacity: 0.88;
	}
</style>
