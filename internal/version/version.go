// Package version says which Afloat this is. Both are set when it is built:
// -ldflags "-X afloat/internal/version.Number=1.4.2".
package version

import (
	"slices"
	"strconv"
	"strings"
)

var (
	// Number is a published version's, "1.4" or "1.4.2". What is built from
	// source has none.
	Number string
	// Commit is what it was built from. Go's own stamp isn't used: in a
	// worktree that lies inside another repository it names that one's.
	Commit string
)

// String is what a listener is shown.
func String() string {
	switch {
	case Number != "":
		return Number
	case Commit != "":
		return "built from source, " + Commit
	}
	return "built from source"
}

// parts are a version's numbers, nil if it is none: two or three of them,
// without signs or leading zeros, so that each version is written in one way.
func parts(v string) []int {
	var out []int
	for _, s := range strings.Split(v, ".") {
		n, err := strconv.Atoi(s)
		if err != nil || strconv.Itoa(n) != s || n < 0 || n > 9999 {
			return nil
		}
		out = append(out, n)
	}
	if len(out) < 2 || len(out) > 3 {
		return nil
	}
	return append(out, 0)[:3]
}

// Is says that v is a published version's number.
func Is(v string) bool { return parts(v) != nil }

// Newer says that a is a published version after b. What is no such number is
// never newer, and nothing is newer than it: it can't be compared.
func Newer(a, b string) bool {
	x, y := parts(a), parts(b)
	return x != nil && y != nil && slices.Compare(x, y) > 0
}
