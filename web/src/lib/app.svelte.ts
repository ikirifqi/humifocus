import { browser } from '$app/env';
import { MediaQuery } from 'svelte/reactivity';
import * as api from '#lib/api.js';
import type { Note, Plan, Project, Release, Result, Session, State, Timer } from '#lib/api.js';
import { startOfDay } from '#lib/format.js';

export type {
	AccessKey,
	Checklist,
	ChecklistItem,
	Note,
	Plan,
	Project,
	Release,
	ReleaseCheck,
	Result,
	Session
} from '#lib/api.js';

export const PALETTE = [
	'#4f7fd9',
	'#3fa66f',
	'#e0784a',
	'#c45fb0',
	'#3aa6a6',
	'#d9a93a',
	'#8a6ad6',
	'#7a8a99'
];

type Theme = 'system' | 'light' | 'dark';
type User = Pick<State['user'], 'id' | 'email'>;
type CachedState = { userId: string; savedAt: number; state: State };

/** The theme is a per-device preference, kept locally so it applies before sign-in. */
const THEME_KEY = 'humifocus:theme';
const STATE_KEY = 'humifocus:state';
const DELETED: Project = { id: '', name: 'Deleted project', color: '#999', loggedMs: 0 };

/** Sum of logged time per project id. */
export function totalsByProject(sessions: Session[]) {
	const totals: Record<string, number> = {};
	for (const s of sessions) totals[s.projectId] = (totals[s.projectId] ?? 0) + s.totalMs;
	return totals;
}

/**
 * The notes of a session that has counted `total` so far, each with the counted time it accounts
 * for: up to the next note, and up to `total` for the last; the first one from the session's
 * start. Mirrors `timer.Durations` on the server, so the running timer's last note can grow
 * between server answers.
 */
export function withDurations(notes: Note[], total: number): Note[] {
	return notes.map((n, i) => ({
		...n,
		durationMs: Math.max(
			0,
			(notes[i + 1]?.elapsedMs ?? Math.max(total, n.elapsedMs)) - (i === 0 ? 0 : n.elapsedMs)
		)
	}));
}

function loadTheme(): Theme {
	const saved = browser ? localStorage.getItem(THEME_KEY) : null;
	return saved === 'light' || saved === 'dark' ? saved : 'system';
}

const fail = (err: unknown) => console.error('HumiFocus sync failed:', err);

const sleep = (ms: number) => new Promise((done) => setTimeout(done, ms));

/** How long to wait for the server to come back on a new binary. */
const RESTART_WAIT_MS = 120000;

class App {
	/** The signed-in user, or `null` when signed out. */
	user = $state.raw<User | null>(null);
	/** False until a cached state is restored or the initial request settles. */
	ready = $state(false);
	theme = $state<Theme>(loadTheme());
	// The lists and timer mirror server snapshots: they are replaced, never mutated in place.
	projects = $state.raw<Project[]>([]);
	sessions = $state.raw<Session[]>([]);
	timer = $state.raw<Timer | null>(null);
	features = $state.raw<NonNullable<State['features']>>({ prayer: false });
	/** Today's checklists; ticking an item during a session also notes it. */
	plan = $state.raw<Plan | null>(null);
	/** Project chosen while no timer runs, kept on this device until `start`. */
	selected = $state<string | null>(null);
	/** Prayer city; `null` uses the default. */
	city = $state<string | null>(null);
	/** Ticks every 250ms while the timer runs, and every 15s otherwise. */
	now = $state(Date.now());
	#connected = $state(browser ? navigator.onLine : true);
	#networkFailed = $state(false);
	online = $derived(this.#connected && !this.#networkFailed);
	/** True from a timer action until the server takes it, so the next one waits its turn. */
	busy = $state(false);

	#offset = 0;
	#revision = -1;
	#auth = 0;
	#timezoneReported = false;
	#stream: EventSource | null = null;
	#systemDark = new MediaQuery('(prefers-color-scheme: dark)');
	dark = $derived(this.theme === 'system' ? this.#systemDark.current : this.theme === 'dark');

	/** The timed project, or else the one chosen to start. */
	current = $derived.by(() => {
		const id = this.timer?.projectId ?? this.selected;
		return id ? this.projectOf(id) : null;
	});

	elapsed = $derived(
		this.timer
			? this.timer.acc + (this.timer.paused ? 0 : Math.max(0, this.now - this.timer.resumedAt))
			: 0
	);

	/** The running timer's notes, the last one counting up with the timer. */
	timerNotes = $derived(this.timer ? withDurations(this.timer.notes, this.elapsed) : []);

	/** Finished sessions plus the running one, if any. */
	allSessions: Session[] = $derived.by(() => {
		if (!this.timer) return this.sessions;
		return [
			...this.sessions,
			{
				id: 'live',
				start: this.timer.startedAt,
				end: this.now,
				totalMs: this.elapsed,
				projectId: this.timer.projectId,
				notes: this.timerNotes,
				live: true
			}
		];
	});

	connect() {
		try {
			const cached = JSON.parse(localStorage.getItem(STATE_KEY) ?? 'null') as CachedState | null;
			if (cached && cached.state?.user?.id === cached.userId) {
				const { state, savedAt } = cached;
				this.#apply({ ...state, now: state.now + (Date.now() - savedAt) });
				this.#revision = -1;
			}
		} catch {
			localStorage.removeItem(STATE_KEY);
		}
		void this.#refresh();

		document.addEventListener('visibilitychange', () => {
			if (document.hidden) this.#closeStream();
			else void this.#refresh();
		});
		addEventListener('online', () => {
			this.#connected = true;
			void this.#refresh();
		});
		addEventListener('offline', () => {
			this.#connected = false;
			this.#closeStream();
		});
		setInterval(() => {
			const t = Date.now() + this.#offset;
			if ((this.timer && !this.timer.paused) || t - this.now >= 15000) {
				// A new day has a new plan, which no change event announces.
				const newDay = startOfDay(t) !== startOfDay(this.now);
				this.now = t;
				if (newDay && this.user && this.online) void this.#refresh(false);
			}
		}, 250);
	}

	#apply(state: State) {
		const sameUser = this.user?.id === state.user.id;
		// A slow refresh must not replace a newer mutation response.
		if (sameUser && state.revision < this.#revision) return;
		const previous = sameUser ? this.timer : null;
		const { id, email } = state.user;
		this.user = { id, email };
		this.features = state.features ?? { prayer: false };
		this.city = state.city ?? null;
		this.timer = state.timer;
		this.projects = state.projects;
		this.sessions = state.sessions;
		this.plan = state.plan ?? null;
		this.#revision = state.revision;
		const savedAt = Date.now();
		this.#offset = state.now - savedAt;
		this.now = state.now;
		localStorage.setItem(STATE_KEY, JSON.stringify({ userId: id, savedAt, state }));

		// A timer started on any device replaces the choice waiting for `start`.
		// Drop the choice waiting for `start` if its project was deleted, on any device.
		if (this.timer || !sameUser || !this.projects.some((p) => p.id === this.selected)) {
			this.selected = null;
		}
		if (
			!this.timer &&
			!this.selected &&
			previous &&
			this.projects.some((p) => p.id === previous.projectId)
		) {
			this.selected = previous.projectId;
		}
		this.ready = true;
	}

	#clear() {
		this.#auth++;
		this.#closeStream();
		localStorage.removeItem(STATE_KEY);
		this.user = null;
		this.features = { prayer: false };
		this.city = null;
		this.timer = null;
		this.projects = [];
		this.sessions = [];
		this.plan = null;
		this.selected = null;
		this.#revision = -1;
		this.#offset = 0;
		this.now = Date.now();
		this.ready = true;
	}

	async #accept(call: Promise<Result>, reportTimezone = false) {
		const auth = this.#auth;
		const result = await call;
		if (auth !== this.#auth) return result;
		this.#networkFailed = result.kind === 'network';
		if (result.kind === 'ok') {
			this.#apply(result.data);
			if (reportTimezone && !this.#timezoneReported) {
				const timezone = Intl.DateTimeFormat().resolvedOptions().timeZone;
				if (timezone !== result.data.user.timezone) {
					this.#timezoneReported = true;
					void this.#accept(api.putTimezone(timezone));
				}
			}
		} else if (result.kind === 'stale') this.#apply(result.state);
		else if (result.kind === 'unauthorized') this.#clear();
		else if (result.kind === 'http') fail(result);
		return result;
	}

	async #refresh(openStream = true) {
		const result = await this.#accept(api.getState(), true);
		this.ready = true;
		if (openStream && result.kind === 'ok') this.#openStream();
	}

	#openStream() {
		if (this.#stream || !this.user || document.hidden || !this.online) return;
		const stream = api.events();
		this.#stream = stream;
		stream.addEventListener('change', () => {
			if (this.#stream === stream) void this.#refresh();
		});
		stream.onerror = () => {
			if (this.#stream !== stream) return;
			if (stream.readyState === EventSource.CLOSED) this.#closeStream();
			void this.#refresh(false);
		};
	}

	#closeStream() {
		this.#stream?.close();
		this.#stream = null;
	}

	projectOf(id: string) {
		return this.projects.find((p) => p.id === id) ?? DELETED;
	}

	async signIn(email: string, password: string) {
		const result = await this.#accept(api.login(email, password), true);
		if (result.kind === 'ok') this.#openStream();
		return result;
	}

	async signOut() {
		this.#closeStream();
		const result = await api.logout();
		this.#networkFailed = result.kind === 'network';
		if (result.kind === 'ok' || result.kind === 'unauthorized') this.#clear();
		else {
			this.#openStream();
			fail(result);
		}
	}

	/** A settings call's answer; a 401 signs the device out like any other. */
	async #settings<T>(call: Promise<Result<T>>) {
		const auth = this.#auth;
		const result = await call;
		if (auth === this.#auth && result.kind === 'unauthorized') this.#clear();
		return result;
	}

	/** The server's version, platform and last update check. */
	getRelease() {
		return this.#settings(api.getRelease());
	}

	/** Ask the server to check the registry for a newer release. */
	checkRelease() {
		return this.#settings(api.checkRelease());
	}

	/** Ask the server to install the newer release; it restarts once the answer is sent. */
	updateRelease() {
		return this.#settings(api.updateRelease());
	}

	/**
	 * Wait for the server to answer on `version` after it restarted, then fetch the state, which
	 * reopens the event stream, and look for the new release's service worker, which reloads the
	 * page onto the new app. Resolves to the release, or `null` if the server did not come back.
	 */
	async waitForRestart(version: string): Promise<Release | null> {
		const deadline = Date.now() + RESTART_WAIT_MS;
		while (Date.now() < deadline) {
			await sleep(1000);
			const result = await this.#settings(api.getRelease());
			if (result.kind === 'unauthorized') return null;
			if (result.kind !== 'ok' || result.data.version !== version) continue;
			this.#closeStream();
			await this.#refresh();
			try {
				await (await navigator.serviceWorker?.getRegistration())?.update();
			} catch {
				// The layout looks for the new worker again the next time the app comes to the front.
			}
			return result.data;
		}
		return null;
	}

	/** The access keys MCP clients use to read this account. */
	listKeys() {
		return this.#settings(api.listKeys());
	}

	/** Make a key; the answer carries its secret, which is never shown again. */
	createKey(name: string) {
		return this.#settings(api.createKey(name));
	}

	/** Revoke a key; clients using it are refused from then on. */
	deleteKey(id: string) {
		return this.#settings(api.deleteKey(id));
	}

	toggleTheme() {
		this.theme = this.dark ? 'light' : 'dark';
	}

	setCity(city: string) {
		if (this.online && this.features.prayer && this.user) void this.#accept(api.putCity(city));
	}

	/** Whether the timer can be changed now: online, and no earlier change still on its way. */
	get canAct() {
		return this.online && !this.busy;
	}

	/** The server only changes the timer shown (`seen`, by its start); otherwise the screen catches up. */
	async #act(seen: Timer | null, call: (seen: number | null) => Promise<Result>) {
		if (!this.canAct || !this.user) return;
		this.busy = true;
		try {
			await this.#accept(call(seen?.startedAt ?? null));
		} finally {
			this.busy = false;
		}
	}

	/** Switch the running timer to a project. With no timer, only choose it for `start`. */
	pick(projectId: string) {
		if (!this.timer) this.selected = projectId;
		else if (this.timer.projectId !== projectId) this.#run(this.timer, projectId);
	}

	/** Start the timer on the chosen project. */
	start() {
		if (this.timer || !this.selected) return;
		this.#run(null, this.selected);
	}

	/** Time a project from now, closing the previous session. */
	#run(seen: Timer | null, projectId: string) {
		void this.#act(seen, (at) => api.timerStart(projectId, at));
	}

	togglePause() {
		if (!this.timer) return;
		const pause = !this.timer.paused;
		void this.#act(this.timer, (at) => api.timerPause(pause, at));
	}

	addNote(text: string) {
		if (this.timer) void this.#act(this.timer, (at) => api.noteAdd(text, at));
	}

	/** Reword a note on the running timer, keeping when it was written and its place. */
	editNote(at: number, text: string) {
		if (this.timer) void this.#act(this.timer, (seen) => api.noteEdit(at, text, seen));
	}

	removeNote(note: Note) {
		if (this.timer) void this.#act(this.timer, (seen) => api.noteRemove(note.at, seen));
	}

	/** A plan change; it needs the server but not the timer. */
	#plan(call: () => Promise<Result>) {
		if (this.online && this.user) void this.#accept(call());
	}

	createChecklist(name: string) {
		this.#plan(() => api.createChecklist(name));
	}

	renameChecklist(id: string, name: string) {
		this.#plan(() => api.renameChecklist(id, name));
	}

	/** Remove a checklist and its items; notes they made stay. */
	deleteChecklist(id: string) {
		this.#plan(() => api.deleteChecklist(id));
	}

	addItem(checklistId: string, text: string) {
		this.#plan(() => api.addItem(checklistId, text));
	}

	editItem(id: string, text: string) {
		this.#plan(() => api.editItem(id, text));
	}

	removeItem(id: string) {
		this.#plan(() => api.deleteItem(id));
	}

	/**
	 * Tick or untick an item. The first tick during a session notes the item's text on the timer
	 * this device shows; with no timer it only ticks. Unticking never removes the note.
	 */
	tickItem(id: string, done: boolean) {
		void this.#act(this.timer, (seen) => api.tickItem(id, done, seen));
	}

	saveProject({ id, name, color }: { id: string | null; name: string; color: string }) {
		if (!this.online || !this.user) return;
		const project = { name, color };
		void this.#accept(id === null ? api.createProject(project) : api.updateProject(id, project));
	}

	/**
	 * Remove a project. Its logged sessions stay in the history, and a running timer on it stops
	 * and joins them. The server's timer decides, whichever timer this device shows, so a timer
	 * started on the project from another device is stopped too.
	 */
	deleteProject(id: string) {
		if (this.canAct && this.user) void this.#accept(api.deleteProject(id));
	}
}

export const app = new App();

if (browser) {
	app.connect();

	$effect.root(() => {
		$effect(() => {
			localStorage.setItem(THEME_KEY, app.theme);
		});
	});
}
