---
title: "tiv summary"
description: "A one-screen overview of a Terraform project in the terminal"
sidebar:
  order: 3
---

A one-screen overview of a Terraform project in the terminal: what is deployed, what a plan would change, and what the configuration declares. No browser involved.

## Quick start

```sh
tiv summary
```

Example output:

```
State
  Source:     backend (s3)
  Location:   s3://my-team-states/shop/terraform.tfstate
  Terraform:  1.9.8
  Resources:  19, 3 data sources
  Modules:    module.notifications, module.ordering, module.storefront

Plan
  not requested — use --plan to generate one, or --plan-file <path> to include a saved plan

Configuration (HCL)
  Path:       /Users/you/shop/infra
  Terraform:  required >= 1.5
  Resources:  19, 3 data sources
  Providers:  aws (hashicorp/aws ~> 5.0)
  Modules:    3 called — notifications, ordering, storefront
  Variables:  6 (2 required)
```

Each section names where its data came from, and says so plainly when a source is unavailable.

![tiv summary --plan-file plan.json run in a project directory: the state section, then the plan's changes with its drifted resource, its move and its changed output, then the configuration section](/assets/gifs/summary.gif)

## The three sections

**State** resolves like the other commands: `--state` flag, then `state.json` or `terraform.tfstate` in the current directory, then the backend via `terraform show`. When state comes from a backend, the summary names the backend type and where the state lives (`s3://bucket/key`, a Terraform Cloud workspace, a local path). Sensitive backend settings are redacted. For local files the last-updated time is shown.

**Plan** is strictly opt-in, because generating a plan takes time and touches providers:

```sh
tiv summary --plan                  # run terraform plan and include the changes
tiv summary --plan-file plan.json   # include a saved plan JSON file instead
```

With a plan included you get change counts: `2 to add, 5 to change, 0 to destroy, 1 to replace, 1 to read (16 unchanged)`. Data source reads are counted separately from unchanged resources, since a read is something Terraform will do. Four more lines appear when there is something to say: `Drifted` names the resources refreshing found changed outside Terraform, `Moved` lists what a `moved` block renamed, `Affected` names the resources the plan leaves alone that use a resource it changes, with the changed resources each one uses, and `Outputs` counts and names the root outputs the plan changes. A plan that errored, or that was made with `-target` or `-exclude` and so covers only part of the configuration, opens with a `Warning` line, since its counts are not the whole story.

**Configuration (HCL)** scans the `.tf` files in the current directory: resource counts, required terraform version, provider requirements with version constraints, module calls, and variable counts.

## Scripting with --json

`--json` prints everything the summary collected, including per-resource detail the text view leaves out:

```sh
tiv summary --json -q | jq '.state.resources'
tiv summary --json -q | jq '.plan.by_action'
tiv summary --plan-file plan.json --json -q | jq '.plan | {complete, errored, drifted, moved, affected, outputs_by_action}'
```

The last six fields are the ones a pipeline should check before trusting a plan: `complete` is false for a `-target` or `-exclude` plan, `errored` is true when planning stopped on an error, `drifted` lists resources changed outside Terraform, `moved` pairs each renamed resource's old address with its new one, `affected` lists each untouched resource that uses a changed one (`address`, and the changed addresses it `uses`), and `outputs_by_action` groups root outputs the way `by_action` groups resources, `no-op` included.

## Flags

| Flag | Default | What it does |
|------|---------|--------------|
| `--state` | none | Path to state JSON or a raw `.tfstate` file |
| `--plan-file` | none | Path to a plan JSON file to include |
| `--plan` | false | Run `terraform plan` and include its changes |
| `--chdir` | none | Directory to summarize instead of the current one |
| `--json` | false | Output everything as JSON |
| `--markdown` | false | Output the summary as Markdown with a Mermaid module overview (excludes `--json`) |
