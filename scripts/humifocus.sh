# shellcheck shell=sh
# Shared by the scripts that read a HumiFocus server through its HTTP API with a HumiFocus
# login. Source it after `set -eu`. Requires curl and jq, and HUMIFOCUS_URL in the
# environment.

fail() {
	echo "$(basename "$0" .sh): $1" >&2
	exit 1
}

# Log out with the cookie jar and remove the temporary files, however the script exits.
cleanup() {
	status=$?
	if [ -n "${jar:-}" ]; then
		curl -sS -o /dev/null -b "$jar" -X POST "$HUMIFOCUS_URL/api/logout" 2>/dev/null || :
	fi
	if [ -n "${tmp:-}" ]; then
		rm -rf "$tmp"
	fi
	exit "$status"
}

# Sign in with an email and password, keeping the session cookie in `jar` and `body` as the
# answer buffer, and a trap that logs out and removes the temporary directory on every exit.
sign_in() {
	[ -n "${HUMIFOCUS_URL:-}" ] || fail 'HUMIFOCUS_URL must be set'
	tmp=$(mktemp -d) || fail 'cannot make a temporary directory'
	jar=$tmp/cookies
	body=$tmp/body
	trap cleanup EXIT HUP INT TERM
	payload=$(jq -n --arg email "$1" --arg password "$2" '{ $email, $password }') ||
		fail 'cannot encode the sign-in request'
	status=$(curl -sS -o "$body" -w '%{http_code}' -c "$jar" \
		-H 'Content-Type: application/json' -d "$payload" "$HUMIFOCUS_URL/api/login") ||
		fail 'sign-in request failed'
	case "$status" in
		2*) ;;
		*)
			code=$(jq -r '.error? // empty' "$body" 2>/dev/null || true)
			fail "sign-in failed: ${code:-HTTP $status}"
			;;
	esac
}

# GET a path with the session cookie, printing the answer body on stdout. A non-2xx answer
# fails with the server's error code, or the HTTP status when the body has none.
api_get() {
	status=$(curl -sS -o "$body" -w '%{http_code}' -b "$jar" "$HUMIFOCUS_URL$1") ||
		fail "GET $1 failed"
	case "$status" in
		2*)
			cat "$body"
			;;
		*)
			code=$(jq -r '.error? // empty' "$body" 2>/dev/null || true)
			fail "GET $1 failed: ${code:-HTTP $status}"
			;;
	esac
}

# Print the signed-in user's projects as a JSON array, oldest first, as the app lists them.
list_projects() {
	state=$(api_get /api/state)
	printf '%s' "$state" | jq '[.projects[] | { id, name, color }]'
}
