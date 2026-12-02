#!/bin/sh
# Smoke test one built humifocus binary end to end: create a user, start
# `all` on a temp database, and check the public and authenticated HTTP
# surfaces. Exits 0 when every check passes, 1 on the first failed check.
# POSIX sh; used by CI on both the runner host and a bare Alpine container.
#
# Usage: smoke.sh /path/to/humifocus
set -eu

BINARY=$1
ADDR=127.0.0.1:${SMOKE_PORT:-18080}
BASE=http://$ADDR
D=
PID=
JAR=

fail() {
    echo "smoke: FAIL: $1" >&2
    exit 1
}

cleanup() {
    status=$?
    if [ -n "$PID" ]; then
        kill "$PID" 2>/dev/null || :
        wait "$PID" 2>/dev/null || :
    fi
    if [ -n "$D" ]; then
        rm -rf "$D"
    fi
    if [ -n "$status" ] && [ "$status" -ne 0 ]; then
        exit "$status"
    fi
}

trap cleanup EXIT
trap 'exit 1' HUP INT TERM

# status_of URL [curl args...] -> HTTP status code
status_of() {
    url=$1
    shift
    # shellcheck disable=SC2312
    curl -sS -o /dev/null -w '%{http_code}' "$@" "$url"
}

D=$(mktemp -d "${TMPDIR:-/tmp}/humifocus-smoke.XXXXXX")
JAR=$D/cookies.txt
LOG=$D/server.log

if [ ! -x "$BINARY" ]; then
    fail "binary is not executable: $BINARY"
fi

# The version command prints and exits cleanly.
if ! version=$("$BINARY" version); then
    fail "version command failed: $BINARY"
fi
[ -n "$version" ] || fail "version printed nothing"

printf 'correct horse battery\n' |
    "$BINARY" user add --email qa@example.com --password-stdin --db "$D/qa.db" >/dev/null ||
    fail "user add"

# shellcheck disable=SC2086
"$BINARY" all --addr "$ADDR" --db "$D/qa.db" >"$LOG" 2>&1 &
PID=$!

# Wait for the port, bounded to 10 seconds.
up=0
i=0
while [ "$i" -lt 40 ]; do
    if ! kill -0 "$PID" 2>/dev/null; then
        fail "server exited before listening on $ADDR (see $LOG)"
    fi
    if status_of "$BASE/" >/dev/null 2>&1; then
        up=1
        break
    fi
    i=$((i + 1))
    sleep 0.25
done
[ "$up" -eq 1 ] || fail "server never listened on $ADDR"

status=$(status_of "$BASE/")
[ "$status" = 200 ] || fail "/ returned $status"
content_type=$(curl -sSI "$BASE/" | grep -i '^content-type:' | head -1)
case "$content_type" in
    *text/html*) : ;;
    *) fail "/ content-type is not HTML: $content_type" ;;
esac

content_type=$(curl -sSI "$BASE/manifest.webmanifest" | grep -i '^content-type:' | head -1)
case "$content_type" in
    *application/manifest+json*) : ;;
    *) fail "/manifest.webmanifest content-type is not application/manifest+json: $content_type" ;;
esac

status=$(status_of "$BASE/service-worker.js")
[ "$status" = 200 ] || fail "/service-worker.js returned $status"

status=$(curl -sS -o /dev/null -w '%{http_code}' -c "$JAR" \
    -H 'Content-Type: application/json' \
    -d '{"email":"qa@example.com","password":"correct horse battery"}' \
    "$BASE/api/login")
[ "$status" = 200 ] || fail "login returned $status"

status=$(status_of "$BASE/api/state" -b "$JAR")
[ "$status" = 200 ] || fail "/api/state with cookie returned $status"

status=$(status_of "$BASE/api/state")
[ "$status" = 401 ] || fail "/api/state without cookie returned $status"

echo "smoke: all checks passed" >&2
