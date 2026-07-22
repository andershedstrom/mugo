// Package color decides whether ANSI color codes should be written to a
// given output stream, and applies them.
package color

import (
	"io"
	"os"
)

const (
	Reset  = "\033[0m"
	Red    = "\033[31m"
	Green  = "\033[32m"
	Yellow = "\033[33m"
)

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
