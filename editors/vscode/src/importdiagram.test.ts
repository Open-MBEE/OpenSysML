import assert from "node:assert/strict";
import { test } from "node:test";

import {
  DEFAULT_IMPORT_INTO,
  IMPORT_INTOS,
  IMPORT_SCOPES,
  authoredSummary,
  authoringParams,
  authoringReport,
  importIntoOf,
  importParams,
  importReport,
  seedModel,
  seedName,
  seededView,
  spliced,
} from "./importdiagram";
import type { ImportDiagramResult } from "./protocol";

const move = { kind: "move", target: "Vehicle::Car", cell: "c1" };
const resize = { kind: "resize", target: "Vehicle::Car::engine", cell: "c2" };

function result(fields: Partial<ImportDiagramResult>): ImportDiagramResult {
  return { view: "Vehicle::Overview", dryRun: false, edits: [], version: 3, ...fields };
}

test("a refused import is an error naming the file and the server's reason, and applies nothing", () => {
  const refused = result({ edits: [move], refused: [{ operation: -1, failure: "stale", message: "the view was edited since the page was exported" }] });
  assert.deepEqual(importReport("car.drawio", refused), {
    severity: "error",
    message: "car.drawio: not imported: the view was edited since the page was exported",
    applies: false,
  });
});

test("the server refuses an import as a whole: the first refusal is the one reported", () => {
  const refused = result({
    refused: [
      { operation: -1, failure: "unknown-target", message: "Vehicle::Boat is not declared" },
      { operation: -1, failure: "stale", message: "never produced alongside another" },
    ],
  });
  assert.equal(importReport("car.drawio", refused).message, "car.drawio: not imported: Vehicle::Boat is not declared");
});

test("a page matching the rendering has nothing to import", () => {
  assert.deepEqual(importReport("car.drawio", result({ edit: {} })), {
    severity: "information",
    message: "car.drawio matches the rendering of Vehicle::Overview; nothing to import",
    applies: false,
  });
});

test("edits without a workspace edit to apply are nothing to import", () => {
  const unapplied = importReport("car.drawio", result({ edits: [move] }));
  assert.equal(unapplied.applies, false);
  assert.equal(unapplied.severity, "information");
});

test("what was left alone is listed after nothing to import, in the rendering's order", () => {
  const left = result({ edit: {}, unmatched: ["Vehicle::Boat"], deleted: ["Vehicle::Car::tank"], notices: ["the page is wider than the view"], unknown: ["c7", "c8"] });
  assert.equal(
    importReport("car.drawio", left).message,
    "car.drawio matches the rendering of Vehicle::Overview; nothing to import (Vehicle::Boat is not in the rendering; Vehicle::Car::tank was deleted in the file; the element stays; the page is wider than the view; 2 cells name no element)",
  );
});

test("an imported edit is counted in the singular and applied first", () => {
  assert.deepEqual(importReport("car.drawio", result({ edit: {}, edits: [move] })), {
    severity: "information",
    message: "1 layout edit imported from car.drawio into Vehicle::Overview",
    applies: true,
  });
});

test("imported edits that left something alone are a warning listing it", () => {
  assert.deepEqual(importReport("car.drawio", result({ edit: {}, edits: [move, resize], unknown: ["c7"] })), {
    severity: "warning",
    message: "2 layout edits imported from car.drawio into Vehicle::Overview; 1 cells name no element",
    applies: true,
  });
});

test("the import command sends inline when the setting writes beside the elements, and not otherwise", () => {
  const uri = "file:///models/car.sysml";
  assert.deepEqual(importParams(uri, "/models/car.drawio", "elements"), { textDocument: { uri }, path: "/models/car.drawio", inline: true });
  assert.deepEqual(importParams(uri, "/models/car.drawio", "view"), { textDocument: { uri }, path: "/models/car.drawio" });
});

test("the import setting is the view's body or the elements, and the view's body for anything else", () => {
  assert.deepEqual([...IMPORT_INTOS], ["view", "elements"]);
  assert.equal(DEFAULT_IMPORT_INTO, "view");
  assert.equal(importIntoOf("elements"), "elements");
  for (const value of [undefined, null, "", "inline", "Elements", true]) {
    assert.equal(importIntoOf(value), "view");
  }
});

const add = { kind: "add", target: "add part engine to Rover", cell: "a" };
const connect = { kind: "connect", target: "add connection from engine.outlet to pump.inlet in Rover", cell: "e" };
const remove = { kind: "delete", target: "delete Rover::spare", cell: "" };

test("the authoring import plans without writing, lets the file author the model, and names the view only when given one", () => {
  const uri = "file:///models/rover.sysml";
  assert.deepEqual(authoringParams(uri, "/models/sketch.drawio", "view"), { textDocument: { uri }, path: "/models/sketch.drawio", structure: true, dryRun: true });
  assert.deepEqual(authoringParams(uri, "/models/sketch.drawio", "elements", "Rover::structure"), {
    textDocument: { uri },
    path: "/models/sketch.drawio",
    inline: true,
    structure: true,
    dryRun: true,
    view: "Rover::structure",
  });
});

test("what an authoring import plans is counted by kind, structure before layout", () => {
  assert.equal(authoredSummary(result({ edits: [move, add, connect, add, resize, remove] })), "2 elements, 1 connection, 1 deletion and 2 layout edits");
  assert.equal(authoredSummary(result({ edits: [add] })), "1 element");
  assert.equal(authoredSummary(result({ edits: [connect, move] })), "1 connection and 1 layout edit");
  assert.equal(authoredSummary(result({})), "");
});

test("an applied authoring import says what was written, and warns of what was left alone", () => {
  assert.deepEqual(authoringReport("sketch.drawio", result({ edit: {}, edits: [add, connect, move] }), true), {
    severity: "information",
    message: "1 element, 1 connection and 1 layout edit imported from sketch.drawio into Vehicle::Overview",
    applies: true,
  });
  const noticed = authoringReport("sketch.drawio", result({ edit: {}, edits: [add], notices: ["cell w (Wheel): not imported"] }), true);
  assert.deepEqual(noticed, { severity: "warning", message: "1 element imported from sketch.drawio into Vehicle::Overview; cell w (Wheel): not imported", applies: true });
});

test("a discarded preview writes nothing and says so", () => {
  assert.deepEqual(authoringReport("sketch.drawio", result({ edit: {}, edits: [add, add] }), false), {
    severity: "information",
    message: "sketch.drawio: the preview was discarded; 2 elements not written to Vehicle::Overview",
    applies: false,
  });
});

test("a refused or empty authoring import is reported as any import is, whatever the preview did", () => {
  const refused = result({ edits: [add], refused: [{ operation: 0, failure: "name-taken", message: "Rover::engine is already declared" }] });
  const empty = result({ edit: {} });
  for (const applied of [true, false]) {
    assert.deepEqual(authoringReport("sketch.drawio", refused, applied), importReport("sketch.drawio", refused));
    assert.deepEqual(authoringReport("sketch.drawio", empty, applied), importReport("sketch.drawio", empty));
  }
});

test("an empty document is seeded with a package and a view of everything in it", () => {
  assert.equal(seedModel("Rover"), "package Rover {\n\tview structure {\n\t\texpose Rover::**;\n\t\trender Views::asInterconnectionDiagram;\n\t}\n}\n");
  assert.equal(seededView("Rover"), "Rover::structure");
});

test("the seeded package is suggested from the file's name only when that is a name", () => {
  assert.equal(seedName("Rover.sysml"), "Rover");
  assert.equal(seedName("rover_v2.kerml"), "rover_v2");
  for (const file of ["my rover.sysml", "2nd.sysml", "rover.draft.sysml", ".sysml"]) {
    assert.equal(seedName(file), "", file);
  }
});

test("the command offers the layout first, then the model with it", () => {
  assert.deepEqual(IMPORT_SCOPES.map((scope) => scope.value), ["layout", "model"]);
  assert.match(IMPORT_SCOPES[1].detail, /previewed/);
});

test("a preview is the text with every planned range replaced, whatever order they come in", () => {
  const text = "package P {\n}\n";
  assert.equal(spliced(text, []), text);
  const edits = [
    { start: 12, end: 12, text: "\tpart b;\n" },
    { start: 0, end: 9, text: "package Q" },
    { start: 12, end: 12, text: "\tpart c;\n" },
  ];
  assert.equal(spliced(text, edits), "package Q {\n\tpart b;\n\tpart c;\n}\n");
});
