# web/src/lib

App state, the API client, domain logic, and UI components. Imported as `#lib/<file>.js` (the `imports` map in `web/package.json`). `format.ts` stays free of Svelte and of the API, so it remains plain domain code.

## Files

| File               | Role                                                                                     |
| ------------------ | ---------------------------------------------------------------------------------------- |
| `app.svelte.ts`    | The `app` singleton: mirrored server state, live sync, offline cache, timer actions      |
| `api.ts`           | The only `fetch` caller; the `State` types; every route as a function returning `Result` |
| `format.ts`        | Duration and clock formatting, `startOfDay` / `endOfDay`                                 |
| `click-outside.ts` | `{@attach clickOutside(fn)}` closes popovers on outside press or Escape                  |
| `components/`      | Popovers and dialogs used by the home page, plus the `SignIn` screen                     |

## The app singleton

- One `App` instance, created at module load. In the browser the same module calls `connect()`, which restores the offline cache, fetches the state, opens the event stream, starts the 250 ms clock (`app.now`) and hooks `visibilitychange`, `online` and `offline`. Do not create another instance or move these into components.
- The server owns the data. `projects`, `sessions`, `timer` and `features` are `$state.raw` and replaced whole from every State the server answers with, a 409 `stale_timer` included. Never mutate them; call an action, which calls the API and applies the State it returns.
- `#apply` ignores a State for the same user whose `revision` is older than the one shown, so a slow refresh never replaces a newer answer.
- `app.now` is `Date.now()` plus the offset to `state.now`, so the screen follows the server's clock. Day math in `format.ts` stays browser-local.
- `plan` is today's checklists from the State, for the server's date in the user's zone. Its other actions (`createChecklist`, `addItem`, ...) need only the server, not the seen check. The clock refetches the state when the local day changes, since a new day's empty plan comes with no change event.
- `selected` is the only device-local choice (project picked while no timer runs). After a rollover the closed timer's project becomes `selected` again if it still exists. The theme lives in `localStorage` (`humifocus:theme`), so it applies before sign-in.
- Release calls (`getRelease`, `checkRelease`, `updateRelease`, `waitForRestart`) return their `Result` to the settings page and keep nothing in the mirror: the version comes from `GET /api/release`, not from State. After an update, `waitForRestart` refetches the state, which reopens the event stream through `#refresh`.
- Read `allSessions` for anything shown to the user: the finished sessions plus a live row for the running timer (`id: 'live'`, `live: true`). `sessions` alone leaves the running one out.
- `ready` turns true as soon as a cached state is restored, or when the first request settles, so the layout renders nothing instead of flashing sign-in.

## Sync and offline

- Live sync is one `EventSource('/api/events')`. A `change` event means the revision moved: fetch `/api/state`. The stream is closed while the page is hidden or offline, and coming back fetches the state at once and reopens it. A stream error probes `/api/state`, and a 401 there signs the device out.
- Every State is cached in `localStorage['humifocus:state']` as `{userId, savedAt, state}`. A cold start applies it at once, then fetches. A network failure keeps the mirror with `online` false. Any 401, and signing out, clears the cache and the mirror.
- The browser reports its timezone with `PUT /api/timezone` at most once per page load, and only when it differs from `state.user.timezone`.
- The service worker never caches `/api/`. Offline data comes only from the `localStorage` cache above.

## Timer invariants

- Every timer change (`start`, `pick`, `togglePause`, `addNote`, `editNote`, `removeNote`, and `tickItem`, which may add a note) goes through `#act`, which sends `seen`: the `startedAt` of the timer this device shows, or `null`. The server applies it only if its timer is still that one; otherwise it answers 409 with the fresh State, which is applied, and nothing changes. The screen can lag another device, such as a PWA resuming or a device opened after days away; this is what stops it closing the wrong session.
- Timer changes need the server: offline, or while one is in flight (`busy`), `canAct` is false and the UI disables the controls. Nothing is queued offline.
- `deleteProject` is not seen-checked: the server decides, and a timer on that project, from any device, is closed into the history.
- Sessions are made only by the server (`SessionOf` in `internal/timer`). The client never writes a session or closes a timer at midnight; the server does both.
- Failures other than 401 and 409 go to `fail` (console). Actions are fire-and-forget, except `signIn`, which returns its `Result` so `SignIn` can show the error.

## Components

- Scoped `<style>` per component using the CSS variables from `src/app.css` (`--bg`, `--fg2`, `--accent`, `--mono`, ...). No CSS framework; do not hardcode colors outside `PALETTE`.
- Popovers keep their own `open` state and close through `clickOutside`.
- Components read and call `app` directly; there are no stores or context.

## Anti-patterns

- Calling `fetch` or `api.*` from routes or components for data (only `app.svelte.ts` uses `api.ts`, and only `api.ts` calls `fetch`).
- Sending a time to the server, or computing a session on the client.
- Adding 24 hours to step a day, or comparing days other than through `startOfDay` / `endOfDay`.
- Writing to the mirrored lists or `timer` in place.
