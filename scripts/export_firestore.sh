#!/bin/sh
# Export a HumiFocus account from Firestore as the JSON file `humifocus import` reads.
#
#   FIREBASE_API_KEY=... FIREBASE_PROJECT_ID=... scripts/export_firestore.sh EMAIL PASSWORD > export.json
#
# Requires curl and jq. FIREBASE_AUTH_URL and FIREBASE_FIRESTORE_URL override Google's base URLs.
# A running timer is not exported: the old app kept its session under the timer's start, and that
# session is left out. Errors go to stderr, and nothing is printed on stdout unless all succeeded.

set -eu

fail() {
	echo "export_firestore: $1" >&2
	exit 1
}

# Exit with the message of a Firebase error response, if this is one.
check() {
	message=$(printf '%s' "$1" |
		jq -r '(if type == "array" then .[0] else . end) | .error.message? // empty') ||
		fail "$2: the answer is not json"
	[ -z "$message" ] || fail "$2: $message"
}

[ $# -eq 2 ] || fail 'usage: export_firestore.sh EMAIL PASSWORD'
command -v curl >/dev/null 2>&1 || fail 'curl is required'
command -v jq >/dev/null 2>&1 || fail 'jq is required'
command -v mktemp >/dev/null 2>&1 || fail 'mktemp is required'
[ -n "${FIREBASE_API_KEY:-}" ] || fail 'FIREBASE_API_KEY must be set'
[ -n "${FIREBASE_PROJECT_ID:-}" ] || fail 'FIREBASE_PROJECT_ID must be set'
auth_url=${FIREBASE_AUTH_URL:-https://identitytoolkit.googleapis.com}
firestore_url=${FIREBASE_FIRESTORE_URL:-https://firestore.googleapis.com}

auth=$(jq -n --arg email "$1" --arg password "$2" \
	'{ $email, $password, returnSecureToken: true }' |
	curl -sS "$auth_url/v1/accounts:signInWithPassword?key=$FIREBASE_API_KEY" \
		-H 'Content-Type: application/json' -d @-)
check "$auth" 'sign-in failed'
token=$(printf '%s' "$auth" | jq -r '.idToken // empty')
user_id=$(printf '%s' "$auth" | jq -r '.localId // empty')
[ -n "$token" ] && [ -n "$user_id" ] || fail 'sign-in failed: no token in the answer'

user_doc="$firestore_url/v1/projects/$FIREBASE_PROJECT_ID/databases/(default)/documents/users/$user_id"

# A user who never chose a city or ran a timer has no document, which is not an error.
user=$(curl -sS "$user_doc" -H "Authorization: Bearer $token")
if [ "$(printf '%s' "$user" | jq -r '.error.status? // empty')" = NOT_FOUND ]; then
	user='{}'
fi
check "$user" 'reading the user failed'

# Run a structured query on one collection of the user's document, ordered by one field.
run_query() {
	jq -n --arg collection "$1" --arg field "$2" '{ structuredQuery: {
		from: [{ collectionId: $collection }],
		orderBy: [{ field: { fieldPath: $field } }]
	} }' |
		curl -sS "$user_doc:runQuery" \
			-H "Authorization: Bearer $token" -H 'Content-Type: application/json' -d @-
}

projects=$(run_query projects createdAt)
check "$projects" 'reading projects failed'
sessions=$(run_query sessions start)
check "$sessions" 'reading sessions failed'

# jq reads the answers from files, not from the command line: an account with a
# long history makes them bigger than the shell's argument-size limit, so
# passing them as --argjson would die with E2BIG.
tmp=$(mktemp -d "${TMPDIR:-/tmp}/export-firestore.XXXXXX") ||
	fail 'cannot make a temporary directory'
trap 'rm -rf "$tmp"' EXIT HUP INT TERM
printf '%s' "$user" >"$tmp/user.json"
printf '%s' "$projects" >"$tmp/projects.json"
printf '%s' "$sessions" >"$tmp/sessions.json"

out=$(jq -n --slurpfile user "$tmp/user.json" --slurpfile projects "$tmp/projects.json" \
	--slurpfile sessions "$tmp/sessions.json" '
	def int: .integerValue | tonumber;
	($user[0].fields.timer.mapValue.fields.startedAt.integerValue? // null) as $running
	| {
		version: 1,
		city: ($user[0].fields.city.stringValue? // null),
		projects: [$projects[0][].document // empty | {
			id: (.name | split("/") | last),
			name: .fields.name.stringValue,
			color: .fields.color.stringValue,
			createdAt: (.fields.createdAt | int)
		}],
		sessions: [$sessions[0][].document.fields // empty
			| select(.start.integerValue != $running)
			| {
				start: (.start | int),
				end: (.end | int),
				totalMs: (.totalMs | int),
				projectId: .projectId.stringValue,
				notes: [.notes.arrayValue.values[]?.mapValue.fields | {
					at: (.at | int),
					text: .text.stringValue
				}]
			}]
	}') || fail 'the firestore answers have an unexpected shape'
printf '%s\n' "$out"
