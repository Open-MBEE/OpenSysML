// Named document queries and rendering, against the real service and the
// renderer's own fixtures.

import assert from "node:assert/strict";
import { create } from "@bufbuild/protobuf";
import { spawn } from "node:child_process";
import { readFileSync } from "node:fs";
import { createInterface } from "node:readline";
import { join } from "node:path";
import { before, test } from "node:test";
import {
  CAPABILITY_INLINE_DOCUMENT_QUERY,
  CAPABILITY_RENDER_VIEW_ROLES,
  DocumentEvent,
  DocumentState,
  DocumentVerdict,
  ElementRef,
  MissingCapabilityError,
  ObjectRef,
  StaleInstanceError,
  SymbolNotFoundError,
  connect,
} from "../src/node/index.js";
import { capabilitiesWithout, fakeConnection } from "./support/fake.js";
import { repoRoot, serviceBinary, useServiceBinary } from "./support/service.js";
import { RenderViewResponseSchema } from "../src/generated/sysml_pb.js";
import { renderedViewOf } from "../src/core/render-view.js";

before(() => {
  useServiceBinary();
});

const VERDICT_FIXTURE = join(
  repoRoot,
  "internal/doc/docrender/testdata/verdict_report.sysml",
);
const OBJECT_FIXTURE = join(
  repoRoot,
  "tests/grpc/testdata/conformance/document_query_object_by_path.sysml",
);
const STATE_FIXTURE = join(repoRoot, "tests/grpc/testdata/conformance/document_query_states.sysml");
const REPORT_FIXTURE = join(repoRoot, "internal/doc/docrender/testdata/telescope_report.sysml");
const REPORT_MD = join(repoRoot, "internal/doc/docrender/testdata/telescope_report.golden.md");
const REPORT_HTML = join(
  repoRoot,
  "internal/doc/docrender/testdata/telescope_report.golden.html",
);
const REPORT_ADOC = join(
  repoRoot,
  "internal/doc/docrender/testdata/telescope_report.golden.adoc",
);
const VIEW_FIXTURE = join(repoRoot, "conformance/fixtures/views.sysml");
const BEHAVIOR_FIXTURE = join(repoRoot, "conformance/fixtures/behavior.sysml");

test("rendered view decoder preserves wire fields and message presence", () => {
  const response = create(RenderViewResponseSchema, {
    view: "Demo::view",
    kind: "interconnection",
    stated: "rendered",
    nodes: [{
      id: "n0",
      elementId: "Demo__root",
      kind: "part",
      name: "root",
      nameSynthesized: true,
      type: "Demo::Part",
      detail: "detail",
      text: "text",
      arrow: "left",
      standIn: true,
      inherited: true,
      parallel: true,
      parent: "",
      ports: [{ id: "n0.0", elementId: "Demo__API__api", name: "api", type: "Demo::API", direction: "inout", inherited: true }],
      origin: { file: "views.sysml", startLine: 4 },
      geometry: { x: 1, y: 2, width: 3, height: 4, hasSize: true, collapsed: true, unplaced: true, keywordHidden: true },
      style: { fill: "#fff", line: "#000", text: "#111", font: "sans", fontSize: 12, bold: true, italic: true, lineWidth: 2.5 },
    }],
    edges: [{
      from: "n0",
      to: "n1",
      elementId: "Demo__link",
      fromPort: "n0.0",
      toPort: "n1.0",
      label: "wire",
      name: "wire",
      kind: "connection",
      route: [{ x: 2, y: 3 }],
      style: { line: "#222" },
    }],
    columns: ["a"],
    rows: [{ cells: ["x"], origin: { file: "views.sysml" } }],
    canvas: { unit: "px", width: 800, height: 400, hasSize: true },
    notes: [{ text: "note", anchor: "n0", edgeFrom: "n0", edgeTo: "n1", x: 1, y: 2, width: 3, height: 4, hasSize: true }],
    notices: ["notice"],
    shown: ["port-symbols", "typings"],
    frame: { name: "Demo::view", type: "ViewDef", exposes: ["expose Demo::car"] },
  });
  const rendered = renderedViewOf(response);
  assert.equal(rendered.view, "Demo::view");
  assert.equal(rendered.nodes[0]?.elementId, "Demo__root");
  assert.equal(rendered.nodes[0]?.ports[0]?.elementId, "Demo__API__api");
  assert.equal(rendered.edges[0]?.elementId, "Demo__link");
  assert.equal(rendered.nodes[0]?.nameSynthesized, true);
  assert.equal(rendered.nodes[0]?.ports[0]?.direction, "inout");
  assert.equal(rendered.nodes[0]?.inherited, true);
  assert.equal(rendered.nodes[0]?.arrow, "left");
  assert.equal(rendered.nodes[0]?.parallel, true);
  assert.equal(rendered.nodes[0]?.ports[0]?.inherited, true);
  assert.equal(rendered.nodes[0]?.origin?.startLine, 4);
  assert.equal(rendered.nodes[0]?.geometry?.collapsed, true);
  assert.equal(rendered.nodes[0]?.geometry?.unplaced, true);
  assert.equal(rendered.nodes[0]?.style?.fontSize, 12);
  assert.equal(rendered.nodes[0]?.geometry?.keywordHidden, true);
  assert.equal(rendered.nodes[0]?.style?.lineWidth, 2.5);
  assert.equal(rendered.edges[0]?.fromPort, "n0.0");
  assert.deepEqual(rendered.edges[0]?.route, [{ x: 2, y: 3 }]);
  assert.equal(rendered.rows[0]?.cells[0], "x");
  assert.equal(rendered.canvas?.hasSize, true);
  assert.equal(rendered.notes[0]?.edgeTo, "n1");
  assert.deepEqual(rendered.notices, ["notice"]);
  assert.deepEqual(rendered.shown, ["port-symbols", "typings"]);
  assert.deepEqual(rendered.frame, {
    name: "Demo::view", type: "ViewDef", exposes: ["expose Demo::car"], filters: [], annotations: [],
  });
  const bare = renderedViewOf(create(RenderViewResponseSchema, {}));
  assert.equal(bare.canvas, undefined);
  assert.equal(bare.frame, undefined);
  const sparse = renderedViewOf(create(RenderViewResponseSchema, {
    nodes: [{}],
    edges: [{}],
    rows: [{}],
    notes: [{}],
  }));
  assert.equal(sparse.nodes[0]?.origin, undefined);
  assert.equal(sparse.nodes[0]?.geometry, undefined);
  assert.equal(sparse.nodes[0]?.style, undefined);
  assert.equal(sparse.edges[0]?.origin, undefined);
  assert.equal(sparse.edges[0]?.style, undefined);
  assert.equal(sparse.rows[0]?.origin, undefined);
  assert.equal(sparse.notes[0]?.origin, undefined);
});

test("a query expression runs in place of a named query", async () => {
  await using connection = await connect();
  const model = await connection.loads(readFileSync(REPORT_FIXTURE, "utf8"));
  const rows = await model.runInlineDocumentQuery(
    'Project(WhereType(Descendants(Observatory::telescope), "PartUsage"), ("name", "mass"))',
  );
  assert.deepEqual(rows.columns, ["name", "mass"]);
  assert.equal(rows.length, 4);
  await assert.rejects(
    model.runInlineDocumentQuery('Project(Named("Observatory") ("name"))'),
    (error: Error) => error.message.includes("inline query 1:"),
  );
});

test("a query expression a service cannot run is refused by rejection, not by a throw", async () => {
  await using connection = await fakeConnection(["document_query"]);
  const pending = connection.model("hash").runInlineDocumentQuery('Project(Named("Observatory") ("name"))');
  assert.ok(pending instanceof Promise);
  await assert.rejects(pending, (error: unknown) => {
    assert.ok(error instanceof MissingCapabilityError);
    assert.equal(error.capability, CAPABILITY_INLINE_DOCUMENT_QUERY);
    return true;
  });
});

test("states and events over the object instantiate built", async () => {
  await using connection = await connect();
  const model = await connection.loads(readFileSync(STATE_FIXTURE, "utf8"));
  await model.instantiate("Lamps::lamp");
  const lamp = { root: new ObjectRef({ path: "Lamps::lamp" }) };
  const states = await model.runDocumentQuery("Lamps::CurrentStates", lamp);
  const off = await model.runDocumentQuery("Lamps::Off");
  const steps = await model.runDocumentQuery("Lamps::Steps", lamp);
  assert.deepEqual(states.columns, ["machine", "statePath", "region"]);
  assert.equal(states.length, 1);
  const state = states.rows[0].state;
  assert.ok(state instanceof DocumentState);
  assert.equal(state.machine, "lp");
  assert.equal(state.name, "off");
  assert.equal(state.path, "off");
  assert.equal(state.object.path, "Lamps::lamp");
  assert.deepEqual(
    off.rows.map((row) => row.object?.toString()),
    ["Lamps::lamp"],
  );
  const entered = steps.rows[0].event;
  assert.ok(entered instanceof DocumentEvent);
  assert.equal(entered.kind, "entry");
  assert.equal(entered.state, "off");
});

test("a verdicts query checks the element as declared", async () => {
  await using connection = await connect();
  const model = await connection.loads(readFileSync(VERDICT_FIXTURE, "utf8"));
  const result = await model.runDocumentQuery("Garage::Checks", {
    root: new ElementRef("Garage::car"),
  });
  assert.deepEqual(result.columns, ["path", "name", "verdict", "reason"]);
  const byText = new Map(
    result.rows.map((row) => [`${row.verdict?.text ?? ""} on ${row.verdict?.path ?? ""}`, row]),
  );
  const massOk = byText.get("assert constraint massOk on Garage::car");
  assert.ok(massOk?.verdict instanceof DocumentVerdict);
  assert.equal(massOk.verdict.status, "holds");
  assert.equal(massOk.verdict.kind, "constraint");
  assert.deepEqual(massOk.cell(0), ["Garage::car"]);
  const powerLow = byText.get("assert constraint powerLow on Garage::car.engine")?.verdict;
  assert.equal(powerLow?.status, "violated");
  const fits = byText.get("assert constraint fits on Garage::car")?.verdict;
  assert.equal(fits?.status, "undecided");
  const satisfied = byText.get("satisfy strongEngine by car.engine on Garage::car.engine")?.verdict;
  assert.ok(satisfied instanceof DocumentVerdict);
  assert.equal(satisfied.kind, "satisfaction");
  assert.equal(satisfied.status, "holds");
});

test("a query binds the object instantiate built by path", async () => {
  await using connection = await connect();
  const model = await connection.loads(readFileSync(OBJECT_FIXTURE, "utf8"));
  await model.instantiate("Garage::car");
  const result = await model.runDocumentQuery("Garage::Parts", {
    root: new ObjectRef({ path: "car" }),
  });
  assert.deepEqual(result.columns, ["name", "pressure"]);
  assert.equal(result.rows.length, 2);
  assert.deepEqual(
    result.rows.map((row) => row.cell(0)),
    [["wheels[1]"], ["wheels[2]"]],
  );
  assert.deepEqual(
    result.rows.map((row) => row.cell(1)),
    [[30n], [30n]],
  );
  const first = result.rows[0].object;
  assert.ok(first instanceof ObjectRef);
  assert.equal(first.element?.id, "Garage::Car::wheels");
});

test("an object a query answered is refused once the model was evicted and loaded again", async () => {
  // A service holding one model, so the next parse evicts the last one.
  const child = spawn(serviceBinary(), ["-port", "0", "-cache-size", "1", "-report-address"], {
    stdio: ["ignore", "pipe", "ignore"],
  });
  try {
    const lines = createInterface({ input: child.stdout })[Symbol.asyncIterator]();
    const address = (await lines.next()).value as string;
    await using connection = await connect({ address });
    const source = readFileSync(OBJECT_FIXTURE, "utf8");
    let model = await connection.loads(source);
    const car = await model.instantiate("Garage::car");
    const answered = await model.runDocumentQuery("Garage::Drive", { root: new ObjectRef({ path: "car" }) });
    const kept = answered.rows[0].object;
    assert.ok(kept instanceof ObjectRef);
    assert.notEqual(kept.generation, 0n);
    assert.equal(kept.generation, car.root.generation);

    await connection.loads("package Other;");
    model = await connection.loads(source);
    await model.instantiate("Garage::spare");
    await assert.rejects(model.runDocumentQuery("Garage::Drive", { root: kept }), StaleInstanceError);
  } finally {
    child.kill();
  }
});

test("a query binds the object instantiate built by id", async () => {
  await using connection = await connect();
  const model = await connection.loads(readFileSync(OBJECT_FIXTURE, "utf8"));
  const car = await model.instantiate("Garage::car");
  const result = await model.runDocumentQuery("Garage::Parts", {
    root: new ObjectRef({ id: car.root.id }),
  });
  assert.equal(result.rows.length, 2);
  assert.ok(result.rows.every((row) => row.object instanceof ObjectRef));
});

test("renderDocument answers the golden markdown", async () => {
  await using connection = await connect();
  const model = await connection.loads(readFileSync(REPORT_FIXTURE, "utf8"));
  const markdown = await model.renderDocument("Observatory::MassReport");
  assert.equal(markdown, readFileSync(REPORT_MD, "utf8"));
});

test("renderDocument answers the golden html", async () => {
  await using connection = await connect();
  const model = await connection.loads(readFileSync(REPORT_FIXTURE, "utf8"));
  const html = await model.renderDocument("Observatory::MassReport", { form: "html" });
  assert.equal(html, readFileSync(REPORT_HTML, "utf8"));
});

test("renderDocument answers the golden asciidoc", async () => {
  await using connection = await connect();
  const model = await connection.loads(readFileSync(REPORT_FIXTURE, "utf8"));
  const asciidoc = await model.renderDocument("Observatory::MassReport", { form: "asciidoc" });
  assert.equal(asciidoc, readFileSync(REPORT_ADOC, "utf8"));
});

test("renderView returns ports, edge endpoints, and origins", async () => {
  await using connection = await connect();
  const model = await connection.load(VIEW_FIXTURE);
  const rendered = await model.renderView("RenderViewDemo::connections");
  assert.equal(rendered.kind, "interconnection");
  assert.equal(rendered.edges.length, 1);
  assert.ok(rendered.edges[0]?.fromPort);
  assert.ok(rendered.edges[0]?.toPort);
  assert.ok(rendered.nodes.every((node) => node.origin !== undefined));
});

test("renderView folds members into compartment rows on request", async () => {
  await using connection = await connect();
  const model = await connection.load(VIEW_FIXTURE);
  const boxes = await model.renderView("#tree:RenderViewDemo::Assembly");
  assert.ok(boxes.nodes.every((node) => node.compartment === ""));
  const folded = await model.renderView("#tree:RenderViewDemo::Assembly", { compartments: "most" });
  const sender = folded.nodes.find((node) => node.name === "sender");
  assert.equal(sender?.compartment, "parts");
  assert.ok(folded.nodes.length < boxes.nodes.length);
  await assert.rejects(
    model.renderView("#tree:RenderViewDemo::Assembly", { compartments: "rows" as "most" }),
    RangeError,
  );
});

const SHARED_ROLES = `package Shared {
  part def Machine; part def User;
  use case def Start { subject machine : Machine; actor user : User; }
  use case def Stop { subject machine : Machine; actor user : User; }
}
`;

test("renderView shares case roles on request", async () => {
  await using connection = await connect();
  const model = await connection.loads(SHARED_ROLES);
  const users = (view: { nodes: readonly { kind: string; name: string }[] }) =>
    view.nodes.filter((node) => node.kind === "actor" && node.name === "user").length;
  const separate = await model.renderView("#case:Shared");
  const shared = await model.renderView("#case:Shared", { roles: "shared" });
  assert.equal(users(separate), 2);
  assert.equal(users(shared), 1);
  assert.equal(shared.nodes.length, separate.nodes.length - 2);
  assert.equal(shared.edges.length, separate.edges.length);
  await assert.rejects(
    model.renderView("#case:Shared", { roles: "merged" as "shared" }),
    RangeError,
  );
});

test("shared roles are refused before the call when render_view_roles is absent", async () => {
  const asked: string[] = [];
  await using connection = await fakeConnection(capabilitiesWithout(CAPABILITY_RENDER_VIEW_ROLES), (method) => {
    asked.push(method);
    return create(RenderViewResponseSchema, { view: "V" });
  });
  await assert.rejects(
    connection.model("hash").renderView("V", { roles: "shared" }),
    (error: unknown) => error instanceof MissingCapabilityError && error.capability === CAPABILITY_RENDER_VIEW_ROLES,
  );
  assert.deepEqual(asked, []);
  await connection.model("hash").renderView("V", { roles: "separate" });
  assert.deepEqual(asked, ["RenderView"]);
});

test("exportGraphs returns the canonical graphs form of a behavior", async () => {
  await using connection = await connect();
  const model = await connection.load(BEHAVIOR_FIXTURE);
  const graphs = await model.exportGraphs("Test::race");
  assert.equal(graphs.version, 1);
  assert.equal(graphs.subject, "Test::race");
  const form = JSON.parse(graphs.content) as { version: number; subject: string; actions: unknown[] };
  assert.equal(form.version, 1);
  assert.equal(form.subject, "Test::race");
  assert.equal(form.actions.length, 1);
  const missing = await model.exportGraphs("Test::Missing").then(
    () => undefined,
    (reason: unknown) => reason,
  );
  assert.ok(missing instanceof SymbolNotFoundError);
  assert.equal(missing.symbolName, "Test::Missing");
  await assert.rejects(model.exportGraphs("Test"), /no lowered graph/);
});
