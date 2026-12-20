// The draw.io import against the real service.

import assert from "node:assert/strict";
import { before, test } from "node:test";
import { create } from "@bufbuild/protobuf";
import { ImportDiagramResponseSchema } from "../src/generated/sysml_pb.js";
import {
  CAPABILITY_IMPORT_DIAGRAM,
  CAPABILITY_IMPORT_DIAGRAM_STRUCTURE,
  InvalidRequestError,
  MissingCapabilityError,
  connect,
} from "../src/node/index.js";
import { fakeConnection } from "./support/fake.js";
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

test("importDiagram with structure declares a shape drawn in the file", async () => {
  await using connection = await connect();
  assert.ok(connection.info.has(CAPABILITY_IMPORT_DIAGRAM_STRUCTURE));
  const model = await connection.loads(PLANT);
  const owner = /<object id="([^"]*)" [^>]*fqn="Plant::Loop"/.exec(EXPORT)?.[1];
  assert.ok(owner, EXPORT);
  const drawn = EXPORT.replace(
    "</root>",
    `<mxCell id="u1" value="«part» valve" style="rounded=1;html=1;" vertex="1" parent="${owner}">` +
      '<mxGeometry x="300" y="90" width="80" height="40" as="geometry"/></mxCell></root>',
  );

  const plain = await model.importDiagram(drawn);
  assert.deepEqual(plain.edits, []);
  assert.deepEqual(plain.unknown, ["u1"]);

  const made = await model.importDiagram(drawn, { structure: true });
  assert.deepEqual(
    [made.edits[0]?.kind, made.edits[0]?.target, made.edits[0]?.cell],
    ["add", "add part valve to Plant::Loop", "u1"],
  );
  assert.deepEqual(made.unknown, []);
  assert.ok(made.content.includes("part valve;"), made.content);
  assert.notEqual(made.modelHash, model.hash);
});

test("structure is refused by a service that would import the layout alone", async () => {
  const asked: boolean[] = [];
  const answer = (_method: string, input: unknown) => {
    asked.push((input as { structure: boolean }).structure);
    return create(ImportDiagramResponseSchema, {});
  };
  const without = (await fakeConnection([CAPABILITY_IMPORT_DIAGRAM], answer)).model("hash");
  await assert.rejects(without.importDiagram("<mxfile/>", { structure: true }), MissingCapabilityError);
  assert.deepEqual(asked, []);
  await without.importDiagram("<mxfile/>");
  const authoring = (
    await fakeConnection([CAPABILITY_IMPORT_DIAGRAM, CAPABILITY_IMPORT_DIAGRAM_STRUCTURE], answer)
  ).model("hash");
  await authoring.importDiagram("<mxfile/>", { structure: true });
  assert.deepEqual(asked, [false, true]);
});
