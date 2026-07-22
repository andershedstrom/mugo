// Package shellquote escapes arguments so they survive being joined and
// re-parsed by a remote POSIX shell (as ssh does with the command it sends
// over the wire).
package shellquote

import "strings"

// Quote wraps s in single quotes so it is passed through a POSIX shell
// (sh -c "...") as one literal argument, regardless of embedded shell
// metacharacters. Embedded single quotes are escaped as '\''.
func Quote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// QuoteAll applies Quote to every element of args.
func QuoteAll(args []string) []string {
	out := make([]string, len(args))
	for i, a := range args {
		out[i] = Quote(a)
	}
	return out
}
