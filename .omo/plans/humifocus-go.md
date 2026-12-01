# humifocus-go - Work Plan

## TL;DR (For humans)

**Who this is for and what changes for them:** You, timing work on a laptop and a phone, and you again as the person who runs it. The app looks and behaves the same, but it runs from one program on your own machine with one database file, and installs to the home screen.

**What you'll get:** The old project kept on a `firebase` branch. A fresh `main` holding a Go program that serves the same screens, keeps the timer on the server, closes overnight timers by itself, works as an installable app, and is checked and released from GitHub Actions for Linux and macOS.

**Why this approach:** The server owns the clock and the timer, so a session is exact with no tab open and a stale device cannot undo another. The existing screens are copied and only their data layer is swapped, which keeps the look identical and the work small.

**What it will NOT do:** No prayer timetable import or automatic sync. No sign-up page, password reset by email, Docker image or built-in HTTPS. No timer changes while offline, no push notifications.

**Effort:** XL
**Risk:** High - the first step rewrites `main` on the public repository and cannot be undone except from the `firebase` backup.
**Decisions to sanity-check:**
- "Remove the import prayer timetable part" is read as: no CSV upload, no stored timetables, no api.co.id tool. Prayer times are calculated for the seven built-in cities only.
- The app gets a new icon, an amber dot on a dark square, because the current one is the Svelte logo and an installable app needs its own.
- The release workflow is checked but never run for real by the executor; the first published release is yours to dispatch.
- A third Go module, `golang.org/x/term`, is added so the password prompt does not echo.
- Each device reports its timezone; the last device to report wins. Until one does, the server's timezone is used.
- The login cookie is marked secure only when `--secure-cookies` is set, so plain HTTP on a home network still works; the server warns when that is off on a public address.
- "Full PWA" means installable, opens offline with the last known day, and updates itself after a release. It does not mean offline timer changes or push.
- Your own local copy of the repository still holds the old main afterwards. The executor does not touch it and tells you the one command to run.

Your next move: start execution, or ask for a high-accuracy review first. Full execution detail follows below.

---

> TL;DR (machine): XL, high risk; 24 todos in 14 waves; firebase backup + main reset, Go single binary (net/http, modernc sqlite, argon2id), SvelteKit SPA port with SSE sync and PWA, prayer flag, parallel CI, manual release, docs.

## Scope
### Affected user and ideal state
**Affected user:** U1 the person timing work (browser and installed app on several devices; today through Firebase, after through their own server). U2 the operator (today the Firebase and Cloudflare consoles; after one binary, one SQLite file, a CLI). U3 automation such as n8n calling `scripts/fetch_projects.sh` and `scripts/fetch_metrics.sh`. U4 contributors and agents, including strangers, since the project is open source (AGPL-3.0).

| Row | Statement | Reason |
| --- | --- | --- |
| IS-1 | Sign-in, timer, picker, notes, projects, analytics, CSV and JSON export and themes look and behave as today. | Ticket: UIs, features and logic stay the same. |
| IS-2 | A timer change applies only while the server's timer is the one the device shows; otherwise nothing is written and the screen catches up. | Same rule as `#act`; losing it brings HUMI-2 back. |
| IS-3 | A change on one device shows on the others within about a second, without a reload. | Firestore listeners do this today. |
| IS-4 | A running session is exact with no tab open, and a timer left overnight is closed at the user's midnight with no device open. | The reliability the ticket asks for. |
| IS-5 | The app installs as a PWA, opens offline showing the last known day with timer controls disabled, and picks up a new release by itself. | Owner: full PWA support. |
| IS-6 | One static binary that runs in a bare Alpine image, with nothing fetched from outside at runtime. | Owner's definition of "no external dependencies". |
| IS-7 | Prayer features are absent from UI and API unless `--enable-prayer-features` is passed; with it, calculated times for the built-in cities work as today. No timetable import exists. | Ticket and owner. |
| IS-8 | `humifocus server`, `worker`, `all`, `user ...`, `import`, `version` work; the process migrates its database and shuts down cleanly. | Ticket: one binary runs server, worker or both. |
| IS-9 | A new install starts empty; old Firestore history can be brought in with an export script and `humifocus import`, keeping project ids. | Owner: start empty, prepare a simple import. |
| IS-10 | The n8n scripts take the same arguments and print the same JSON; only environment variables change. | U3 keeps working. |
| IS-11 | `firebase` holds old main; `main` is a new history of atomic Conventional Commits; tags v0.9.0 to v0.9.4 are untouched; the ruleset is back. | Ticket and owner. |
| IS-12 | CI runs parallel jobs that pass on forks without secrets; a manual release with a version input publishes four binaries and checksums. | Ticket; open source. |
| IS-13 | README and AGENTS.md describe the system that exists, well enough for a stranger to run and contribute. | U2 and U4 read them first. |
| GAP-1 | All data access is the Firebase SDK in `src/lib/app.svelte.ts`; no server, no API. | Blocks IS-1. |
| GAP-2 | The seen-timer rule is a Firestore transaction on the client (`app.svelte.ts:364-383`). | Blocks IS-2. |
| GAP-3 | Live sync is Firestore `onSnapshot` (`app.svelte.ts:206-301`). | Blocks IS-3. |
| GAP-4 | An open tab saves the running session each minute and the rollover waits for a device (`app.svelte.ts:444-457, 520-554, 595-624`). | Blocks IS-4. |
| GAP-5 | No manifest, icons or service worker; offline display relies on Firestore's cache; the favicon is the Svelte logo. | Blocks IS-5. |
| GAP-6 | Fonts come from the Google CDN (`+layout.svelte:26-31`); config from `PUBLIC_FIREBASE_CONFIG`; hosting is Cloudflare Pages. | Blocks IS-6. |
| GAP-7 | Prayer UI is always on and includes CSV upload (`PrayerDialog.svelte:90-107`). | Blocks IS-7. |
| GAP-8 | No binary, CLI or accounts table. | Blocks IS-8. |
| GAP-9 | History exists only in Firestore; nothing can read it into SQLite. | Blocks IS-9. |
| GAP-10 | Scripts call Google REST APIs (`scripts/firebase.sh:16-47`). | Blocks IS-10. |
| GAP-11 | No `firebase` branch; main has 99 commits; ruleset 25481317 blocks force-pushes. | Blocks IS-11. |
| GAP-12 | CI is one job and needs a Firebase variable; the release deploys to Cloudflare Pages. | Blocks IS-12. |
| GAP-13 | README and both AGENTS.md files describe Firebase. | Blocks IS-13. |

### Must have
These contracts are fixed. Todos refer to them by letter.

**A. Layout** (module `github.com/ikirifqi/humifocus`; `go 1.27.0` in `go.mod`, not 1.27.4, so the prebuilt golangci-lint, compiled with Go 1.27.0, accepts it)
```
cmd/humifocus/main.go        imports time/tzdata, calls cli.Run
internal/cli/                subcommands with stdlib flag.NewFlagSet
internal/config/             flags + HUMIFOCUS_* environment
internal/timer/              pure timer rules, no I/O
internal/store/              SQLite open, migrations/*.sql (embedded), every query
internal/auth/               argon2id, login tokens, throttle
internal/api/                handlers, middleware, SSE hub
internal/worker/             midnight rollover, login purge
internal/importer/           Firestore export -> SQLite
internal/web/                //go:embed all:dist, SPA handler; dist/.gitkeep is committed
internal/version/            Version, set by -ldflags
web/                         SvelteKit app (copied from the firebase branch)
scripts/                     humifocus.sh, fetch_projects.sh, fetch_metrics.sh, export_firestore.sh
Makefile  mise.toml  .golangci.yml  .github/workflows/{ci,release}.yml
```
Direct Go modules: `modernc.org/sqlite`, `golang.org/x/crypto`, `golang.org/x/term`. Nothing else.

**B. Tools** (`mise.toml`): `go = "1.27.4"`, `node = "26.13.1"`, `"npm:pnpm" = "10.33.2"`, `golangci-lint = "2.15.0"`, `"go:golang.org/x/vuln/cmd/govulncheck" = "1.10.0"`, `actionlint = "1.7.12"`, plus `jq` and `shellcheck` pinned to the versions `mise latest jq` and `mise latest shellcheck` print when todo 2 runs. The first six are already installed in the local mise. If the prebuilt golangci-lint refuses the module's Go version, switch that one entry to `"go:github.com/golangci/golangci-lint/v2/cmd/golangci-lint" = "2.15.0"`.

**C. Makefile targets**: `frontend` (pnpm install --frozen-lockfile, pnpm build in `web/`, then `find internal/web/dist -mindepth 1 ! -name .gitkeep -delete` and `cp -R web/build/. internal/web/dist/`), `build-go` (`CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X github.com/ikirifqi/humifocus/internal/version.Version=$(VERSION)" -o bin/humifocus ./cmd/humifocus`, `VERSION ?= dev`), `build` (frontend, then build-go), `test` (`go test -race ./...`), `lint-go` (`golangci-lint run ./...`), `lint-web` (`cd web && pnpm install --frozen-lockfile && pnpm lint && pnpm check`), `lint-scripts` (`shellcheck scripts/*.sh` and `actionlint`), `lint` (the three), `check` (lint, test, build), `dev` (`go run ./cmd/humifocus all`), `dev-web` (`cd web && pnpm dev`), `dist` (frontend, then the four `GOOS`/`GOARCH` builds of contract L into `dist/` with the same flags, then in `dist/` write `checksums.txt` with `sha256sum humifocus_*`, or `shasum -a 256 humifocus_*` where `sha256sum` is missing), `clean`.

**D. Commands and flags**
```
humifocus server|worker|all [flags]
humifocus user add --email E [--password-stdin]
humifocus user list
humifocus user passwd --email E [--password-stdin]
humifocus user remove --email E
humifocus import --email E --file export.json [--replace]
humifocus version
```
| Flag | Environment | Default | Used by |
| --- | --- | --- | --- |
| `--db` | `HUMIFOCUS_DB` | `humifocus.db` | all but `version` |
| `--addr` | `HUMIFOCUS_ADDR` | `127.0.0.1:8080` | server, all |
| `--timezone` | `HUMIFOCUS_TIMEZONE` | `time.Local` (so `TZ` works; UTC in a bare container) | server, worker, all |
| `--enable-prayer-features` | `HUMIFOCUS_ENABLE_PRAYER_FEATURES` | false | server, all |
| `--secure-cookies` | `HUMIFOCUS_SECURE_COOKIES` | false | server, all |
| `--trust-proxy-headers` | `HUMIFOCUS_TRUST_PROXY_HEADERS` | false | server, all |
| `--log-level` | `HUMIFOCUS_LOG_LEVEL` | `info` | all |

A flag wins over its environment variable. Logs are `log/slog` text on stderr. Without `--password-stdin` the password is asked twice with no echo through `golang.org/x/term`; if stdin is not a terminal the command fails and names `--password-stdin`. Passwords are 8 to 200 characters. Exit code 0 on success, 1 on a runtime error, 2 on a usage error. `server` and `all` log a warning when `--secure-cookies` is off and the address is not loopback.

**E. Database** (`internal/store/migrations/0001_init.sql`, every table `STRICT`)
```sql
CREATE TABLE users (
  id TEXT PRIMARY KEY, email TEXT NOT NULL UNIQUE, password_hash TEXT NOT NULL,
  timezone TEXT NOT NULL DEFAULT '', city TEXT,
  revision INTEGER NOT NULL DEFAULT 0, created_at INTEGER NOT NULL);
CREATE TABLE logins (
  token_hash BLOB PRIMARY KEY,
  user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  created_at INTEGER NOT NULL, expires_at INTEGER NOT NULL);
CREATE TABLE projects (
  id TEXT PRIMARY KEY,
  user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  name TEXT NOT NULL, color TEXT NOT NULL, created_at INTEGER NOT NULL);
CREATE INDEX projects_by_user ON projects(user_id, created_at, id);
CREATE TABLE timers (
  user_id TEXT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
  project_id TEXT NOT NULL, started_at INTEGER NOT NULL, resumed_at INTEGER NOT NULL,
  acc INTEGER NOT NULL, paused INTEGER NOT NULL, notes TEXT NOT NULL);
CREATE TABLE sessions (
  user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  start INTEGER NOT NULL, "end" INTEGER NOT NULL, total_ms INTEGER NOT NULL,
  project_id TEXT NOT NULL, notes TEXT NOT NULL,
  PRIMARY KEY (user_id, start)) WITHOUT ROWID;
```
- `timers.project_id` and `sessions.project_id` have NO foreign key: a deleted project keeps its history (`app.svelte.ts:495-507`).
- `notes` is a JSON array of `{"at":int,"text":string}`. All times are integer epoch milliseconds. Emails are stored lowercased and trimmed. `timezone` empty means the server default.
- Ids are 20 random characters from `A-Za-z0-9` (`crypto/rand`), the Firestore auto-id shape, so imported ids fit.
- DSN: `file:<path>?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=foreign_keys(1)&_txlock=immediate`, driver `sqlite`, `SetMaxOpenConns(1)`.
- Migrations are embedded `NNNN_name.sql` files applied in order inside one transaction that re-reads `PRAGMA user_version` first, then sets it. Every command that opens the database migrates. A database whose `user_version` is higher than the binary knows is refused with an error.
- Every write for a user increments `users.revision` in the same transaction.

**F. Timer rules** (`internal/timer`; the port of `sessionOf`, `#act` and `endDay`; `loc` is the user's timezone, or the server default when empty)
- `DayStart(t, loc)` and `DayEnd(t, loc)` are built with `time.Date(y, m, d or d+1, 0,0,0,0, loc)`; never add 24 hours.
- `SessionOf(timer, now, loc)`: `end = min(max(now, startedAt), DayEnd(startedAt))`; `totalMs = min(acc + (paused ? 0 : max(0, end - resumedAt)), end - startedAt)`; if `totalMs < 1000` there is no session.
- Rollover: when `now >= DayEnd(startedAt)`, write `SessionOf(timer, now)` if there is one and delete the timer. It runs at the top of every state read and every timer or project write, and in the worker.
- Seen check: a timer write carries `seen` (the `startedAt` the device shows, or `null`). After the rollover, if the stored timer's `startedAt` (or `null`) differs from `seen`, nothing is written and the answer is 409.
- Start(projectId): unknown project is 404. Same project as the running timer is a no-op. Otherwise close the running timer through `SessionOf(timer, now)` and create `{projectId, startedAt: now, resumedAt: now, acc: 0, paused: false, notes: []}`.
- Pause(paused): no timer or already in that state is a no-op. Pausing sets `acc += max(0, now - resumedAt)`; resuming sets `resumedAt = now`.
- AddNote(text): `at = max(now, lastNote.at + 1)`, so `at` is unique within a timer; more than 1000 notes is 422. EditNote(at, text) keeps `at` and position. RemoveNote(at). An unknown `at` is a no-op.
- DeleteProject(id): no seen check. Deletes the project; if the timer is on it, closes it through `SessionOf` and deletes it.
- Sessions are upserted on `(user_id, start)`.
- The clock is always the server's, injected as `func() time.Time`.

**G. HTTP API** (JSON, same origin, cookie auth)
| Route | Body | Result |
| --- | --- | --- |
| `POST /api/login` | `{email,password}` | 200 State + cookie; 401 `invalid_credentials`; 429 `too_many_attempts` |
| `POST /api/logout` | - | 204, cookie cleared, login row deleted |
| `GET /api/state` | - | 200 State |
| `GET /api/events` | - | `text/event-stream` |
| `PUT /api/timezone` | `{timezone}` | 200 State; 422 for an unknown IANA name |
| `POST /api/timer/start` | `{projectId,seen}` | 200 State; 404; 409 |
| `POST /api/timer/pause` | `{paused,seen}` | 200 State; 409 |
| `POST /api/timer/notes/add` | `{text,seen}` | 200 State; 409; 422 |
| `POST /api/timer/notes/edit` | `{at,text,seen}` | 200 State; 409; 422 |
| `POST /api/timer/notes/remove` | `{at,seen}` | 200 State; 409 |
| `POST /api/projects` | `{name,color}` | 201 State |
| `PUT /api/projects/{id}` | `{name,color}` | 200 State; 404 |
| `DELETE /api/projects/{id}` | - | 200 State; 404 |
| `GET /api/sessions?from=&to=` | - | 200 `{"sessions":[...]}` with `from <= start < to`, the running session included with `"live":true` |
| `PUT /api/city` | `{city}` | 200 State; registered only with `--enable-prayer-features` |

State:
```json
{"version":"1.0.0","now":1764500000000,"revision":12,
 "user":{"id":"...","email":"you@example.com","timezone":"Asia/Jakarta"},
 "features":{"prayer":false},"city":null,
 "timer":{"projectId":"...","startedAt":0,"resumedAt":0,"acc":0,"paused":false,"notes":[{"at":0,"text":"..."}]},
 "projects":[{"id":"...","name":"...","color":"#4f7fd9","loggedMs":0}],
 "sessions":[{"id":"1764490000000","start":0,"end":0,"totalMs":0,"projectId":"...","notes":[]}]}
```
- `timer` is `null` when none runs. `user.timezone` is the effective zone. `projects` are ordered by `created_at`, then `id`. `loggedMs` sums every finished session of the project. `sessions` are finished sessions with `start >= DayStart(now) minus 91 calendar days`, ordered by `start`; `id` is `String(start)`.
- Errors are `{"error":"<code>"}` with codes `invalid_credentials`, `too_many_attempts`, `unauthorized` (401), `not_found` (404), `stale_timer` (409, the body also carries `"state"`), `invalid_request` (400 or 422), `unsupported_media_type` (415). Unknown `/api/` paths answer 404 JSON, never the HTML shell.
- Validation (from `firestore.rules:17-59`): project name 1 to 200 characters after trimming; color `^#[0-9a-fA-F]{6}$`; note text 1 to 1000 characters after trimming; city 1 to 100 characters; timezone must load with `time.LoadLocation`.
- Every request body is capped at 64 KiB with `http.MaxBytesReader`. Requests with a body must send `Content-Type: application/json`. The whole mux sits behind `http.NewCrossOriginProtection()`.
- Events: headers `Content-Type: text/event-stream`, `Cache-Control: no-cache`, `X-Accel-Buffering: no`; on connect and on every revision change send `event: change` with the revision as data; send `: ping` every 25 seconds; clear the write deadline with `http.ResponseController`. The hub is told of local writes at once and also polls `users.revision` for its subscribers every second, so writes from a separate `worker` process arrive. Streams end when the server's base context is cancelled, before `Shutdown`.

**H. Auth**
- argon2id (`golang.org/x/crypto/argon2`): memory 19456 KiB, time 2, threads 1, 16-byte salt, 32-byte key, stored as a PHC string `$argon2id$v=19$m=19456,t=2,p=1$<salt>$<hash>`; compared in constant time.
- Login token: 32 random bytes, base64url in the cookie, SHA-256 in `logins.token_hash`. Cookie `humifocus_session`, `HttpOnly`, `SameSite=Lax`, `Path=/`, 90 days, `Secure` only with `--secure-cookies`. An authenticated request with under 89 days left extends the row and re-sends the cookie.
- Unknown emails are verified against a fixed dummy hash, so both failures cost the same and return the same body.
- Throttle, in memory, keyed separately by lowercased email and by client IP: from the fifth failure within 15 minutes, each key is blocked for `min(2^(n-5) seconds, 15 minutes)`; a success clears the email key. Client IP is `RemoteAddr`, or the last `X-Forwarded-For` entry with `--trust-proxy-headers`.
- `user passwd` and `user remove` delete that user's login rows; `remove` deletes the user row, and the cascades delete everything that user owns.

**I. Frontend** (`web/`)
- `web/src/lib/app.svelte.ts` keeps the one `app` singleton and its public surface: `user`, `ready`, `theme`, `dark`, `projects`, `sessions`, `timer`, `selected`, `city`, `now`, `online`, `busy`, `canAct`, `current`, `elapsed`, `allSessions`, `projectOf`, `signIn`, `signOut`, `toggleTheme`, `setCity`, `pick`, `start`, `togglePause`, `addNote`, `editNote`, `removeNote`, `saveProject`, `deleteProject`, plus the new `features`. Removed: `timetables`, `timetableCities`, `uploadTimetable`, `endDay`, `save`. `user` becomes `{id, email} | null`.
- `web/src/lib/api.ts` is the only place that calls `fetch`. Every answer that carries a State replaces the mirrored state whole, a 409 included.
- `app.now = Date.now() + offset`, where `offset = state.now - Date.now()` is refreshed by every State. Day math in `format.ts` stays browser-local and unchanged.
- The browser reports `Intl.DateTimeFormat().resolvedOptions().timeZone` with `PUT /api/timezone` at most once per page load, and only when it differs from `state.user.timezone`.
- `online = navigator.onLine && the last API call did not fail at the network level`. `busy` is one timer change in flight. `canAct = online && !busy`. Project Save and Delete and the city menu are disabled while offline.
- Live sync: one `EventSource('/api/events')`, closed while the document is hidden, reopened with an immediate state fetch when it becomes visible; a `change` event triggers a state fetch; a closed stream triggers a state fetch, and a 401 there signs the device out.
- After a rollover the project stays chosen: when a fetch turns a known timer into `null` and nothing is selected, set `selected` to that timer's project if it still exists.
- Offline cache: `localStorage['humifocus:state'] = {userId, savedAt, state}`, written on every State, removed on sign-out and on any 401. Cold start: a cached state is applied at once (`ready = true`), as Firestore's cache did, then the state is fetched; a network failure keeps the cached state with `online = false`; with no cache, `ready` waits for the fetch, and a network failure or a 401 shows the signed-out screen. A 401 always clears the cache.
- The projects page shows `loggedMs` plus the running timer's `elapsed` for its project.
- Prayer: `web/src/lib/prayer.ts` keeps the calculation for the built-in cities; `Place` loses `timetable()`; `timetable.ts` is deleted; the dialog loses its upload button, file input and the two timetable notes. With `features.prayer` false, the prayer button and `PrayerDialog` are not rendered.
- Fonts: `@fontsource/ibm-plex-mono` (200, 300, 400) and `@fontsource-variable/manrope`, imported in `+layout.svelte`; `--sans` starts with `'Manrope Variable'`.
- PWA: `web/static/manifest.webmanifest`, icons generated from a new `web/static/icon.svg`, `web/src/service-worker/index.ts` with its own `tsconfig.json`. The worker precaches the build, the static files and `/`; answers navigations with the cached `/`; never handles `/api/`; calls `skipWaiting` and `clients.claim`. The page calls `registration.update()` when it becomes visible and reloads once on `controllerchange` if a controller existed before.
- `web/vite.config.ts`: `adapter({ fallback: 'index.html', strict: true })`, `paths: { relative: false }`, `server.proxy['/api'] = { target: 'http://127.0.0.1:8080' }`.

**J. Static serving** (`internal/web`)
- Existing files are served from the embedded `dist`; `/_app/immutable/*` gets `Cache-Control: public, max-age=31536000, immutable`; everything else, `index.html` and `service-worker.js` included, gets `no-cache`. Unknown GET paths outside `/api/` get `index.html`. Only GET and HEAD are allowed.
- `mime.AddExtensionType` registers `.webmanifest` as `application/manifest+json`, `.woff2` as `font/woff2`, `.ico` as `image/x-icon`, `.txt` as `text/plain; charset=utf-8`, so a system without `/etc/mime.types` serves them correctly.
- When `dist` holds no `index.html`, `/` answers 503 with the text `frontend not built: run make frontend`.

**K. Import file** (written by `scripts/export_firestore.sh`, read by `humifocus import`)
```json
{"version":1,"city":null,
 "projects":[{"id":"...","name":"...","color":"#4f7fd9","createdAt":0}],
 "sessions":[{"start":0,"end":0,"totalMs":0,"projectId":"...","notes":[{"at":0,"text":"..."}]}]}
```
Import keeps project ids and `createdAt`, upserts sessions on `(user, start)`, sets `city`, and never imports a running timer. It runs in one transaction, validates with the rules in G, and refuses a user who already has projects or sessions unless `--replace` is given, which deletes them first.

**L. Git and release**
- Old main is commit `29b072719d7db7d940674379f45919dc58d0e793`. The ruleset is id 25481317.
- Commits follow Conventional Commits, one logical change each, files staged by path, the tree buildable after each. Generated or copied files get their own commit. Behavior docs in the README get their own `docs:` commit.
- Released files: `humifocus_linux_amd64`, `humifocus_linux_arm64`, `humifocus_darwin_amd64`, `humifocus_darwin_arm64`, `checksums.txt`. Tags are `v<version>`; the version must be semver, must not exist as a tag, and must sort above every existing `v*` tag.

### Must NOT have (guardrails, anti-slop, scope boundaries)
- No prayer timetable import, upload, storage or sync; no `prayer-timetable.ts`; no `timetable.ts`.
- No sign-up, email password reset, roles, admin UI, or custom install button.
- No offline writes, background sync or push notifications.
- No new UI, restyling, CSS framework or other frontend framework; every visible string stays as it is unless a todo names the change.
- No Postgres, ORM, web framework, CLI framework, migration library or GoReleaser. Direct Go modules are exactly `modernc.org/sqlite`, `golang.org/x/crypto`, `golang.org/x/term`.
- No Dockerfile, no TLS in the binary, no health endpoint.
- No cgo, no file the binary needs beside itself except its database.
- No Firebase, Firestore, Cloudflare or Google Fonts reference on main, except in the migration path: `scripts/export_firestore.sh`, its test, `internal/importer/`, `internal/cli/import.go`, and the README and AGENTS.md sections that explain it.
- No change to tags v0.9.x, releases, repository variables or secrets. The ruleset is only removed in todo 1 and restored in todo 24.
- Never touch the other worktree at `/Users/rifqi/Projects/shinobi_workspace/humifocus`.
- No `eslint-disable`, `@ts-ignore`, `//nolint` without a reason on the same line; no skipped or deleted tests.
- No sibling repository is a source of truth; naruto, kabuto and juala-core are reference only.

## Verification strategy
> Zero human intervention - all verification is agent-executed.
- Test decision: Go tests. Timer rules are written test-first; store, auth, API, worker and import get tests in the same todo. `go test -race ./...`, a real SQLite file in `t.TempDir()`, an injected clock (`func() time.Time`), no sleeps. The web keeps `pnpm lint`, `pnpm check`, `pnpm build`; no web test framework is added.
- Behavior QA: every todo names its tool. API through `curl` against `bin/humifocus` started on a free port with a temp database; UI through a real browser session (Playwright) against the same binary; static binary through `go version -m` and the CI Alpine job.
- Evidence: `.omo/evidence/task-<N>-humifocus-go.<ext>` (`.txt` for command output, `.png` for screenshots, `.json` for API bodies).

## Execution strategy
Rules that hold for every todo:
- Run tools through `mise exec --` (or an activated mise shell) so the pinned versions are used.
- After todo 1, every branch or worktree used for this plan starts from `origin/main`. Work reaches main only by fast-forward (`git push origin HEAD:refs/heads/main`). Never force-push again.
- The old code is read with `git show 29b0727:<path>`; "old" paths below are paths in that commit.
- Before each commit, the checks that exist so far pass (`make lint-go test build-go` from todo 2 on, `make check` from todo 6 on). A todo is done when its acceptance commands pass and its evidence files exist; then `git pull --rebase origin main` and `git push origin HEAD:refs/heads/main`.
- QA servers run as `bin/humifocus server --addr 127.0.0.1:<free port> --db <temp dir>/qa.db` (`all` from todo 16 on), with a user created by `printf 'correct horse battery\n' | bin/humifocus user add --email qa@example.com --password-stdin --db <same db>`. Stop the server and delete the temp dir afterwards.
- `$R` below means `repos/ikirifqi/humifocus`, and `$OLD` means `29b072719d7db7d940674379f45919dc58d0e793`.

### Parallel execution waves
> Two todos share a wave unless one reads what the other produces or both write the same file, generated artifact, schema, port or branch; shared setup (install, codegen, fixture, test server) is ONE todo the others depend on; every edge names its reason.

| Wave | Todos |
| --- | --- |
| 1 | 1 |
| 2 | 2 |
| 3 | 3, 4, 5, 6 |
| 4 | 7, 8, 9 |
| 5 | 10, 11 |
| 6 | 12 |
| 7 | 13 |
| 8 | 14 |
| 9 | 15, 16, 17, 18 |
| 10 | 19 |
| 11 | 20, 21 |
| 12 | 22 |
| 13 | 23 |
| 14 | 24 |

### Dependency matrix
| Todo | Writes (files, shared state) | Depends on (reason) | Blocks |
| --- | --- | --- | --- |
| 1 | remote `firebase`, remote `main`, ruleset, `<git common dir>/humifocus-ruleset-25481317.json` | - | all |
| 2 | `LICENSE`, `.gitignore`, `mise.toml`, `go.mod`, `cmd/`, `internal/version/`, `internal/cli/`, `scripts/doc.go`, `Makefile`, `.golangci.yml` | 1 (new root) | 3-24 |
| 3 | `internal/timer/` | 2 (module) | 7, 13, 14, 16 |
| 4 | `internal/auth/`, `go.mod`, `go.sum` | 2 (module) | 7 (go.mod is written in turn), 10, 12 |
| 5 | `internal/web/` | 2 (module) | 12 |
| 6 | `web/**`, `.vscode/`, `Makefile` | 2 (Makefile, ignore rules) | 8, 9, 11, 19 |
| 7 | `internal/store/`, `go.mod`, `go.sum` | 3 (types), 4 (go.mod is written in turn) | 10, 12-17 |
| 8 | `web/package.json`, `web/pnpm-lock.yaml`, `web/src/routes/+layout.svelte`, `web/src/app.css` | 6 (web builds) | 11 (same layout and package files) |
| 9 | `web/src/lib/app.svelte.ts`, `prayer.ts`, `PrayerDialog.svelte`, `web/src/routes/+page.svelte`, delete `timetable.ts` | 6 (files exist) | 19 (same state file) |
| 10 | `internal/config/`, `internal/cli/user.go`, `go.mod`, `go.sum` | 7 (store), 4 (hashing) | 12, 16, 17 |
| 11 | `web/static/`, `web/src/app.html`, `web/src/routes/+layout.svelte`, `web/package.json`, `web/pnpm-lock.yaml` | 8 (same layout and package files) | 19, 20 |
| 12 | `internal/api/`, `internal/cli/server.go` | 10 (config, users), 5 (static handler) | 13 |
| 13 | `internal/api/`, `internal/store/` | 12 (server, middleware) | 14 |
| 14 | `internal/api/timer.go`, `internal/api/server.go`, `internal/store/timerops.go` | 13 (state, rollover) | 15-19 |
| 15 | `internal/api/events.go`, `internal/api/server.go` | 14 (writes to announce) | 19 |
| 16 | `internal/worker/`, `internal/cli/worker.go`, `internal/cli/all.go`, `internal/cli/server.go` | 14 (shared rollover) | 21, 23 |
| 17 | `internal/importer/`, `internal/cli/import.go`, `scripts/export_firestore.sh`, `scripts/export_firestore_test.go` | 14 (store writes, validation) | 23 |
| 18 | `scripts/humifocus.sh`, `scripts/fetch_projects.sh`, `scripts/fetch_metrics.sh`, `scripts/fetch_test.go` | 14 (`/api/sessions` with the live session) | 21, 23 |
| 19 | `web/src/lib/app.svelte.ts`, `api.ts`, `SignIn.svelte`, `web/src/routes/**`, `web/package.json`, `web/pnpm-lock.yaml`, `Makefile`; delete `firebase.ts`, `env.ts` | 15 (live sync to test against), 9 and 11 (same files settled) | 20-23 |
| 20 | `web/src/service-worker/`, `web/tsconfig.json`, `web/src/routes/+layout.svelte` | 19 (cached state, layout settled) | 23 |
| 21 | `.github/workflows/ci.yml`, `scripts/smoke.sh` | 18, 19 (every check exists) | 22 (called by it), 23 |
| 22 | `.github/workflows/release.yml`, `scripts/check_version.sh`, `scripts/check_version_test.go` | 21 (calls `ci.yml` and `scripts/smoke.sh`) | 23 |
| 23 | `README.md`, `AGENTS.md`, `web/src/lib/AGENTS.md`, `docs/screenshots/` | 20-22 (describes them) | 24 |
| 24 | ruleset on GitHub | 23 (last commit pushed) | final wave |

`internal/cli` commands register themselves from their own file (`func init() { register("name", run) }`), so todos 10, 12, 16 and 17 never edit a shared dispatch file.

## Todos
> Implementation + Test = ONE todo. Never separate.
- [x] 1. Back up main to `firebase` and reset main to an empty root
  What to do: (a) Check `gh auth status`, that `git ls-remote origin refs/heads/main` prints `$OLD`, and that `refs/heads/firebase` does not exist; stop and report if any check fails. (b) Save `git ls-remote --tags origin` to `.omo/evidence/task-1-tags-before.txt`. (c) Save the ruleset: `gh api $R/rulesets/25481317 > "$(git rev-parse --git-common-dir)/humifocus-ruleset-25481317.json"`. (d) `git push origin $OLD:refs/heads/firebase`. (e) `gh api -X DELETE $R/rulesets/25481317`. (f) `ROOT=$(git commit-tree "$(git hash-object -w -t tree /dev/null)" -m "chore: start over from an empty tree")`. (g) `git push --force-with-lease=refs/heads/main:$OLD origin $ROOT:refs/heads/main`. (h) `git switch -c humi-3-go $ROOT` in the executor's own worktree; all later work continues from `origin/main`. (i) Tell the owner in the final report that their checkout at `/Users/rifqi/Projects/shinobi_workspace/humifocus` still holds the old main and needs `git fetch origin && git reset --hard origin/main` when they are ready.
  Must NOT do: delete or move any tag or release; touch the other worktree or the local `main`, `HUMI-1-*`, `HUMI-2-*` branches; change repository settings other than deleting this one ruleset; use `--force` without the lease.
  Closes: GAP-11
  Parallelization: Wave 1 | Blocked by: - | Blocks: 2-24
  References: contract L; ruleset 25481317 (rules `deletion`, `non_fast_forward`, `pull_request`, `required_status_checks`; bypass actor user 7533952); remote `git@github.com:ikirifqi/humifocus.git`; old `.github/workflows/ci.yml` runs on every push, so the `firebase` push starts one harmless CI run.
  Acceptance criteria (agent-executable): `git ls-remote origin refs/heads/firebase` prints `$OLD`; `gh api "$R/commits?sha=main&per_page=5" --jq length` prints `1`; `git ls-remote --tags origin | diff - .omo/evidence/task-1-tags-before.txt` is empty; `gh api $R/rulesets --jq length` prints `0`; `jq -r .name "$(git rev-parse --git-common-dir)/humifocus-ruleset-25481317.json"` prints `Main branch protection`; `gh api $R --jq .default_branch` prints `main`.
  QA scenarios: happy - the six acceptance commands, output saved to `.omo/evidence/task-1-humifocus-go.txt`. Failure - `git push origin $OLD:refs/heads/main` (no force) is rejected as non-fast-forward, proving the old history is no longer main's; output saved to `.omo/evidence/task-1-reject-humifocus-go.txt`.
  Commit: Y | chore: start over from an empty tree
  Recommended task executor category: git - destructive git and GitHub API steps with exact commands and checks.

- [x] 2. Bootstrap the Go module, toolchain pins and build entry point
  What to do: `LICENSE` taken byte for byte from `git show $OLD:LICENSE`; `.gitignore` (`/bin`, `/dist`, `*.db`, `*.db-wal`, `*.db-shm`, `web/node_modules`, `web/build`, `web/.svelte-kit`, `internal/web/dist/*`, `!internal/web/dist/.gitkeep`, `.env`, `.env.*`, `.DS_Store`, `.omo/`, `.omc/`); `mise.toml` per contract B; `go.mod` per contract A; `cmd/humifocus/main.go` (imports `time/tzdata`, calls `os.Exit(cli.Run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))`); `internal/version` (`var Version = "dev"`); `internal/cli/cli.go` (a registry: each command file calls `register(name, usage, run)` from `init`; no arguments or an unknown command prints usage to stderr and returns 2) and `internal/cli/version.go` (`humifocus <version>`); `scripts/doc.go` (`package scripts`, with a comment that the directory holds shell tools and Go tests that run them, so later test-only files have a package to join); `Makefile` with `build-go`, `test`, `lint-go`, `clean` per contract C; `.golangci.yml` (`version: "2"`, `linters.default: standard`, enable `misspell`, `gocritic`, `revive`, `bodyclose`, `errorlint`, `sqlclosecheck`; formatters `gofmt`, `goimports`; exclude path `web/`).
  Must NOT do: add a CLI framework; add any Go module; write Makefile targets for parts that do not exist yet.
  Closes: GAP-8
  Parallelization: Wave 2 | Blocked by: 1 (new root) | Blocks: 3-24
  References: contracts A, B, C, D; old `LICENSE`; Go layout guidance https://go.dev/doc/modules/layout; golangci-lint v2 config https://golangci-lint.run/docs/configuration/file/.
  Acceptance criteria (agent-executable): `mise install` exits 0; `make lint-go test build-go` exits 0; `bin/humifocus version` prints `humifocus dev`; `make build-go VERSION=9.9.9 && bin/humifocus version` prints `humifocus 9.9.9`; `go version -m bin/humifocus` shows `CGO_ENABLED=0`; `git show $OLD:LICENSE | diff - LICENSE` is empty; `go list -m all | wc -l` prints `1`.
  QA scenarios: happy - the commands above, saved to `.omo/evidence/task-2-humifocus-go.txt`. Failure - `bin/humifocus nope; echo $?` prints usage on stderr and `2`; `bin/humifocus; echo $?` prints `2`; saved to `.omo/evidence/task-2-usage-humifocus-go.txt`. Go tests cover both through `cli.Run`.
  Commit: Y | chore: add agpl-3.0 license / chore: ignore build output, databases and agent state / build: pin toolchain with mise / build: add go module and version command / build: add makefile for go builds / build: configure golangci-lint
  Recommended task executor category: unspecified-low - small multi-file scaffold with fixed contents.

- [ ] 3. Timer rules as pure Go, written test-first
  What to do: `internal/timer` with types `Note{At int64; Text string}`, `Timer{ProjectID string; StartedAt, ResumedAt, Acc int64; Paused bool; Notes []Note}`, `Session{Start, End, TotalMs int64; ProjectID string; Notes []Note}` (JSON tags match contract G) and functions `DayStart`, `DayEnd`, `SessionOf`, `Expired`, `Seen`, `Start`, `Pause`, `AddNote`, `EditNote`, `RemoveNote` per contract F. Every function takes `now` (epoch ms) and `*time.Location` as arguments; no I/O, no `time.Now`. Write the table tests first, watch them fail, then implement.
  Must NOT do: read the clock; import `database/sql` or `net/http`; add 24 hours to step a day.
  Closes: GAP-2, GAP-4
  Parallelization: Wave 3 | Blocked by: 2 (module) | Blocks: 7, 13, 14, 16
  References: contract F; old `src/lib/app.svelte.ts:562-571` (`sessionOf`), `:364-383` (`#act`), `:398-417` (`#run`), `:419-433` (`togglePause`), `:444-457` (`endDay`), `:459-484` (notes); old `src/lib/format.ts:27-38`; old `firestore.rules:21-23` (1000 notes).
  Acceptance criteria (agent-executable): `go test -race ./internal/timer/` passes with cases for: 10 minutes running gives `TotalMs` 600000; paused counts `Acc` only; `now` before `StartedAt` gives no session; 999 ms gives none and 1000 ms gives one; started 23:50 Asia/Jakarta and read at 08:00 next day gives `End` at that midnight and 600000; `Acc` larger than `End - StartedAt` is capped; America/New_York 2026-03-08 has a 23-hour day and 2026-11-01 a 25-hour day (`DayEnd - DayStart`); two notes added at the same `now` get `at` and `at + 1`; the 1001st note is an error; `EditNote` keeps position and `at`; unknown `at` reports no change; `Seen(nil, nil)` true, `Seen(timer, nil)` false, equal `StartedAt` true; `Start` on the running project and `Pause` to the current state report no change. `go test -cover ./internal/timer/` reports at least 95%.
  QA scenarios: happy - `go test -race -v ./internal/timer/` output saved to `.omo/evidence/task-3-humifocus-go.txt`. Failure - the red run of the tests before the implementation exists, saved to `.omo/evidence/task-3-red-humifocus-go.txt`.
  Commit: Y | feat(timer): turn a timer into a session / feat(timer): start, pause and switch rules / feat(timer): session notes
  Recommended task executor category: deep-low - correctness of the central rules, settled by reading the old code.

- [ ] 4. Password hashing, login tokens and login throttle
  What to do: `internal/auth` with `ValidatePassword` (8 to 200 characters), `HashPassword`, `VerifyPassword`, `DummyVerify`, `NewToken() (plain string, hash []byte)`, `HashToken`, and `Throttle` (`Blocked(key) (bool, time.Duration)`, `Fail(key)`, `Reset(key)`) with an injected clock, all per contract H. Adds `golang.org/x/crypto`.
  Must NOT do: use bcrypt; store or log a plain token or password; use `math/rand`.
  Closes: GAP-8
  Parallelization: Wave 3 | Blocked by: 2 (module) | Blocks: 7 (go.mod is written in turn), 10, 12
  References: contract H; OWASP Password Storage Cheat Sheet (argon2id m=19456, t=2, p=1); https://pkg.go.dev/golang.org/x/crypto/argon2 (`IDKey(password, salt, time, memory, threads, keyLen)`).
  Acceptance criteria (agent-executable): `go test -race ./internal/auth/` passes with cases for: hash then verify is true; a wrong password is false; a malformed or empty hash is false without a panic; two hashes of one password differ; the stored string starts with `$argon2id$v=19$m=19456,t=2,p=1$`; `HashToken(plain)` equals the hash `NewToken` returned and is 32 bytes; throttle allows four failures, blocks 1 s after the fifth and 2 s after the sixth, never more than 15 minutes, forgets a key 15 minutes after its last failure, and `Reset` clears it - all with a fake clock.
  QA scenarios: happy - test output saved to `.omo/evidence/task-4-humifocus-go.txt`. Failure - the malformed-hash and blocked-key cases named above, visible in the same `-v` output.
  Commit: Y | feat(auth): hash passwords with argon2id / feat(auth): add login tokens / feat(auth): throttle failed logins
  Recommended task executor category: unspecified-low - small, well-specified security helpers.

- [ ] 5. Embed and serve the frontend build
  What to do: `internal/web/embed.go` (`//go:embed all:dist`, `FS()` returning `fs.Sub(dist, "dist")`), committed `internal/web/dist/.gitkeep`, and `internal/web/handler.go` with `Handler(fsys fs.FS) http.Handler` per contract J, including the MIME registrations and the 503 when `index.html` is missing.
  Must NOT do: read from disk at runtime; serve the HTML shell for `/api/` paths; use build tags.
  Closes: GAP-6
  Parallelization: Wave 3 | Blocked by: 2 (module) | Blocks: 12
  References: contract J; https://pkg.go.dev/embed (`all:` keeps `_app`; a pattern must match one file); https://pkg.go.dev/io/fs#Sub; reference only: `naruto/internal/web/spa.go`.
  Acceptance criteria (agent-executable): `go test -race ./internal/web/` passes with `fstest.MapFS` cases for: `/_app/immutable/x.js` has `Cache-Control: public, max-age=31536000, immutable`; `/` and `/service-worker.js` have `no-cache`; `/analytics` returns the index body with 200; `/api/nope` returns 404 with `{"error":"not_found"}`; `POST /` returns 405 with `Allow: GET, HEAD`; `/manifest.webmanifest` has `Content-Type: application/manifest+json`; `/a.woff2` has `font/woff2`; an FS without `index.html` returns 503 with `frontend not built: run make frontend`. `go build ./...` passes on a clean checkout with only `.gitkeep` in `dist`.
  QA scenarios: happy - test output saved to `.omo/evidence/task-5-humifocus-go.txt`. Failure - the 404, 405 and 503 cases above in the same output.
  Commit: Y | feat(web): embed the frontend build / feat(web): serve the app shell with cache headers
  Recommended task executor category: unspecified-low - one small handler with table tests.

- [ ] 6. Copy the SvelteKit app from `firebase` into `web/` and make it build there
  What to do: Commit 1, a pure copy: `mkdir -p web`, then `git archive $OLD src static package.json pnpm-lock.yaml pnpm-workspace.yaml .npmrc tsconfig.json vite.config.ts eslint.config.js prettier.config.js .prettierignore | tar -x -C web`, then remove `web/src/lib/AGENTS.md`. Commit 2, the smallest edits that make `pnpm lint`, `pnpm check` and `PUBLIC_FIREBASE_CONFIG= pnpm build` pass inside `web/`: add `web/.gitignore` (`node_modules`, `/build`, `/.svelte-kit`, `vite.config.*.timestamp-*`), drop the `timetable` script from `package.json`, drop `scripts` from `tsconfig.json`'s `include`, and in `vite.config.ts` add `strict: true`, `paths: { relative: false }` and the `/api` proxy of contract I. Commit 3: extend the `Makefile` with a top line `export PUBLIC_FIREBASE_CONFIG =` (an empty value the copied build and type-check accept; todo 19 removes it) and the targets `frontend`, `build`, `lint-web`, `lint-scripts` (skips cleanly while there are no scripts or workflows), `lint`, `check`, `dev`, `dev-web`, `dist` per contract C. Commit 4: `.vscode/extensions.json` from the old one plus `golang.go`.
  Must NOT do: change any component, style or logic in commit 1; copy `scripts/prayer-timetable.ts`, `firebase.json`, `.firebaserc.example`, `firestore.rules`, `.env.example`, `.node-version` or `.github/`; upgrade any dependency.
  Closes: GAP-1
  Parallelization: Wave 3 | Blocked by: 2 (Makefile, ignore rules) | Blocks: 8, 9, 11, 19
  References: ticket note "prefer to copy the frontend codes"; old `package.json`, `vite.config.ts:5-19`, `eslint.config.js:9` (resolves `.gitignore` beside the config), `tsconfig.json`, `.prettierignore`; old `AGENTS.md` gotcha: an empty `PUBLIC_FIREBASE_CONFIG` is accepted, unset fails.
  Acceptance criteria (agent-executable): `git diff --name-status $OLD:src <commit 1>:web/src` prints exactly `D	lib/AGENTS.md`; `make check` exits 0; after `make frontend`, `test -f internal/web/dist/index.html` and `git status --short` is empty; `make build && bin/humifocus version` prints `humifocus dev`.
  QA scenarios: happy - the commands above saved to `.omo/evidence/task-6-humifocus-go.txt`. Failure - `cd web && env -u PUBLIC_FIREBASE_CONFIG pnpm build` fails with the "must be set" message, proving the copied validation still runs; saved to `.omo/evidence/task-6-unset-humifocus-go.txt`.
  Commit: Y | chore(web): copy the sveltekit app from the firebase branch / build(web): build the copied app inside web / build: build and embed the frontend from make / chore: recommend editor extensions
  Recommended task executor category: unspecified-low - mechanical copy plus a handful of config edits.

- [ ] 7. SQLite store: open, migrate, and the queries for users, logins, projects, sessions and the timer
  What to do: `internal/store` with `Open(ctx, path)` (DSN, pool and migration rules of contract E), `migrations/0001_init.sql` (the schema of contract E, embedded), `ids.go`, and methods: `CreateUser`, `UserByEmail`, `UserByID`, `ListUsers`, `SetPassword` (also deletes that user's logins), `DeleteUser`, `SetTimezone`, `SetCity`, `Revisions(ids)`; `CreateLogin`, `LoginUser(tokenHash, now)`, `ExtendLogin`, `DeleteLogin`, `PurgeLogins(now)`; `CreateProject`, `UpdateProject`, `ListProjects` (with `LoggedMs`); `UpsertSession`, `SessionsBetween(user, from, to)`; `Timer(user)`, `PutTimer`, `DeleteTimer`; and `Mutate(ctx, userID, fn)` that runs `fn` in one transaction and increments `users.revision` once when `fn` reports a change. Typed errors `ErrNotFound`, `ErrEmailTaken`. Adds `modernc.org/sqlite`; let `go mod tidy` choose `modernc.org/libc` and never bump it by hand.
  Must NOT do: add a foreign key from `timers` or `sessions` to `projects`; use an ORM or a migration library; open more than one connection; write SQL outside this package.
  Closes: GAP-8, GAP-1
  Parallelization: Wave 4 | Blocked by: 3 (timer types), 4 (go.mod is written in turn) | Blocks: 10, 12-17
  References: contract E; old `firestore.rules:17-59` (shapes); old `src/lib/app.svelte.ts:44-96` (types), `:495-507` (history survives a deleted project); https://pkg.go.dev/modernc.org/sqlite (driver `sqlite`, `_pragma`, `_txlock`, bounded pool); https://sqlite.org/pragma.html#pragma_user_version.
  Acceptance criteria (agent-executable): `go test -race ./internal/store/` passes, each test on a file in `t.TempDir()`, with cases for: a fresh file ends at `user_version` 1 and reopening changes nothing; `journal_mode` is `wal` and `foreign_keys` is 1; a file with `user_version` 99 is refused; two `Open` calls racing on one fresh file both succeed; emails are unique ignoring case and surrounding spaces; `DeleteUser` removes that user's logins, projects, sessions and timer and leaves another user's rows; `UpsertSession` on an existing `(user, start)` replaces it; deleting a project leaves its sessions; `LoggedMs` sums a project's sessions; `SessionsBetween` includes `from` and excludes `to`; `Mutate` raises the revision by exactly 1 on a change and by 0 otherwise; an expired login is not returned; `PurgeLogins` removes only expired rows.
  QA scenarios: happy - `go test -race -v ./internal/store/` saved to `.omo/evidence/task-7-humifocus-go.txt`. Failure - the refused newer database and the duplicate email cases in the same output.
  Commit: Y | feat(store): open sqlite and apply embedded migrations / feat(store): users and logins / feat(store): projects and sessions / feat(store): the running timer and revisions
  Recommended task executor category: unspecified-high - a multi-file data layer with concurrency and migration cases.

- [ ] 8. Bundle the fonts instead of loading them from Google
  What to do: in `web/`, `pnpm add @fontsource/ibm-plex-mono @fontsource-variable/manrope`; in `src/routes/+layout.svelte` remove the two `preconnect` links and the Google Fonts stylesheet link and import `@fontsource/ibm-plex-mono/200.css`, `/300.css`, `/400.css` and `@fontsource-variable/manrope`; in `src/app.css` make `--sans` start with `'Manrope Variable', Manrope`.
  Must NOT do: change any weight, size or other style; add other font packages.
  Closes: GAP-6
  Parallelization: Wave 4 | Blocked by: 6 (web builds) | Blocks: 11 (same layout and package files)
  References: old `src/routes/+layout.svelte:26-31`; old `src/app.css:12-13`; weights in use: mono 200, 300, 400 and sans 400, 500, 600; https://fontsource.org/docs/getting-started/install (both packages are OFL-1.1).
  Acceptance criteria (agent-executable): `make lint-web` exits 0; after `make frontend`, `find web/build -name '*.woff2' | wc -l` is greater than 0 and `grep -rlE "IBM Plex Mono" web/build/_app/immutable/assets/` finds a CSS file.
  QA scenarios: happy - the commands above saved to `.omo/evidence/task-8-humifocus-go.txt`. Failure - `grep -rE "fonts\.(googleapis|gstatic)\.com" web/build web/src` exits 1 (no match); saved to `.omo/evidence/task-8-cdn-humifocus-go.txt`. The in-browser font check runs in todo 19.
  Commit: Y | build(web): add fontsource packages / feat(web): serve fonts from the app instead of google
  Recommended task executor category: quick - two files and one install.

- [ ] 9. Remove prayer timetable import from the copied frontend
  What to do: in `web/src/lib/`: delete `timetable.ts`; in `prayer.ts` drop the `Timetable` import and the `timetables` parameters, `Place.timetable` and `placeNames`' `uploaded` argument, so `findPlace(name)` returns the named built-in city or the default city, `Place.method` is a `string`, and `Place.times(date)` always returns calculated times; drop the header comment's Firestore sentence on `citySlug` and delete `citySlug` if nothing uses it. In `app.svelte.ts` remove `timetables`, `timetableCities`, `uploadTimetable`, the `prayerTimetables` and `prayerCities` listeners, the `timetable.js` import and the now unused Firestore imports; `pending` becomes `['user', 'projects', 'sessions']`. In `components/PrayerDialog.svelte` remove the upload button, the hidden file input, `upload()`, `uploadError`, `uploadedOn`, `fileInput`, both timetable notes and the `.note` styles; the subtitle shows `{place.name} · {place.method} · UTC±N`; the city menu lists `Object.keys(CITIES)` with each method. In `routes/+page.svelte` call `findPlace(app.city)` and drop the "No timetable" branch.
  Must NOT do: change the calculation in `prayerTimes`, the built-in `CITIES`, `nextPrayer`, `nearestCity` or "Use my location"; add the feature flag yet (todo 19).
  Closes: GAP-7
  Parallelization: Wave 4 | Blocked by: 6 (files exist) | Blocks: 19 (same state file)
  References: owner: "remove the import prayer timetable part, and mark it as out of scope"; old `src/lib/prayer.ts:99-135`, `src/lib/timetable.ts`, `src/lib/app.svelte.ts:133-136, 219-246, 288-295, 332-348`, `src/lib/components/PrayerDialog.svelte:14, 27, 33, 90-110, 127, 180-211, 254-265`, `src/routes/+page.svelte:19-24, 52-60`.
  Acceptance criteria (agent-executable): `make lint-web` exits 0 (svelte-check proves no dangling reference); `test ! -e web/src/lib/timetable.ts`; `PUBLIC_FIREBASE_CONFIG= make frontend` exits 0.
  QA scenarios: happy - the commands above saved to `.omo/evidence/task-9-humifocus-go.txt`. Failure - none can be driven yet without a backend; the browser check that the dialog shows a month of times and has no upload control runs in todo 19 (scenario "prayer").
  Commit: Y | refactor(web): drop prayer timetable uploads
  Recommended task executor category: unspecified-low - deletions across four files guided by the type checker.

- [ ] 10. Configuration and the `user` commands
  What to do: `internal/config` with one `Config` struct, `Register(fs *flag.FlagSet, groups...)` and `Load` implementing the table of contract D (flag over environment over default; `--timezone` validated with `time.LoadLocation`; `--log-level` one of debug, info, warn, error; builds the `slog` logger). `internal/cli/user.go` registering `user` with `add`, `list`, `passwd`, `remove` per contract D: `list` prints one `email<TAB>created (RFC 3339)` line per user ordered by email; `add` and `passwd` read the password from the first stdin line with `--password-stdin`, or prompt twice with `term.ReadPassword` when stdin is a terminal. Adds `golang.org/x/term`.
  Must NOT do: accept a password as a flag or argument; print a password or hash; create a user through HTTP.
  Closes: GAP-8
  Parallelization: Wave 5 | Blocked by: 7 (store), 4 (hashing) | Blocks: 12, 16, 17
  References: contracts D, H; https://pkg.go.dev/flag#NewFlagSet; https://pkg.go.dev/golang.org/x/term#ReadPassword; old README "Set up Firebase" step 2 (invite-only, accounts added by the owner).
  Acceptance criteria (agent-executable): `go test -race ./internal/config/ ./internal/cli/` passes with cases for: flag beats environment beats default for every row of contract D; an unknown timezone or log level returns exit 2; `user add` then `user list` shows the email; a second `add` of the same email exits 1 with `already exists` on stderr; a 7-character password exits 1; `passwd` makes the old password fail and the new one verify, and removes that user's logins; `remove` of an unknown email exits 1; stdin that is not a terminal without `--password-stdin` exits 2 and names the flag.
  QA scenarios: happy - with a temp database: `printf 'correct horse battery\n' | bin/humifocus user add --email qa@example.com --password-stdin --db $D && bin/humifocus user list --db $D`, saved to `.omo/evidence/task-10-humifocus-go.txt`. Failure - `printf 'short\n' | bin/humifocus user add --email b@example.com --password-stdin --db $D; echo $?` prints an error and `1`; `bin/humifocus user add --email c@example.com --db $D < /dev/null; echo $?` prints `2`; saved to `.omo/evidence/task-10-fail-humifocus-go.txt`.
  Commit: Y | feat(config): read flags and environment / build: add golang.org/x/term / feat(cli): manage accounts from the command line
  Recommended task executor category: unspecified-low - flag plumbing and four small commands.

- [ ] 11. App identity for an installable app: icon, manifest, meta tags
  What to do: first get three sRGB hex values from the theme: LIGHT_BG (`--bg` in the light theme), DARK_BG (`--bg` in the dark theme) and ACCENT (`--accent` in the dark theme). Convert each `oklch(...)` value in a Chromium page (Playwright on `about:blank`: fill a 1 by 1 canvas with the value and read the pixel). Write `web/static/icon.svg`: a 512 by 512 square filled DARK_BG with a centred circle of radius 132 filled ACCENT. Add `@vite-pwa/assets-generator` as a dev dependency and the script `"icons": "pwa-assets-generator --preset minimal-2023 static/icon.svg"`; run it once and commit its output in `web/static/` (`pwa-64x64.png`, `pwa-192x192.png`, `pwa-512x512.png`, `maskable-icon-512x512.png`, `apple-touch-icon-180x180.png`, `favicon.ico`); if pnpm refuses to run `sharp`'s install script, add `sharp` to `onlyBuiltDependencies` in `web/pnpm-workspace.yaml`. Write `web/static/manifest.webmanifest`: `name` and `short_name` "HumiFocus", `description` "A simple focus timer for people who constantly switch context.", `id`, `start_url` and `scope` all `/`, `display` `standalone`, `background_color` and `theme_color` LIGHT_BG, and icons 64, 192, 512 with purpose `any` plus the maskable 512. In `web/src/app.html` add `<link rel="manifest">`, the `favicon.ico` and `icon.svg` icon links, the apple touch icon link, two `theme-color` metas (LIGHT_BG for light, DARK_BG for dark, by `media`), and `apple-mobile-web-app-title`. In `+layout.svelte` remove the favicon import and its `<link>`; delete `web/src/lib/assets/favicon.svg`.
  Must NOT do: add a custom install button or splash screens; change any screen; use the Svelte logo anywhere.
  Closes: GAP-5
  Parallelization: Wave 5 | Blocked by: 8 (same layout and package files) | Blocks: 19, 20
  References: contract I (PWA); old `src/app.html`; old `src/routes/+layout.svelte:3, 25`; old `src/lib/assets/favicon.svg` (the Svelte logo); old `src/app.css:3-9, 19-26` (`--bg` and `--accent` in both themes); https://vite-pwa-org.netlify.app/assets-generator/cli (preset `minimal-2023` output names).
  Acceptance criteria (agent-executable): `make lint-web` exits 0; after `make frontend`: `jq -e '.display=="standalone" and .start_url=="/" and (.icons|length)==4 and (.theme_color|test("^#[0-9a-f]{6}$"))' web/build/manifest.webmanifest` exits 0; every `src` in the manifest and every icon `href` in `web/build/index.html` exists as a file in `web/build`; `file web/build/pwa-512x512.png` reports 512 x 512.
  QA scenarios: happy - the commands above saved to `.omo/evidence/task-11-humifocus-go.txt`, plus `.omo/evidence/task-11-icon-humifocus-go.png` (a copy of `pwa-512x512.png`). Failure - `grep -r "svelte-logo" web/src web/static` exits 1; saved to the same text file. Installability in a browser is checked in todo 20.
  Commit: Y | feat(web): add the humifocus icon / build(web): generate pwa icons from the icon / feat(web): add a web app manifest and icon links
  Recommended task executor category: visual-engineering - icon and manifest assets for the app's identity.

- [ ] 12. HTTP server, sign-in and sign-out
  What to do: `internal/api` with `New(Deps) *Server` and `Handler()`: a `net/http.ServeMux` with method patterns, wrapped by request logging (method, path, status, duration; never bodies or cookies), panic recovery to a 500 JSON error, `http.NewCrossOriginProtection()`, the 64 KiB body cap and the JSON content-type rule of contract G; helpers `writeJSON`, `writeError`, `decode`; `requireUser` middleware (cookie to login row to user, sliding expiry per contract H, 401 `unauthorized` otherwise); `POST /api/login` (dummy verify for unknown emails, throttle by email and by client IP, sets the cookie, answers `{"user":{"id","email"}}` for now), `POST /api/logout`; unknown `/api/` paths answer 404 JSON; everything else goes to `web.Handler(web.FS())`. `internal/cli/server.go` registers `server`: load config, open the store, serve with `ReadHeaderTimeout` 10 s, cancel the base context then `Shutdown` within 10 s on SIGINT or SIGTERM, log the address, and warn when `--secure-cookies` is off on a non-loopback address.
  Must NOT do: add CORS headers; set `WriteTimeout` on the server (the event stream is long-lived); log secrets; register a health endpoint.
  Closes: GAP-1, GAP-8
  Parallelization: Wave 6 | Blocked by: 10 (config, users), 5 (static handler) | Blocks: 13
  References: contracts D, G, H, J; https://pkg.go.dev/net/http#CrossOriginProtection; https://pkg.go.dev/net/http#Server.Shutdown; https://pkg.go.dev/os/signal#NotifyContext; old `src/lib/components/SignIn.svelte:7-15` (the messages the client must be able to tell apart).
  Acceptance criteria (agent-executable): `go test -race ./internal/api/ ./internal/cli/` passes with `httptest` cases for: a correct login returns 200 and a cookie that is `HttpOnly`, `SameSite=Lax`, `Path=/`, `Max-Age` of 90 days, with `Secure` only when configured; a wrong password and an unknown email return the same 401 body; the fifth failure onwards returns 429 with `Retry-After`; logout returns 204, clears the cookie and makes it useless; `POST /api/login` with `Sec-Fetch-Site: cross-site` returns 403; a body without `Content-Type: application/json` returns 415; a 70 KiB body returns 400; `/api/nope` returns 404 JSON; a login with under 89 days left is extended; the client IP comes from `RemoteAddr` unless proxy headers are trusted; SIGTERM makes `server` return 0.
  QA scenarios: happy - start the QA server, `curl -si -c jar -H 'Content-Type: application/json' -d '{"email":"qa@example.com","password":"correct horse battery"}' $URL/api/login` shows 200 and the cookie, then `curl -si -b jar -X POST $URL/api/logout` shows 204; saved to `.omo/evidence/task-12-humifocus-go.txt`. Failure - the same login with a wrong password shows 401 `invalid_credentials`; `kill -TERM` the server and `wait` shows exit status 0; saved to `.omo/evidence/task-12-fail-humifocus-go.txt`.
  Commit: Y | feat(api): add the http server skeleton and middleware / feat(api): sign in and out with a session cookie / feat(cli): add the server command with clean shutdown
  Recommended task executor category: unspecified-high - a new HTTP layer with security-relevant middleware.

- [ ] 13. State, projects, timezone, city and sessions endpoints
  What to do: add `store.State(ctx, userID, now, defaultLoc, opts)` which, in one write transaction, applies the rollover of contract F (through `internal/timer`) and builds the State of contract G; this rollover helper is shared by every later write. Handlers: `GET /api/state`; `POST /api/projects`, `PUT /api/projects/{id}`, `DELETE /api/projects/{id}` (contract F DeleteProject); `PUT /api/timezone`; `PUT /api/city` registered only when prayer features are on; `GET /api/sessions?from=&to=` (finished sessions in range plus the running one through `SessionOf` with `"live":true`). `POST /api/login` now answers the full State. Validation per contract G. The server takes its clock as `func() time.Time` so tests drive time.
  Must NOT do: return another user's rows (every query is scoped by the user id from the cookie, never from the request); let a project id from the client be anything but a path lookup; compute days with the server's zone when the user has one.
  Closes: GAP-1, GAP-4, GAP-7
  Parallelization: Wave 7 | Blocked by: 12 (server, middleware) | Blocks: 14
  References: contracts E, F, G; old `src/lib/app.svelte.ts:164-183` (`allSessions`), `:268` (order by `createdAt`), `:486-507` (save and delete project); old `src/routes/projects/+page.svelte:9, 12` (totals, palette index); old `src/routes/analytics/+page.svelte:6, 16-21` (90-day window); old `firestore.rules:37, 41-49`.
  Acceptance criteria (agent-executable): `go test -race ./internal/api/ ./internal/store/` passes with a fake clock for: a new user's State has `timer` null, empty lists, `features.prayer` false and the server zone; a created project appears last with `loggedMs` 0; names of 0 or 201 characters and the color `red` return 422; updating or deleting a project of another user returns 404; deleting a project with sessions keeps them and its `loggedMs` no longer appears; deleting the running timer's project closes the timer into a session; `PUT /api/timezone` with `Mars/Olympus` returns 422 and with `Asia/Jakarta` changes `user.timezone`; `PUT /api/city` returns 404 without the flag and stores the city with it; a session 92 days old is absent from State and present in its project's `loggedMs`; a timer started at 23:50 user time is gone from a State read at 00:05 and one session ends exactly at that midnight; `/api/sessions` includes `from`, excludes `to`, and reports the running session with `live` true; a missing or non-numeric `from` returns 400; every State carries `now` and a revision that rose by 1 per write.
  QA scenarios: happy - against the QA server with a cookie jar: create two projects, `GET /api/state`, check with `jq -e '.projects|length==2'`; saved to `.omo/evidence/task-13-humifocus-go.json`. Failure - `curl -s -o /dev/null -w '%{http_code}' $URL/api/state` without a cookie prints `401`; `PUT /api/city` on a server started without the flag prints `404`; saved to `.omo/evidence/task-13-fail-humifocus-go.txt`.
  Commit: Y | feat(api): serve the signed-in state / feat(api): create, edit and delete projects / feat(api): store the user's timezone / feat(api): list sessions for a time range / feat(api): store the prayer city behind the feature flag
  Recommended task executor category: unspecified-high - several endpoints over one shared transaction.

- [ ] 14. Timer endpoints with the seen check
  What to do: `store.TimerOp(ctx, userID, now, loc, seen *int64, op)` that, in one write transaction, applies the rollover, compares `seen` with the stored timer per contract F, runs the `internal/timer` operation, writes the timer and any closed session, raises the revision only on a change, and returns the fresh State. Handlers for `POST /api/timer/start`, `/pause`, `/notes/add`, `/notes/edit`, `/notes/remove` per contract G; a mismatch answers 409 `stale_timer` with the fresh State in the body and writes nothing.
  Must NOT do: trust a time, a note timestamp or a session length from the client; write a timer outside `TimerOp`; skip the seen check on any of the five routes.
  Closes: GAP-2, GAP-4
  Parallelization: Wave 8 | Blocked by: 13 (state, rollover) | Blocks: 15-19
  References: contracts F, G; old `src/lib/app.svelte.ts:355-383` (why the check exists), `:385-433`, `:459-484`; old `src/lib/AGENTS.md` "Timer and session invariants"; Shinobi ticket HUMI-2 (the bug this rule prevents).
  Acceptance criteria (agent-executable): `go test -race ./internal/api/ ./internal/store/` passes with a fake clock for: start with `seen` null creates a timer; a second start with `seen` null returns 409 and leaves timer, sessions and revision unchanged; switching projects after 10 minutes writes one session of 600000 ms and a new timer; switching after 999 ms writes no session; start on the running project is a 200 no-op with an unchanged revision; an unknown project returns 404; pause then resume 5 minutes later then switch 5 minutes after that gives a session whose `totalMs` leaves out the pause; pause while paused is a no-op; two notes added in the same millisecond get distinct `at`; edit keeps `at` and order; remove deletes exactly one; empty or 1001-character text returns 422; a pause sent with the `seen` of a timer that rolled over at midnight returns 409 and the State shows `timer` null with the session closed at midnight; two start requests racing with the same `seen` end with exactly one 200 and one 409.
  QA scenarios: happy - against the QA server: start, add a note, pause, resume, switch, then `GET /api/state` and check one session with the note; saved to `.omo/evidence/task-14-humifocus-go.json`. Failure - replay the first start with `"seen":null` and show `409` with `stale_timer`; saved to `.omo/evidence/task-14-stale-humifocus-go.txt`.
  Commit: Y | feat(store): change the timer only while it is the one seen / feat(api): start, switch and pause the timer / feat(api): add, edit and remove session notes
  Recommended task executor category: deep-low - the concurrency-sensitive core, settled by the old code and the rules package.

- [ ] 15. Live change stream
  What to do: `internal/api/events.go` with a hub (`Subscribe(userID) (ch, cancel)`, `Notify(userID)`, `Run(ctx)`) and `GET /api/events` per contract G: on connect send `event: change` with the current revision; send it again whenever the revision moves; `: ping` every 25 s; flush through `http.ResponseController`; clear the write deadline; end when the request or the server's base context ends. Every handler that changed something calls `Notify`. `Run` also reads `store.Revisions` for the subscribed users on a ticker (1 s; the interval and the ping interval are fields, so tests set them small) and notifies on a difference, so writes from another process arrive.
  Must NOT do: send state in the stream (the client refetches); keep a stream open past shutdown; buffer unboundedly for a slow client (a subscriber channel holds one pending signal).
  Closes: GAP-3
  Parallelization: Wave 9 | Blocked by: 14 (writes to announce) | Blocks: 19
  References: contract G (Events); https://html.spec.whatwg.org/multipage/server-sent-events.html; https://pkg.go.dev/net/http#ResponseController; MDN note on six connections per origin over HTTP/1.1 (why the client closes the stream in hidden tabs); old `src/lib/app.svelte.ts:206-301` (what the listeners did).
  Acceptance criteria (agent-executable): `go test -race ./internal/api/` passes for: the response has `Content-Type: text/event-stream`, `Cache-Control: no-cache`, `X-Accel-Buffering: no`; the first frame is `event: change` with the current revision; a project created through the API produces a second `change` frame; a write for another user produces none; raising a user's revision directly in the store (as a separate worker would) produces a frame after the poll interval; a ping frame arrives after the ping interval; cancelling the base context ends the handler and `Shutdown` returns; a request without a cookie gets 401.
  QA scenarios: happy - against the QA server: `curl -sN -b jar $URL/api/events > stream.txt &`, create a project with a second `curl`, then show `stream.txt` holds two `event: change` frames; saved to `.omo/evidence/task-15-humifocus-go.txt`. Failure - with the stream still open, `kill -TERM` the server and show it exits with status 0; saved to `.omo/evidence/task-15-shutdown-humifocus-go.txt`.
  Commit: Y | feat(api): stream change signals to signed-in devices
  Recommended task executor category: unspecified-high - a long-lived handler with shutdown and cross-process cases.

- [ ] 16. Worker: close overnight timers, purge logins; `worker` and `all` commands
  What to do: `store.TimerUsers(ctx)` returning the id of every user who has a timer (at most one row per user). `internal/worker` with `Run(ctx, deps)`: every `Interval` (default 30 s) run the rollover for those users with the same store code path the API uses (it does nothing for a timer whose day has not ended), and every hour `PurgeLogins`; one pass runs at start; errors are logged and the loop continues. `internal/cli/worker.go` registers `worker` (no HTTP); `internal/cli/all.go` registers `all`, running the server and the worker in one process under one context so the first to fail or a signal stops both; move what `server` and `all` share into a helper in `server.go`.
  Must NOT do: start a second timer rule implementation; sleep in tests (drive `RunOnce` with a fake clock); open HTTP from `worker`.
  Closes: GAP-4, GAP-8
  Parallelization: Wave 9 | Blocked by: 14 (shared rollover) | Blocks: 21, 23
  References: contracts D, F; ticket: "a single independent binary is expected to run server or worker or both"; old `src/lib/app.svelte.ts:435-457` (`endDay`), `:589-618` (the client-side rollover this replaces); old README: "A timer left running overnight counts up to midnight once the app is next opened online".
  Acceptance criteria (agent-executable): `go test -race ./internal/worker/ ./internal/cli/` passes with a fake clock for: a timer started at 23:50 in the user's zone is still there at 23:59 and, after `RunOnce` at 00:01, is gone with a session ending at that midnight and the user's revision raised; a user in another zone whose midnight has not come is untouched; a paused timer is closed with its counted time only; a timer that counted under a second is deleted with no session; expired logins are purged and live ones kept; a store error on one user does not stop the pass; `all` returns 0 on SIGTERM.
  QA scenarios: happy - insert, with `sqlite3`, a timer for the QA user whose `started_at` is 30 hours ago into a temp database; run `bin/humifocus worker --db $D` for 3 seconds; then `sqlite3 $D 'select count(*) from timers; select count(*) from sessions'` prints `0` and `1`; saved to `.omo/evidence/task-16-humifocus-go.txt`. Failure - `bin/humifocus all --addr 127.0.0.1:$P --db $D` on a port already in use exits non-zero with the bind error on stderr and leaves no process behind; saved to `.omo/evidence/task-16-fail-humifocus-go.txt`.
  Commit: Y | feat(worker): close timers left running past midnight / feat(worker): purge expired logins / feat(cli): add the worker and all commands
  Recommended task executor category: unspecified-high - background loop plus process wiring.

- [ ] 17. Firestore export script and the `import` command
  What to do: `scripts/export_firestore.sh EMAIL PASSWORD > export.json`: POSIX `sh` with `set -eu`, needs `curl` and `jq`, reads `FIREBASE_API_KEY` and `FIREBASE_PROJECT_ID`; base URLs default to Google's and can be overridden with `FIREBASE_AUTH_URL` and `FIREBASE_FIRESTORE_URL` (for tests); signs in, reads the user document, all projects ordered by `createdAt` and all sessions ordered by `start` through `runQuery`, and prints the file of contract K; errors go to stderr with stdout empty. `internal/importer` reads and validates that file and writes it in one transaction per contract K. `internal/cli/import.go` registers `import --email --file [--replace]`; it prints `imported N projects and M sessions` on success. `scripts/export_firestore_test.go` runs the script against an `httptest` server that returns canned Firestore answers.
  Must NOT do: import a running timer; change project ids; write anything when validation fails; require Firebase for anything but this script.
  Closes: GAP-9
  Parallelization: Wave 9 | Blocked by: 14 (store writes, validation) | Blocks: 23
  References: contract K; owner: "start empty, but prepare the simple script to import"; old `scripts/firebase.sh:16-47` (sign-in, `runQuery`, the Firestore value shapes `stringValue`, `integerValue`, `arrayValue.values[].mapValue.fields`); old `scripts/fetch_metrics.sh:51-64`; old `firestore.rules:35-59`.
  Acceptance criteria (agent-executable): `go test -race ./internal/importer/ ./internal/cli/ ./scripts/` passes for: a valid file imports and `GET /api/state` shows the projects with their original ids, order and `loggedMs`; sessions keep `start`, `end`, `totalMs` and notes; importing into a user who has data exits 1 and changes nothing; `--replace` swaps the data; an unknown email exits 1; a file with a bad color, a session whose `end` is before `start`, or `version` 2 exits 1 and writes nothing; the script against the fake Firestore prints JSON that the importer accepts; the script without `FIREBASE_API_KEY` exits non-zero with empty stdout. `shellcheck scripts/export_firestore.sh` exits 0.
  QA scenarios: happy - write a two-project, three-session file by hand, run `bin/humifocus import --email qa@example.com --file f.json --db $D`, then show the State through `curl`; saved to `.omo/evidence/task-17-humifocus-go.txt`. Failure - run the same import again and show exit status 1 and the unchanged counts; saved to `.omo/evidence/task-17-fail-humifocus-go.txt`.
  Commit: Y | feat(importer): load an exported history into sqlite / feat(cli): add the import command / feat(scripts): export a firestore account to json
  Recommended task executor category: unspecified-high - a format bridge with a shell script, a Go reader and a fake upstream.

- [ ] 18. Port the n8n scripts to the new API
  What to do: `scripts/humifocus.sh` (sourced helper replacing `firebase.sh`): `fail`, `sign_in EMAIL PASSWORD` (requires `HUMIFOCUS_URL`; logs in with a cookie jar from `mktemp`; installs a `trap` that calls `POST /api/logout` and deletes the jar on exit), `api_get PATH` (fails with the server's error code on a non-2xx answer), `list_projects` (from `/api/state`, printing `[{id,name,color}]`). `scripts/fetch_projects.sh EMAIL PASSWORD` and `scripts/fetch_metrics.sh PROJECT_ID EMAIL PASSWORD DAY`: keep the old argument order, the BSD and GNU `date` handling, the `today|yesterday|YYYY-MM-DD` rules in the caller's `TZ`, the "deleted project keeps its history" rule and the exact output shape; sessions come from `/api/sessions?from=<ms>&to=<ms>`. `scripts/fetch_test.go` runs both against a real server from `httptest` with a seeded store.
  Must NOT do: change argument order or output keys; print anything on stdout when failing; leave a login row or a temp file behind; use bashisms.
  Closes: GAP-10
  Parallelization: Wave 9 | Blocked by: 14 (`/api/sessions` with the live session) | Blocks: 21, 23
  References: old `scripts/firebase.sh`, `scripts/fetch_projects.sh`, `scripts/fetch_metrics.sh:10-85` (port line by line; the output object is at `:69-85`); old README "Fetch projects and metrics"; old `AGENTS.md` gotcha on shell scripts (POSIX `sh`, `set -eu`, BSD and GNU `date`, errors on stderr).
  Acceptance criteria (agent-executable): `go test -race ./scripts/` passes for: `fetch_projects.sh` prints the seeded projects as `[{id,name,color}]` in creation order; `fetch_metrics.sh` for a day with two sessions of one hour prints `{"date":..., "project":{"id","name"}, "hours":2, "totalMs":7200000, "sessions":2, "notes":[{"at":"<UTC ISO seconds>","text":...}]}` with exactly those keys; a day with no sessions prints zeros; a deleted project with sessions reports the name `Deleted project`; an unknown id with no sessions exits non-zero with empty stdout; a wrong password exits non-zero with empty stdout; a running session is counted and `sessions` includes it; `DAY` `2026-02-30` is rejected; after each run the `logins` table is empty. `shellcheck scripts/*.sh` exits 0.
  QA scenarios: happy - against the QA server with seeded sessions: `HUMIFOCUS_URL=$URL TZ=Asia/Jakarta scripts/fetch_metrics.sh $PID qa@example.com 'correct horse battery' today | jq .`; saved to `.omo/evidence/task-18-humifocus-go.json`. Failure - the same call with `HUMIFOCUS_URL` unset prints the error on stderr, nothing on stdout, and a non-zero status; saved to `.omo/evidence/task-18-fail-humifocus-go.txt`.
  Commit: Y | feat(scripts): read projects and daily metrics from the humifocus api
  Recommended task executor category: unspecified-low - a faithful port of two short scripts with tests.

- [ ] 19. Swap the frontend's data layer from Firebase to the API
  What to do: add `web/src/lib/api.ts` (the only `fetch` caller; typed functions for every route of contract G; a result type that separates success, `stale` with its State, `unauthorized`, `network`, and other HTTP errors). Rewrite `web/src/lib/app.svelte.ts` per contract I, keeping the names and comments that still hold: `connect()` applies the cached state then fetches; one `apply(state)` replaces `user`, `features`, `city`, `timer`, `projects`, `sessions`, the clock offset and the cache, drops `selected` when a timer runs or its project is gone, and re-selects the rolled-over timer's project; `#act(seen, call)` keeps `busy` and `canAct` and applies the State of a 200 and of a 409; `pick`, `start`, `togglePause`, `addNote`, `editNote`, `removeNote`, `saveProject`, `deleteProject`, `setCity`, `signIn`, `signOut` call the API; `removeNote(note)` sends `note.at`; the event stream, visibility handling, timezone report and `online` rule of contract I replace the Firestore listeners, the minute save, `endDay`, the midnight timer and the `pagehide` and `online` saves; the 250 ms clock stays. `SignIn.svelte`: map `invalid_credentials` to "Incorrect email or password.", `too_many_attempts` to "Too many attempts. Try again in a few minutes.", a network failure to "Could not reach the server. Check your connection.", anything else to the generic message; drop the `firebase/app` import. `routes/projects/+page.svelte`: totals from `loggedMs` plus the running timer's `elapsed`; Save and Delete disabled while offline. `routes/+page.svelte` and `PrayerDialog.svelte`: render the prayer button and dialog only when `app.features.prayer`; the city menu is disabled while offline. `+layout.svelte`: update the "until Firebase restores the session" comment. Delete `web/src/lib/firebase.ts` and `web/src/env.ts`; remove the `firebase` dependency; remove the `export PUBLIC_FIREBASE_CONFIG =` line from the `Makefile`.
  Must NOT do: change any markup, class, style or visible string other than the ones named; call `fetch` outside `api.ts`; add a state library, a router change or a test framework; compute session lengths on the client beyond the existing `elapsed`.
  Closes: GAP-1, GAP-3, GAP-4, GAP-6, GAP-7
  Parallelization: Wave 10 | Blocked by: 15 (live sync to test against), 9 and 11 (same files settled) | Blocks: 20-23
  References: contracts G, I; the copied `web/src/lib/app.svelte.ts` in full (old lines: state `:119-183`, `connect` `:186-203`, listeners `:206-301`, `#act` `:364-383`, actions `:385-507`, save `:520-554`, module tail `:581-625`); old `src/lib/AGENTS.md` (the invariants to keep: one singleton, state replaced whole, `selected` device-local, theme in `localStorage`, read `allSessions` for display); `web/src/lib/components/*.svelte` and `web/src/routes/**` (callers of `app`).
  Acceptance criteria (agent-executable): `make check` exits 0 with no `PUBLIC_FIREBASE_CONFIG` in the environment; `grep -rIl -i firebase web/src web/package.json` prints nothing; `grep -rn "fetch(" web/src --include=*.ts --include=*.svelte` prints only lines in `web/src/lib/api.ts`; `go test -race ./...` still passes.
  QA scenarios (Playwright against `bin/humifocus all` with a temp database; each scenario saves a screenshot `.omo/evidence/task-19-<name>-humifocus-go.png` and a line in `.omo/evidence/task-19-humifocus-go.txt`):
  - happy "day": sign in; create project "Alpha" on `/projects`; pick it and press Start; the digits advance; add the note "first"; Pause then Resume; create "Beta" and switch to it; `/analytics` shows an Alpha session with the note and a Live Beta row; Export JSON downloads a file whose `sessions` has two entries; toggle the theme and reload - the theme and the running timer are still there.
  - happy "two-devices": a second browser context signed in as the same user shows the timer within 2 s of the first one starting it, and the first shows "paused" within 2 s of the second pausing.
  - happy "prayer": on the default server no prayer button exists; on a server started with `--enable-prayer-features` the button shows the next prayer, the dialog lists a month of times for Jakarta, picking Dubai survives a reload, and no upload control exists.
  - happy "fonts": every request during a full page load has the server's own origin, and `document.fonts.check('300 16px "IBM Plex Mono"')` is true.
  - failure "stale-device": context A shows no timer; context B starts one; before A's refetch (block `/api/events` and `/api/state` for A with request interception), A presses Start on another project - nothing is written (B's timer is unchanged in the database) and A's screen switches to B's timer from the 409 answer.
  - failure "wrong-password": the form shows "Incorrect email or password." and stays on the sign-in screen.
  - failure "offline": with the context set offline, the footer shows "Offline. The timer can change again once you are back online.", Pause is disabled, the day's totals stay visible; back online the controls work again.
  Commit: Y | feat(web): add the api client / feat(web): mirror state from the server instead of firestore / feat(web): sign in against the server / feat(web): take project totals from the server / feat(web): show prayer times only when the server enables them / build(web): remove firebase / build: build the frontend without firebase config
  Recommended task executor category: deep-low - one cohesive rewrite of the state module whose parts share the same invariants; do not split it.

- [ ] 20. Service worker and offline start
  What to do: `web/src/service-worker/index.ts` with `web/src/service-worker/tsconfig.json` (`{"extends": "$app/tsconfig/service-worker"}`), and `"exclude": ["src/service-worker"]` in `web/tsconfig.json`. The worker follows the SvelteKit docs example with these rules: cache name `humifocus-${version}`; on install, add every `immutable` and `assets` path from `$app/manifest` plus `/`, then `skipWaiting()`; on activate, delete other caches and `clients.claim()`; on fetch, ignore non-GET, other origins and any path starting with `/api/`; answer navigations with the network first and the cached `/` on failure; answer precached paths from the cache; let everything else go to the network. SvelteKit registers the worker by itself; if `web/build/index.html` holds no reference to `service-worker.js`, register it by hand as the "Manual registration" section of the SvelteKit docs shows. In `+layout.svelte`: when the document becomes visible call `registration.update()`; on `controllerchange`, reload once if a controller already existed when the page loaded.
  Must NOT do: cache any `/api/` response; add Workbox or a PWA plugin; show an update prompt or an install button; queue writes offline.
  Closes: GAP-5
  Parallelization: Wave 11 | Blocked by: 19 (cached state, layout settled), 11 (assets to precache) | Blocks: 23
  References: contract I (PWA, offline cache), contract J (`service-worker.js` served `no-cache`); https://svelte.dev/docs/kit/service-workers (the example, type safety, "Updating the service worker"); owner: "must be full PWA support".
  Acceptance criteria (agent-executable): `make check` exits 0; `test -f web/build/service-worker.js`; against the QA server, `curl -sI $URL/service-worker.js` shows `Cache-Control: no-cache` and a JavaScript content type, and `curl -sI $URL/manifest.webmanifest` shows `application/manifest+json`.
  QA scenarios (Playwright, Chromium, against `bin/humifocus all` on `127.0.0.1`; evidence `.omo/evidence/task-20-<name>-humifocus-go.png` and `.omo/evidence/task-20-humifocus-go.txt`):
  - happy "installable": after load, `navigator.serviceWorker.ready` resolves and `navigator.serviceWorker.controller` is set after one reload; `document.querySelector('link[rel=manifest]')` resolves to a manifest that fetches with 200; the cache `humifocus-<version>` contains `/`.
  - happy "offline start": sign in, start a timer, reload once, set the context offline, reload - the timer screen renders with the project name, today's totals and the offline message, and Pause is disabled; `/analytics` opens offline and lists today's session.
  - happy "update": copy the running binary aside first, then `make build VERSION=qa2` (this rebuilds the frontend, which gives the worker a new version string), restart the server from the new binary on the same port and database, bring the page to the foreground (dispatch `visibilitychange`) - within 10 s the page has reloaded once and `fetch('/api/state')` reports version `qa2`; it does not reload a second time.
  - failure "signed out offline": sign out, set the context offline, reload - the sign-in screen renders and no project name of the previous user is in the DOM or in `localStorage`.
  - failure "another user": sign in as A, sign out, sign in as B, go offline, reload - none of A's project names are in the DOM.
  Commit: Y | feat(web): cache the app with a service worker / feat(web): pick up a new release when the app comes to the front
  Recommended task executor category: unspecified-high - a small file with tricky lifecycle behavior that needs real-browser checks.

- [ ] 21. CI with parallel jobs
  What to do: `scripts/smoke.sh BINARY`: POSIX `sh`; creates a temp dir, adds a user through `--password-stdin`, starts `BINARY all` on `127.0.0.1:${SMOKE_PORT:-18080}`, waits for the port by polling `curl` (bounded to 10 s), then checks: `version` prints, `/` is 200 HTML, `/manifest.webmanifest` has `application/manifest+json`, `/service-worker.js` is 200, login returns 200, `/api/state` returns 200 with the cookie and 401 without; stops the server and cleans up; exits non-zero on the first failed check. `.github/workflows/ci.yml`: triggers `push` to `main`, `pull_request`, `workflow_call`; top-level `permissions: contents: read`; concurrency group `ci-${{ github.workflow }}-${{ github.ref }}` with `cancel-in-progress: ${{ github.event_name != 'workflow_dispatch' }}` (as the old file had, so a release is never cancelled); jobs, each `ubuntu-latest`, each starting with `actions/checkout@v7` and `jdx/mise-action@v5`:
  - `go-lint`: `make lint-go`
  - `go-test`: `make test`
  - `go-vuln`: `govulncheck ./...`
  - `web`: `make lint-web`
  - `scripts`: `make lint-scripts`
  - `build`: `make dist`, then `scripts/smoke.sh dist/humifocus_linux_amd64`, then `docker run --rm -v "$PWD:/w" -w /w alpine:3 sh -c 'apk add --no-cache curl >/dev/null && scripts/smoke.sh dist/humifocus_linux_amd64'`, then `actions/upload-artifact@v7` with `dist/` (name `dist`, 7 days).
  Must NOT do: use secrets or repository variables; add a deploy step; pin tool versions anywhere but `mise.toml`; make jobs depend on each other.
  Closes: GAP-12
  Parallelization: Wave 11 | Blocked by: 18, 19 (every check exists) | Blocks: 22 (called by it), 23
  References: contracts B, C, L; ticket: "linters check, tests, etc ... running in parallel"; old `.github/workflows/ci.yml` (shape, concurrency, `workflow_call`); owner: the binary must run in a bare Alpine image; action majors checked 2026-12-01: `actions/checkout@v7`, `jdx/mise-action@v5`, `actions/upload-artifact@v7`.
  Acceptance criteria (agent-executable): `actionlint` exits 0; `shellcheck scripts/smoke.sh` exits 0; `make build && scripts/smoke.sh bin/humifocus` exits 0 locally; after the push, `gh run watch --exit-status $(gh run list --workflow ci.yml --branch main --limit 1 --json databaseId --jq '.[0].databaseId')` exits 0 and `gh run view <id> --json jobs --jq '[.jobs[].name]|sort'` lists the six jobs.
  QA scenarios: happy - the green run's job list and conclusions saved to `.omo/evidence/task-21-humifocus-go.txt`. Failure - `scripts/smoke.sh /bin/false; echo $?` prints a non-zero status and a message naming the failed check; saved to `.omo/evidence/task-21-fail-humifocus-go.txt`.
  Commit: Y | test: add a smoke test for a built binary / ci: lint, test and build in parallel jobs
  Recommended task executor category: unspecified-low - one workflow and one short script with fixed contents.

- [ ] 22. Manual release workflow
  What to do: `scripts/check_version.sh VERSION`: POSIX `sh`; strips a leading `v`; fails unless the version matches `^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$`; reads existing tags from `git tag --list 'v*'`; fails if `v<version>` exists or if the version does not sort above every existing tag (compare the three numbers; a prerelease sorts below its own release); prints `tag=v<version>` and `prerelease=true|false`. `scripts/check_version_test.go` covers it in temp repositories. `.github/workflows/release.yml`: `workflow_dispatch` with a required `version` input; top-level `permissions: contents: read`; concurrency group `release`, never cancelled; jobs: `version` (fails unless `github.ref` is `refs/heads/main`; checkout with `fetch-depth: 0`; runs the script; outputs `tag` and `prerelease`), `checks` (`uses: ./.github/workflows/ci.yml`), `release` (needs both; `permissions: contents: write`; `GH_TOKEN: ${{ github.token }}` in `env`; checkout, mise, `make dist VERSION=<version without v>`, `scripts/smoke.sh dist/humifocus_linux_amd64`, then `gh release create "$TAG" dist/humifocus_* dist/checksums.txt --target "$GITHUB_SHA" --title "$TAG" --notes "HumiFocus $TAG. Install and upgrade notes are in the README."` plus `--prerelease` when set).
  Must NOT do: run this workflow for real; deploy anywhere; use GoReleaser; pass the version input into a shell line directly (use `env:`); create the tag before the builds pass.
  Closes: GAP-12
  Parallelization: Wave 12 | Blocked by: 21 (calls `ci.yml` and `scripts/smoke.sh`) | Blocks: 23
  References: contract L; ticket: "manual dispatch with version as input, then it will compiles linux and macos binaries and creates GH Release"; old `.github/workflows/deploy.yml:5-11, 16-19, 38-54, 101-108`; existing tags v0.9.0 to v0.9.4, which share no history with the new main (so notes are a fixed text, not generated).
  Acceptance criteria (agent-executable): `go test -race ./scripts/` passes for: with tags `v0.9.4` and `v1.0.0`, the script rejects `0.9.5`, `1.0.0`, `1.0`, `x` and `1.0.0-rc.1`, and accepts `1.0.1` (`prerelease=false`), `v1.1.0` (`tag=v1.1.0`) and `2.0.0-beta.1` (`prerelease=true`). `actionlint` and `shellcheck scripts/check_version.sh` exit 0. `make dist VERSION=0.0.0-qa` produces exactly the five files of contract L; `(cd dist && shasum -a 256 -c checksums.txt)` passes (`sha256sum -c` on Linux); `go version -m dist/humifocus_linux_arm64` shows `GOOS=linux`, `GOARCH=arm64`, `CGO_ENABLED=0`, and the darwin files show `GOOS=darwin`; `file dist/humifocus_linux_amd64` says `statically linked`; the host's own binary prints `humifocus 0.0.0-qa`.
  QA scenarios: happy - the `make dist` checks above saved to `.omo/evidence/task-22-humifocus-go.txt`. Failure - `scripts/check_version.sh 0.9.4; echo $?` prints a message that the tag exists and a non-zero status; saved to `.omo/evidence/task-22-fail-humifocus-go.txt`.
  Commit: Y | ci: validate a release version against existing tags / ci: release binaries for linux and macos from a manual run
  Recommended task executor category: unspecified-low - one workflow and one script with fixed contents and tests.

- [ ] 23. Documentation for users, operators and contributors
  What to do: `README.md` for a stranger: what it is; features (the old list, with sync and offline wording made true for the new system, prayer marked as off by default, installable app added); screenshots; install (download a release file, `chmod +x`, the macOS quarantine note with `xattr -d com.apple.quarantine`, or build from source with mise and `make build`); quick start (`user add`, `all`, open the address); every command, flag and environment variable of contract D; running `server` and `worker` as separate processes on one machine; data (one SQLite file plus `-wal` and `-shm` beside it, back up with `sqlite3 humifocus.db "VACUUM INTO 'backup.db'"`, not for network filesystems); timezones (per device, last report wins, server default from `TZ` or `--timezone`, UTC in a bare container); HTTPS (plain HTTP only; installing the app and the service worker need HTTPS or localhost, so put a TLS proxy in front and set `--secure-cookies`, and `--trust-proxy-headers` when the proxy is trusted); prayer features (flag, built-in cities, timetable import out of scope); the n8n scripts with `HUMIFOCUS_URL`; migrating from the Firebase version (stop the timer, run `scripts/export_firestore.sh`, `humifocus import`; the old code is on the `firebase` branch); development; CI and releases; contributing; license. `AGENTS.md` rewritten for the new project: structure, where to look, commands, lint rules, architecture rules (static CGO-free binary, three direct modules, server owns the clock, all SQL in `internal/store`, timer rules only in `internal/timer`, every timer write through the seen check, the SPA stays a static build with `ssr = false`), cross-file contracts (the schema and the State type in `web/src/lib/api.ts`; `SessionOf` and the README's script notes; contract G routes and the scripts), gotchas, and the commit conventions section carried over from the old file. `web/src/lib/AGENTS.md` rewritten from the old one for the API-backed singleton. `docs/screenshots/`: retake the six images with the old file names from the running app at 1280 by 800 (`prayer.png` on a server with the flag on).
  Must NOT do: document anything that does not exist; keep Firebase or Cloudflare setup steps; add badges for services that are not used.
  Closes: GAP-13
  Parallelization: Wave 13 | Blocked by: 20-22 (describes them) | Blocks: 24
  References: old `README.md` (structure, tone, tables), old `AGENTS.md` (sections and the commit conventions to carry over), old `src/lib/AGENTS.md`; contracts A-L; old `docs/screenshots/*.png` (file names and framing); owner: this is an open source project.
  Acceptance criteria (agent-executable): `cd web && pnpm exec prettier --check ../README.md ../AGENTS.md src/lib/AGENTS.md` exits 0; every relative link and image path in the three files resolves to a file in the tree (check with a short script, output saved); `ls docs/screenshots` lists the six old file names; `make check` exits 0.
  QA scenarios: happy "follow the README" - in a fresh temp directory, clone `origin/main`, run exactly the README's build-from-source and quick-start commands, and reach a signed-in timer screen in Playwright; screenshot `.omo/evidence/task-23-quickstart-humifocus-go.png`, commands and output in `.omo/evidence/task-23-humifocus-go.txt`. Failure - run every `humifocus` flag named in the README through `bin/humifocus <command> -h` and show each one is listed (a documented flag that the binary rejects fails the todo); saved to `.omo/evidence/task-23-flags-humifocus-go.txt`.
  Commit: Y | docs: add the project readme / docs: add the agents guide / docs: add the agents guide for the web state module / docs: retake the screenshots
  Recommended task executor category: writing - user and contributor documentation.

- [ ] 24. Restore the branch ruleset
  What to do: confirm `git ls-remote origin refs/heads/main` equals the last pushed commit and the latest CI run on main is green. Build the request body from the saved file: `jq '{name, target, enforcement, conditions, rules, bypass_actors}' "$(git rev-parse --git-common-dir)/humifocus-ruleset-25481317.json" > body.json`; `gh api -X POST $R/rulesets --input body.json`. If GitHub rejects the body only because of the `required_status_checks` rule with an empty list, post again without that rule and say so in the final report. Delete `body.json`; keep the saved file.
  Must NOT do: change any rule, condition or bypass actor; add required checks; touch other repository settings; push after the ruleset is back except through whatever the ruleset allows.
  Closes: GAP-11
  Parallelization: Wave 14 | Blocked by: 23 (last commit pushed) | Blocks: final verification wave
  References: contract L; todo 1 (where the file was saved); owner: "remove the ruleset and re-add later once finished"; the saved ruleset's rules: `deletion`, `non_fast_forward`, `pull_request` (one approval, merge only), `required_status_checks` (empty), bypass user 7533952 always.
  Acceptance criteria (agent-executable): `gh api $R/rulesets --jq length` prints `1`; with `NEW=$(gh api $R/rulesets --jq '.[0].id')`, `diff <(gh api $R/rulesets/$NEW | jq -S '{name,target,enforcement,conditions,rules,bypass_actors}') <(jq -S '{name,target,enforcement,conditions,rules,bypass_actors}' "$(git rev-parse --git-common-dir)/humifocus-ruleset-25481317.json")` is empty (or differs only by the one rule named above); `gh api $R/rules/branches/main --jq '[.[].type]|sort|join(",")'` contains `deletion` and `non_fast_forward`; `git ls-remote origin refs/heads/firebase` still prints `$OLD`; `git ls-remote --tags origin | diff - .omo/evidence/task-1-tags-before.txt` is empty.
  QA scenarios: happy - the commands above saved to `.omo/evidence/task-24-humifocus-go.txt`. Failure - `gh api $R/rules/branches/firebase --jq length` prints `0`, showing the backup branch is deliberately outside the ruleset as agreed; saved to the same file.
  Commit: N | no repository files change
  Recommended task executor category: git - one GitHub API call with an exact comparison.

## Final verification wave
> Runs in parallel after ALL todos. ALL must APPROVE. Surface results and wait for the user's explicit okay before declaring complete.
- [ ] F1. Plan compliance audit - every todo's acceptance commands re-run on a fresh clone of `origin/main`; every "Must NOT have" line checked against the tree (`go list -m all` shows only the three direct modules and their dependencies; `git grep -Il -iE "firebase|firestore|cloudflare|googleapis|gstatic"` prints only `scripts/export_firestore.sh`, `scripts/export_firestore_test.go`, files under `internal/importer/`, `internal/cli/import.go`, `README.md` and `AGENTS.md`); every commit subject on main matches Conventional Commits and no commit mixes the copy of todo 6 with edits.
- [ ] F2. Code quality review - Go and Svelte changes read for the rules in `AGENTS.md`: SQL only in `internal/store`, timer rules only in `internal/timer`, every timer write through the seen check, no client-supplied times, no secrets in logs, no dead code or leftover Firebase names, no suppressed lint.
- [ ] F3. Real manual QA - one Playwright pass on the released-style binary (`make dist`, the host's file): the "day", "two-devices", "stale-device", "offline start", "update" and "another user" scenarios of todos 19 and 20, plus the n8n scripts and an import, on a database that starts empty.
- [ ] F4. Ideal-state fidelity - the delivered behavior checked against IS-1 to IS-13 one by one with the evidence in the table below; any shortfall becomes new numbered todos, never a note.

## Commit strategy
- One logical change per commit, Conventional Commits, summary of 72 characters or fewer in the imperative, files staged by path. The commit lists in the todos are the expected split; a todo may add commits but never merge two listed ones.
- Copies and generated output are their own commits: the `web/` copy in todo 6, the generated icons in todo 11, `go.sum` changes with the commit that adds the module.
- Scopes: `timer`, `auth`, `store`, `api`, `worker`, `importer`, `cli`, `config`, `web`, `scripts`; none for repository-wide `build`, `ci`, `docs`, `chore`.
- After todo 1 the history is linear and pushed by fast-forward only. No force-push, no merge commits, no amend of a pushed commit.
- The tree builds at every commit from todo 2 on (`make build-go`), and `make check` passes at the end of every todo from todo 6 on.

## Success criteria
> One row per IS row. The plan is complete only when every IS row has a delivering todo and a proving QA scenario; F4 checks the delivered behavior against these rows 1:1, and a shortfall becomes new `- [ ] N.` rows, never a note.
| IS | Delivering todo(s) | Proving QA scenario | Evidence |
| --- | --- | --- | --- |
| IS-1 | 6, 13, 14, 19 | todo 19 "day" | `.omo/evidence/task-19-day-humifocus-go.png` |
| IS-2 | 3, 14, 19 | todo 14 failure (409 on a replayed start); todo 19 "stale-device" | `.omo/evidence/task-14-stale-humifocus-go.txt`, `.omo/evidence/task-19-stale-device-humifocus-go.png` |
| IS-3 | 15, 19 | todo 19 "two-devices" | `.omo/evidence/task-19-two-devices-humifocus-go.png` |
| IS-4 | 3, 13, 16 | todo 16 happy (worker closes a 30-hour-old timer with no client); todo 18 happy (running session counted) | `.omo/evidence/task-16-humifocus-go.txt`, `.omo/evidence/task-18-humifocus-go.json` |
| IS-5 | 11, 19, 20 | todo 20 "installable", "offline start", "update" | `.omo/evidence/task-20-humifocus-go.txt` |
| IS-6 | 2, 5, 8, 21, 22 | todo 21 happy (smoke test inside `alpine:3`); todo 19 "fonts"; todo 22 happy (static, `CGO_ENABLED=0`) | `.omo/evidence/task-21-humifocus-go.txt`, `.omo/evidence/task-19-fonts-humifocus-go.png`, `.omo/evidence/task-22-humifocus-go.txt` |
| IS-7 | 9, 13, 19 | todo 19 "prayer"; todo 13 failure (`PUT /api/city` is 404 without the flag) | `.omo/evidence/task-19-prayer-humifocus-go.png`, `.omo/evidence/task-13-fail-humifocus-go.txt` |
| IS-8 | 2, 7, 10, 12, 16 | todo 10 happy; todo 12 failure (SIGTERM exits 0); todo 16 happy | `.omo/evidence/task-10-humifocus-go.txt`, `.omo/evidence/task-12-fail-humifocus-go.txt`, `.omo/evidence/task-16-humifocus-go.txt` |
| IS-9 | 17 | todo 17 happy and failure | `.omo/evidence/task-17-humifocus-go.txt` |
| IS-10 | 18 | todo 18 happy and failure | `.omo/evidence/task-18-humifocus-go.json` |
| IS-11 | 1, 24, and the commit rule in every todo | todo 1 happy; todo 24 happy; F1 commit audit | `.omo/evidence/task-1-humifocus-go.txt`, `.omo/evidence/task-24-humifocus-go.txt` |
| IS-12 | 21, 22 | todo 21 happy (six green jobs, no secrets); todo 22 happy (five files, checksums) | `.omo/evidence/task-21-humifocus-go.txt`, `.omo/evidence/task-22-humifocus-go.txt` |
| IS-13 | 23 | todo 23 "follow the README" | `.omo/evidence/task-23-quickstart-humifocus-go.png` |
