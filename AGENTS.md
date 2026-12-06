# AGENTS.md

Guidance for AI agents and human contributors working on HumiFocus.

## Project

HumiFocus is a simple timer for people who constantly switch context, keeping their to-dos organized and tracked.

- One Go binary (`humifocus`) serves a SvelteKit single-page app embedded in it, a JSON API and a Server-Sent Events stream, and runs the background jobs. Data is one SQLite file.
- Go module `github.com/ikirifqi/humifocus`, `go 1.27.0` in `go.mod`. The web app is SvelteKit (Svelte 5 runes) with TypeScript in strict mode, built with pnpm.
- Every tool version is pinned in `mise.toml`. Run commands through `mise exec --` or an activated mise shell.
- Licensed AGPL-3.0. The previous Firebase version lives on the `firebase` branch; nothing on `main` depends on it.

## Structure

```
.
├── cmd/humifocus/main.go     # imports time/tzdata, calls cli.Run
├── internal/
│   ├── cli/                  # one file per subcommand, each registers itself in init()
│   ├── config/               # flags + HUMIFOCUS_* environment (flag > env > default)
│   ├── timer/                # pure timer rules: SessionOf, Expired, Seen, Start, Pause, notes
│   ├── store/                # SQLite open, embedded migrations/*.sql, every query, State
│   ├── auth/                 # argon2id passwords, login tokens, login throttle
│   ├── api/                  # HTTP handlers, middleware, SSE hub
│   ├── worker/               # midnight rollover, expired-login purge
│   ├── importer/             # Firestore export file -> SQLite
│   ├── release/              # registry version check and in-place binary update
│   ├── web/                  # //go:embed all:dist and the SPA handler
│   └── version/              # Version, set with -ldflags
├── web/                      # the SvelteKit app; see web/src/lib/AGENTS.md
├── scripts/                  # POSIX sh tools and their Go tests (package scripts)
├── docs/screenshots/         # README images, 1280x800
├── Makefile  mise.toml  .golangci.yml
└── .github/workflows/        # ci.yml (six parallel jobs), release.yml (manual release)
```

## Where to look

| Task                                    | Location                                                                                 |
| --------------------------------------- | ---------------------------------------------------------------------------------------- |
| Session length, midnight, transitions   | `internal/timer`                                                                         |
| A query, the schema, a migration        | `internal/store`, `internal/store/migrations/`                                           |
| The State JSON and the rollover         | `internal/store/state.go`                                                                |
| Seen-checked timer writes               | `internal/store/timer_op.go`, `internal/api/timer.go`, `notes.go`                        |
| Routes and middleware                   | `internal/api/server.go` (`routes()`, `wrap`)                                            |
| Login, cookie, throttle                 | `internal/api/auth.go`, `internal/auth`                                                  |
| Live updates                            | `internal/api/events.go` (hub), `web/src/lib/app.svelte.ts`                              |
| Flags and environment variables         | `internal/config/config.go`                                                              |
| A subcommand                            | `internal/cli/<name>.go`                                                                 |
| Static files and cache headers          | `internal/web/handler.go`                                                                |
| Every `fetch` in the browser            | `web/src/lib/api.ts`                                                                     |
| App state, offline cache, timer actions | `web/src/lib/app.svelte.ts`                                                              |
| Service worker and app updates          | `web/src/service-worker/index.ts`, `web/src/routes/+layout.svelte`                       |
| MCP endpoint and access keys            | `internal/api/mcp.go`, `internal/api/keys.go`, `internal/store/access_keys.go`           |
| Note durations                          | `timer.Durations`, `decodeNotes` in `internal/store/sessions.go`                         |
| JSON for n8n and other tools            | `scripts/fetch_projects.sh`, `scripts/fetch_metrics.sh`                                  |
| Release check, update, restart in place | `internal/release`, `internal/api/release.go`, `withRestart` in `internal/cli/server.go` |
| Firebase migration path                 | `scripts/export_firestore.sh`, `internal/importer`, `cli/import.go`                      |
| CI and release                          | `.github/workflows/`, `scripts/smoke.sh`, `scripts/check_version.sh`                     |
| User-facing behavior docs               | `README.md` (keep in step with behavior; see Gotchas)                                    |

## Commands

| Command                   | Purpose                                                                                |
| ------------------------- | -------------------------------------------------------------------------------------- |
| `mise install`            | Install the pinned toolchain                                                           |
| `make build`              | `frontend`, then `build-go`                                                            |
| `make frontend`           | `pnpm install --frozen-lockfile && pnpm build` in `web/`, copy to `internal/web/dist/` |
| `make build-go`           | Static `CGO_ENABLED=0` build of `bin/humifocus` (`VERSION ?= dev`)                     |
| `make test`               | `go test -race ./...`                                                                  |
| `make lint-go`            | `golangci-lint run ./...`                                                              |
| `make lint-web`           | `pnpm lint` (Prettier + ESLint) and `pnpm check` (svelte-check, worker `tsc`)          |
| `make lint-scripts`       | `shellcheck scripts/*.sh` and `actionlint`                                             |
| `make check`              | `lint`, `test`, `build`. Must pass before every commit                                 |
| `make dev`                | `go run ./cmd/humifocus all`                                                           |
| `make dev-web`            | Vite dev server; `/api` is proxied to `127.0.0.1:8080`                                 |
| `make dist`               | The four release binaries and `checksums.txt` in `dist/`                               |
| `scripts/smoke.sh BINARY` | End-to-end smoke test of a built binary                                                |

Binary commands: `humifocus server|worker|all`, `user add|list|passwd|remove`, `import`, `version`. The README lists every flag.

## Linting and formatting

- Go: `gofmt` and `goimports`, and golangci-lint v2 (`.golangci.yml`) with the `standard` set plus `misspell`, `gocritic`, `revive`, `bodyclose`, `errorlint` and `sqlclosecheck`. `web/` is excluded.
- Web: Prettier (`web/prettier.config.js`: tabs, single quotes, no trailing commas, 100 columns) owns formatting; ESLint (`web/eslint.config.js`) owns code quality. `web/static/` is not formatted.
- Shell: `shellcheck`. Workflows: `actionlint`.
- Markdown at the repository root is checked with the web app's Prettier: `cd web && pnpm exec prettier --check ../README.md ../AGENTS.md src/lib/AGENTS.md`.
- Never silence a rule (`//nolint`, `eslint-disable`, `@ts-ignore`) without a reason on the same line. Never skip or delete a failing test.

## Architecture rules

- **One static binary.** `CGO_ENABLED=0`, nothing beside it at runtime but its database, nothing fetched from the network at runtime (fonts are bundled, `time/tzdata` is embedded). It must run in a bare Alpine image; CI checks that.
- **Three direct Go modules, no more:** `modernc.org/sqlite`, `golang.org/x/crypto`, `golang.org/x/term`. No web framework, CLI framework, ORM or migration library: the standard library's `net/http`, `flag`, `log/slog` and `database/sql` do the job.
- **The server owns the clock.** Business code takes the time from an injected `func() time.Time` (`api.Deps.Now`, `worker.Deps.Now`) or an explicit `now int64` in epoch milliseconds, never `time.Now()` directly. Clients never send times; the browser derives its clock from `state.now`.
- **All SQL lives in `internal/store`.** No other package builds a query. New data access is a `Store` method.
- **Timer rules live only in `internal/timer`**, which is pure: no I/O, no clock, no database. Midnights are built with `time.Date` on the calendar date, never by adding 24 hours.
- **Every timer change a client asks for goes through the seen check**: `store.TimerOp`, which runs the rollover, compares `seen` with the stored timer's `startedAt` (`timer.Seen`) and writes nothing on a mismatch (409 `stale_timer` with the fresh State). The only timer writes outside it are the midnight rollover (`withRollover`/`CloseTimer`) and deleting the project a timer runs on, both server decisions by design.
- **Every write for a user goes through `Store.Mutate`** (or `Write`/`TimerOp`, which use it), which bumps `users.revision` in the same transaction. The SSE hub and the client's stale-response guard depend on that revision.
- **The rollover runs first** on every state read and every timer or project write, and in the worker, so a timer past its midnight is never seen or extended.
- **The SPA stays a static build.** `ssr = false` in `web/src/routes/+layout.ts`; `adapter-static` with `fallback: 'index.html'`; no `+page.server.ts`, `+server.ts`, `hooks.server.ts` or private env. SvelteKit config lives in `web/vite.config.ts`; there is no `svelte.config.js`.
- **`web/src/lib/api.ts` is the only `fetch` caller** in the app. Every answer that carries a State replaces the client's mirror whole.
- **No HTTPS in the binary**, no Dockerfile, no health endpoint, no sign-up or email reset.

## Cross-file contracts

These must change together; only some are checked by tests.

| If you change                                                                                               | Also change                                                                                                                       |
| ----------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------- |
| `State` and its parts in `internal/store/state.go`, or `timer.Timer`/`timer.Session`/`timer.Note` JSON tags | The `State`, `Timer`, `Session`, `Project`, `Note` types in `web/src/lib/api.ts`                                                  |
| The schema (a new `migrations/NNNN_name.sql`, never an edit of a shipped one)                               | The store methods and their tests; numbering must stay 1..N with no gaps                                                          |
| `SessionOf` arithmetic in `internal/timer`                                                                  | The README's script notes; `scripts/fetch_metrics.sh` reads sessions from the API                                                 |
| A route, body or answer in `internal/api`                                                                   | `web/src/lib/api.ts`, and `scripts/humifocus.sh`/`fetch_*.sh` if they call it                                                     |
| The MCP tools' arguments or answers in `internal/api/mcp.go`                                                | The README's MCP section                                                                                                          |
| `/api/login`, `/api/logout`, `/api/state`, `/api/sessions`                                                  | `scripts/humifocus.sh`, `scripts/fetch_metrics.sh`, `scripts/smoke.sh`                                                            |
| A flag or environment variable in `internal/config`                                                         | The README's command table                                                                                                        |
| Validation rules in `internal/api` (names, colors, notes and the rest)                                      | The copy in `internal/importer` (`File.Validate`)                                                                                 |
| The import file shape                                                                                       | `scripts/export_firestore.sh` and its test                                                                                        |
| Release file names in the `Makefile` `dist` target                                                          | `.github/workflows/release.yml` (also the DevRepo path), `internal/release`, `scripts/smoke.sh` callers, the README install table |

## Gotchas

- `time.LoadLocation("")` succeeds and returns UTC. `internal/config` maps an empty `--timezone` to `time.Local` before calling it; keep that order.
- `time.Local.String()` is `"Local"`, not an IANA name. `zoneName` in `internal/store/state.go` resolves it from `TZ` or the `/etc/localtime` link for `user.timezone`. `PUT /api/timezone` rejects `""` and `"Local"` because `LoadLocation` accepts both.
- The database pool has one connection (`SetMaxOpenConns(1)`). Inside a `Mutate` callback use only the `tx` store it hands you: calling the outer `Store` waits forever for the connection the transaction holds.
- Two processes opening the same new database file race on the switch to WAL, and the loser gets `SQLITE_BUSY` without waiting. `Open` retries the migration for up to five seconds; keep that if you touch it.
- Notes are stored as a JSON array, never `null`; the State's lists are always `[]`, never `null`.
- The hub must be started by the caller (`go srv.Hub().Run(ctx)` in `runHTTP`). Without it local writes still notify streams, but the worker's writes from another process never arrive.
- Tests use a real SQLite file in `t.TempDir()` and an injected clock. No sleeps, and no test may pass or fail by the time of day: seed fixed dates, or, where a script reads the real clock, derive the expected value from that same clock. A test that seeded "90 minutes ago" and expected a full hour failed every night just after midnight.
- Go tests under `scripts/` need `sh`, `curl` and `jq` on `PATH`; run them through `mise exec --`.
- Run make through `mise exec --`: a bare shell lacks golangci-lint and the pinned pnpm. A stray `.mise.toml` (often hidden by a global gitignore) overrides `mise.toml`; delete it if `pnpm --version` is not the pinned one. `mise install` can hit GitHub's rate limit; set `GITHUB_TOKEN`.
- `make build-go` embeds whatever is in `internal/web/dist`; without `make frontend` first, `/` answers 503 `frontend not built: run make frontend`.
- Kit 3 has no `$service-worker` module: the worker imports from `$app/service-worker`, `$app/env` and `$app/manifest`. `web/tsconfig.json` excludes the worker, so `pnpm check` type-checks it with its own `tsc -p src/service-worker/tsconfig.json`.
- Shell scripts are POSIX `sh` with `set -eu`, must work with both BSD (macOS) and GNU/BusyBox `date`, print errors to stderr and leave stdout empty on failure. Do not pipe `api_get` into `jq` (`set -e` would miss the failure); assign first. On macOS `/bin/sh` runs the shell linked at `/private/var/select/sh`, by default Bash 3.2 in POSIX mode, where `set -u` errors on a `$3` that was not passed.
- Scripts that `scripts/smoke.sh` and the release workflow call directly must be committed executable.
- The README documents behavior in detail (timezones, overnight timers, script output, offline). When behavior changes, update it in a separate `docs:` commit.

## Commit conventions

Commits must be **atomic and semantic**. This is a hard rule.

### Atomic

- One commit = one logical change. If the message needs "and", it is probably two commits.
- Never bundle unrelated changes or dump a large change into a few commits. Split by context: config, dependency, feature, docs, formatting, and so on.
- Each commit should leave the project buildable, and `make check` should pass.
- Keep generated or copied output (generated icons, `go.sum` with the commit that adds its module, a formatter's output) in its own commit, separate from hand-written changes, so the history shows what was generated and what was authored.
- Mechanical changes (formatting, renames) go in their own commit, never mixed with behavior changes.
- Stage files explicitly (`git add <path>`). Avoid `git add -A` or `git add .`, which pull in unrelated changes.
- History on `main` is linear: no merge commits, no force-push, no amending a pushed commit.

### Semantic

Use [Conventional Commits](https://www.conventionalcommits.org):

```
<type>(<optional scope>): <imperative summary, lower case, no period>

<optional body explaining what and why>
```

| Type       | Use for                                                 |
| ---------- | ------------------------------------------------------- |
| `feat`     | User-facing functionality                               |
| `fix`      | Bug fixes                                               |
| `docs`     | Documentation only                                      |
| `style`    | Formatting with no code meaning change                  |
| `refactor` | Code change that neither fixes a bug nor adds a feature |
| `perf`     | Performance improvements                                |
| `test`     | Adding or fixing tests                                  |
| `build`    | Build system, toolchain, dependencies                   |
| `ci`       | CI configuration                                        |
| `chore`    | Tooling and maintenance that touches no app code        |
| `revert`   | Reverting a previous commit                             |

- Scopes are the package or area: `timer`, `auth`, `store`, `api`, `worker`, `importer`, `cli`, `config`, `web`, `scripts`. Repository-wide `build`, `ci`, `docs` and `chore` commits take no scope.
- Keep the summary at 72 characters or fewer, in the imperative mood ("add", not "added").
- Mark breaking changes with `!` after the type (`feat!: ...`) and a `BREAKING CHANGE:` footer.

Examples from this repository:

```
feat(timer): turn a timer into a session
feat(api): stream change signals to signed-in devices
fix(scripts): stop TestFetchMetricsCountsRunningSession flaking near midnight
ci: lint, test and build in parallel jobs
docs: add the project readme
```
