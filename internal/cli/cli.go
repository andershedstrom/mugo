// Package cli implements mugo's command-line interface: parsing flags,
// separating mugo/ssh/grep argument namespaces, and driving the runner.
package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/andershedstrom/mugo/internal/runner"
)

const usage = `mugo runs grep in parallel over ssh against a list of hosts.

Usage:

  mugo --hosts host1,host2,... [--ssh-args "ssh options"] [--parallel N] [--timeout D] -- <grep args...>

Example:

  mugo --hosts host1,host2,host3 --ssh-args "-i ~/.ssh/id_rsa -J bastion.example.com" --parallel 10 -- -i -A 3 -B 2 -r 'ERROR' /var/log

Flags:
`

const defaultParallel = 10
const defaultTimeout = 30 * time.Second

// Config is the fully parsed and validated set of options for one mugo run.
type Config struct {
	Hosts    []string
	SSHArgs  []string
	GrepArgs []string
	Parallel int
	Timeout  time.Duration
}

// Run parses args, executes the grep-over-ssh fan-out, and returns the
// process exit code. It never calls os.Exit itself.
func Run(args []string, stdout, stderr io.Writer) int {
	cfg, err := parseConfig(args, stderr)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		fmt.Fprintln(stderr, "mugo:", err)
		return 2
	}

	results := runner.Run(context.Background(), runner.Config{
		Hosts:    cfg.Hosts,
		SSHArgs:  cfg.SSHArgs,
		GrepArgs: cfg.GrepArgs,
		Parallel: cfg.Parallel,
		Timeout:  cfg.Timeout,
	}, stdout, stderr)

	return reportExitCode(results, stderr)
}

// reportExitCode computes the aggregate exit code and, when it is 1 (ran
// cleanly everywhere, no host matched), prints a message so that outcome
// isn't mistaken for an error hidden behind a bare "exit status 1".
func reportExitCode(results []runner.Result, stderr io.Writer) int {
	code := exitCode(results)
	if code == 1 {
		fmt.Fprintln(stderr, "mugo: no match found on any host")
	}
	return code
}

func parseConfig(args []string, errOut io.Writer) (Config, error) {
	fs := flag.NewFlagSet("mugo", flag.ContinueOnError)
	fs.SetOutput(errOut)
	fs.Usage = func() {
		fmt.Fprint(errOut, usage)
		fs.PrintDefaults()
	}

	hostsFlag := fs.String("hosts", "", "comma-separated list of hosts to run grep on (required)")
	sshArgsFlag := fs.String("ssh-args", "", `ssh options, e.g. "-i ~/.ssh/id_rsa -J bastion.example.com" (whitespace-split, no quote support)`)
	parallelFlag := fs.Int("parallel", 0, "max concurrent ssh connections (default: min(len(hosts), 10))")
	timeoutFlag := fs.Duration("timeout", defaultTimeout, "per-host timeout")

	if err := fs.Parse(args); err != nil {
		return Config{}, err
	}

	hosts := splitAndTrim(*hostsFlag)
	if len(hosts) == 0 {
		return Config{}, errors.New("no hosts specified (use --hosts host1,host2,...)")
	}

	grepArgs := fs.Args()
	if len(grepArgs) == 0 {
		return Config{}, errors.New("no grep arguments specified (put them after --)")
	}

	parallel := *parallelFlag
	if parallel <= 0 {
		parallel = min(len(hosts), defaultParallel)
	}
	if parallel < 1 {
		parallel = 1
	}

	return Config{
		Hosts:    hosts,
		SSHArgs:  strings.Fields(*sshArgsFlag),
		GrepArgs: grepArgs,
		Parallel: parallel,
		Timeout:  *timeoutFlag,
	}, nil
}

func splitAndTrim(s string) []string {
	var out []string
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}

// exitCode aggregates per-host results into mugo's process exit code:
// 0 if at least one host matched, 1 if none matched but no host errored,
// 2 if any host had a connection/ssh/grep error. Errors take priority over
// a match found elsewhere, so a silently unreachable host is never hidden
// behind another host's success.
func exitCode(results []runner.Result) int {
	anyMatch := false
	for _, r := range results {
		if r.Err != nil || (r.ExitCode != 0 && r.ExitCode != 1) {
			return 2
		}
		if r.ExitCode == 0 {
			anyMatch = true
		}
	}
	if anyMatch {
		return 0
	}
	return 1
}
