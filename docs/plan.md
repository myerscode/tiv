---
title: "tiv plan"
description: "See what a Terraform plan will add, change, and destroy before you apply it"
sidebar:
  order: 1
---

See what a Terraform plan will do before you apply it: every change with before and after values, and a graph of how the changing resources relate.

## Quick start

From an initialized Terraform directory:

```sh
tiv plan
```

tiv runs `terraform plan` into a temporary file, converts it, and serves the report at `http://127.0.0.1:4747/?token=…`, opening your browser. Nothing is applied, and no plan files are left behind.

## Reading the report

- **A notice** leads the page when the plan is not the whole story: planning stopped on an error, or the plan was made with `-target` or `-exclude` and covers only part of the configuration.
- **Change counts** across the top: add (green), change (amber), destroy (red), replace (purple), and drifted (pink) when refreshing found resources changed outside Terraform. Each chip is a filter. Click one to hide that kind of change in both the list and the graph.
- **The graph** shows changed resources inside their module containers, with arrows for dependencies between them. A module called from another module draws inside its parent's container. Resources the plan leaves alone but that use one it changes are drawn in grey, with grey arrows to what they use (see **Affected** below). Clicking a node jumps to its detail card. When filters change, the graph re-lays itself out.
- **Changed outside Terraform** lists the drifted resources with the diff from what state recorded to what exists now. A drifted resource the plan also changes is tagged "drifted" on its change card, so you can tell a reaction from a planned change.
- **Change cards**, grouped by module, say what will happen and, when Terraform recorded one, why: "cannot be updated in place", "no longer in configuration", "waiting on a pending change". A resource an import block brings in is tagged "import"; one a moved block renamed says where it moved from. Each card expands to an attribute diff laid out the way `terraform plan` prints it: nested blocks, objects and lists indent their members beneath them, with list elements numbered `[0]`, `[1]`. Values Terraform cannot know yet show as `(known after apply)`. Sensitive values are masked, whole objects included; a masked value that changes still shows as changed, as `terraform plan` shows it. Updates show only the attributes that change, with a count of the hidden unchanged ones at every level, and the attribute that forces a replacement is tagged.
- **Dependency chips** on each card ("depends on" / "used by") jump to the related resource.
- **Affected** lists the resources the plan leaves alone that use one it changes: the blast radius the change list cannot show. A policy that points at a queue being replaced, or a DNS record aimed at a zone being updated, is listed with links to the changes it uses. The `affected` chip hides or shows them, in the list and the graph. They come from the references in the plan's configuration, so a dependency Terraform does not know about, such as a hardcoded ARN or a reference through a `local`, is not found.
- **Moved** lists every resource a moved block renamed, old address to new, including the ones the plan then leaves alone.
- **Outputs** lists the root outputs the plan changes with their before and after values, masked when sensitive, and counts the ones it leaves alone.
- **Configuration** shows how the project is put together, read from the plan's configuration block: the module calls as a tree (source, version constraint, `count` or `for_each`, the inputs each call passes and the outputs it exposes, and its resource count), the root variables (description, whether they are required, and the value this plan used), and the provider configurations with how many resources use each. It is collapsed until opened, and `--markdown` and the JSON report carry it too. It lists the references an input or output uses, such as `var.region` or `module.ordering.queue_arn`, never constant values. A sensitive variable's value is shown as `(sensitive)` in every format. Locals are not shown, because plan JSON does not include them. A plan without a configuration block has no section.
- **Search** filters cards by resource address. Screen readers hear how many resources the filters leave once typing pauses.

## Console mode

Pass `--console` to review the same plan without leaving the terminal:

```sh
tiv plan --console
```

![tiv plan --console: opening a change into its diff, searching for the replaced queue and reading why it is replaced, following an edge to a resource that uses it, then cycling the graph, list and module views](/assets/gifs/plan-console.gif)

Changed resources are laid out in dependency columns, each card bordered in its action's colour and led by its sign: `+` create (green), `~` update (amber), `−` destroy (red), `±` replace (purple), `≠` drifted (pink) for a resource changed outside Terraform that the plan leaves alone. Resources the plan leaves alone stay hidden until you ask for them, except the affected ones, which use something the plan changes: they show from the start with a grey border, and the list view tags them `affected`. The header counts drifted resources, changed outputs and moves alongside the actions, and its first line warns when the plan errored or is partial.

- `↑↓` move within a column; `←→` follow dependency edges across columns, with connector arrows drawn beside the selection
- `space` expands the selected change into a diff: `-` lines are values leaving, `+` lines are values arriving, `(known after apply)` marks what Terraform cannot know yet, and sensitive values stay masked. Nested blocks and objects indent their members beneath them, each noting how many unchanged members it hides, and the attribute forcing a replacement says so beside its name. The diff opens with what else there is to know: why Terraform chose the action, where a moved resource came from, the ID an import brings a resource in under, and whether the resource had also changed outside Terraform. The footer repeats the reason beside the action, and a resource an import block brings in or that also drifted is badged wherever it is listed
- `u` reveals the unchanged resources, with their current values; press it again to hide them
- `a` hides the affected resources, and shows them again
- `t` cycles three views of the plan: the dependency graph, a flat list, and the modules the changes sit in. The module view shows what each module is passed and declares
- `/` searches by resource address and `Enter` jumps to the first match, then `n` and `N` walk forward and back through the rest
- `m` cycles all → each action present; `p` cycles providers; the two filters combine
- `?` shows the full key reference; `q` quits

The browser is the default. `--console` shows the report in the terminal instead.

## Supplying a plan yourself

Terraform saves plans as a binary file that no tool reads directly. `terraform show -json` converts it, so producing plan input by hand is a two-step process:

```sh
terraform plan -out=tf.plan
terraform show -json tf.plan > plan.json
```

Then any of these work:

```sh
tiv plan --plan plan.json                 # explicit path
tiv plan < plan.json                      # redirected
terraform show -json tf.plan | tiv plan   # piped, skipping the .json file
tiv plan                                  # picks up plan.json from the current directory
```

### What is not accepted

- The binary plan file itself (`tf.plan`)
- Human-readable `terraform plan` output, with or without `-no-color`
- The `terraform plan -json` log stream, which carries no before/after values

If you pass one of these, tiv tells you the exact commands to produce the right format.

## Passing options to terraform

These apply when tiv runs terraform for you, and are omitted otherwise:

```sh
tiv plan --chdir infra --var 'region=eu-west-1' --var-file prod.tfvars
```

Running `terraform plan` executes your configuration, including providers and `external` data sources, and takes the state lock. `--var` values are passed as command-line arguments, so other users on the machine can see them in the process list; put secrets in a `--var-file` instead.

## Saving and sharing a report

`-o` writes the report to a file instead of serving it. The extension picks the format:

```sh
tiv plan -o plan-report.html   # a self-contained page: opens from disk, no server, no network
tiv plan -o plan-report.json   # the report itself, to reopen later
```

A saved `.json` report reopens anywhere tiv reads a plan, without running terraform:

```sh
tiv plan --plan plan-report.json             # in the browser
tiv plan --plan plan-report.json --console   # in the terminal
```

tiv says when it reopens a saved report and when that report was generated: it shows the plan as it was then, not your infrastructure now. `--chdir`, `--var` and `--var-file` only shape a fresh plan, so they are ignored with a warning.

Both files hold every attribute value the report shows. Values Terraform marks sensitive are masked; anything a provider does not mark, such as user data or policy documents, is not. tiv writes them readable by you only. Review one before you share it, as you would the plan it came from.

tiv will not write over its own input: `-o plan.json` would replace the plan JSON it reads by default, so the report needs another name.

## Flags

| Flag | Default | What it does |
|------|---------|--------------|
| `--plan` | none | Path to a plan JSON file |
| `--console` | false | Render the report as an interactive terminal UI |
| `--markdown` | false | Write the report to stdout as Markdown with Mermaid diagrams |
| `-o`, `--output` | none | Write the report to a file instead of serving it: `.html` or `.json` |
| `--port` | 4747 | Report server port (random fallback when taken) |
| `--open` | true | Open the report in your browser |
| `--chdir` | none | Directory to run terraform in and to look for default input files (like `terraform -chdir`) |
| `--var` | none | Terraform input variable, repeatable |
| `--var-file` | none | Terraform variable file, repeatable |
