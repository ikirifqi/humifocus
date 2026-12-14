export interface Note {
	at: number;
	text: string;
	/** The session's counted time when the note was written. */
	elapsedMs: number;
	/** Counted time from this note to the next, or to the session's end for the last one. */
	durationMs: number;
}

export interface Project {
	id: string;
	name: string;
	color: string;
	loggedMs: number;
}

export interface Session {
	id: string;
	start: number;
	end: number;
	totalMs: number;
	projectId: string;
	notes: Note[];
	live?: boolean;
}

/** The session currently being timed. */
export interface Timer {
	projectId: string;
	startedAt: number;
	/** When the timer last started counting, after a pick or a resume. */
	resumedAt: number;
	/** Time counted before `resumedAt`. */
	acc: number;
	paused: boolean;
	notes: Note[];
}

export interface ChecklistItem {
	id: string;
	text: string;
	done: boolean;
}

export interface Checklist {
	id: string;
	name: string;
	items: ChecklistItem[];
}

/** Today's checklists, for the server's date in the user's zone. */
export interface Plan {
	/** YYYY-MM-DD. */
	day: string;
	checklists: Checklist[];
}

export interface State {
	version: string;
	now: number;
	revision: number;
	user: { id: string; email: string; timezone: string };
	/** Present only when the server turned an optional feature on. */
	features?: { prayer: boolean };
	city?: string | null;
	timer: Timer | null;
	projects: Project[];
	sessions: Session[];
	plan: Plan;
}

/** The last registry check since the server started. */
export interface ReleaseCheck {
	current_version: string;
	latest_version: string;
	update_available: boolean;
	checked_at: number;
}

/** The running server's version and whether it can update itself. */
export interface Release {
	version: string;
	os: string;
	arch: string;
	enabled: boolean;
	updating: boolean;
	last_check: ReleaseCheck | null;
}

/** A credential an MCP client uses to read this account. The secret is only shown at creation. */
export interface AccessKey {
	id: string;
	name: string;
	createdAt: number;
	lastUsedAt: number | null;
}

export type Result<T = State> =
	| { kind: 'ok'; data: T }
	| { kind: 'stale'; state: State }
	| { kind: 'unauthorized'; code: string }
	| { kind: 'network' }
	| { kind: 'http'; status: number; code: string };

async function request<T>(path: string, method = 'GET', body?: object): Promise<Result<T>> {
	let response: Response;
	try {
		response = await fetch(`/api${path}`, {
			method,
			...(body && { headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) })
		});
	} catch {
		return { kind: 'network' };
	}

	const { status } = response;
	try {
		const data: unknown = status === 204 ? undefined : await response.json();
		if (response.ok) return { kind: 'ok', data: data as T };
		const error = data as { error?: string; state?: State } | null;
		const code = error?.error ?? 'invalid_response';
		if (status === 401) return { kind: 'unauthorized', code };
		if (status === 409 && code === 'stale_timer' && error?.state) {
			return { kind: 'stale', state: error.state };
		}
		return { kind: 'http', status, code };
	} catch (error) {
		if (status === 401) return { kind: 'unauthorized', code: 'unauthorized' };
		if (error instanceof TypeError) return { kind: 'network' };
		return { kind: 'http', status, code: 'invalid_response' };
	}
}

type Seen = number | null;
type ProjectFields = Pick<Project, 'name' | 'color'>;

export const login = (email: string, password: string) =>
	request<State>('/login', 'POST', { email, password });
export const logout = () => request<void>('/logout', 'POST');
export const getState = () => request<State>('/state');
export const events = () => new EventSource('/api/events');
export const putTimezone = (timezone: string) => request<State>('/timezone', 'PUT', { timezone });
export const timerStart = (projectId: string, seen: Seen) =>
	request<State>('/timer/start', 'POST', { projectId, seen });
export const timerPause = (paused: boolean, seen: Seen) =>
	request<State>('/timer/pause', 'POST', { paused, seen });
export const noteAdd = (text: string, seen: Seen) =>
	request<State>('/timer/notes/add', 'POST', { text, seen });
export const noteEdit = (at: number, text: string, seen: Seen) =>
	request<State>('/timer/notes/edit', 'POST', { at, text, seen });
export const noteRemove = (at: number, seen: Seen) =>
	request<State>('/timer/notes/remove', 'POST', { at, seen });
export const createProject = (project: ProjectFields) =>
	request<State>('/projects', 'POST', project);
export const updateProject = (id: string, project: ProjectFields) =>
	request<State>(`/projects/${encodeURIComponent(id)}`, 'PUT', project);
export const deleteProject = (id: string) =>
	request<State>(`/projects/${encodeURIComponent(id)}`, 'DELETE');
export const getSessions = (from: number, to: number) =>
	request<{ sessions: Session[] }>(`/sessions?from=${from}&to=${to}`);
export const createChecklist = (name: string) =>
	request<State>('/plan/checklists', 'POST', { name });
export const renameChecklist = (id: string, name: string) =>
	request<State>(`/plan/checklists/${encodeURIComponent(id)}`, 'PUT', { name });
export const deleteChecklist = (id: string) =>
	request<State>(`/plan/checklists/${encodeURIComponent(id)}`, 'DELETE');
export const addItem = (checklistId: string, text: string) =>
	request<State>(`/plan/checklists/${encodeURIComponent(checklistId)}/items`, 'POST', { text });
export const editItem = (id: string, text: string) =>
	request<State>(`/plan/items/${encodeURIComponent(id)}`, 'PUT', { text });
export const deleteItem = (id: string) =>
	request<State>(`/plan/items/${encodeURIComponent(id)}`, 'DELETE');
export const tickItem = (id: string, done: boolean, seen: Seen) =>
	request<State>(`/plan/items/${encodeURIComponent(id)}/tick`, 'POST', { done, seen });
export const putCity = (city: string) => request<State>('/city', 'PUT', { city });
export const getRelease = () => request<Release>('/release');
export const checkRelease = () => request<ReleaseCheck>('/release/check', 'POST');
export const updateRelease = () =>
	request<{ version: string; restarting: boolean }>('/release/update', 'POST');
export const listKeys = () => request<{ keys: AccessKey[] }>('/keys');
export const createKey = (name: string) =>
	request<{ key: AccessKey; secret: string }>('/keys', 'POST', { name });
export const deleteKey = (id: string) => request<void>(`/keys/${encodeURIComponent(id)}`, 'DELETE');
