#!/bin/sh
# Print one day's focus time and notes for a HumiFocus project as JSON, read from the
# HumiFocus API with a HumiFocus login. fetch_projects.sh lists the project ids.
#
#   HUMIFOCUS_URL=... scripts/fetch_metrics.sh PROJECT_ID EMAIL PASSWORD DAY
#
# DAY is `today`, `yesterday`, or YYYY-MM-DD, in the timezone of the TZ environment variable.
# A running session counts up to the moment of the request, as the server times it. Each note
# carries durationMs, the counted time from it (from the session's start for the first note) to
# the next note or to the end of its session.

set -eu

# shellcheck source=scripts/humifocus.sh
. "$(dirname "$0")/humifocus.sh"

[ $# -eq 4 ] || fail 'usage: fetch_metrics.sh PROJECT_ID EMAIL PASSWORD today|yesterday|YYYY-MM-DD'
[ -n "$1" ] || fail 'PROJECT_ID must not be empty'

project=$1
email=$2
password=$3
day=$4

# `date` takes different flags on macOS (BSD) and on Linux (GNU and BusyBox).
if date -j >/dev/null 2>&1; then
	midnight() { date -j -f '%Y-%m-%d %H:%M:%S' "$1 00:00:00" +%s 2>/dev/null; }
	date_of() { date -r "$1" +%F; }
else
	midnight() { date -d "$1 00:00:00" +%s 2>/dev/null; }
	date_of() { date -d "@$1" +%F; }
fi

# Stepping to a neighbouring day goes via its middle, as a day across a daylight saving change
# is not 24 hours.
case $day in
	today) day=$(date +%F) ;;
	yesterday) day=$(date_of $(($(midnight "$(date +%F)") - 43200))) ;;
	[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]) ;;
	*) fail "DAY must be today, yesterday, or YYYY-MM-DD, not '$day'" ;;
esac
from=$(midnight "$day") || fail "'$day' is not a valid date"
[ "$(date_of "$from")" = "$day" ] || fail "'$day' is not a valid date"
to=$(midnight "$(date_of $((from + 129600)))")

sign_in "$email" "$password"

projects=$(list_projects)
name=$(printf '%s' "$projects" | jq -r --arg project "$project" \
	'map(select(.id == $project))[0].name // empty')

# Sessions are filtered by project here, as the API lists every project's sessions for the day.
all_sessions=$(api_get "/api/sessions?from=${from}000&to=${to}000")
sessions=$(printf '%s' "$all_sessions" | jq -c --arg project "$project" \
	'[.sessions[] | select(.projectId == $project)]')

# A deleted project keeps its history, so only an unknown id with no sessions is a mistake.
[ -n "$name" ] || [ "$sessions" != '[]' ] || fail "no project with id '$project'"

printf '%s' "$sessions" | jq --arg date "$day" --arg id "$project" \
	--arg name "${name:-Deleted project}" '
	(map(.totalMs) | add // 0) as $ms
	| {
		date: $date,
		project: { $id, $name },
		hours: ($ms / 36000 | round / 100),
		totalMs: $ms,
		sessions: length,
		notes: [
			.[].notes[]
			| {
				at: (.at / 1000 | floor | todate),
				text: .text,
				durationMs: .durationMs
			}
		]
	}'
