// The draw.io import against the real service.

import assert from "node:assert/strict";
import { before, test } from "node:test";
import { InvalidRequestError, connect } from "../src/node/index.js";
import { readFileSync } from "node:fs";
import { join } from "node:path";
import { repoRoot, useServiceBinary } from "./support/service.js";

before(() => {
  useServiceBinary();
});

const PLANT = readFileSync(join(repoRoot, "conformance/fixtures/import_diagram.sysml"), "utf8");

// The draw.io file RenderView writes of the fixture's view, as the scenarios hold it.
const scenarios = (
  JSON.parse(readFileSync(join(repoRoot, "conformance/scenarios/22-import-diagram.json"), "utf8")) as {
    scenarios: { id: string; request: { content: string } }[];
  }
).scenarios;
const EXPORT = scenarios.find((s) => s.id === "import_diagram/untouched_export_changes_nothing")?.request.content ?? "";

const LABEL = 'label="«part»&#xA;pump"';

test("importDiagram of an untouched export changes nothing", async () => {
  await using connection = await connect();
  const model = await connection.loads(PLANT);
  const result = await model.importDiagram(EXPORT);
  assert.equal(result.view, "PlantViews::loopView");
  assert.deepEqual(result.edits, []);
  assert.equal(result.content, "");
  assert.equal(result.modelHash, model.hash);
});

test("importDiagram renames a retyped element, and a dry run makes no model", async () => {
  await using connection = await connect();
  const model = await connection.loads(PLANT);
  assert.ok(EXPORT.includes(LABEL), EXPORT);
  const renamed = EXPORT.replace(LABEL, 'label="«part»&#xA;feedPump"');

  const dry = await model.importDiagram(renamed, { dryRun: true, view: "PlantViews::loopView" });
  assert.deepEqual(
    dry.edits.map((e) => [e.kind, e.target, e.newName]),
    [["Rename", "Plant::Loop::pump", "feedPump"]],
  );
  assert.notEqual(dry.edits[0]?.cell, "");
  assert.equal(dry.modelHash, "");
  assert.ok(dry.content.includes("part feedPump : Pump;"), dry.content);

  const made = await model.importDiagram(renamed);
  assert.equal(made.content, dry.content);
  assert.equal(made.documents.length, 1);
  assert.notEqual(made.modelHash, "");
  assert.notEqual(made.modelHash, model.hash);
});

test("importDiagram reports a refused rename as a notice", async () => {
  await using connection = await connect();
  const model = await connection.loads(PLANT);
  const result = await model.importDiagram(EXPORT.replace(LABEL, 'label="«part»&#xA;tank"'), { inline: true });
  assert.deepEqual(result.edits, []);
  assert.equal(result.notices.length, 1);
  assert.match(result.notices[0] ?? "", /not renamed to "tank"/);
});

test("importDiagram refuses a page the file lacks", async () => {
  await using connection = await connect();
  const model = await connection.loads(PLANT);
  await assert.rejects(model.importDiagram(EXPORT, { view: "PlantViews::other" }), InvalidRequestError);
  await assert.rejects(model.importDiagram(""), InvalidRequestError);
});
