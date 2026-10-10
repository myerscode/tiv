# vendor-graph

One-time bundler for the self-contained graph assets tiv embeds, so the browser
report — served or exported with `tiv plan -o report.html` — needs no CDN and
makes no network request.

`build.mjs` bundles `internal/server/web/static/graph.js` and everything it
imports (React, React DOM, `@xyflow/react`, elkjs) into one minified IIFE at
`internal/server/web/static/graph.bundle.js`, and copies the React Flow
stylesheet to `internal/server/web/static/xyflow.css`. Both are committed; this
script is run only to update the pinned versions in `package.json`.

```sh
make vendor-graph        # from the repo root
# or:
npm install && node build.mjs
```

`node_modules/` here is build-only and git-ignored.
