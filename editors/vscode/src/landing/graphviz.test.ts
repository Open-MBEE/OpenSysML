import assert from "node:assert/strict";
import { test } from "node:test";

import { JSDOM } from "jsdom";

import { edgeEnds, edgeIndices, graphDrawing, layoutDot } from "./graphviz";
import { snapshotModel } from "./model";
import { LUNAR_MISSION_SCENE, MISSION_PHASES_SCENE } from "./scene";

test("an edge's title names its ends, less ports and compass points", () => {
  assert.deepEqual(edgeEnds("n1->n2"), { from: "n1", to: "n2" });
  assert.deepEqual(edgeEnds("n1:out:e->n2:in"), { from: "n1", to: "n2" });
  assert.equal(edgeEnds("n1"), undefined);
});

test("drawn edges take the rendering's indices, parallel edges in order", () => {
  const edges = [
    { from: "a", to: "b" },
    { from: "b", to: "c" },
    { from: "a", to: "b" },
  ];
  assert.deepEqual(edgeIndices(["b->c", "a->b", "a->b", "a->b", "c->a"], edges), [1, 0, 2, -1, -1]);
});

for (const scene of [MISSION_PHASES_SCENE, LUNAR_MISSION_SCENE]) {
  test(`Graphviz draws every node and edge of the ${scene.id} snapshot's DOT form`, async () => {
    const dom = new JSDOM("<!doctype html><html><body></body></html>");
    const previous = globalThis.DOMParser;
    globalThis.DOMParser = dom.window.DOMParser;
    try {
      const model = snapshotModel(scene);
      assert.match(model.dot, /^\/\/ kind: (state|action)\n/u);
      const drawing = graphDrawing(await layoutDot(model.dot), model.render.edges, dom.window.document);
      assert.ok(drawing.width > 0 && drawing.height > 0);
      const drawnNodes = new Set(
        [...drawing.group.querySelectorAll<SVGGElement>("g.opensysml-node")].map((node) => node.dataset.opensysmlId),
      );
      const boxes = [...(model.machine?.states.values() ?? []), ...(model.action?.nodes.values() ?? [])];
      assert.ok(boxes.length > 0);
      for (const box of boxes) {
        assert.ok(drawnNodes.has(box.id), `${box.name || box.kind} (${box.id}) is drawn`);
      }
      for (const node of drawing.group.querySelectorAll("g.opensysml-node")) {
        assert.ok(node.querySelector(".shape"), "every node has an outline to light");
      }
      const drawnEdges = [...drawing.group.querySelectorAll<SVGGElement>("g.opensysml-edge")].map((edge) => edge.dataset.edge);
      assert.deepEqual(
        [...drawnEdges].sort(),
        model.render.edges.map((_, index) => String(index)).sort(),
      );
      assert.equal(drawing.group.querySelector("title"), null);
    } finally {
      globalThis.DOMParser = previous;
    }
  });
}
