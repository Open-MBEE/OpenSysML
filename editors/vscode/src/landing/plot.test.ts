import assert from "node:assert/strict";
import { test } from "node:test";

import { JSDOM } from "jsdom";

import type { DynamicsRun } from "./model";
import { PLOT, chartElement, niceCeil, numberText, plotPoints, plotScale, verdictOf, verdictText } from "./plot";
import { BUCKET_SCENE, type SceneDynamics } from "./scene";

const program = BUCKET_SCENE.program as SceneDynamics;
const overflowing: DynamicsRun = {
  samples: [
    { time: 0, value: 0 },
    { time: 0.5, value: 1.5 },
    { time: 7, value: 9.9 },
    { time: 7.5, value: 10.16 },
  ],
  unit: "L",
  timeUnit: "s",
  bound: 10,
  error: "satisfaction satisfy neverOverflows: require condition evaluated to false",
};
const holding: DynamicsRun = {
  samples: [
    { time: 0, value: 0 },
    { time: 10, value: 7.3 },
    { time: 20, value: 7.946 },
  ],
  unit: "L",
  timeUnit: "s",
  bound: 10,
};

test("niceCeil rounds an axis up to the next step of a power of ten", () => {
  assert.deepEqual([7.5, 20, 11.5, 0.031, 2.5, 1000, 81].map(niceCeil), [8, 20, 12, 0.04, 2.5, 1000, 100]);
  assert.deepEqual([0, -3, Number.NaN, Number.POSITIVE_INFINITY].map(niceCeil), [1, 1, 1, 1]);
});

test("plotScale fits time to the last sample and the state to the bound or the peak, with headroom", () => {
  const scale = plotScale(overflowing);
  assert.equal(scale.timeMax, 8);
  assert.equal(scale.valueMax, 12);
  assert.equal(scale.x(0), PLOT.left);
  assert.equal(scale.x(8), PLOT.width - PLOT.right);
  assert.equal(scale.y(0), PLOT.height - PLOT.bottom);
  assert.equal(scale.y(12), PLOT.top);
  assert.equal(plotScale({ samples: [] }).timeMax, 1);
  assert.equal(plotScale({ samples: [{ time: 4, value: 30 }], bound: 10 }).valueMax, 40);
});

test("plotPoints draws the samples revealed so far", () => {
  const scale = plotScale(holding);
  assert.equal(plotPoints(holding.samples, scale, 0), "");
  assert.equal(plotPoints(holding.samples, scale, 2).split(" ").length, 2);
  assert.equal(plotPoints(holding.samples, scale).split(" ")[0], `${PLOT.left.toFixed(1)},${(PLOT.height - PLOT.bottom).toFixed(1)}`);
});

test("verdictOf reads a run as violated at the first sample over the bound, held, failed or empty", () => {
  assert.deepEqual(verdictOf(overflowing), { kind: "violated", at: { time: 7.5, value: 10.16 } });
  assert.deepEqual(verdictOf(holding), { kind: "held", last: { time: 20, value: 7.946 }, steps: 3 });
  // A failure with every sample within the bound is not the assertion's: the engine's reason is reported.
  assert.deepEqual(verdictOf({ ...holding, error: "step budget exhausted" }), { kind: "failed", error: "step budget exhausted" });
  // Without a bound the page cannot say which sample broke the assertion, so the error stands.
  assert.deepEqual(verdictOf({ ...overflowing, bound: undefined }), { kind: "failed", error: overflowing.error });
  assert.deepEqual(verdictOf({ samples: [], unit: "", timeUnit: "" }), { kind: "empty" });
  const allowed: DynamicsRun = { ...overflowing, error: undefined };
  assert.deepEqual(verdictOf(allowed), { kind: "held", last: overflowing.samples.at(-1), steps: overflowing.samples.length });
  assert.match(verdictText(verdictOf(allowed), allowed, program), /^✓ .*which the model's assertion allows over /u);
});

test("verdictText states the verdict in the model's own names and the engine's units", () => {
  assert.equal(
    verdictText(verdictOf(overflowing), overflowing, program),
    "✗ neverOverflows is false at t = 7.5 s: volume = 10.16 L, over capacity = 10 L. The engine stopped the run there.",
  );
  assert.equal(
    verdictText(verdictOf(holding), holding, program),
    "✓ neverOverflows held at all 3 steps to t = 20 s: volume ends at 7.95 L, within capacity = 10 L.",
  );
  assert.equal(numberText(1234.5678), "1,234.57");
});

test("chartElement draws the empty axes, then the bound, the curve and a head that turns on the crossing", () => {
  const dom = new JSDOM("<!doctype html><html><body></body></html>");
  const previous = globalThis.document;
  globalThis.document = dom.window.document;
  try {
    const empty = chartElement(undefined, program, 0, "the bucket");
    assert.equal(empty.getAttribute("aria-label"), "the bucket");
    assert.equal(empty.querySelector(".osml-plot__empty")?.textContent, "Not run yet");
    assert.equal(empty.querySelector(".osml-plot__curve"), null);

    const before = chartElement(overflowing, program, 3, "the bucket");
    assert.equal(before.querySelector(".osml-plot__curve")?.getAttribute("points")?.split(" ").length, 3);
    assert.equal(before.querySelector(".osml-plot__bound-label")?.textContent, "capacity = 10 L");
    assert.equal(before.querySelector(".is-crossed"), null, "the bound is not crossed until the sample over it is drawn");

    const after = chartElement(overflowing, program, 4, "the bucket");
    assert.equal(after.querySelectorAll(".is-crossed").length, 3, "the bound, its label and the head");
    assert.equal(after.querySelector(".osml-plot__label")?.textContent, "time [s]");
  } finally {
    globalThis.document = previous;
  }
});
