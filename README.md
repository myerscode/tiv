# tiv: Terraform Infrastructure Viewer

> tiv only supports Terraform 0.12 and later.

`tiv` turns Terraform plans and state into interactive reports, in your browser or in your terminal: attribute diffs, module grouping, and a dependency graph. A summary command covers the quick questions without leaving the shell. It ships as a single self-contained binary, and browser reports are served from a temporary localhost web server rather than written to disk.


## Quick start

```sh
go build -o tiv .
```

Then, from any initialized Terraform directory:

```sh
tiv plan       # what would change, in your browser
tiv state      # what exists right now, in your browser
tiv summary    # project overview, in the terminal
```

Add `--console` to `plan` or `state` for the same report as an interactive terminal UI instead of a browser tab.

Each command also accepts piped input, an explicit file flag, or a default file in the current directory. No arguments are required when run from a Terraform project.

## Documentation

The documentation is published at [tiv.tf](https://tiv.tf). The same pages live in this repository:

| Page | Covers |
|------|--------|
| [Getting started](docs/index.md) | Install, how input resolution works, the report server, global flags |
| [tiv plan](docs/plan.md) | Visualizing pending changes, supplying plan files, terraform pass-through flags |
| [tiv state](docs/state.md) | Browsing current infrastructure, local and remote state sources |
| [tiv summary](docs/summary.md) | The terminal overview, backend detection, JSON output for scripting |
| [Samples](docs/samples.md) | Coffee-shop fixtures for trying everything without real infrastructure |

## Try it without infrastructure

```sh
tiv plan --plan samples/Venti/plan.json
```

The [samples](docs/samples.md) tell the story of Brew & Bean, a coffee shop whose app grows from a static site to a four-module platform, with fully fictional identifiers throughout.


## License

[MIT](LICENSE)
