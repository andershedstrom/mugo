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

func TestHostColor_Deterministic(t *testing.T) {
	a := HostColor("web1.prod.example.com")
	b := HostColor("web1.prod.example.com")
	if a != b {
		t.Errorf("HostColor called twice with the same host returned %q then %q", a, b)
	}
}

func TestHostColor_ReturnsPaletteMember(t *testing.T) {
	got := HostColor("some-host")
	for _, c := range HostPalette {
		if got == c {
			return
		}
	}
	t.Errorf("HostColor(%q) = %q, not a member of HostPalette", "some-host", got)
}

func TestHostColor_DifferentHostsCanDiffer(t *testing.T) {
	hosts := []string{"web1", "web2", "web3", "web4", "db1", "db2"}
	colors := map[string]bool{}
	for _, h := range hosts {
		colors[HostColor(h)] = true
	}
	if len(colors) < 2 {
		t.Errorf("expected at least 2 distinct colors across %v, got %d", hosts, len(colors))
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
