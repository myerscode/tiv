// One-time bundler: produces the self-contained graph assets tiv embeds, so
// the report (served or exported to HTML) needs no CDN and makes no network
// request. Run `npm install && node build.mjs`; it writes into
// ../../internal/server/web/static. Re-run only to update the pinned versions
// in package.json.
import { build } from "esbuild";
import { copyFileSync, mkdirSync, readFileSync, writeFileSync, rmSync } from "node:fs";
import { dirname, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const here = dirname(fileURLToPath(import.meta.url));
const staticDir = resolve(here, "../../internal/server/web/static");
mkdirSync(staticDir, { recursive: true });

// esbuild resolves a file's bare imports (react, @xyflow/react, …) from that
// file's own directory. graph.js lives in the Go tree, which has no
// node_modules, so bundle a copy placed beside this script's node_modules and
// write the result into the static dir.
const entry = resolve(here, "graph.entry.js");
writeFileSync(entry, readFileSync(resolve(staticDir, "graph.js")));
try {
  await build({
    entryPoints: [entry],
    bundle: true,
    format: "iife",
    target: "es2022",
    minify: true,
    legalComments: "none",
    define: { "process.env.NODE_ENV": '"production"' },
    // Use ELK's self-contained browser bundle; the default entry pulls in a
    // Node-only web-worker require the browser build does not need.
    alias: { elkjs: resolve(here, "node_modules/elkjs/lib/elk.bundled.js") },
    outfile: resolve(staticDir, "graph.bundle.js"),
  });
} finally {
  rmSync(entry, { force: true });
}

// The React Flow stylesheet, copied verbatim so the template can inline or
// link it from our own origin instead of the CDN.
copyFileSync(
  resolve(here, "node_modules/@xyflow/react/dist/style.css"),
  resolve(staticDir, "xyflow.css"),
);

console.log("wrote graph.bundle.js and xyflow.css");
