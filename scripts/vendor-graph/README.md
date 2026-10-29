# vendor-graph

Source and bundler for the self-contained graph tiv embeds, so the browser
report, served or exported with `tiv plan -o report.html`, needs no CDN and
makes no network request.

`graph.js` is the graph's source. `build.mjs` bundles it with everything it
imports (React, React DOM, `@xyflow/react`, elkjs and their dependencies) into
one minified IIFE at `internal/server/web/static/graph.bundle.js`, copies the
React Flow stylesheet to `internal/server/web/static/xyflow.css`, and writes
`THIRD_PARTY_NOTICES.txt` from the license of every bundled package.

The outputs are committed. Rebuild them after changing `graph.js` or the pinned
versions in `package.json`; CI fails when they do not match a fresh build.

```sh
make vendor-graph        # rebuild, from the repo root
make vendor-graph-check  # rebuild and fail on any difference, as CI does
```

The Node major version is pinned in `.nvmrc`. `node_modules/` is build-only and
git-ignored.
