package runner

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"
)

func useFakeSSH(t *testing.T) {
	t.Helper()
	prev := sshBinary
	sshBinary = "testdata/fake-ssh.sh"
	t.Cleanup(func() { sshBinary = prev })
}

func TestSSHCommand(t *testing.T) {
	cfg := Config{
		SSHArgs:  []string{"-i", "/key", "-J", "bastion"},
		GrepArgs: []string{"-i", "-r", "ERROR"},
	}
	got := SSHCommand(cfg, "web1")
	want := []string{"-i", "/key", "-J", "bastion", "web1", "grep", "'-i'", "'-r'", "'ERROR'"}
	if len(got) != len(want) {
		t.Fatalf("SSHCommand = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("SSHCommand[%d] = %q, want %q", i, got[i], want[i])
		}
	}
}

func TestRunHost_EchoesArgvWithQuotedGrepArgs(t *testing.T) {
	useFakeSSH(t)
	t.Setenv("FAKE_SSH_MODE", "echo")

	cfg := Config{
		SSHArgs:  []string{"-i", "/key"},
		GrepArgs: []string{"-i", "-r", "it's; here"},
		Timeout:  5 * time.Second,
	}

	var out, errOut strings.Builder
	var outMu, errMu sync.Mutex
	res := runHost(context.Background(), cfg, "host1", "host1", &out, &errOut, &outMu, &errMu)

	if res.Err != nil {
		t.Fatalf("unexpected error: %v", res.Err)
	}
	if res.ExitCode != 0 {
		t.Fatalf("ExitCode = %d, want 0", res.ExitCode)
	}

	want := "host1: -i /key host1 grep '-i' '-r' 'it'\\''s; here'\n"
	if out.String() != want {
		t.Errorf("stdout = %q, want %q", out.String(), want)
	}
}

func TestRunHost_ExitCodePropagated(t *testing.T) {
	useFakeSSH(t)
	t.Setenv("FAKE_SSH_MODE", "exit")
	t.Setenv("FAKE_SSH_EXIT_CODE", "1")

	cfg := Config{GrepArgs: []string{"pattern"}, Timeout: 5 * time.Second}
	var out, errOut strings.Builder
	var outMu, errMu sync.Mutex
	res := runHost(context.Background(), cfg, "host1", "host1", &out, &errOut, &outMu, &errMu)

	if res.Err != nil {
		t.Fatalf("unexpected error: %v", res.Err)
	}
	if res.ExitCode != 1 {
		t.Fatalf("ExitCode = %d, want 1", res.ExitCode)
	}
}

func TestRunHost_TimeoutIsReportedAsError(t *testing.T) {
	useFakeSSH(t)
	t.Setenv("FAKE_SSH_MODE", "sleep")
	t.Setenv("FAKE_SSH_SLEEP_SECONDS", "5")

	cfg := Config{GrepArgs: []string{"pattern"}, Timeout: 100 * time.Millisecond}
	var out, errOut strings.Builder
	var outMu, errMu sync.Mutex
	res := runHost(context.Background(), cfg, "host1", "host1", &out, &errOut, &outMu, &errMu)

	if res.Err == nil {
		t.Fatal("expected timeout error, got nil")
	}
	if !strings.Contains(res.Err.Error(), "timed out") {
		t.Errorf("error = %v, want it to mention timed out", res.Err)
	}
}

func TestRunHost_StderrCaptured(t *testing.T) {
	useFakeSSH(t)
	t.Setenv("FAKE_SSH_MODE", "stderr")

	cfg := Config{GrepArgs: []string{"pattern"}, Timeout: 5 * time.Second}
	var out, errOut strings.Builder
	var outMu, errMu sync.Mutex
	res := runHost(context.Background(), cfg, "host1", "host1", &out, &errOut, &outMu, &errMu)

	if res.ExitCode != 1 {
		t.Fatalf("ExitCode = %d, want 1", res.ExitCode)
	}
	if !strings.HasPrefix(errOut.String(), "host1: ") {
		t.Errorf("stderr = %q, want host1-prefixed content", errOut.String())
	}
}

func TestRun_FansOutToAllHostsBoundedByParallel(t *testing.T) {
	useFakeSSH(t)
	t.Setenv("FAKE_SSH_MODE", "echo")

	hosts := []string{"h1", "h2", "h3", "h4", "h5"}
	cfg := Config{
		Hosts:    hosts,
		GrepArgs: []string{"pattern"},
		Parallel: 2,
		Timeout:  5 * time.Second,
	}

	var out, errOut strings.Builder
	results := Run(context.Background(), cfg, &out, &errOut)

	if len(results) != len(hosts) {
		t.Fatalf("got %d results, want %d", len(results), len(hosts))
	}
	for i, r := range results {
		if r.Host != hosts[i] {
			t.Errorf("results[%d].Host = %q, want %q", i, r.Host, hosts[i])
		}
		if r.Err != nil || r.ExitCode != 0 {
			t.Errorf("results[%d] = %+v, want success", i, r)
		}
	}
	for _, h := range hosts {
		if !strings.Contains(out.String(), h+": ") {
			t.Errorf("stdout missing prefixed output for host %q; got %q", h, out.String())
		}
	}
}

func TestRun_GroupedOutputKeepsHostBlocksContiguous(t *testing.T) {
	useFakeSSH(t)
	t.Setenv("FAKE_SSH_MODE", "lines")
	t.Setenv("FAKE_SSH_LINE_COUNT", "5")
	t.Setenv("FAKE_SSH_LINE_DELAY", "0.02")

	hosts := []string{"h1", "h2", "h3"}
	cfg := Config{
		Hosts:    hosts,
		GrepArgs: []string{"pattern"},
		Parallel: len(hosts), // run genuinely concurrently to encourage interleaving
		Timeout:  5 * time.Second,
		Grouped:  true,
	}

	var out, errOut strings.Builder
	Run(context.Background(), cfg, &out, &errOut)

	rawLines := strings.Split(strings.TrimRight(out.String(), "\n"), "\n")

	separatorCount := 0
	var lines []string
	for _, line := range rawLines {
		if line == groupSeparator {
			separatorCount++
			continue
		}
		lines = append(lines, line)
	}
	if want := len(hosts) - 1; separatorCount != want {
		t.Errorf("got %d separators, want %d; output:\n%s", separatorCount, want, out.String())
	}

	if len(lines) != len(hosts)*5 {
		t.Fatalf("got %d lines, want %d; output:\n%s", len(lines), len(hosts)*5, out.String())
	}

	seen := map[string]bool{}
	closed := map[string]bool{}
	current := ""
	for _, line := range lines {
		host, _, ok := strings.Cut(line, ":")
		if !ok {
			t.Fatalf("line %q missing host prefix", line)
		}
		if host != current {
			if current != "" {
				closed[current] = true
			}
			if closed[host] {
				t.Fatalf("host %q reappeared after another host's block started; output not grouped:\n%s", host, out.String())
			}
			current = host
		}
		seen[host] = true
	}
	for _, h := range hosts {
		if !seen[h] {
			t.Errorf("no output seen for host %q", h)
		}
	}
}

func TestRun_ColorPaintsHostPrefixButNotResultHost(t *testing.T) {
	useFakeSSH(t)
	t.Setenv("FAKE_SSH_MODE", "echo")

	cfg := Config{
		Hosts:    []string{"h1"},
		GrepArgs: []string{"pattern"},
		Parallel: 1,
		Timeout:  5 * time.Second,
		Color:    true,
	}

	var out, errOut strings.Builder
	results := Run(context.Background(), cfg, &out, &errOut)

	if results[0].Host != "h1" {
		t.Errorf("Result.Host = %q, want plain %q (no ANSI codes)", results[0].Host, "h1")
	}
	if !strings.Contains(out.String(), "\033[") {
		t.Errorf("stdout = %q, want it to contain an ANSI escape code for the host prefix", out.String())
	}
	if !strings.Contains(out.String(), "h1") {
		t.Errorf("stdout = %q, want it to still contain the hostname", out.String())
	}
}

func TestRun_ColorDisabledLeavesPrefixPlain(t *testing.T) {
	useFakeSSH(t)
	t.Setenv("FAKE_SSH_MODE", "echo")

	cfg := Config{Hosts: []string{"h1"}, GrepArgs: []string{"pattern"}, Parallel: 1, Timeout: 5 * time.Second}
	var out, errOut strings.Builder
	Run(context.Background(), cfg, &out, &errOut)

	if strings.Contains(out.String(), "\033[") {
		t.Errorf("stdout = %q, want no ANSI codes when Color is false", out.String())
	}
}

func TestRun_UngroupedIsDefault(t *testing.T) {
	useFakeSSH(t)
	t.Setenv("FAKE_SSH_MODE", "echo")

	cfg := Config{Hosts: []string{"h1"}, GrepArgs: []string{"pattern"}, Parallel: 1, Timeout: 5 * time.Second}
	if cfg.Grouped {
		t.Fatal("zero-value Config.Grouped should be false (raw/streaming by default)")
	}
	var out, errOut strings.Builder
	Run(context.Background(), cfg, &out, &errOut)
	if !strings.Contains(out.String(), "h1: ") {
		t.Errorf("stdout = %q, want h1-prefixed output", out.String())
	}
}
