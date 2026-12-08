---
title: "tiv documentation"
description: "Turn Terraform plans and state into interactive browser reports, with a quick project summary in the terminal"
sidebar:
  label: "Overview"
  order: 0
---

`tiv` (Terraform Infrastructure Viewer) turns Terraform plans and state into interactive reports in your browser, and gives you a quick project summary in the terminal.

- [`tiv plan`](plan/): see what a plan will add, change, and destroy before you apply it
- [`tiv state`](state/): browse everything Terraform currently manages
- [`tiv summary`](summary/): a one-screen project overview in the terminal
- [`tiv diff`](diff/): compare two plans or two states to see what a change does
- [Samples](samples/): try every command without real infrastructure

## Install

Latest release: **unreleased**. Download the archive for your platform from the [releases page](https://github.com/myerscode/tiv/releases): Linux, macOS and Windows, on amd64 and arm64. Each release lists a `checksums.txt` to verify it against. Unpack it and put `tiv` somewhere on your `PATH`; `tiv --version` says which release you have.

With the [GitHub CLI](https://cli.github.com/), fetch the latest release for your platform directly:

```sh
gh release download --repo myerscode/tiv --pattern 'tiv_*_darwin_arm64.tar.gz'
```

Or build from source (Go 1.27 or later):

```sh
go build -o tiv .
```

## Quick start

Run from any initialized Terraform directory:

```sh
tiv plan
```

tiv runs `terraform plan` for you, converts the result, and opens a report in your browser showing every planned change with attribute diffs and a dependency graph.

```sh
tiv state      # browse current infrastructure the same way
tiv summary    # quick overview without leaving the terminal
```

Add `--console` to `plan` or `state` to review the same report in the terminal instead:

![tiv plan --console reviewing a plan in the terminal: a change opened into its diff, the replaced queue found by search with the reason and the attribute forcing the replacement, a dependency followed, and the graph, list and module views](/assets/gifs/plan-console.gif)

## How tiv finds its input

Every command resolves input the same way, stopping at the first source that works:

1. An explicit flag (`--plan`, `--state`, `--plan-file`)
2. Piped or redirected stdin
3. A default file in the current directory (`plan.json` for plan, `state.json` or `terraform.tfstate` for state)
4. Running terraform for you in the current directory

A leftover default file that turns out to be empty or unreadable is skipped with a warning rather than stopping the chain. A file you name explicitly is never second-guessed: if it is unusable you get an error.

When tiv reaches step 4 it shows a spinner while terraform works. Ctrl+C cancels cleanly, stopping the terraform process underneath.

## The report server

`plan` and `state` serve their report from a temporary web server on your machine:

- Bound to `127.0.0.1` only. Nothing is reachable from other machines.
- The URL carries a random token made for each run, so other users and programs on your machine cannot read the report either. Open the printed URL as is.
- Default port 4747. If that port is busy, a random free port is chosen and printed. `--port` pins a specific one.
- Your browser opens automatically. Pass `--open=false` to skip that and open the printed URL, token included, yourself.
- The server runs until you press Ctrl+C.

The report runs entirely offline: the graph's rendering libraries are bundled into the
binary, so nothing is fetched from the network.

Pass `-o report.html` to `plan` or `state` to write a single self-contained HTML file
instead of serving it. The file embeds the report and the viewer, opens straight from
disk, and makes no network request, so you can attach it to a pull request or share it.

Both formats contain what the report shows: resource names and topology, and every
attribute value from your plan or state. Values terraform marks sensitive are masked,
but anything a provider does not mark, such as user data, policy documents or
endpoints, is included as-is. tiv writes these files readable by you only; review one
before you share it, the same way you would the plan or state it came from.

Pass `-o report.json` instead to save the report itself. The saved file reopens in the
browser, the console or Markdown with `tiv plan --plan report.json` or
`tiv state --state report.json`, without re-running terraform. It reflects the
infrastructure when it was saved, and tiv says so when it reopens one.

## Global flags

Available on every command:

| Flag | What it does |
|------|--------------|
| `--version` | Print the tiv version (`tiv --version`) |
| `-v, --verbose` | Show debug detail: which input source was used, terraform invocations |
| `-q, --quiet` | Only show errors |

Logs go to stderr. Data (summary text, `--json` output, the report URL) goes to stdout, so piping stays clean:

```sh
tiv summary --json -q | jq .
```
