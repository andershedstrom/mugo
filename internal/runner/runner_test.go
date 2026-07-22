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
	res := runHost(context.Background(), cfg, "host1", &out, &errOut, &outMu, &errMu)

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
	res := runHost(context.Background(), cfg, "host1", &out, &errOut, &outMu, &errMu)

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
	res := runHost(context.Background(), cfg, "host1", &out, &errOut, &outMu, &errMu)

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
	res := runHost(context.Background(), cfg, "host1", &out, &errOut, &outMu, &errMu)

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
