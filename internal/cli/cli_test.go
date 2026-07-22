package cli

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/andershedstrom/mugo/internal/runner"
)

func TestMaybeForceGrepColor_DisabledLeavesArgsUnchanged(t *testing.T) {
	in := []string{"-i", "-r", "ERROR"}
	got := maybeForceGrepColor(in, false)
	if len(got) != len(in) || got[0] != in[0] {
		t.Errorf("maybeForceGrepColor = %v, want unchanged %v", got, in)
	}
}

func TestMaybeForceGrepColor_PrependsColorAlwaysWhenEnabled(t *testing.T) {
	got := maybeForceGrepColor([]string{"-i", "-r", "ERROR"}, true)
	want := []string{"--color=always", "-i", "-r", "ERROR"}
	if len(got) != len(want) {
		t.Fatalf("maybeForceGrepColor = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("maybeForceGrepColor[%d] = %q, want %q", i, got[i], want[i])
		}
	}
}

func TestMaybeForceGrepColor_RespectsExistingColorFlag(t *testing.T) {
	cases := [][]string{
		{"--color", "-i", "ERROR"},
		{"--color=auto", "-i", "ERROR"},
		{"--color=never", "-i", "ERROR"},
	}
	for _, in := range cases {
		got := maybeForceGrepColor(in, true)
		if len(got) != len(in) || got[0] != in[0] {
			t.Errorf("maybeForceGrepColor(%v) = %v, want unchanged", in, got)
		}
	}
}

func TestDryRun_PrintsCommandPerHostWithoutRunning(t *testing.T) {
	cfg := Config{
		Hosts:    []string{"web1", "web2"},
		SSHArgs:  []string{"-i", "/key"},
		GrepArgs: []string{"-i", "ERROR"},
	}
	var out strings.Builder
	code := dryRun(cfg, &out)
	if code != 0 {
		t.Errorf("dryRun exit code = %d, want 0", code)
	}
	want := "web1: ssh -i /key web1 grep '-i' 'ERROR'\nweb2: ssh -i /key web2 grep '-i' 'ERROR'\n"
	if out.String() != want {
		t.Errorf("dryRun output = %q, want %q", out.String(), want)
	}
}

func TestParseConfig_DryRunDefaultsFalse(t *testing.T) {
	var errOut strings.Builder
	cfg, err := parseConfig([]string{"--hosts", "h1", "--", "pattern"}, &errOut)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.DryRun {
		t.Error("DryRun = true, want false by default")
	}
}

func TestRun_DryRunNeverContactsHosts(t *testing.T) {
	var out, errOut strings.Builder
	code := Run([]string{"--hosts", "unreachable.invalid", "--dry-run", "--", "-i", "ERROR"}, &out, &errOut)
	if code != 0 {
		t.Errorf("Run(--dry-run) = %d, want 0; stderr = %q", code, errOut.String())
	}
	want := "unreachable.invalid: ssh unreachable.invalid grep '-i' 'ERROR'\n"
	if out.String() != want {
		t.Errorf("stdout = %q, want %q", out.String(), want)
	}
}

func TestParseConfig_MissingHosts(t *testing.T) {
	var errOut strings.Builder
	_, err := parseConfig([]string{"--", "pattern"}, &errOut)
	if err == nil {
		t.Fatal("expected error for missing --hosts")
	}
}

func TestParseConfig_EmptyHostEntriesAreDropped(t *testing.T) {
	var errOut strings.Builder
	cfg, err := parseConfig([]string{"--hosts", " host1 ,,host2 ,", "--", "pattern"}, &errOut)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := []string{"host1", "host2"}
	if len(cfg.Hosts) != len(want) || cfg.Hosts[0] != want[0] || cfg.Hosts[1] != want[1] {
		t.Errorf("Hosts = %v, want %v", cfg.Hosts, want)
	}
}

func TestParseConfig_SSHArgsTokenized(t *testing.T) {
	var errOut strings.Builder
	cfg, err := parseConfig([]string{"--hosts", "h1", "--ssh-args", "-i /key -J bastion", "--", "pattern"}, &errOut)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := []string{"-i", "/key", "-J", "bastion"}
	if len(cfg.SSHArgs) != len(want) {
		t.Fatalf("SSHArgs = %v, want %v", cfg.SSHArgs, want)
	}
	for i := range want {
		if cfg.SSHArgs[i] != want[i] {
			t.Errorf("SSHArgs[%d] = %q, want %q", i, cfg.SSHArgs[i], want[i])
		}
	}
}

func TestParseConfig_GrepArgsAfterDoubleDash(t *testing.T) {
	var errOut strings.Builder
	cfg, err := parseConfig([]string{"--hosts", "h1", "--", "-i", "-A", "3", "ERROR", "/var/log"}, &errOut)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := []string{"-i", "-A", "3", "ERROR", "/var/log"}
	if len(cfg.GrepArgs) != len(want) {
		t.Fatalf("GrepArgs = %v, want %v", cfg.GrepArgs, want)
	}
	for i := range want {
		if cfg.GrepArgs[i] != want[i] {
			t.Errorf("GrepArgs[%d] = %q, want %q", i, cfg.GrepArgs[i], want[i])
		}
	}
}

func TestParseConfig_NoGrepArgsIsError(t *testing.T) {
	var errOut strings.Builder
	_, err := parseConfig([]string{"--hosts", "h1"}, &errOut)
	if err == nil {
		t.Fatal("expected error when no grep args are given")
	}
}

func TestParseConfig_DefaultParallel(t *testing.T) {
	cases := []struct {
		name  string
		hosts string
		want  int
	}{
		{"few hosts", "h1,h2,h3", 3},
		{"many hosts capped at 10", "h1,h2,h3,h4,h5,h6,h7,h8,h9,h10,h11,h12", 10},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var errOut strings.Builder
			cfg, err := parseConfig([]string{"--hosts", c.hosts, "--", "pattern"}, &errOut)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if cfg.Parallel != c.want {
				t.Errorf("Parallel = %d, want %d", cfg.Parallel, c.want)
			}
		})
	}
}

func TestParseConfig_ExplicitParallel(t *testing.T) {
	var errOut strings.Builder
	cfg, err := parseConfig([]string{"--hosts", "h1,h2,h3", "--parallel", "1", "--", "pattern"}, &errOut)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.Parallel != 1 {
		t.Errorf("Parallel = %d, want 1", cfg.Parallel)
	}
}

func TestParseConfig_DefaultTimeout(t *testing.T) {
	var errOut strings.Builder
	cfg, err := parseConfig([]string{"--hosts", "h1", "--", "pattern"}, &errOut)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.Timeout != defaultTimeout {
		t.Errorf("Timeout = %v, want %v", cfg.Timeout, defaultTimeout)
	}
}

func TestParseConfig_ExplicitTimeout(t *testing.T) {
	var errOut strings.Builder
	cfg, err := parseConfig([]string{"--hosts", "h1", "--timeout", "5s", "--", "pattern"}, &errOut)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.Timeout != 5*time.Second {
		t.Errorf("Timeout = %v, want 5s", cfg.Timeout)
	}
}

func TestParseConfig_OutputModeDefaultsToGrouped(t *testing.T) {
	var errOut strings.Builder
	cfg, err := parseConfig([]string{"--hosts", "h1", "--", "pattern"}, &errOut)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.OutputMode != "grouped" {
		t.Errorf("OutputMode = %q, want %q", cfg.OutputMode, "grouped")
	}
}

func TestParseConfig_ExplicitOutputMode(t *testing.T) {
	var errOut strings.Builder
	cfg, err := parseConfig([]string{"--hosts", "h1", "--output", "raw", "--", "pattern"}, &errOut)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.OutputMode != "raw" {
		t.Errorf("OutputMode = %q, want %q", cfg.OutputMode, "raw")
	}
}

func TestParseConfig_InvalidOutputValue(t *testing.T) {
	var errOut strings.Builder
	_, err := parseConfig([]string{"--hosts", "h1", "--output", "fancy", "--", "pattern"}, &errOut)
	if err == nil || !strings.Contains(err.Error(), "invalid --output value") {
		t.Errorf("err = %v, want it to mention invalid --output value", err)
	}
}

func writeTempConfig(t *testing.T, dir, contents string) string {
	t.Helper()
	path := filepath.Join(dir, ".mugo")
	if err := os.WriteFile(path, []byte(contents), 0o644); err != nil {
		t.Fatalf("writing temp config: %v", err)
	}
	return path
}

func TestParseConfig_HostsAndGroupMutuallyExclusive(t *testing.T) {
	var errOut strings.Builder
	_, err := parseConfig([]string{"--hosts", "h1", "--group", "prod", "--", "pattern"}, &errOut)
	if err == nil || !strings.Contains(err.Error(), "mutually exclusive") {
		t.Errorf("err = %v, want it to mention mutually exclusive", err)
	}
}

func TestParseConfig_ConfigWithoutGroupIsError(t *testing.T) {
	var errOut strings.Builder
	_, err := parseConfig([]string{"--config", "/some/path", "--", "pattern"}, &errOut)
	if err == nil || !strings.Contains(err.Error(), "--config has no effect") {
		t.Errorf("err = %v, want it to mention --config has no effect", err)
	}
}

func TestParseConfig_GroupResolvesHostsFromConfigFile(t *testing.T) {
	path := writeTempConfig(t, t.TempDir(), "prod:\n  - web1\n  - web2\n")
	var errOut strings.Builder
	cfg, err := parseConfig([]string{"--group", "prod", "--config", path, "--", "pattern"}, &errOut)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := []string{"web1", "web2"}
	if len(cfg.Hosts) != len(want) || cfg.Hosts[0] != want[0] || cfg.Hosts[1] != want[1] {
		t.Errorf("Hosts = %v, want %v", cfg.Hosts, want)
	}
}

func TestParseConfig_UnknownGroupListsAvailableGroups(t *testing.T) {
	path := writeTempConfig(t, t.TempDir(), "prod:\n  - web1\nstaging:\n  - web2\n")
	var errOut strings.Builder
	_, err := parseConfig([]string{"--group", "qa", "--config", path, "--", "pattern"}, &errOut)
	if err == nil {
		t.Fatal("expected error for unknown group")
	}
	for _, want := range []string{"qa", "prod", "staging"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("err = %v, want it to mention %q", err, want)
		}
	}
}

func TestParseConfig_GroupDefaultConfigPath(t *testing.T) {
	home := t.TempDir()
	writeTempConfig(t, home, "prod:\n  - web1\n")
	t.Setenv("HOME", home)

	var errOut strings.Builder
	cfg, err := parseConfig([]string{"--group", "prod", "--", "pattern"}, &errOut)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(cfg.Hosts) != 1 || cfg.Hosts[0] != "web1" {
		t.Errorf("Hosts = %v, want [web1]", cfg.Hosts)
	}
}

func TestParseConfig_GroupMissingConfigFile(t *testing.T) {
	home := t.TempDir() // no .mugo written here
	t.Setenv("HOME", home)

	var errOut strings.Builder
	_, err := parseConfig([]string{"--group", "prod", "--", "pattern"}, &errOut)
	if err == nil || !strings.Contains(err.Error(), "does not exist") {
		t.Errorf("err = %v, want it to mention the config file does not exist", err)
	}
}

func TestRun_HelpReturnsZero(t *testing.T) {
	var out, errOut strings.Builder
	code := Run([]string{"--help"}, &out, &errOut)
	if code != 0 {
		t.Errorf("Run(--help) = %d, want 0", code)
	}
}

func TestRun_HelpShowsDoubleDashFlags(t *testing.T) {
	var out, errOut strings.Builder
	Run([]string{"--help"}, &out, &errOut)

	for _, want := range []string{"--hosts", "--group", "--color", "--dry-run"} {
		if !strings.Contains(errOut.String(), want) {
			t.Errorf("help output missing %q; got:\n%s", want, errOut.String())
		}
	}
	if regexp.MustCompile(`(?m)^  -[a-z]`).MatchString(errOut.String()) {
		t.Errorf("help output has a single-dash flag line; got:\n%s", errOut.String())
	}
}

func TestRun_MissingHostsReturnsTwo(t *testing.T) {
	var out, errOut strings.Builder
	code := Run([]string{"--", "pattern"}, &out, &errOut)
	if code != 2 {
		t.Errorf("Run without --hosts = %d, want 2", code)
	}
	if !strings.Contains(errOut.String(), "no hosts specified") {
		t.Errorf("errOut = %q, want it to mention missing hosts", errOut.String())
	}
}

func TestExitCode(t *testing.T) {
	cases := []struct {
		name    string
		results []runner.Result
		want    int
	}{
		{"single match", []runner.Result{{Host: "h1", ExitCode: 0}}, 0},
		{"all no match", []runner.Result{{Host: "h1", ExitCode: 1}, {Host: "h2", ExitCode: 1}}, 1},
		{"one match one no match", []runner.Result{{Host: "h1", ExitCode: 0}, {Host: "h2", ExitCode: 1}}, 0},
		{"local error wins over match", []runner.Result{{Host: "h1", ExitCode: 0}, {Host: "h2", Err: errors.New("timeout")}}, 2},
		{"grep error exit code", []runner.Result{{Host: "h1", ExitCode: 2}}, 2},
		{"ssh connection failure", []runner.Result{{Host: "h1", ExitCode: 255}}, 2},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := exitCode(c.results)
			if got != c.want {
				t.Errorf("exitCode(%v) = %d, want %d", c.results, got, c.want)
			}
		})
	}
}

func TestReportExitCode_PrintsMessageOnlyWhenNoMatchFound(t *testing.T) {
	cases := []struct {
		name        string
		results     []runner.Result
		wantCode    int
		wantMessage bool
	}{
		{"match found", []runner.Result{{Host: "h1", ExitCode: 0}}, 0, false},
		{"no match anywhere", []runner.Result{{Host: "h1", ExitCode: 1}, {Host: "h2", ExitCode: 1}}, 1, true},
		{"error", []runner.Result{{Host: "h1", ExitCode: 255}}, 2, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var stderr strings.Builder
			got := reportExitCode(c.results, &stderr, "auto")
			if got != c.wantCode {
				t.Errorf("reportExitCode(%v) = %d, want %d", c.results, got, c.wantCode)
			}
			hasMessage := strings.Contains(stderr.String(), "no match found")
			if hasMessage != c.wantMessage {
				t.Errorf("stderr = %q, wantMessage = %v", stderr.String(), c.wantMessage)
			}
		})
	}
}

func TestReportExitCode_ColorsMessageWhenEnabled(t *testing.T) {
	var stderr strings.Builder
	reportExitCode([]runner.Result{{Host: "h1", ExitCode: 1}}, &stderr, "always")
	if !strings.Contains(stderr.String(), "\033[") {
		t.Errorf("stderr = %q, want it to contain an ANSI escape code", stderr.String())
	}
}

func TestParseConfig_InvalidColorValue(t *testing.T) {
	var errOut strings.Builder
	_, err := parseConfig([]string{"--hosts", "h1", "--color", "rainbow", "--", "pattern"}, &errOut)
	if err == nil || !strings.Contains(err.Error(), "invalid --color value") {
		t.Errorf("err = %v, want it to mention invalid --color value", err)
	}
}

func TestParseConfig_ColorModeDefaultsToAuto(t *testing.T) {
	var errOut strings.Builder
	cfg, err := parseConfig([]string{"--hosts", "h1", "--", "pattern"}, &errOut)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.ColorMode != "auto" {
		t.Errorf("ColorMode = %q, want %q", cfg.ColorMode, "auto")
	}
}

func TestPrintSummary(t *testing.T) {
	results := []runner.Result{
		{Host: "h1", ExitCode: 0},
		{Host: "h2", ExitCode: 1},
		{Host: "h3", Err: errors.New("timed out")},
		{Host: "h4", ExitCode: 255},
	}
	var buf strings.Builder
	printSummary(results, "never", &buf)
	out := buf.String()

	for _, want := range []string{
		"h1",
		"h2 (no match)",
		"h3: timed out",
		"h4: ssh/grep exited with code 255",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("summary = %q, want it to contain %q", out, want)
		}
	}
	if strings.Contains(out, "\033[") {
		t.Errorf("summary = %q, want no ANSI codes with color mode never", out)
	}
}

func TestPrintSummary_ColorsWhenAlways(t *testing.T) {
	var buf strings.Builder
	printSummary([]runner.Result{{Host: "h1", ExitCode: 0}}, "always", &buf)
	if !strings.Contains(buf.String(), "\033[") {
		t.Errorf("summary = %q, want it to contain an ANSI escape code", buf.String())
	}
}
