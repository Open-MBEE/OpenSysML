import assert from "node:assert/strict";
import { test } from "node:test";

import type { FromWebview, LayoutParams } from "../protocol";
import { layoutRequests } from "./layoutrequests";

const graph: LayoutParams = { nodes: [{ id: "a", width: 10, height: 10 }], edges: [], gap: 64, pad: 16 };

test("each ask is posted under its own number and settled by the answer of that number", async () => {
  const posted: FromWebview[] = [];
  const requests = layoutRequests((message) => posted.push(message));
  const first = requests.place(graph);
  const second = requests.place(graph);
  assert.deepEqual(posted, [
    { type: "layout", id: 1, graph },
    { type: "layout", id: 2, graph },
  ]);
  const boxes = { a: { x: 1, y: 2, width: 10, height: 10 } };
  requests.answer(2, boxes);
  requests.answer(1, undefined);
  // An answer to no pending ask is dropped.
  requests.answer(2, undefined);
  requests.answer(9, boxes);
  assert.equal(await first, undefined);
  assert.equal(await second, boxes);
});

test("an ask nothing answers in time resolves without boxes, and a late answer is dropped", async () => {
  const requests = layoutRequests(() => undefined, 5);
  assert.equal(await requests.place(graph), undefined);
  requests.answer(1, { a: { x: 0, y: 0, width: 1, height: 1 } });
});
