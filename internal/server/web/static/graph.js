// tiv graph: renders the module/resource graph with React Flow.
// ELK computes positions (layered algorithm, nested module containers).
// Layout re-runs whenever the action filters change.
import React, { useCallback, useEffect, useState } from "react";
import { createRoot } from "react-dom/client";
import { Background, Controls, Handle, MiniMap, Position, ReactFlow } from "@xyflow/react";
import ELK from "elkjs";

const h = React.createElement;

const payload = JSON.parse(document.getElementById("tiv-data").textContent);
const graph = payload.graph || { nodes: [], edges: [] };
const byId = Object.fromEntries((graph.nodes || []).map((n) => [n.id, n]));

const NODE_WIDTH = 230;
const NODE_HEIGHT = 46;
const MODULE_PADDING = "[top=44,left=16,bottom=16,right=16]";

const elk = new ELK();

const LAYOUT_OPTIONS = {
  "elk.algorithm": "layered",
  "elk.direction": "DOWN",
  "elk.hierarchyHandling": "INCLUDE_CHILDREN",
  "elk.spacing.nodeNode": "20",
  "elk.layered.spacing.nodeNodeBetweenLayers": "36",
  "elk.spacing.componentComponent": "44",
  "elk.padding": MODULE_PADDING,
};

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
// Flow nodes and edges. ELK child coordinates are parent-relative, which
// matches React Flow's parentId positioning.
async function layout(hiddenActions) {
  const resources = visibleResources(hiddenActions);
  const visibleIds = new Set(resources.map((n) => n.id));

  const modules = (graph.nodes || [])
    .filter((n) => n.kind === "module")
    .map((m) => ({
      id: m.id,
      layoutOptions: { "elk.padding": MODULE_PADDING },
      children: resources
        .filter((r) => r.parent === m.id)
        .map((r) => ({ id: r.id, width: NODE_WIDTH, height: NODE_HEIGHT })),
    }))
    .filter((m) => m.children.length);

  const elkEdges = (graph.edges || [])
    .filter((e) => visibleIds.has(e.from) && visibleIds.has(e.to))
    .map((e, i) => ({ id: `elk-${i}`, sources: [e.from], targets: [e.to] }));

  const result = await elk.layout({
    id: "root",
    layoutOptions: LAYOUT_OPTIONS,
    children: modules,
    edges: elkEdges,
  });

  const nodes = [];
  for (const moduleNode of result.children || []) {
    const meta = byId[moduleNode.id];
    nodes.push({
      id: moduleNode.id,
      type: "module",
      position: { x: moduleNode.x, y: moduleNode.y },
      data: { label: meta.label },
      style: { width: moduleNode.width, height: moduleNode.height },
      draggable: false,
      selectable: false,
      connectable: false,
    });

    for (const childNode of moduleNode.children || []) {
      const meta = byId[childNode.id];
      nodes.push({
        id: childNode.id,
        type: "resource",
        position: { x: childNode.x, y: childNode.y },
        parentId: moduleNode.id,
        data: { label: meta.label, action: meta.action, provider: meta.provider },
        style: { width: NODE_WIDTH, height: NODE_HEIGHT },
        connectable: false,
      });
    }
  }

  const edges = (graph.edges || []).map((e, i) => ({
    id: `edge-${i}`,
    source: e.from,
    target: e.to,
    hidden: !visibleIds.has(e.from) || !visibleIds.has(e.to),
    markerEnd: { type: "arrowclosed" },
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
    card.scrollIntoView({ behavior: "smooth", block: "center" });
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
    minZoom: 0.15,
    nodesConnectable: false,
    onNodeClick,
  },
    h(Background, { gap: 24 }),
    h(Controls, { showInteractive: false }),
    h(MiniMap, { pannable: true }));
}

const mount = document.getElementById("graph");
if (mount) {
  if ((graph.nodes || []).length) {
    createRoot(mount).render(h(App));
  } else {
    mount.innerHTML = '<p class="muted graph-empty">Nothing to visualize.</p>';
  }
}
