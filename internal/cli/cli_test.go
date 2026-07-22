package cli

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/andershedstrom/mugo/internal/runner"
)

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

func TestRun_HelpReturnsZero(t *testing.T) {
	var out, errOut strings.Builder
	code := Run([]string{"--help"}, &out, &errOut)
	if code != 0 {
		t.Errorf("Run(--help) = %d, want 0", code)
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
			got := reportExitCode(c.results, &stderr)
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
