package color

import (
	"os"
	"strings"
	"testing"
)

func TestEnabled_Always(t *testing.T) {
	var buf strings.Builder
	if !Enabled("always", &buf) {
		t.Error("Enabled(\"always\", ...) = false, want true")
	}
}

func TestEnabled_Never(t *testing.T) {
	if Enabled("never", os.Stdout) {
		t.Error("Enabled(\"never\", os.Stdout) = true, want false")
	}
}

func TestEnabled_AutoNonTerminalIsDisabled(t *testing.T) {
	var buf strings.Builder
	if Enabled("auto", &buf) {
		t.Error("Enabled(\"auto\", non-terminal writer) = true, want false")
	}
}

func TestEnabled_AutoRespectsNoColor(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	var buf strings.Builder
	if Enabled("auto", &buf) {
		t.Error("Enabled(\"auto\", ...) with NO_COLOR set = true, want false")
	}
}

func TestPaint(t *testing.T) {
	if got := Paint(false, Red, "x"); got != "x" {
		t.Errorf("Paint(false, ...) = %q, want %q", got, "x")
	}
	want := Red + "x" + Reset
	if got := Paint(true, Red, "x"); got != want {
		t.Errorf("Paint(true, ...) = %q, want %q", got, want)
	}
}
