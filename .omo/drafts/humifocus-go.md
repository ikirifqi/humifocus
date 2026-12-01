---
slug: humifocus-go
status: approved
intent: clear
review_required: false
pending-action: none - plan written; high-accuracy review offered, not run
approach: Back up main to `firebase`, reset main to an empty root commit, then rebuild HumiFocus as one Go binary (stdlib net/http + SQLite via modernc, server/worker/all) that embeds the existing SvelteKit SPA copied from the firebase branch with Firebase swapped for a same-origin JSON API and SSE; server owns the timer with the same rules; prayer features behind `--enable-prayer-features`; parallel CI and a manually dispatched release that ships linux and macOS binaries.
---

# Draft: humifocus-go

> Status: the plan is written at `.omo/plans/humifocus-go.md` and is the only thing to execute. This draft is the record behind it: the findings, the owner's decisions, and why each default was chosen. Where the two differ, the plan wins. The "Affected user and ideal state" rows below are the first-turn version (IS-1 to IS-12); the plan renumbers them (IS-1 to IS-13) after the owner added full PWA support and removed prayer timetable import.

Source of the request: Shinobi ticket HUMI-3 "The All New HumiFocus" (Plan Builder, target branch main, no attachments, no comments).
Classification: Architecture. Scaffold note: this session has no shell, so this draft was written by hand from the `buildDraft` template in `scripts/plan-templates.mjs`; a later plain run of `scaffold-plan.mjs humifocus-go --clear` sees it as an existing artifact and creates only the plan skeleton.

## Affected user and ideal state
<!-- Who this output touches (a customer, another programmer, a program or agent consuming it - often more than one) and how each uses it today and will use it after. -->
- U1, the person timing work: opens the app on a laptop and a phone, picks a project, pauses, adds notes, reads analytics. Today the browser talks to Firebase; after, it talks to their own server.
- U2, the operator (the same person): today clicks around the Firebase and Cloudflare consoles; after, downloads one binary, runs it, adds accounts from the command line, keeps one database file.
- U3, automation (n8n): calls `scripts/fetch_projects.sh` and `scripts/fetch_metrics.sh` and parses their JSON.
- U4, contributors and agents: read AGENTS.md, run the checks, rely on CI and the release workflow.

<!-- IS-n | property of the ideal state: nothing snags, feels odd, regresses, or degrades for them | reason -->
- IS-1 | Sign-in, timer, project picker, notes, projects, analytics, CSV and JSON export, and light and dark themes look and behave as they do today. | The ticket says UIs, features and logic stay the same.
- IS-2 | A timer change applies only while the server's timer is the one the device shows; a stale device never closes or wipes another device's session. | Same rule as `#act` today; losing it would bring HUMI-2 back.
- IS-3 | A change made on one device shows on the others within about a second, without a reload. | Firestore listeners do this today.
- IS-4 | History, exports and the scripts show a running session at its exact length with no tab open, and a timer left overnight is closed at the user's midnight even if no device opens. | This is the reliability the ticket says serverless could not give.
- IS-5 | When the connection drops, the open app keeps showing the day, disables the timer controls with today's message, and catches up when the connection returns. | Same as today's offline behavior for an open tab.
- IS-6 | One binary and one SQLite file, with nothing fetched from outside at runtime: no Firebase, no Google Fonts CDN. | "No longer have external dependencies."
- IS-7 | Prayer features are absent from the UI and the API unless the server runs with `--enable-prayer-features`; with it they work as today. | Explicit in the ticket.
- IS-8 | The operator runs `humifocus server`, `humifocus worker` or `humifocus all`, manages accounts with `humifocus user ...`, and the process shuts down cleanly and migrates its own database. | "A single independent binary is expected to run server or worker or both."
- IS-9 | The history already logged in Firestore is in the new database. | Losing weeks of sessions would be a regression for U1. Pending Q1.
- IS-10 | The n8n scripts take the same arguments and print the same JSON; only the environment variables change. | U3 must keep working.
- IS-11 | `firebase` holds the old main; `main` starts from an empty root and grows by atomic Conventional Commits; CI runs its checks as parallel jobs; a manual release with a version input publishes linux and macOS binaries. | Explicit in the ticket.
- IS-12 | README and AGENTS.md describe the system that exists. | U2 and U4 read them first.

<!-- GAP-n | difference between IS-n and today | reason | closed by todo(s) -->
- GAP-1 | All data access is the Firebase SDK inside `src/lib/app.svelte.ts`; there is no server and no API. | IS-1, IS-6 | backend + frontend port
- GAP-2 | The seen-timer rule lives in a Firestore transaction on the client. | IS-2 | Go timer rules + API
- GAP-3 | Live sync is Firestore `onSnapshot`. | IS-3 | SSE + state refetch
- GAP-4 | The running session is saved by an open tab once a minute and the midnight rollover waits for a device. | IS-4 | server-computed live session + worker
- GAP-5 | Offline display comes from Firestore's IndexedDB cache. | IS-5 | last state kept in the client, online flag from the server link
- GAP-6 | Fonts load from fonts.googleapis.com; config comes from `PUBLIC_FIREBASE_CONFIG`; hosting is Cloudflare Pages. | IS-6 | self-hosted fonts, embed, config removal
- GAP-7 | Prayer features are always on; shapes are checked by `firestore.rules`. | IS-7 | feature flag + Go validation
- GAP-8 | There is no binary, no CLI, no accounts table; users live in Firebase Auth. | IS-8 | CLI, auth, store
- GAP-9 | Existing projects and sessions exist only in Firestore. | IS-9 | export script + import command (Q1)
- GAP-10 | The scripts call Google's REST APIs with `FIREBASE_API_KEY` and `FIREBASE_PROJECT_ID`. | IS-10 | ported scripts
- GAP-11 | No `firebase` branch; main has 99 commits; CI is one job; the release deploys to Cloudflare Pages. | IS-11 | git reset, workflows
- GAP-12 | README and both AGENTS.md files describe Firebase. | IS-12 | docs

## Components (topology ledger)
<!-- Lock the SHAPE before depth. One row per top-level component that can succeed or fail independently. -->
<!-- id | outcome (one line) | status: active|deferred | evidence path -->
- C1 | Git reset and repo bootstrap: `firebase` backup, empty-root `main`, mise pins, Go module, layout, ignore rules, license | active | git state, ruleset 25481317
- C2 | Go backend: config and CLI, SQLite store and migrations, auth, timer rules, JSON API, SSE, worker, prayer flag | active | src/lib/app.svelte.ts, firestore.rules
- C3 | Frontend port in `web/`: copied from the firebase branch, Firebase replaced by an API client, fonts self-hosted, prayer flag, embedded in the binary | active | src/**
- C4 | Automation: parallel CI, manual release, ported shell scripts, lint configs | active | .github/workflows, scripts/
- C5 | Data migration: Firestore export script and `humifocus import` (a new install starts empty; this is the optional way in) | active | scripts/firebase.sh
- C6 | Docs: README, AGENTS.md, web guide | active | README.md, AGENTS.md, src/lib/AGENTS.md

## Open assumptions (announced defaults)
<!-- Record any default you adopt instead of asking, so the user can veto it at the gate. -->
<!-- assumption | adopted default | rationale | reversible? -->
- "No external dependencies" | owner's definition: the binary runs in a minimal runtime such as a bare Alpine image (static, CGO-free, nothing fetched from outside). Go modules are allowed but kept to three direct ones (`modernc.org/sqlite`, `golang.org/x/crypto`, `golang.org/x/term`) | SQLite needs a driver; the password prompt must not echo; stdlib covers the rest | yes
- Go toolchain | Go 1.27.4, Node 26.13.1, pnpm 10.33.2, golangci-lint 2.15.0 pinned in a committed `mise.toml` | latest stable; all already installed in mise; matches naruto and kabuto | yes
- Module path | `github.com/ikirifqi/humifocus` | remote is git@github.com:ikirifqi/humifocus.git | yes
- Layout | `cmd/humifocus`, `internal/...`, `web/` for SvelteKit, Makefile as the entry point | go.dev "Organizing a Go module"; naruto precedent | yes
- Commands | `server`, `worker`, `all`, `user add|list|passwd|remove`, `version` (and `import` if Q1) with stdlib `flag` | ticket wording; naruto naming | yes
- SQLite | CGO-free modernc driver, WAL, foreign keys, busy timeout, one writer connection with immediate transactions, embedded SQL migrations tracked by `PRAGMA user_version`, applied on start | static cross-compiled binaries; driver docs ask for a bounded pool | yes
- Timer ownership | the server owns the timer and its clock; Go repeats `sessionOf`, the seen check and the midnight rule; the running session is computed on read, so the client's minute save goes away | IS-2, IS-4 | yes
- Day boundary | each user has an IANA timezone reported by the browser; `time/tzdata` is embedded | days are local calendar days today; the worker needs to know the user's midnight | yes
- Worker job | closes timers at the user's midnight and purges expired login sessions; in split mode the server notices through a per-user revision it polls | the only background work the current logic implies | yes
- Live sync | SSE `GET /api/events` signals a change, the client refetches `GET /api/state`; the stream closes while a tab is hidden | stdlib only; avoids the six-connection limit of HTTP/1.1 | yes
- Auth | accounts created by CLI only (invite-only as today), argon2id hashes, opaque session token stored hashed, HttpOnly SameSite=Lax cookie, 90-day sliding expiry, login throttle, `http.CrossOriginProtection` | OWASP cheat sheets; Go 1.25+ stdlib | yes
- Fonts | IBM Plex Mono (200, 300, 400) and Manrope (variable) from Fontsource, bundled by Vite | IS-6 | yes
- Embed | SvelteKit builds to `web/build`, copied into `internal/web/dist`, which holds a committed `.gitkeep` so Go tools work before the frontend is built | embed needs one matching file; keeps the tree clean | yes
- CI | one workflow, parallel jobs (Go lint, Go test with race, govulncheck, web lint and check, full build with a smoke run, shell and workflow lint), tools from `mise.toml` through `jdx/mise-action` | ticket; one source of versions | yes
- Release | `workflow_dispatch` with `version`; reuses CI; cross-compiles `humifocus_{linux,darwin}_{amd64,arm64}` with `CGO_ENABLED=0`, adds `checksums.txt`, tags `v<version>`, publishes a GitHub release; no GoReleaser | ticket; kabuto, juala-core and cloud-plane ship raw binaries the same way | yes
- Old tags and releases | v0.9.0 to v0.9.4 stay | deleting them was not asked and cannot be undone | yes
- Dropped from main | `firebase.json`, `.firebaserc.example`, `firestore.rules`, `.env.example`, the Cloudflare deploy workflow | nothing reads them any more | yes (they stay on `firebase`)
- Prayer timetable CSV tool | removed with the rest of timetable import: no upload, no stored timetables, no `prayer-timetable.ts` | owner: "remove the import prayer timetable part, and mark it as out of scope" | yes (it stays on `firebase`)
- License | AGPL-3.0, LICENSE carried over | unchanged in the ticket | yes

## Findings (cited - path:lines)
- Every timer change runs through `#act`, a transaction that writes only if the server's timer has the `startedAt` the device saw: src/lib/app.svelte.ts:364-383. Callers: `#run` 398-417, `togglePause` 419-433, `endDay` 444-457, notes 459-484, `deleteProject` 500-507 (no seen check).
- `sessionOf` is the single place a timer becomes a session (clamp to the midnight after the start, drop under one second): src/lib/app.svelte.ts:562-571; sessions are keyed by `String(startedAt)`: 574-577.
- The minute save and its triggers exist only because no server computes the session: src/lib/app.svelte.ts:520-554, 595-624.
- Five listeners feed the state, and `ready` waits for all of them: src/lib/app.svelte.ts:206-301.
- Stored shapes and limits: firestore.rules:21-59 (notes at most 1000, project name 1 to 200, color `#rrggbb`), timetable checks 61-113, city slug 75-84.
- Firebase is initialized in src/lib/firebase.ts:13-21 from `PUBLIC_FIREBASE_CONFIG` declared in src/env.ts:6-34; `SignIn` maps Firebase error codes: src/lib/components/SignIn.svelte:2-15.
- Google Fonts are loaded from the CDN: src/routes/+layout.svelte:26-31; the families are named in src/app.css:12-13.
- Prayer UI entry points: src/routes/+page.svelte:19-24, 40-61, 193; upload flow in src/lib/components/PrayerDialog.svelte:90-107; "by you" compares `uploadedBy` with the user id at 259.
- Projects page totals use every stored session: src/routes/projects/+page.svelte:9; analytics needs at most 90 days: src/routes/analytics/+page.svelte:6, 17-21.
- Scripts: shared Firebase REST helpers in scripts/firebase.sh:16-47; metrics output shape in scripts/fetch_metrics.sh:69-85.
- No service worker or manifest anywhere in `src/` or `static/` (grep), so an offline reload already fails today.
- CI is a single job (.github/workflows/ci.yml:17-57); the release validates the version, requires main and refuses an existing tag (.github/workflows/deploy.yml:38-54) before deploying to Cloudflare Pages (85-108).
- Git: worktree is detached at 29b0727 = origin/main, 99 linear commits, tags v0.9.0 to v0.9.4, no `firebase` branch, no pull request ever opened.
- Ruleset 25481317 on the default branch: deletion and non-fast-forward blocked, pull request with one approval, merge commits only; `ikirifqi` bypasses always; it does not cover a `firebase` branch. Repo allows merge commits only.
- A branch that shares no history with main cannot be merged into it through a pull request, so main must be reset before the new work is raised as one.
- mise has go 1.27.4, node 26.13.1, npm:pnpm 10.33.2, golangci-lint 2.15.0, govulncheck 1.10.0 and actionlint 1.7.12 installed; the repo tracks no mise file.
- Sibling repos: naruto (Makefile, `//go:embed all:build`, SPA handler with immutable cache headers, `server|worker|all`), kabuto, juala-core and cahaves-cloud-plane (manual release with a `version` input that ships one raw binary per platform).
- Stack facts checked on 2026-12-01: Go 1.27.4 is latest; ServeMux method and wildcard patterns since 1.22; `http.CrossOriginProtection` since 1.25; modernc.org/sqlite v1.64.0 (driver `sqlite`, `_pragma=` and `_txlock=` DSN keys, all four targets); golang.org/x/crypto v0.59.0; OWASP argon2id minimum m=19456, t=2, p=1; SvelteKit 3.4.1 keeps its config in `vite.config.ts`; `@fontsource/ibm-plex-mono` 5.3.0 and `@fontsource-variable/manrope` 5.3.0 (OFL-1.1); actions/checkout v7, jdx/mise-action v5, upload-artifact v7, download-artifact v8; pure-Go darwin binaries cross-compiled on Linux run, but a browser download is quarantined by Gatekeeper.

## Decisions (with rationale)
- Reset main first, raise the work second: the executor pushes old main to `firebase`, turns its own branch into an empty root commit with `git commit-tree` on the empty tree, force-pushes that root to main with a lease on 29b0727, then builds on it and pushes each finished task to main by fast-forward (the owner turns PR mode off on Shinobi). The ruleset is saved and deleted before the reset and re-created unchanged at the end. Rationale: the ticket's order, and an orphan branch cannot be merged into the old main.
- Copy the frontend verbatim from `firebase` into `web/` in its own commit, then edit: the ticket asks for copy-then-edit, and the repo's rule keeps mechanical changes separate.
- Server owns time and the timer; client keeps only `selected`, the theme and the last state it saw.
- One state endpoint plus a change stream instead of five listeners: `ready` becomes "the first state arrived or the session check said signed out".
- Projects carry `loggedMs` from the server so the client loads only 90 days of sessions.
- Prayer flag is a server fact delivered in the state; with it off the prayer routes are not registered.

## Scope IN
- Everything in C1 to C6, plus full PWA support (manifest, icons, service worker, offline start).

## Scope OUT (Must NOT have)
- Automatic prayer timetable sync (ticket).
- Sign-up, password reset by email, roles, or an admin UI (the app has none today).
- Offline writes, background sync, push notifications. (A service worker and manifest are now IN scope: full PWA.)
- Prayer timetable import of any kind, including `prayer-timetable.ts`.
- New UI, restyling, a CSS framework, or a different frontend framework.
- Postgres or any second database, an ORM, a web framework, a CLI framework.
- Docker images, deployment to any host, TLS termination inside the binary.
- Deleting or moving the v0.9.x tags and releases; changing repository settings, variables or secrets. The ruleset is the one exception: removed before the reset and restored unchanged at the end, as the owner asked.
- Any Firebase, Cloudflare or CDN reference left on main outside the migration notes.

## Open questions
RESOLVED on 2026-12-01 - see "Decisions from the user" below, which wins over every earlier line of this draft (pull request wording in Decisions, the kept CSV tool, the two-module limit: `golang.org/x/term` is added for a no-echo password prompt). The plan is at .omo/plans/humifocus-go.md. Metis gap analysis: session ses_dce578014ffeTaNP576TZuJJXC, 20 findings, all folded into the plan as defaults.
- Q1 (data): bring the existing Firestore history into SQLite? Recommended: yes - a one-off export script committed on the `firebase` branch plus `humifocus import --email --file` on main. Alternatives: start empty; leave it to a later ticket.
- Q2 (destructive git): who rewrites main and what happens to old tags? Recommended: the executor does it as its first step using your bypass, and v0.9.x tags and releases stay. Alternatives: you rewrite main by hand before execution starts; the executor also deletes the old tags and releases.
- Q3 (tests): Recommended: Go tests written first for the timer rules and alongside the store and API (race detector, real SQLite in a temp dir, injected clock); the web keeps lint, type-check and build with no new test framework; every todo carries agent-run QA against the built binary in a real browser. Alternatives: add Vitest for the pure TypeScript modules too; no committed tests.

## Decisions from the user (2026-12-01, second turn) - these override anything above that conflicts
- PR mode will be turned off on Shinobi: the executor pushes straight to main.
- Ruleset 25481317: the executor saves it, deletes it before the reset, and re-creates it unchanged once the work is finished.
- `firebase` being unprotected is fine. Tags and releases v0.9.x stay as they are.
- Sibling repos are reference only, not the source of truth.
- NEW SCOPE: full PWA support (installable, service worker, offline app shell and last known state, icons, standalone display).
- "No external dependencies" means the binary runs in a minimal runtime such as a bare Alpine image: static, CGO-free, timezone data embedded, no files needed beside it.
- Accounts from the command line only: confirmed.
- Timezone: per user, reported by the browser, defaulting to the server's timezone until it is.
- Firebase and Cloudflare files removed from main: confirmed.
- Prayer timetable import is removed and out of scope: no CSV upload in the dialog, no stored timetables, no `prayer-timetable.ts` tool. Prayer times are calculated for the built-in cities only. (My reading of "remove the import prayer timetable part"; flagged in the plan.)
- No Docker image, no TLS in the binary, no GoReleaser: confirmed for now.
- History: start empty, plus a simple import path (a Firestore export script and `humifocus import`).
- Tests: my call - Go tests (rules first, store and API alongside, race detector, fake clock); web keeps lint, type-check and build; agent-run browser QA per todo.
- The project is open source (public repo, AGPL-3.0): docs must work for a stranger, CI must pass on forks without secrets.

## Plan
Written 2026-12-01 to .omo/plans/humifocus-go.md: 24 implementation todos in 14 waves plus F1-F4. Structural self-check passed (24 `- [ ] N.` rows, 4 `- [ ] F<n>.` rows, 24 executor category lines, template headers in order, TL;DR first). High-accuracy review: not requested, offered at handoff.

## Approval gate
status: approved
<!-- When exploration is exhausted and unknowns are answered, set status: awaiting-approval. -->
<!-- That durable record is the loop guard: on a later turn read it and resume at the gate instead of re-running exploration. -->
Brief presented once on 2026-12-01. Next action after approval: write .omo/plans/humifocus-go.md (scaffold, Metis gap analysis, todos, TL;DR last), then offer the high-accuracy review. A reply that skips a question resolves it to the recommended option.
