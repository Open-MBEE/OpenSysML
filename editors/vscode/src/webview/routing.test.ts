import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import path from "node:path";
import { test } from "node:test";

import type { RenderResult } from "../protocol";
import { autoLayout } from "./autolayout";
import { loadAvoid } from "./avoid";
import { headerBox, layoutCanvas, type PlacedEdge, type PlacedNode } from "./layout";

// The fixture is what the server renders for diagrams whose nested members have edges that
// leave their owners (TestRenderPanelRoutingFixture pins it). Each mixed diagram comes with
// the number of edges the router left unrouted, drawn as a straight line, before the nesting
// drew the memberships: drawing fewer edges may not leave more of the others without a route.
const {
  "header-crossing tree": tree,
  "owner-bindings mixed": bindings,
  "positioned-views tree": positioned,
  ...fixture
} = JSON.parse(
  readFileSync("src/webview/testdata/routing.json", "utf8"),
) as Record<string, RenderResult>;
const UNROUTED: Record<string, number> = {
  "collapsed-ports mixed": 0,
  "depth-interconnection mixed": 0,
  "mixed-memberships memberships": 0,
};

test("the router routes every edge of a mixed diagram whose memberships the nesting draws", async () => {
  await loadAvoid(path.resolve("node_modules/libavoid-js/dist/libavoid.wasm"));
  assert.deepEqual(Object.keys(fixture).sort(), Object.keys(UNROUTED).sort());
  for (const [name, result] of Object.entries(fixture)) {
    const layout = layoutCanvas(result);
    const drawn = layout.edges.filter((edge) => !edge.hidden && edge.edge.from !== edge.edge.to);
    assert.ok(drawn.length > 0, `${name} draws edges`);
    const unrouted = drawn.filter((edge) => !edge.rerouted);
    const names = unrouted.map((edge) => `${layout.nodes.get(edge.edge.from)!.node.name} -> ${layout.nodes.get(edge.edge.to)!.node.name}`);
    assert.ok(unrouted.length <= UNROUTED[name], `${name}: ${unrouted.length} unrouted edge(s), ${UNROUTED[name]} before: ${names.join(", ")}`);
  }
});

// entersHeader reports an edge that runs through the header of a container one of its ends is drawn inside.
function entersHeader(edge: PlacedEdge, nodes: Map<string, PlacedNode>): string | undefined {
  for (const id of [edge.edge.from, edge.edge.to]) {
    for (let owner = nodes.get(id)!.parent; owner; owner = owner.parent) {
      const { x, y, width, height } = headerBox(owner);
      for (let i = 1; i < edge.points.length; i++) {
        const [a, b] = [edge.points[i - 1], edge.points[i]];
        for (let t = 0; t <= 1; t += 1 / 256) {
          const [px, py] = [a.x + (b.x - a.x) * t, a.y + (b.y - a.y) * t];
          if (px > x && px < x + width && py > y && py < y + height) {
            return owner.node.name;
          }
        }
      }
    }
  }
  return undefined;
}

test("no edge of a tree the panel lays out with ELK leaves a container through its header", async () => {
  await loadAvoid(path.resolve("node_modules/libavoid-js/dist/libavoid.wasm"));
  const auto = await autoLayout(tree);
  assert.ok(auto, "ELK lays the rendering out, as the panel does");
  const layout = layoutCanvas(tree, {}, auto);
  const drawn = layout.edges.filter((edge) => !edge.hidden);
  assert.deepEqual(drawn.map((edge) => edge.edge.kind), ["typing", "typing", "typing"]);
  for (const edge of drawn) {
    const [from, to] = [layout.nodes.get(edge.edge.from)!.node.name, layout.nodes.get(edge.edge.to)!.node.name];
    assert.equal(entersHeader(edge, layout.nodes), undefined, `${from} -> ${to} runs through a header`);
  }
});

// Two bindings of an owner at one member each get a place of their own on the owner's header
// line; sharing one left the second to be routed from outside the owner, through its header.
test("two edges from an owner to one member both leave its header line", async () => {
  await loadAvoid(path.resolve("node_modules/libavoid-js/dist/libavoid.wasm"));
  const layout = layoutCanvas(bindings);
  const name = (id: string): string => layout.nodes.get(id)!.node.name;
  const pair = layout.edges.filter(
    (edge) => !edge.hidden && edge.edge.kind === "binding" && name(edge.edge.from) === "Parametrics::Amplifier" && name(edge.edge.to) === "amplify",
  );
  assert.equal(pair.length, 2);
  const line = headerBox(layout.nodes.get(pair[0].edge.from)!);
  for (const edge of pair) {
    assert.equal(edge.rerouted, true);
    assert.equal(edge.points[0].y, line.y + line.height, "the edge leaves the owner's header line");
    assert.equal(entersHeader(edge, layout.nodes), undefined, "the edge runs through the owner's header");
  }
  assert.notEqual(pair[0].points[0].x, pair[1].points[0].x);
});

// crossed names the childless boxes, other than its ends and their owners, an edge runs over.
function crossed(edge: PlacedEdge, nodes: Map<string, PlacedNode>): string[] {
  const own = new Set<PlacedNode>();
  for (const id of [edge.edge.from, edge.edge.to]) {
    for (let entry = nodes.get(id); entry; entry = entry.parent) {
      own.add(entry);
    }
  }
  const names: string[] = [];
  for (const entry of nodes.values()) {
    if (own.has(entry) || entry.snapped || entry.clipped || entry.children.length > 0) {
      continue;
    }
    const { x, y, width, height } = entry.box;
    const inside = edge.points.some((b, i) => {
      const a = edge.points[i - 1];
      for (let t = 0; a && t <= 1; t += 1 / 256) {
        const [px, py] = [a.x + (b.x - a.x) * t, a.y + (b.y - a.y) * t];
        if (px > x + 2 && px < x + width - 2 && py > y + 2 && py < y + height - 2) {
          return true;
        }
      }
      return false;
    });
    if (inside) {
      names.push(entry.node.name);
    }
  }
  return names;
}

// The router's route replaces ELK's only where it is over no more boxes: taking an edge
// off a header may not put it across a box ELK's own route went around.
test("no edge of a tree ELK routes clear of the boxes is rerouted over one", async () => {
  await loadAvoid(path.resolve("node_modules/libavoid-js/dist/libavoid.wasm"));
  const auto = await autoLayout(positioned);
  assert.ok(auto, "ELK lays the rendering out, as the panel does");
  const layout = layoutCanvas(positioned, {}, auto);
  const drawn = layout.edges.filter((edge) => !edge.hidden && edge.edge.from !== edge.edge.to);
  assert.ok(drawn.length > 0);
  for (const edge of drawn) {
    const [from, to] = [layout.nodes.get(edge.edge.from)!.node.name, layout.nodes.get(edge.edge.to)!.node.name];
    assert.deepEqual(crossed(edge, layout.nodes), [], `${from} -> ${to} runs over a box`);
  }
});
