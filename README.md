# mugo

```
        .-. .-.  ,--,    .---.  
|\    /|| | | |.' .'    / .-. ) 
|(\  / || | | ||  |  __ | | |(_)
(_)\/  || | | |\  \ ( _)| | | | 
| \  / || `-')| \  `-) )\ `-' / 
| |\/| |`---(_) )\____/  )---'  
'-'  '-'       (__)     (_)     
```

Current version: **0.1.0**

`mugo` runs `grep` in parallel over SSH against a list of hosts — think of it
as a minimal, purpose-built `pssh`/`parallel-ssh` for grep. It shells out to
your system's real `ssh` binary, so anything your `ssh` already supports
(`~/.ssh/config` host aliases, `ProxyJump`/jump hosts, `ssh-agent`,
`known_hosts`) works with `mugo` for free.

## How the command line works

Common `grep` flags and common `ssh` flags collide (`-i` means "ignore case"
in grep, but "identity file" in ssh), so `mugo` never mixes them in the same
namespace:

- **`mugo`'s own flags** are always long-form (`--hosts`, `--group`, `--ssh-args`, ...).
- **`--ssh-args`** takes a single quoted string of real ssh options, forwarded as-is to the local `ssh` process.
- **Everything after a literal `--`** is the grep invocation (flags, pattern, paths) and is forwarded verbatim to `grep` on each remote host.

```
mugo --hosts host1,host2,... [flags] -- <grep args...>
```

## Building

Requires Go 1.26.3+ and a working `ssh` client on your `PATH`.

```
go build -o mugo ./cmd/mugo
```

Or run it directly during development:

```
go run ./cmd/mugo --hosts host1,host2 -- -i 'ERROR' /var/log
```

Run `mugo --help` (or `-h`) any time for the full flag reference and usage
examples, shown with the banner above and the current version.

## Usage

```
mugo --hosts host1,host2,... [--ssh-args "ssh options"] [--parallel N] [--timeout D] [--color auto|always|never] [--output grouped|raw] -- <grep args...>
mugo --group name [--config path] [--ssh-args "ssh options"] [--parallel N] [--timeout D] [--color auto|always|never] [--output grouped|raw] -- <grep args...>
```

| Flag          | Default              | Description |
|---------------|----------------------|-------------|
| `--hosts`     | *(required unless `--group`)* | Comma-separated list of hosts to run grep on. |
| `--group`     | `""`                 | Name of a host group from the config file (mutually exclusive with `--hosts`). |
| `--config`    | `""`                 | Path to the YAML config file. Only used with `--group`; defaults to `~/.mugo` if omitted. |
| `--ssh-args`  | `""`                 | ssh options, e.g. `"-i ~/.ssh/id_rsa -J bastion.example.com"` (whitespace-split, no quote support). |
| `--parallel`  | `min(len(hosts), 10)`| Max concurrent ssh connections. |
| `--timeout`   | `30s`                | Per-host timeout. |
| `--color`     | `auto`               | `auto`, `always`, or `never` — colors each host's line prefix (a distinct color per hostname), colors the per-host summary, and forces remote grep's own `--color=always` unless you've already passed your own `--color` flag after `--`. |
| `--output`    | `grouped`            | `grouped` keeps each host's lines together as one block, printed as soon as that host finishes. `raw` streams lines from all hosts interleaved in real time as they arrive. |
| `--dry-run`   | `false`              | Print the ssh command that would be run for each host (including the shell-quoted grep arguments) without contacting any host. |

## Examples

Basic run against a few hosts:

```
mugo --hosts web1,web2,web3 -- -i -r 'ERROR' /var/log
```

Using a jump host and a specific identity file:

```
mugo --hosts db1.internal --ssh-args "-i ~/.ssh/id_rsa -J bastion.example.com" -- -A 3 -B 2 'panic' /var/log/app.log
```

Higher parallelism and a shorter timeout for a large fleet:

```
mugo --hosts $(seq -f 'web%02g' 1 50 | paste -sd,) --parallel 20 --timeout 10s -- -c 'OutOfMemory' /var/log/app.log
```

Force colored match highlighting even when `--color` is left at its default:

```
mugo --hosts web1,web2 --color always -- -i -r 'ERROR' /var/log
```

See exactly what would run on each host, without touching any of them —
useful for sanity-checking quoting or flags before firing at a real fleet:

```
mugo --hosts web1,web2 --dry-run -- -i -A 3 'ERROR' /var/log
```
```
web1: ssh web1 grep '-i' '-A' '3' 'ERROR'
web2: ssh web2 grep '-i' '-A' '3' 'ERROR'
```

### Host groups via a config file

Instead of typing `--hosts` every time, group hosts under a name in a YAML
config file (default location: `~/.mugo`):

```yaml
prod:
  - web1.prod.example.com
  - web2.prod.example.com
  - web3.prod.example.com

staging:
  - web1.staging.example.com
  - web2.staging.example.com

dev:
  - web1.dev.example.com
```

```
mugo --group prod -- -i -r 'ERROR' /var/log
mugo --group staging --config ./my-hosts.yaml -- -i -r 'ERROR' /var/log
```

Only flat `group: [hosts...]` mappings are supported — no per-group
`--ssh-args`, no nested groups.

## Output

Each output line is prefixed with the originating host. When color is
enabled (the default is `auto`, see `--color` above), each hostname's prefix
is colored — a distinct color per hostname, picked deterministically from
its name, so the same host always gets the same color, run after run,
making it easy to visually track a given host across interleaved or grouped
output.

By default (`--output grouped`), each host's lines are also kept together
as one contiguous block, printed as soon as that host finishes — so output
from a fast host never gets interrupted by a slower one:

```
web1: 2026-07-22 10:00:01 INFO starting up
web1: 2026-07-22 10:00:02 ERROR disk full on /var
web2: 2026-07-22 10:00:03 INFO retrying
web2: 2026-07-22 10:00:04 ERROR connection refused
```

Use `--output raw` to instead stream lines from all hosts interleaved in
real time as they arrive, which can be useful for watching a fleet-wide
event happen live:

```
web2: 2026-07-22 10:00:03 INFO retrying
web1: 2026-07-22 10:00:02 ERROR disk full on /var
web1: 2026-07-22 10:00:01 INFO starting up
web2: 2026-07-22 10:00:04 ERROR connection refused
```

After all hosts finish, a per-host summary is printed:

```
  ✓ web1              # match found
  · web2 (no match)
  ✗ web3: timed out after 30s
```

## Exit codes

`mugo` mirrors `grep`'s own exit codes, aggregated across all hosts:

- **0** — at least one host matched.
- **1** — every host ran cleanly, but none matched.
- **2** — at least one host had an ssh connection failure, a grep error, or a local error (e.g. timeout). Errors always take priority over a match found elsewhere, so an unreachable host is never hidden behind another host's success.

## Known limitations

- `--ssh-args` is whitespace-split (`strings.Fields`), not a full shell tokenizer — a quoted path containing a space won't split correctly.
- Killing a timed-out host kills the local `ssh` client, but cannot guarantee the remote command itself is killed (inherent to shelling out to `ssh` rather than speaking the SSH protocol directly).
- No `--hosts-file`, no per-group ssh-args, no nested config groups, no retries.

## Windows

mugo works on Windows as long as an `ssh` client (e.g. the built-in Windows
OpenSSH Client feature) is on your `PATH` — `%USERPROFILE%\.ssh\config` is
read the same way `~/.ssh/config` is on macOS/Linux.

One gotcha: **`cmd.exe` (Command Prompt) does not treat single quotes as a
quoting mechanism** — only double quotes group text containing spaces into
one argument. `'Connected to host'` in `cmd.exe` is passed through as four
separate words (`'Connected`, `to`, `host'`, ...), not one pattern, which
will make remote `grep` fail with confusing "No such file or directory"
errors for words that got split off. Use double quotes for any grep
argument containing spaces instead:

```
mugo --group prod -- "Connected to host" applog
```

PowerShell doesn't have this problem — both single and double quotes group
text with spaces there, much like on macOS/Linux.
