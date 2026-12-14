# HumiFocus

[![CI](https://github.com/ikirifqi/humifocus/actions/workflows/ci.yml/badge.svg)](https://github.com/ikirifqi/humifocus/actions/workflows/ci.yml)
[![License: AGPL-3.0](https://img.shields.io/badge/license-AGPL--3.0-blue.svg)](LICENSE)

A simple focus timer for people who constantly switch context. Pick what you are working on, and HumiFocus keeps time, notes, and history for every switch, so your day stays organized and tracked.

HumiFocus is one program you run yourself. It serves the app, keeps the timer, and stores everything in one SQLite file. There is nothing else to set up and nothing it fetches from the internet while it runs.

<picture>
	<source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/home-dark.png" />
	<img alt="HumiFocus timing a project, with today's totals below the clock" src="docs/screenshots/home-light.png" />
</picture>

## Features

- **One-click context switching.** With no timer running, choose a project and press Start. While a timer runs, choosing another project switches to it at once and closes the previous session automatically.
- **Pause and resume** without losing the session.
- **Session notes.** Jot down what you did or where you left off, attached to the running session, and edit or remove them while it runs. Each note shows how long it was the active context: up to the next note, or to the end of the session for the last one, and the first from the moment the timer started.
- **My Today's Plan.** Make named checklists for today and add items to them. Ticking an item while a timer runs adds a note with the item's text to the session, so what you planned becomes the record of what you did. See [Today's plan](#todays-plan).
- **Projects** with colors and the time logged on each.
- **Analytics** over 7, 30, or 90 days: total focus, daily average, time per project, a day-by-day history with notes and their durations, and CSV or JSON export of the chosen range and project.
- **MCP access.** Give an agent such as Claude or Codex read-only access to your projects and daily metrics with a key you create in Settings. See [MCP](#mcp).
- **Synced across devices.** The timer lives on the server, so a change on one device shows on the others within about a second, without a reload. A session is timed exactly even with no tab open, and a timer left running overnight is closed at your midnight by the server itself.
- **Safe with stale devices.** A timer change only applies while the server's timer is still the one the device shows. A phone that wakes up behind cannot undo what another device did; it catches up instead.
- **Installable app.** Add it to your home screen or dock. Once loaded online, it opens without a connection and shows the last day it saw. Starting, switching, pausing, notes and project changes need a connection, so they are disabled offline. A new release is picked up by itself the next time the app comes to the front.
- **Light and dark themes.**

## Screenshots

| Switch projects                                                              | Notes for the running session                                 |
| ---------------------------------------------------------------------------- | ------------------------------------------------------------- |
| ![Project picker with today's time per project](docs/screenshots/picker.png) | ![Notes added during the session](docs/screenshots/notes.png) |

| Analytics                                                                               |
| --------------------------------------------------------------------------------------- |
| ![Analytics with totals, time per project, and history](docs/screenshots/analytics.png) |

## Install

HumiFocus is a single static binary for Linux and macOS, on amd64 and arm64. It needs no runtime, no cgo and no other files; the app is built into it.

### Download a release

Each release on the [Releases page](https://github.com/ikirifqi/humifocus/releases) carries four binaries and a `checksums.txt`:

| File                     | For                  |
| ------------------------ | -------------------- |
| `humifocus_linux_amd64`  | Linux, x86-64        |
| `humifocus_linux_arm64`  | Linux, ARM64         |
| `humifocus_darwin_amd64` | macOS, Intel         |
| `humifocus_darwin_arm64` | macOS, Apple silicon |

Stable releases are also published to the DevRepo package registry as `shinobi/humifocus/<os>_<arch>`, one package per platform holding the same binary per version. Prereleases are on GitHub only. That registry is what [Updating](#updating) reads.

Download the file for your machine, check it, and make it executable:

```sh
shasum -a 256 -c checksums.txt --ignore-missing   # sha256sum on Linux
chmod +x humifocus_darwin_arm64
mv humifocus_darwin_arm64 humifocus
```

The binaries are not signed. macOS marks a downloaded file as quarantined and refuses to run it; clear the mark once:

```sh
xattr -d com.apple.quarantine humifocus
```

### Build from source

You need [mise](https://mise.jdx.dev), which installs the pinned Go, Node, pnpm and linters from `mise.toml`.

```sh
git clone https://github.com/ikirifqi/humifocus.git
cd humifocus
mise trust
mise install
mise exec -- make build
```

The binary is `bin/humifocus`. If `mise install` fails with a GitHub rate limit, run it again with `GITHUB_TOKEN` set.

## Quick start

Add an account, start everything in one process, and open the app. The examples use `bin/humifocus`; use the path of your downloaded file instead if you have one.

```sh
bin/humifocus user add --email you@example.com
bin/humifocus all
```

`user add` asks for the password twice without echoing it. Then open <http://127.0.0.1:8080> and sign in. The database is `humifocus.db` in the current directory, created on first use. If port 8080 is taken, choose another address, such as `bin/humifocus all --addr 127.0.0.1:8090`.

There is no sign-up page and no password reset by email: accounts are managed with `humifocus user`.

## Commands

```
humifocus server|worker|all [flags]
humifocus user add --email E [--password-stdin]
humifocus user list
humifocus user passwd --email E [--password-stdin]
humifocus user remove --email E
humifocus import --email E --file export.json [--replace]
humifocus version [--json]
```

| Command       | Does                                                                                                       |
| ------------- | ---------------------------------------------------------------------------------------------------------- |
| `server`      | Serves the app and the API.                                                                                |
| `worker`      | Runs the background jobs with no HTTP: closes timers at midnight, purges old logins.                       |
| `all`         | `server` and `worker` in one process. This is what most installs want.                                     |
| `user add`    | Adds an account.                                                                                           |
| `user list`   | Lists accounts as email and creation time (UTC).                                                           |
| `user passwd` | Sets a new password and signs the account out everywhere.                                                  |
| `user remove` | Deletes the account and everything it owns, and signs it out everywhere.                                   |
| `import`      | Loads a history exported from the Firebase version. See [Migrating](#migrating-from-the-firebase-version). |
| `version`     | Prints the version; `--json` prints `{"version":"1.2.0"}`.                                                 |

Every flag has an environment variable:

| Flag                    | Environment                     | Default                                               | Used by             |
| ----------------------- | ------------------------------- | ----------------------------------------------------- | ------------------- |
| `--db`                  | `HUMIFOCUS_DB`                  | `humifocus.db`                                        | all but `version`   |
| `--addr`                | `HUMIFOCUS_ADDR`                | `127.0.0.1:8080`                                      | server, all         |
| `--timezone`            | `HUMIFOCUS_TIMEZONE`            | `time.Local` (so `TZ` works; UTC in a bare container) | server, worker, all |
| `--secure-cookies`      | `HUMIFOCUS_SECURE_COOKIES`      | false                                                 | server, all         |
| `--trust-proxy-headers` | `HUMIFOCUS_TRUST_PROXY_HEADERS` | false                                                 | server, all         |
| `--log-level`           | `HUMIFOCUS_LOG_LEVEL`           | `info`                                                | all                 |
| (none)                  | `HUMIFOCUS_DEVREPO_READ_KEY`    | empty: updating from the app is disabled              | server, all         |
| (none)                  | `HUMIFOCUS_RELEASE_URL`         | `https://package.devrepo.my.id/shinobi/humifocus`     | server, all         |

- A flag wins over its environment variable. Boolean variables take `true` or `false` (also `1` and `0`).
- `HUMIFOCUS_DEVREPO_READ_KEY` and `HUMIFOCUS_RELEASE_URL` have no flag, so the key never shows in the process list or in `-h`. See [Updating](#updating).
- `--log-level` is `debug`, `info`, `warn` or `error`. It applies to `server`, `worker` and `all`, which log `log/slog` text on stderr.
- Without `--password-stdin`, `user add` and `user passwd` ask for the password twice with no echo. If stdin is not a terminal they fail and name `--password-stdin`, which reads the first line of stdin instead: `printf '%s\n' "$PASSWORD" | humifocus user add --email you@example.com --password-stdin`. Passwords are 8 to 200 characters.
- Exit status is 0 on success, 1 on a runtime error, and 2 on a usage error. `-h` lists the flags of a command that takes them (`server`, `worker`, `all`, `import`, and each `user` subcommand); `version` takes only `--json`.
- `server`, `worker` and `all` stop cleanly on `SIGINT` or `SIGTERM`.

## Running the server and the worker separately

`all` is the simple choice. You can also run the two halves as separate processes on the same machine and the same database, for example to restart the web server without pausing the midnight closes, or to give each its own service unit:

```sh
humifocus server --db /var/lib/humifocus/humifocus.db
humifocus worker --db /var/lib/humifocus/humifocus.db
```

The worker checks every 30 seconds for timers that have reached their midnight and closes them, and purges expired logins every hour. The server notices the worker's changes within a second and pushes them to open devices. Both processes must share one database file on one machine; do not run more than one worker per database.

## Updating

Open **Settings** (the gear in the header). The version card shows the running version and platform. With `HUMIFOCUS_DEVREPO_READ_KEY` set to a key that can read `shinobi/humifocus`, **Check for updates** asks the registry for the latest stable release of this platform, and **Update to <version>** installs it:

- The server downloads the new binary into the directory of the running one, runs it to confirm it reports the expected version, and renames it over the old file. Anything that fails leaves the running binary as it was. A link to the binary is kept; the file it points to is replaced.
- That directory must be writable by the user HumiFocus runs as. A binary owned by root in `/usr/local/bin` cannot update itself; install it somewhere its own user owns, or update it by hand.
- The server then stops cleanly, closes the database and starts the new binary in its place, with the same arguments, environment and process id, so launchd and systemd see no restart. Open devices reconnect, and the app reloads itself onto the new release.
- Only a version above the running one is installed. The registry's "latest" is whatever was published most recently, so an older version there is refused.
- The registry is contacted only when you press a button; HumiFocus never checks on its own.
- Only the HTTP process updates itself. In [split mode](#running-the-server-and-the-worker-separately) the `server` restarts on the new binary, but a running `worker` keeps the old one until you restart it; if both run the same file, that restart picks up the update.

Without the key, the card says that updating from the app is disabled, and you upgrade by downloading a release as in [Install](#install).

## Data

Everything is in one SQLite file, `humifocus.db` by default. While HumiFocus runs, SQLite keeps `humifocus.db-wal` and `humifocus.db-shm` beside it; they are part of the database, so keep them with it.

Back up a running database with the `sqlite3` tool, which writes a consistent copy:

```sh
sqlite3 humifocus.db "VACUUM INTO 'backup.db'"
```

To restore, stop HumiFocus and put the copy in place of `humifocus.db`, deleting any `-wal` and `-shm` files beside it.

Keep the database on a local disk. SQLite's locking is not safe on network filesystems such as NFS or SMB.

Every command that opens the database upgrades its schema first. A database written by a newer HumiFocus is refused by an older one, so take a backup before you upgrade.

## Timezones

A day, and the midnight that closes a timer, belong to a timezone:

- Each device reports its own timezone when it opens the app, and the last device to report wins. Travel with your laptop and the next day starts where you are.
- Until any device has reported, the server's timezone is used. It comes from `--timezone` (an IANA name such as `Asia/Jakarta`), or else from the system: the `TZ` environment variable or `/etc/localtime`.
- A bare container has neither, so the server default there is UTC. Set `TZ` or `--timezone` if that matters to you.

## HTTPS

HumiFocus speaks plain HTTP only. That is fine on `localhost` and on a home network, but browsers only allow installing the app and running its service worker over HTTPS or on `localhost`, and a password should not cross the internet unencrypted.

To serve it beyond your own machine, put a TLS-terminating reverse proxy (Caddy, nginx, Traefik and the like) in front of it, keep HumiFocus on a loopback address, and turn on secure cookies:

```sh
humifocus all --addr 127.0.0.1:8080 --secure-cookies
```

`--secure-cookies` marks the login cookie `Secure`, so the browser only sends it over HTTPS. `server` and `all` log a warning when it is off and `--addr` is not a loopback address.

Add `--trust-proxy-headers` only when the proxy is yours: the login throttle then reads the client's address from the last `X-Forwarded-For` entry instead of the connection. Without a trusted proxy in front, anyone could set that header.

The proxy must not buffer `/api/events`, a Server-Sent Events stream. HumiFocus sends `X-Accel-Buffering: no`, which nginx honours.

## Note durations

A note accounts for the time from when it was written to the next note, and the last note runs to the end of its session. The first note also covers the time before it, from the moment the timer started: until it was written it was the session's only context. A session that starts at 00:00:00 with notes at 00:00:05 and 00:30:00 and ends at 01:00:00 gives the first note 30m and the second 30m; a timer started at 08:00 with its first note at 09:00 shows that note at 2h by 10:00. A session's notes therefore add up to the session. Durations count timed time only, like sessions: a pause does not lengthen any note, before the first note or after it, and the open note freezes while the timer is paused and grows again on resume. This applies to existing sessions too, with no data to change.

Notes written before HumiFocus recorded durations get one from their timestamps, which is exact unless the session was paused before the note.

## Today's plan

**Today's plan**, beside the timer controls, holds checklists for the current day in your timezone. Name a checklist, add items of one line each, and tick them off as you go. A plan belongs to its day: at midnight the next day starts empty, and yesterday's checklists are not carried over.

Ticking an item while a timer runs adds a note with the item's text to that session, at the moment of the tick. From then on the note is an ordinary note, with its duration, in history, analytics, the scripts and MCP. The item and the note are not linked: editing or removing either never touches the other, and unticking the item leaves the note. An item makes at most one note, however often it is ticked. With no timer running a tick only ticks the item; it never starts or resumes a timer, and ticking it again later during a session does make its note. Like other timer changes, ticking needs a connection.

## MCP

HumiFocus serves the [Model Context Protocol](https://modelcontextprotocol.io) at `/mcp` on the same address as the app, so an MCP client can read your data. Access is per user and read-only: nothing over MCP can start, stop or change a timer, a project or a note.

1. Open **Settings** and, under **MCP access**, create a key with a name you will recognise, such as the client and the machine it runs on.
2. Copy the key. It starts with `hfk_` and is shown only this once; HumiFocus keeps a hash of it, never the key itself, and never logs it.
3. Point the client at `http://127.0.0.1:8080/mcp` (your server's address) with the key as a bearer token.

```sh
# Claude Code
claude mcp add --transport http humifocus http://127.0.0.1:8080/mcp \
  --header "Authorization: Bearer $HUMIFOCUS_MCP_KEY"

# Codex
codex mcp add humifocus --url http://127.0.0.1:8080/mcp --bearer-token-env-var HUMIFOCUS_MCP_KEY
```

A key reads only the account that made it, and no password or browser login is involved. Revoke a key in Settings and the next request with it is refused. Each key shows when it was last used.

Two tools are offered:

| Tool            | Arguments                                         | Answers                                                                                                                                   |
| --------------- | ------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------- |
| `list_projects` | none                                              | Your projects with their ids, colors and logged time, and your timezone                                                                   |
| `daily_metrics` | `from`, optional `to` (`YYYY-MM-DD`), `projectId` | Every day in the range with its total, time per project, and sessions with their notes and note durations, for one project or all of them |

Days are calendar days in your timezone, as in the app, and a range is at most 366 days. A running session counts up to the moment of the call and is marked `live`. A deleted project keeps its history under the name `Deleted project`.

The endpoint speaks the Streamable HTTP transport with plain JSON answers and no sessions, for clients on protocol versions `2025-03-26` through `2026-07-28`. Behind a reverse proxy, `/mcp` needs no special handling. As with the app, use HTTPS beyond your own machine: the key is a password for your data.

## Fetch projects and metrics

Two scripts print your data as JSON, so tools such as n8n can read it. They sign in with a HumiFocus login, so they only see that account's data, and they sign out again when they finish. They need `curl` and `jq`, and `scripts/humifocus.sh` next to them. `HUMIFOCUS_URL` is the address of your server.

`scripts/fetch_projects.sh` lists your projects and their ids:

```sh
HUMIFOCUS_URL=http://127.0.0.1:8080 scripts/fetch_projects.sh "you@example.com" "password"
```

```json
[{ "id": "abcd123", "name": "Website redesign", "color": "#4f7fd9" }]
```

`scripts/fetch_metrics.sh` prints one day's focus time and notes for a project:

```sh
HUMIFOCUS_URL=http://127.0.0.1:8080 scripts/fetch_metrics.sh "abcd123" "you@example.com" "password" "yesterday"
```

```json
{
  "date": "2026-11-02",
  "project": { "id": "abcd123", "name": "Website redesign" },
  "hours": 2,
  "totalMs": 7200000,
  "sessions": 2,
  "notes": [
    {
      "at": "2026-11-02T03:14:00Z",
      "text": "Fixed the login form",
      "durationMs": 2700000
    }
  ]
}
```

The day is `today`, `yesterday`, or a date such as `2026-11-02`, in the timezone of the script's `TZ`. Set `TZ=Asia/Jakarta` on machines that run in UTC. Time leaves out pauses. Each note's `durationMs` is its [duration](#note-durations). A running session counts up to the moment you ask, as the server times it. A project with no sessions that day reports zero, a deleted project keeps its history, and an unknown project id is an error.

Errors go to stderr with a non-zero exit, and stdout stays empty. Arguments are visible in your shell history and the process list, so pass the password from a secret store where you can, such as `"$HUMIFOCUS_PASSWORD"`.

## Migrating from the Firebase version

Earlier versions of HumiFocus ran on Firebase. That code is kept on the [`firebase` branch](https://github.com/ikirifqi/humifocus/tree/firebase). A new install starts empty; to bring your history along:

1. Stop the running timer in the old app. A running timer is not exported.
2. Export your account. `FIREBASE_API_KEY` and `FIREBASE_PROJECT_ID` are the `apiKey` and `projectId` of your old web app config. The script needs `curl` and `jq`.

   ```sh
   FIREBASE_API_KEY=... FIREBASE_PROJECT_ID=... scripts/export_firestore.sh "you@example.com" "password" > export.json
   ```

3. Add the account in HumiFocus if you have not, then import:

   ```sh
   humifocus user add --email you@example.com
   humifocus import --email you@example.com --file export.json
   ```

The import keeps project ids, so `fetch_metrics.sh` calls keep working, along with project colors, creation order, and every session and its notes. It runs in one transaction and refuses an account that already has projects or sessions; `--replace` deletes those first.

## Development

The toolchain is pinned in `mise.toml`: Go, Node, pnpm, golangci-lint, govulncheck, actionlint, jq and shellcheck. Run `mise install` once, then prefix commands with `mise exec --` (or activate mise in your shell).

| Command         | Purpose                                                                  |
| --------------- | ------------------------------------------------------------------------ |
| `make build`    | Build the web app, embed it, and build `bin/humifocus`                   |
| `make build-go` | Build `bin/humifocus` only, with whatever web build is already embedded  |
| `make frontend` | Build the web app into `internal/web/dist`                               |
| `make test`     | `go test -race ./...`                                                    |
| `make lint`     | `lint-go`, `lint-web` and `lint-scripts`                                 |
| `make check`    | Lint, test and build: run this before every commit                       |
| `make dev`      | Run `humifocus all` from source on `127.0.0.1:8080`                      |
| `make dev-web`  | Run the Vite dev server, which sends `/api` to `127.0.0.1:8080`          |
| `make dist`     | Cross-compile the four release binaries and `checksums.txt` into `dist/` |
| `make clean`    | Remove `bin/` and `dist/`                                                |

For frontend work, run `make dev` in one terminal (after `make frontend` once, or the server answers `frontend not built`) and `make dev-web` in another, then open the address Vite prints. Add a user to the dev database with `go run ./cmd/humifocus user add --email you@example.com`.

The code layout, architecture rules and gotchas are in [AGENTS.md](AGENTS.md).

## CI and releases

- **CI** (`.github/workflows/ci.yml`) runs on every push to `main` and every pull request, as six parallel jobs: `go-lint`, `go-test`, `go-vuln`, `web`, `scripts`, and `build`, which cross-compiles the release binaries and smoke-tests the Linux one on the runner and inside a bare `alpine:3` container. It uses no secrets, so it runs on forks.
- **Release** (`.github/workflows/release.yml`) runs by hand from the **Actions** tab on `main`. Enter a version such as `1.2.0`: it must be semver, must not exist as a tag, and must sort above every existing `v*` tag. The workflow runs all of CI, builds the four binaries and checksums, uploads each binary to DevRepo at `shinobi/humifocus/<os>_<arch>` (with the `DEVREPO_PUBLISH_KEY` secret; the job fails without it), and publishes a GitHub release tagged `v1.2.0` with them attached. A version with a suffix, such as `1.3.0-beta.1`, becomes a prerelease, which is published on GitHub only. Nothing is tagged unless the checks and builds pass.

## Contributing

Contributions are welcome. Please read [AGENTS.md](AGENTS.md) first: it covers the project's architecture rules and its commit conventions (atomic [Conventional Commits](https://www.conventionalcommits.org)). Before opening a pull request, make sure `make check` passes.

## License

HumiFocus is licensed under the [GNU Affero General Public License v3.0](LICENSE). If you run a modified version for others over a network, you must make its source available to them.
