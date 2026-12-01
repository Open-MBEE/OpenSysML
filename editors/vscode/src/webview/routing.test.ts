import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import path from "node:path";
import { test } from "node:test";

import type { RenderResult } from "../protocol";
import { loadAvoid } from "./avoid";
import { layoutCanvas } from "./layout";

// The fixture is what the server renders for three mixed diagrams whose nested members have
// edges that leave their owners (TestRenderPanelRoutingFixture pins it), each with the number
// of edges the router left unrouted, drawn as a straight line, before the nesting drew the
// memberships. Drawing fewer edges may not leave more of the others without a route.
const fixture = JSON.parse(readFileSync("src/webview/testdata/routing.json", "utf8")) as Record<string, RenderResult>;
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
