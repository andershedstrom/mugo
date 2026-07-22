// Package cli implements mugo's command-line interface: parsing flags,
// separating mugo/ssh/grep argument namespaces, and driving the runner.
package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"regexp"
	"strings"
	"time"

	"github.com/andershedstrom/mugo/internal/color"
	"github.com/andershedstrom/mugo/internal/config"
	"github.com/andershedstrom/mugo/internal/runner"
)

// singleDashFlagLine matches the "  -name" line prefix that flag.FlagSet's
// PrintDefaults always emits, regardless of how many dashes the flag was
// defined with. mugo's own flags are all long-form, so the help output
// should show them as "--name" to match how they're actually typed.
var singleDashFlagLine = regexp.MustCompile(`(?m)^(  )-`)

// Version is mugo's release version, shown in --help output.
const Version = "0.1.0"

// banner can't be a raw string (backtick-delimited) since the art itself
// contains literal backtick characters.
const banner = "\n" +
	"        .-. .-.  ,--,    .---.  \n" +
	"|\\    /|| | | |.' .'    / .-. ) \n" +
	"|(\\  / || | | ||  |  __ | | |(_)\n" +
	"(_)\\/  || | | |\\  \\ ( _)| | | | \n" +
	"| \\  / || `-')| \\  `-) )\\ `-' / \n" +
	"| |\\/| |`---(_) )\\____/  )---'  \n" +
	"'-'  '-'       (__)     (_)     \n"

const usage = `mugo runs grep in parallel over ssh against a list of hosts.

Usage:

  mugo --hosts host1,host2,... [--ssh-args "ssh options"] [--parallel N] [--timeout D] [--output grouped|raw] -- <grep args...>
  mugo --group name [--config path] [--ssh-args "ssh options"] [--parallel N] [--timeout D] [--output grouped|raw] -- <grep args...>

Examples:

  mugo --hosts host1,host2,host3 -- -i -r 'ERROR' /var/log
  mugo --hosts db1.internal --ssh-args "-i ~/.ssh/id_rsa -J bastion.example.com" -- -A 3 -B 2 'panic' /var/log/app.log
  mugo --group prod -- -i -r 'ERROR' /var/log
  mugo --hosts host1,host2 --dry-run -- -i -r 'ERROR' /var/log

Flags:
`

const defaultParallel = 10
const defaultTimeout = 30 * time.Second

// Config is the fully parsed and validated set of options for one mugo run.
type Config struct {
	Hosts      []string
	SSHArgs    []string
	GrepArgs   []string
	Parallel   int
	Timeout    time.Duration
	ColorMode  string // "auto", "always", or "never"
	OutputMode string // "grouped" or "raw"
	DryRun     bool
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

	if cfg.DryRun {
		return dryRun(cfg, stdout)
	}

	stdoutColor := color.Enabled(cfg.ColorMode, stdout)

	results := runner.Run(context.Background(), runner.Config{
		Hosts:    cfg.Hosts,
		SSHArgs:  cfg.SSHArgs,
		GrepArgs: maybeForceGrepColor(cfg.GrepArgs, stdoutColor),
		Parallel: cfg.Parallel,
		Timeout:  cfg.Timeout,
		Grouped:  cfg.OutputMode == "grouped",
		Color:    stdoutColor,
	}, stdout, stderr)

	printSummary(results, cfg.ColorMode, stderr)
	return reportExitCode(results, stderr, cfg.ColorMode)
}

// dryRun prints, for every host, the exact ssh command that would be run —
// including the POSIX-shell-quoted grep arguments — without contacting any
// host. It always returns exit code 0, since nothing was actually attempted.
func dryRun(cfg Config, stdout io.Writer) int {
	for _, host := range cfg.Hosts {
		args := runner.SSHCommand(runner.Config{SSHArgs: cfg.SSHArgs, GrepArgs: cfg.GrepArgs}, host)
		fmt.Fprintf(stdout, "%s: ssh %s\n", host, strings.Join(args, " "))
	}
	return 0
}

// maybeForceGrepColor prepends --color=always to grepArgs when colorEnabled
// is true and the user hasn't already passed their own --color flag.
// Remote grep's stdout is a pipe over ssh, not a terminal, so grep's own
// "--color=auto" default would otherwise never trigger.
func maybeForceGrepColor(grepArgs []string, colorEnabled bool) []string {
	if !colorEnabled {
		return grepArgs
	}
	for _, a := range grepArgs {
		if a == "--color" || strings.HasPrefix(a, "--color=") {
			return grepArgs
		}
	}
	out := make([]string, 0, len(grepArgs)+1)
	out = append(out, "--color=always")
	return append(out, grepArgs...)
}

// printSummary prints a one-line, per-host outcome report after a run
// completes: a green check for a match, a plain bullet for no match, and a
// red cross with the failure reason for anything else.
func printSummary(results []runner.Result, colorMode string, w io.Writer) {
	enabled := color.Enabled(colorMode, w)
	for _, r := range results {
		switch {
		case r.Err != nil:
			fmt.Fprintf(w, "  %s %s: %s\n", color.Paint(enabled, color.Red, "✗"), r.Host, r.Err)
		case r.ExitCode == 0:
			fmt.Fprintf(w, "  %s %s\n", color.Paint(enabled, color.Green, "✓"), r.Host)
		case r.ExitCode == 1:
			fmt.Fprintf(w, "  · %s (no match)\n", r.Host)
		default:
			fmt.Fprintf(w, "  %s %s: ssh/grep exited with code %d\n", color.Paint(enabled, color.Red, "✗"), r.Host, r.ExitCode)
		}
	}
}

// reportExitCode computes the aggregate exit code and, when it is 1 (ran
// cleanly everywhere, no host matched), prints a message so that outcome
// isn't mistaken for an error hidden behind a bare "exit status 1".
func reportExitCode(results []runner.Result, stderr io.Writer, colorMode string) int {
	code := exitCode(results)
	if code == 1 {
		enabled := color.Enabled(colorMode, stderr)
		fmt.Fprintln(stderr, color.Paint(enabled, color.Yellow, "mugo: no match found on any host"))
	}
	return code
}

func parseConfig(args []string, errOut io.Writer) (Config, error) {
	fs := flag.NewFlagSet("mugo", flag.ContinueOnError)
	fs.SetOutput(errOut)
	fs.Usage = func() {
		fmt.Fprint(errOut, banner)
		fmt.Fprintf(errOut, "mugo %s\n\n", Version)
		fmt.Fprint(errOut, usage)

		var defaults strings.Builder
		fs.SetOutput(&defaults)
		fs.PrintDefaults()
		fs.SetOutput(errOut)
		fmt.Fprint(errOut, singleDashFlagLine.ReplaceAllString(defaults.String(), "$1--"))
	}

	hostsFlag := fs.String("hosts", "", "comma-separated list of hosts to run grep on (required, unless --group is used)")
	groupFlag := fs.String("group", "", "name of a host group from the config file (mutually exclusive with --hosts)")
	configFlag := fs.String("config", "", "path to the YAML config file (default: ~/.mugo; only used with --group)")
	sshArgsFlag := fs.String("ssh-args", "", `ssh options, e.g. "-i ~/.ssh/id_rsa -J bastion.example.com" (whitespace-split, no quote support)`)
	parallelFlag := fs.Int("parallel", 0, "max concurrent ssh connections (default: min(len(hosts), 10))")
	timeoutFlag := fs.Duration("timeout", defaultTimeout, "per-host timeout")
	colorFlag := fs.String("color", "auto", `when to colorize output: "auto", "always", or "never" (also forces remote grep's own --color=always unless already specified)`)
	outputFlag := fs.String("output", "grouped", `how to display output: "grouped" (each host's lines kept together) or "raw" (interleaved as it arrives)`)
	dryRunFlag := fs.Bool("dry-run", false, "print the ssh command that would be run for each host, without running it")

	if err := fs.Parse(args); err != nil {
		return Config{}, err
	}

	switch *colorFlag {
	case "auto", "always", "never":
	default:
		return Config{}, fmt.Errorf("invalid --color value %q (want auto, always, or never)", *colorFlag)
	}

	switch *outputFlag {
	case "grouped", "raw":
	default:
		return Config{}, fmt.Errorf("invalid --output value %q (want grouped or raw)", *outputFlag)
	}

	hosts, err := resolveHosts(*hostsFlag, *groupFlag, *configFlag)
	if err != nil {
		return Config{}, err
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
		Hosts:      hosts,
		SSHArgs:    strings.Fields(*sshArgsFlag),
		GrepArgs:   grepArgs,
		Parallel:   parallel,
		Timeout:    *timeoutFlag,
		ColorMode:  *colorFlag,
		OutputMode: *outputFlag,
		DryRun:     *dryRunFlag,
	}, nil
}

// resolveHosts determines the host list from exactly one of --hosts or
// --group. It enforces that the two are mutually exclusive, that --config
// is only meaningful alongside --group, and that at least one of --hosts or
// --group is given.
func resolveHosts(hostsFlag, groupFlag, configFlag string) ([]string, error) {
	if hostsFlag != "" && groupFlag != "" {
		return nil, errors.New("--hosts and --group are mutually exclusive")
	}

	if groupFlag == "" {
		if configFlag != "" {
			return nil, errors.New("--config has no effect without --group")
		}
		hosts := splitAndTrim(hostsFlag)
		if len(hosts) == 0 {
			return nil, errors.New("no hosts specified (use --hosts host1,host2,... or --group name)")
		}
		return hosts, nil
	}

	path := configFlag
	if path == "" {
		var err error
		path, err = config.DefaultPath()
		if err != nil {
			return nil, err
		}
	}

	cfg, err := config.Load(path)
	if err != nil {
		return nil, err
	}
	return cfg.Group(groupFlag)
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
