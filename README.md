<picture>
  <source media="(prefers-color-scheme: dark)" srcset="art/tiv-banner-dark.png">
  <img alt="tiv" src="art/tiv-banner-light.png">
</picture>

# tiv: Terraform Infrastructure Viewer

[![Release](https://img.shields.io/badge/release-unreleased-7b42bc)](https://github.com/myerscode/tiv/releases)
[![Docs](https://img.shields.io/badge/docs-tiv.tf-7b42bc)](https://tiv.tf/)
[![Changelog](https://img.shields.io/badge/changelog-CHANGELOG.md-7b42bc)](CHANGELOG.md)

> tiv only supports Terraform 0.12 and later.

`tiv` turns Terraform plans and state into interactive reports, in your browser or in your terminal: attribute diffs, module grouping, and a dependency graph. A summary command covers the quick questions without leaving the shell. It ships as a single self-contained binary, and browser reports are served from a temporary localhost web server rather than written to disk.

![tiv plan --console reviewing a plan in the terminal: a change opened into its diff, the replaced queue found by search with the reason and the attribute forcing the replacement, a dependency followed, and the graph, list and module views](docs/gifs/plan-console.gif)


## Quick start

Download `tiv` for your platform from the [releases page](https://github.com/myerscode/tiv/releases), or build it:

```sh
go build -o tiv .
```

Then, from any initialized Terraform directory:

```sh
tiv plan       # what would change, in your browser
tiv state      # what exists right now, in your browser
tiv summary    # project overview, in the terminal
tiv diff base.json head.json   # what a change does to the plan, or between two states
```

Add `--console` to `plan` or `state` for the same report as an interactive terminal UI instead of a browser tab.

Each command also accepts piped input, an explicit file flag, or a default file in the current directory. No arguments are required when run from a Terraform project.

## Documentation

The documentation is published at [tiv.tf](https://tiv.tf); its source is the `docs/` directory here.

| Page | Covers |
|------|--------|
| [Getting started](https://tiv.tf/) | Install, how input resolution works, the report server, global flags |
| [tiv plan](https://tiv.tf/plan/) | Visualizing pending changes, supplying plan files, terraform pass-through flags |
| [tiv state](https://tiv.tf/state/) | Browsing current infrastructure, local and remote state sources |
| [tiv summary](https://tiv.tf/summary/) | The terminal overview, backend detection, JSON output for scripting |
| [tiv diff](https://tiv.tf/diff/) | Comparing two plans or two states, reading the comparison, what it cannot tell you |
| [Samples](https://tiv.tf/samples/) | Coffee-shop fixtures for trying everything without real infrastructure |

## Try it without infrastructure

```sh
tiv plan --plan samples/Venti/plan.json
```

The [samples](https://tiv.tf/samples/) tell the story of Brew & Bean, a coffee shop whose app grows from a static site to a four-module platform, with fully fictional identifiers throughout.


## License

[MIT](LICENSE)
