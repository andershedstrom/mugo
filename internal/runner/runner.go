// Package runner executes a grep invocation over ssh against a list of
// hosts in parallel, streaming prefixed output as it arrives.
package runner

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/andershedstrom/mugo/internal/shellquote"
)

// sshBinary is overridden in tests to point at a fake ssh script.
var sshBinary = "ssh"

// Config describes one fan-out run across hosts.
type Config struct {
	Hosts    []string
	SSHArgs  []string
	GrepArgs []string
	Parallel int
	Timeout  time.Duration
}

// Result is the outcome of running grep on a single host.
type Result struct {
	Host     string
	ExitCode int // -1 if ssh never produced an exit code; see Err
	Err      error
}

// Run fans out cfg.GrepArgs to every host in cfg.Hosts via ssh, bounded by
// cfg.Parallel concurrent connections, streaming output prefixed with the
// host name to stdout/stderr as it arrives.
func Run(ctx context.Context, cfg Config, stdout, stderr io.Writer) []Result {
	sem := make(chan struct{}, cfg.Parallel)
	var wg sync.WaitGroup
	results := make([]Result, len(cfg.Hosts))

	var outMu, errMu sync.Mutex

	for i, host := range cfg.Hosts {
		wg.Add(1)
		sem <- struct{}{}
		go func(i int, host string) {
			defer wg.Done()
			defer func() { <-sem }()
			results[i] = runHost(ctx, cfg, host, stdout, stderr, &outMu, &errMu)
		}(i, host)
	}
	wg.Wait()
	return results
}

func runHost(ctx context.Context, cfg Config, host string, stdout, stderr io.Writer, outMu, errMu *sync.Mutex) Result {
	hostCtx, cancel := context.WithTimeout(ctx, cfg.Timeout)
	defer cancel()

	args := make([]string, 0, len(cfg.SSHArgs)+2+len(cfg.GrepArgs))
	args = append(args, cfg.SSHArgs...)
	args = append(args, host, "grep")
	args = append(args, shellquote.QuoteAll(cfg.GrepArgs)...)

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
	go func() { defer pipeWG.Done(); streamLines(stdoutPipe, stdout, host, outMu) }()
	go func() { defer pipeWG.Done(); streamLines(stderrPipe, stderr, host, errMu) }()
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

func streamLines(r io.Reader, w io.Writer, host string, mu *sync.Mutex) {
	reader := bufio.NewReader(r)
	for {
		line, err := reader.ReadString('\n')
		if len(line) > 0 {
			mu.Lock()
			fmt.Fprintf(w, "%s: %s", host, line)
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
