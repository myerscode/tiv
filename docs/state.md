---
title: "tiv state"
description: "Browse everything Terraform currently manages, grouped by module with a dependency graph"
sidebar:
  order: 2
---

Browse everything Terraform currently manages: every resource with its live attribute values, grouped by module, with outputs and a dependency graph.

## Quick start

```sh
tiv state
```

From a Terraform directory, tiv finds your state automatically: a local state file if one exists, otherwise it reads through your configured backend with `terraform show`. Remote backends (S3, Terraform Cloud, and the rest) work without any extra setup because terraform itself does the reading.

If no state is reachable at all, tiv falls back to scanning your `.tf` files so you still get a picture of the configuration.

## Console mode

Pass `--console` to explore the same report without leaving the terminal:

```sh
tiv state --console
```

![tiv state --console: expanding a resource's nested attributes, cycling to the module view where a nested module names its parent, then searching for a subnet inside that module](/assets/gifs/state-console.gif)

Resources are laid out in dependency columns: anything with no dependencies sits on the left, and each column depends on the ones before it. Cards are Terraform purple for resources and blue for data sources; the tiv teal is reserved for the cursor and chrome so the accent never competes with resource meaning.

- `↑↓` move within a column; `←→` follow dependency edges across columns, with connector arrows drawn beside the selection
- `space` expands the selected resource's attribute table in place (sensitive values stay masked)
- `t` cycles three views of the state: the dependency graph, a flat list, and the modules the resources sit in, with modules linked wherever their resources depend on each other; the selection carries over
- `/` searches by resource address and `Enter` jumps to the first match, then `n` and `N` walk forward and back through the rest; the footer shows which match you are on and how many there are
- `m` cycles all → resources → data sources; `p` cycles providers; the two filters combine
- `?` shows the full key reference; `q` quits

`--console` and `--browser` are mutually exclusive. The browser remains the default for now.

## Reading the report

- **Summary chips** across the top: resource and data source counts, module count, outputs.
- **The graph** shows every resource inside its module container, with dependency arrows drawn from state. Cross-module dependencies show as arrows between containers, and a module called from another module draws inside its parent's container.
- **The module sidebar** filters the resource list to one module. Outputs are listed beneath it, with sensitive outputs masked.
- **Resource cards** expand to the full attribute table, with nested blocks, objects and lists indenting their members beneath them. Sensitive values are masked, whole objects included. Dependency chips ("depends on" / "used by") jump between related resources.
- **Search** filters cards by resource address.

## Supplying state yourself

Both state formats are accepted:

```sh
terraform show -json > state.json
tiv state --state state.json          # the JSON representation

tiv state --state terraform.tfstate   # a raw state file, converted automatically
terraform show -json | tiv state      # piped
```

Raw `.tfstate` files are transformed into the same canonical form, keeping module addresses, dependencies, and outputs.

## Flags

| Flag | Default | What it does |
|------|---------|--------------|
| `--state` | none | Path to state JSON or a raw `.tfstate` file |
| `--console` | false | Render the report as an interactive terminal UI |
| `--browser` | false | Serve the report in the browser (the current default; excludes `--console`) |
| `--port` | 4747 | Report server port (random fallback when taken) |
| `--open` | true | Open the report in your browser |
| `--chdir` | none | Directory to run terraform in and to look for default input files (like `terraform -chdir`) |
