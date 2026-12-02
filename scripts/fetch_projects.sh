#!/bin/sh
# Print a HumiFocus login's projects as JSON, with the ids fetch_metrics.sh takes.
#
#   HUMIFOCUS_URL=... scripts/fetch_projects.sh EMAIL PASSWORD

set -eu

# shellcheck source=scripts/humifocus.sh
. "$(dirname "$0")/humifocus.sh"

[ $# -eq 2 ] || fail 'usage: fetch_projects.sh EMAIL PASSWORD'

sign_in "$1" "$2"
list_projects
