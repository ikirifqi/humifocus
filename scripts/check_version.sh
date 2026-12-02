#!/bin/sh
# Check that a version may be released: it must be a semver, must not exist
# as a tag, and must sort above every existing v* tag (a prerelease of an
# existing release sorts below that release, so it is rejected too).
# On success prints the two lines GitHub Actions reads into $GITHUB_OUTPUT:
#   tag=v<version>
#   prerelease=true|false
# POSIX sh; usage: check_version.sh VERSION
set -eu

if [ "$#" -ne 1 ]; then
    echo "usage: $0 VERSION" >&2
    exit 2
fi

version=${1#v}

# A semver: 1.2.3 with an optional -prerelease suffix.
if ! echo "$version" | grep -qE '^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$'; then
    echo "error: '$1' is not a semantic version such as 1.2.0 or 1.3.0-beta.1" >&2
    exit 1
fi

tag="v$version"
if git tag --list "$tag" | grep -q .; then
    echo "error: tag $tag already exists, choose a new version" >&2
    exit 1
fi

case "$version" in
    *-*) prerelease=true ;;
    *) prerelease=false ;;
esac

# The numeric major.minor.patch triple of an existing tag, ignoring any
# prerelease suffix; "0 0 0" when the tag has no parseable triple.
triple_of() {
    echo "$1" | awk -F. '
        {
            gsub(/^v/, "", $1)
            for (i = 1; i <= 3; i++) {
                if (i == 3) sub(/-.*/, "", $i)
                if ($i ~ /^[0-9]+$/) printf "%s", $i
                else printf "0"
                if (i < 3) printf " "
            }
            printf "\n"
        }'
}

# Compare two major.minor.patch triple strings; exit 0 when the first is
# greater. The strings are split inside awk so the shell never references
# positional parameters past the ones it was called with.
gt_triple() {
    awk -v a="$1" -v b="$2" '
        BEGIN {
            na = split(a, x, " ")
            nb = split(b, y, " ")
            for (i = 1; i <= 3; i++) {
                xi = (i <= na) ? x[i] : 0
                yi = (i <= nb) ? y[i] : 0
                if (xi > yi) exit 0
                if (xi < yi) exit 1
            }
            exit 1
        }'
}

# Reports, by its exit status, whether two triple strings are equal.
eq_triple() {
    awk -v a="$1" -v b="$2" '
        BEGIN {
            na = split(a, x, " ")
            nb = split(b, y, " ")
            for (i = 1; i <= 3; i++) {
                xi = (i <= na) ? x[i] : 0
                yi = (i <= nb) ? y[i] : 0
                if (xi != yi) exit 1
            }
            exit 0
        }'
}

new_triple=$(triple_of "$version")
max_triple="0 0 0"
# Whether a stable (no -suffix) tag already sits at the same triple as the
# version being checked: that version has shipped, so neither a late
# prerelease of it nor a second release of it may follow.
shipped_at_new_triple=false
for existing in $(git tag --list 'v*'); do
    existing_triple=$(triple_of "$existing")
    if gt_triple "$existing_triple" "$max_triple"; then
        max_triple=$existing_triple
    fi
    if eq_triple "$existing_triple" "$new_triple"; then
        case "${existing#v}" in
            *-*) ;;
            *) shipped_at_new_triple=true ;;
        esac
    fi
done
# Above the newest tag's triple always sorts; tying it is fine only when
# nothing stable has shipped there yet, so a release may follow its own
# prereleases (and a prerelease may follow an earlier one of the same,
# still-unreleased, triple).
if gt_triple "$new_triple" "$max_triple"; then
    :
elif eq_triple "$new_triple" "$max_triple" && [ "$shipped_at_new_triple" = false ]; then
    :
else
    echo "error: $tag does not sort above the newest existing tag, choose a higher version" >&2
    exit 1
fi

echo "tag=$tag"
echo "prerelease=$prerelease"
