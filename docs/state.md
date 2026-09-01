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

## Reading the report

- **Summary chips** across the top: resource totals, managed vs data source counts, module count, outputs.
- **The graph** shows every resource inside its module container, with dependency arrows drawn from state. Cross-module dependencies show as arrows between containers.
- **The module sidebar** filters the resource list to one module. Outputs are listed beneath it, with sensitive outputs masked.
- **Resource cards** expand to the full attribute table. Sensitive values are masked. Dependency chips ("depends on" / "used by") jump between related resources.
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
| `--port` | 4747 | Report server port (random fallback when taken) |
| `--open` | true | Open the report in your browser |
| `--chdir` | none | Directory to run terraform in (like `terraform -chdir`) |
