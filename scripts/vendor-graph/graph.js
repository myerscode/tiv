// tiv graph: renders the module/resource graph with React Flow.
// ELK computes positions: modules packed into a grid, resources layered
// inside each module.
// Layout re-runs whenever the action filters change.
import React, { useCallback, useEffect, useState } from "react";
import { createRoot } from "react-dom/client";
import { Background, Controls, Handle, Position, ReactFlow } from "@xyflow/react";
import ELK from "elkjs";

const h = React.createElement;

const payload = JSON.parse(document.getElementById("tiv-data").textContent);
const graph = payload.graph || { nodes: [], edges: [] };
const byId = Object.fromEntries((graph.nodes || []).map((n) => [n.id, n]));

const NODE_WIDTH = 230;
const NODE_HEIGHT = 46;
const MODULE_PADDING = "[top=44,left=16,bottom=16,right=16]";

const elk = new ELK();

// The top level packs the modules into a grid shaped like the panel, so a
// project of many modules fills it instead of running off in one band that
// fitView has to shrink. Inside a module, ELK's layered algorithm still orders
// resources by their dependencies. React Flow draws the edges itself, straight
// between the nodes, so an edge between two modules needs no routing here.
const PACK_OPTIONS = {
  "elk.algorithm": "rectpacking",
  "elk.spacing.nodeNode": "28",
  "elk.padding": "[top=12,left=12,bottom=12,right=12]",
};

const MODULE_OPTIONS = {
  "elk.algorithm": "layered",
  "elk.direction": "DOWN",
  "elk.spacing.nodeNode": "20",
  "elk.layered.spacing.nodeNodeBetweenLayers": "36",
  "elk.spacing.componentComponent": "24",
  "elk.padding": MODULE_PADDING,
};

// panelRatio is the graph panel's width over its height, the shape the grid
// aims for.
function panelRatio() {
  const mount = document.getElementById("graph");
  const ratio = mount && mount.clientHeight ? mount.clientWidth / mount.clientHeight : 2.4;
  return String(Math.max(1, Math.min(ratio, 4)).toFixed(2));
}

function ModuleNode({ data }) {
  return h("div", { className: "rf-module" },
    h("div", { className: "rf-module-label" }, data.label));
}

function ResourceNode({ data }) {
  return h("div", { className: `rf-resource${data.action ? ` action-${data.action}` : ""}` },
    h(Handle, { type: "target", position: Position.Top, className: "rf-handle" }),
    h("span", { className: "rf-resource-label", title: data.label }, data.label),
    data.provider ? h("span", { className: "rf-provider" }, data.provider) : null,
    h(Handle, { type: "source", position: Position.Bottom, className: "rf-handle" }));
}

const nodeTypes = { module: ModuleNode, resource: ResourceNode };

// visibleResources applies the action filter driven by the summary chips.
function visibleResources(hiddenActions) {
  return (graph.nodes || []).filter((n) =>
    n.kind === "resource" && !(n.action && hiddenActions.has(n.action)));
}

// layout runs ELK over the visible subgraph and maps the result to React
// Flow nodes and edges. Modules nest: a module's ELK node holds its visible
// resources and the modules called from it, and one left with nothing visible
// is dropped. ELK child coordinates are parent-relative, which matches React
// Flow's parentId positioning at every depth.
async function layout(hiddenActions) {
  const resources = visibleResources(hiddenActions);
  const visibleIds = new Set(resources.map((n) => n.id));
  const modules = (graph.nodes || []).filter((n) => n.kind === "module");

  // Each module lays out its own resources and the modules it calls, using the
  // edges that join two of its own resources to order them.
  const elkModule = (m) => {
    const own = resources.filter((r) => r.parent === m.id);
    const ownIds = new Set(own.map((r) => r.id));
    const children = [
      ...modules.filter((c) => c.parent === m.id).map(elkModule).filter(Boolean),
      ...own.map((r) => ({ id: r.id, width: NODE_WIDTH, height: NODE_HEIGHT })),
    ];
    if (!children.length) return null;
    const edges = (graph.edges || [])
      .filter((e) => ownIds.has(e.from) && ownIds.has(e.to))
      .map((e, i) => ({ id: `${m.id}-${i}`, sources: [e.from], targets: [e.to] }));
    return { id: m.id, layoutOptions: MODULE_OPTIONS, children, edges };
  };

  const result = await elk.layout({
    id: "root",
    layoutOptions: { ...PACK_OPTIONS, "elk.aspectRatio": panelRatio() },
    children: modules.filter((m) => !m.parent).map(elkModule).filter(Boolean),
  });

  // React Flow wants a parent before its children, which walking the ELK tree
  // top-down gives for free.
  const nodes = [];
  const collect = (elkNode, parentId) => {
    const meta = byId[elkNode.id];
    const position = { x: elkNode.x, y: elkNode.y };
    if (meta.kind === "module") {
      nodes.push({
        id: elkNode.id,
        type: "module",
        position,
        ...(parentId && { parentId }),
        data: { label: meta.label },
        style: { width: elkNode.width, height: elkNode.height },
        draggable: false,
        selectable: false,
        connectable: false,
      });
      for (const child of elkNode.children || []) collect(child, elkNode.id);
      return;
    }
    nodes.push({
      id: elkNode.id,
      type: "resource",
      position,
      parentId,
      data: { label: meta.label, action: meta.action, provider: meta.provider },
      style: { width: NODE_WIDTH, height: NODE_HEIGHT },
      connectable: false,
    });
  };
  for (const top of result.children || []) collect(top, undefined);

  // An edge from an affected resource (one the plan leaves alone) is grey, so
  // the blast radius reads apart from the dependencies between changes.
  const edges = (graph.edges || []).map((e, i) => ({
    id: `edge-${i}`,
    source: e.from,
    target: e.to,
    hidden: !visibleIds.has(e.from) || !visibleIds.has(e.to),
    markerEnd: { type: "arrowclosed" },
    ...(byId[e.from] && byId[e.from].action === "no-op" && {
      className: "rf-edge-affected",
      style: { stroke: "var(--text-soft)" },
    }),
  }));

  return { nodes, edges };
}

function App() {
  const [hiddenActions, setHiddenActions] = useState(new Set());
  const [flow, setFlow] = useState(null);

  useEffect(() => {
    // app.js drives filtering through this hook.
    window.tivSetHiddenActions = (actions) => setHiddenActions(new Set(actions));
    return () => { delete window.tivSetHiddenActions; };
  }, []);

  useEffect(() => {
    let cancelled = false;
    layout(hiddenActions).then((result) => {
      if (!cancelled) setFlow(result);
    });
    return () => { cancelled = true; };
  }, [hiddenActions]);

  const onNodeClick = useCallback((_event, node) => {
    const card = document.getElementById(node.id);
    if (!card) return;
    card.classList.remove("hidden");
    card.open = true;
    const reduceMotion = window.matchMedia("(prefers-reduced-motion: reduce)").matches;
    card.scrollIntoView({ behavior: reduceMotion ? "auto" : "smooth", block: "center" });
    card.classList.add("flash");
    setTimeout(() => card.classList.remove("flash"), 1500);
  }, []);

  if (!flow) {
    return h("p", { className: "muted graph-empty" }, "Laying out the graph…");
  }
  if (!flow.nodes.length) {
    return h("p", { className: "muted graph-empty" }, "Nothing to visualize.");
  }

  // Remount on each layout generation so fitView reframes the new
  // arrangement after filters change.
  return h(ReactFlow, {
    key: [...hiddenActions].sort().join(","),
    nodes: flow.nodes,
    edges: flow.edges,
    nodeTypes,
    fitView: true,
    // Fit what fits at a readable size; the user pans for the rest. Without a
    // floor, a large plan zoomed out until labels were a few pixels tall.
    fitViewOptions: { minZoom: 0.6, padding: 0.1 },
    minZoom: 0.15,
    nodesConnectable: false,
    // The list below the graph carries everything the graph shows, so a
    // keyboard user should not have to tab through every node and edge to
    // reach it. Pointer users still click a node to jump to its card.
    nodesFocusable: false,
    edgesFocusable: false,
    onNodeClick,
  },
    h(Background, { gap: 24 }),
    // No minimap: it drew as an empty panel over the graph's corner, and the
    // controls' fit-view button already reframes the whole graph.
    h(Controls, { showInteractive: false }));
}

const mount = document.getElementById("graph");
if (mount) {
  if ((graph.nodes || []).length) {
    createRoot(mount).render(h(App));
  } else {
    mount.innerHTML = '<p class="muted graph-empty">Nothing to visualize.</p>';
  }
}
