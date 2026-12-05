---
title: "tiv diff"
description: "Compare two Terraform plans or two states to see what a change does to the plan or the infrastructure"
sidebar:
  order: 4
---

Compare two plans, or two states. `tiv diff` works out which you gave it from the files, and both sides must be the same kind.

## Comparing plans

Compare two plans made against the same state: which changes the second plan adds, which it no longer makes, and which it makes differently, attribute by attribute. It answers the question a pull request raises: what does this change do to the plan?

## Quick start

Plan once from the main branch and once from your change, then compare:

```sh
git switch main
terraform plan -out=base.tfplan && terraform show -json base.tfplan > base.json
git switch my-change
terraform plan -out=head.tfplan && terraform show -json head.tfplan > head.json

tiv diff base.json head.json
```

Either side can also be a plan report saved with `tiv plan -o report.json`. `tiv diff` never runs terraform.

![tiv diff base.json head.json comparing two plans: a new store's opening hours only in the head plan, the budget deletion only in the base plan, and the analytics export batch size planned differently](/assets/gifs/diff.gif)

### Reading the comparison

- **Only in the head plan**: changes the head plans that the base does not.
- **Only in the base plan**: changes the base planned that the head no longer makes.
- **Planned differently**: changes both plans make, with a different action or different planned values. Each attribute the plans set differently is listed with the value each plan moves it to, or `unchanged` when that plan leaves it alone. A plan that destroys the resource sets no attributes, so only the action is shown.
- **Outputs planned differently**: root outputs the plans change differently.
- The last line counts the changes both plans make the same way.

### What it cannot tell you

- **Partial or errored plans.** A plan made with `-target` or `-exclude`, or one that stopped on an error, leaves changes out. tiv warns when either plan is one of these, because a change missing from it may still be needed.
- **Sensitive values.** tiv masks them, so two plans that set a sensitive value to different secrets look the same. tiv warns with a count of the masked values it could not compare.
- **Values known only after apply.** Both plans show `(known after apply)`, so they compare as equal even if they will turn out different.
- **Drift.** What refreshing found changed outside Terraform is not compared; it describes the state, not the change.

## Comparing states

Compare two snapshots of the infrastructure: which resources the second state adds, which it no longer holds, and which attribute values differ. It answers: what changed between these two states?

```sh
terraform show -json > before.json
# ... apply a change ...
terraform show -json > after.json

tiv diff before.json after.json
```

Either side can be state JSON (`terraform show -json`), a raw `terraform.tfstate`, or a state report saved with `tiv state -o report.json`. A plan on one side and a state on the other is refused.

- **Only in the head state**: resources the head holds that the base does not.
- **Only in the base state**: resources the base holds that the head no longer does.
- **Changed between the states**: resources both hold with different attribute values. Each attribute is listed by its path, such as `ingress[0].cidr_blocks`, with its base and head value, or `(absent)` when that state has no such attribute.
- **Outputs that differ**: root outputs whose values differ, or that only one state has.
- The last line counts the resources both states hold identically.

tiv masks sensitive values, so two states that hold different secrets look the same. tiv warns with a count of the masked values it could not compare.

## Output formats

```sh
tiv diff base.json head.json              # text, in the terminal
tiv diff base.json head.json --markdown   # Markdown, for a pull request comment
tiv diff base.json head.json --json       # JSON, for scripts
```

The Markdown writes every resource address and value as code, so nothing taken from a plan or state can add links or markup to the comment it is pasted into.

## Flags

| Flag | Default | What it does |
|------|---------|--------------|
| `--markdown` | false | Write the comparison to stdout as Markdown |
| `--json` | false | Write the comparison to stdout as JSON (excludes `--markdown`) |
