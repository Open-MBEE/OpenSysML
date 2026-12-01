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
const { "header-crossing tree": tree, ...fixture } = JSON.parse(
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
