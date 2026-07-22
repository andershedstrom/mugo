// Package runner executes a grep invocation over ssh against a list of
// hosts in parallel, streaming prefixed output as it arrives.
package runner

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/andershedstrom/mugo/internal/color"
	"github.com/andershedstrom/mugo/internal/shellquote"
)

// sshBinary is overridden in tests to point at a fake ssh script.
var sshBinary = "ssh"

// groupSeparator is printed between consecutive hosts' blocks in grouped
// mode, so their output stays visually distinguishable even though each
// line is already host-prefixed.
const groupSeparator = "----------------------------------------"

// Config describes one fan-out run across hosts.
type Config struct {
	Hosts    []string
	SSHArgs  []string
	GrepArgs []string
	Parallel int
	Timeout  time.Duration

	// Grouped, when true, keeps each host's stdout/stderr lines together as
	// one contiguous block (flushed once that host finishes) instead of
	// interleaving lines from different hosts as they arrive in real time.
	Grouped bool

	// Color, when true, colors each host's line prefix with a color picked
	// deterministically per hostname, so different hosts are visually
	// distinguishable at a glance.
	Color bool
}

// Result is the outcome of running grep on a single host.
type Result struct {
	Host     string
	ExitCode int // -1 if ssh never produced an exit code; see Err
	Err      error
}

// Run fans out cfg.GrepArgs to every host in cfg.Hosts via ssh, bounded by
// cfg.Parallel concurrent connections. When cfg.Grouped is false, output is
// streamed prefixed with the host name to stdout/stderr as it arrives, and
// lines from different hosts may interleave. When cfg.Grouped is true, each
// host's output is buffered privately and flushed as one contiguous block
// as soon as that host finishes, so a host's lines are never split up by
// another host's output.
func Run(ctx context.Context, cfg Config, stdout, stderr io.Writer) []Result {
	sem := make(chan struct{}, cfg.Parallel)
	var wg sync.WaitGroup
	results := make([]Result, len(cfg.Hosts))

	var outMu, errMu sync.Mutex
	firstBlock := true

	for i, host := range cfg.Hosts {
		wg.Add(1)
		sem <- struct{}{}
		go func(i int, host string) {
			defer wg.Done()
			defer func() { <-sem }()

			label := color.Paint(cfg.Color, color.HostColor(host), host)

			if !cfg.Grouped {
				results[i] = runHost(ctx, cfg, host, label, stdout, stderr, &outMu, &errMu)
				return
			}

			var hostOut, hostErr bytes.Buffer
			var privateOutMu, privateErrMu sync.Mutex
			results[i] = runHost(ctx, cfg, host, label, &hostOut, &hostErr, &privateOutMu, &privateErrMu)

			outMu.Lock()
			if !firstBlock {
				fmt.Fprintln(stdout, groupSeparator)
			}
			firstBlock = false
			stdout.Write(hostOut.Bytes())
			outMu.Unlock()

			errMu.Lock()
			stderr.Write(hostErr.Bytes())
			errMu.Unlock()
		}(i, host)
	}
	wg.Wait()
	return results
}

// SSHCommand returns the argv that would be passed to the local ssh binary
// for host: cfg's ssh options, the destination, and the remote grep
// invocation with each grep argument POSIX-shell-quoted (see
// internal/shellquote) so it survives the remote shell ssh hands it to.
func SSHCommand(cfg Config, host string) []string {
	args := make([]string, 0, len(cfg.SSHArgs)+2+len(cfg.GrepArgs))
	args = append(args, cfg.SSHArgs...)
	args = append(args, host, "grep")
	args = append(args, shellquote.QuoteAll(cfg.GrepArgs)...)
	return args
}

func runHost(ctx context.Context, cfg Config, host, label string, stdout, stderr io.Writer, outMu, errMu *sync.Mutex) Result {
	hostCtx, cancel := context.WithTimeout(ctx, cfg.Timeout)
	defer cancel()

	args := SSHCommand(cfg, host)

	cmd := exec.CommandContext(hostCtx, sshBinary, args...)

	stdoutPipe, err := cmd.StdoutPipe()
	if err != nil {
		return Result{Host: host, ExitCode: -1, Err: fmt.Errorf("stdout pipe: %w", err)}
	}
	stderrPipe, err := cmd.StderrPipe()
	if err != nil {
		return Result{Host: host, ExitCode: -1, Err: fmt.Errorf("stderr pipe: %w", err)}
	}

	if err := cmd.Start(); err != nil {
		return Result{Host: host, ExitCode: -1, Err: fmt.Errorf("starting ssh: %w", err)}
	}

	var pipeWG sync.WaitGroup
	pipeWG.Add(2)
	go func() { defer pipeWG.Done(); streamLines(stdoutPipe, stdout, label, outMu) }()
	go func() { defer pipeWG.Done(); streamLines(stderrPipe, stderr, label, errMu) }()
	pipeWG.Wait() // must drain both pipes before Wait, per os/exec docs

	err = cmd.Wait()
	switch {
	case err == nil:
		return Result{Host: host, ExitCode: 0}
	case hostCtx.Err() == context.DeadlineExceeded:
		return Result{Host: host, ExitCode: -1, Err: fmt.Errorf("timed out after %s", cfg.Timeout)}
	default:
		if exitErr, ok := errors.AsType[*exec.ExitError](err); ok {
			return Result{Host: host, ExitCode: exitErr.ExitCode()}
		}
		return Result{Host: host, ExitCode: -1, Err: err}
	}
}

func streamLines(r io.Reader, w io.Writer, prefix string, mu *sync.Mutex) {
	reader := bufio.NewReader(r)
	for {
		line, err := reader.ReadString('\n')
		if len(line) > 0 {
			mu.Lock()
			fmt.Fprintf(w, "%s: %s", prefix, line)
			if !strings.HasSuffix(line, "\n") {
				fmt.Fprintln(w)
			}
			mu.Unlock()
		}
		if err != nil {
			return
		}
	}
}
