package release

import (
	"strconv"
	"strings"
)

// semver is a parsed MAJOR.MINOR.PATCH[-PRERELEASE][+BUILD] version.
type semver struct {
	core [3]int
	pre  []string
}

// parseVersion parses s, ignoring a leading v and any build metadata.
func parseVersion(s string) (semver, bool) {
	s = strings.TrimPrefix(s, "v")
	s, _, _ = strings.Cut(s, "+")
	core, pre, hasPre := strings.Cut(s, "-")
	parts := strings.Split(core, ".")
	if len(parts) != 3 {
		return semver{}, false
	}
	var v semver
	for i, p := range parts {
		n, ok := number(p)
		if !ok {
			return semver{}, false
		}
		v.core[i] = n
	}
	if hasPre {
		v.pre = strings.Split(pre, ".")
		for _, id := range v.pre {
			if id == "" {
				return semver{}, false
			}
		}
	}
	return v, true
}

// number parses a numeric identifier without a leading zero.
func number(s string) (int, bool) {
	if s == "" || (len(s) > 1 && s[0] == '0') {
		return 0, false
	}
	n, err := strconv.Atoi(s)
	return n, err == nil && n >= 0
}

// compareVersions compares a and b by semver precedence. ok is false when
// either is not a version.
func compareVersions(a, b string) (cmp int, ok bool) {
	va, okA := parseVersion(a)
	vb, okB := parseVersion(b)
	if !okA || !okB {
		return 0, false
	}
	for i := range va.core {
		if c := compareInt(va.core[i], vb.core[i]); c != 0 {
			return c, true
		}
	}
	switch {
	case len(va.pre) == 0 && len(vb.pre) == 0:
		return 0, true
	case len(va.pre) == 0:
		return 1, true // a release sorts above its prereleases
	case len(vb.pre) == 0:
		return -1, true
	}
	for i := 0; i < len(va.pre) && i < len(vb.pre); i++ {
		if c := compareIdentifier(va.pre[i], vb.pre[i]); c != 0 {
			return c, true
		}
	}
	return compareInt(len(va.pre), len(vb.pre)), true
}

// compareIdentifier orders numeric identifiers numerically and below
// alphanumeric ones, which compare as strings.
func compareIdentifier(a, b string) int {
	na, numA := number(a)
	nb, numB := number(b)
	switch {
	case numA && numB:
		return compareInt(na, nb)
	case numA:
		return -1
	case numB:
		return 1
	}
	return strings.Compare(a, b)
}

func compareInt(a, b int) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

// newer reports whether latest sorts strictly above current. A current that
// is not a version, such as a dev build, is never offered an update.
func newer(latest, current string) bool {
	cmp, ok := compareVersions(latest, current)
	return ok && cmp > 0
}
