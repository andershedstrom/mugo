// Package color decides whether ANSI color codes should be written to a
// given output stream, and applies them.
package color

import (
	"hash/fnv"
	"io"
	"os"
)

const (
	Reset   = "\033[0m"
	Red     = "\033[31m"
	Green   = "\033[32m"
	Yellow  = "\033[33m"
	Blue    = "\033[34m"
	Magenta = "\033[35m"
	Cyan    = "\033[36m"

	BrightYellow  = "\033[93m"
	BrightBlue    = "\033[94m"
	BrightMagenta = "\033[95m"
	BrightCyan    = "\033[96m"
)

// HostPalette is the set of colors HostColor picks from for host name
// prefixes. Red and Green are deliberately left out: they're already used
// elsewhere (the per-host summary and error output) to mean "error" and
// "match", so reusing them here would blur that meaning.
var HostPalette = []string{Cyan, Yellow, Blue, Magenta, BrightCyan, BrightBlue, BrightMagenta, BrightYellow}

// HostColor deterministically picks a color from HostPalette for host, so
// the same hostname always gets the same color, both across lines within a
// single run and across separate runs.
func HostColor(host string) string {
	h := fnv.New32a()
	h.Write([]byte(host))
	return HostPalette[h.Sum32()%uint32(len(HostPalette))]
}

// Enabled reports whether ANSI color codes should be written to w, given
// the --color flag value ("auto", "always", or "never"). "auto" colors
// only when w is a terminal and the NO_COLOR environment variable
// (https://no-color.org) is unset.
func Enabled(mode string, w io.Writer) bool {
	switch mode {
	case "always":
		return true
	case "never":
		return false
	default: // "auto"
		if os.Getenv("NO_COLOR") != "" {
			return false
		}
		return isTerminal(w)
	}
}

func isTerminal(w io.Writer) bool {
	f, ok := w.(*os.File)
	if !ok {
		return false
	}
	info, err := f.Stat()
	if err != nil {
		return false
	}
	return info.Mode()&os.ModeCharDevice != 0
}

// Paint wraps s in code (and a trailing reset) when enabled is true;
// otherwise it returns s unchanged.
func Paint(enabled bool, code, s string) string {
	if !enabled {
		return s
	}
	return code + s + Reset
}
