import assert from "node:assert/strict";
import { before, test } from "node:test";
import {
  CAPABILITY_RENDER_VIEW_FORM,
  CAPABILITY_QUERY_RESULT_VIEW,
  MissingCapabilityError,
  Model,
  OpenSysMLError,
  connect,
} from "../src/node/index.js";
import { capabilitiesWithout, fakeConnection } from "./support/fake.js";
import { useServiceBinary } from "./support/service.js";

before(useServiceBinary);

const SOURCE = `package Observatory {
  part telescope { part mount; part optics; }
}
package Answers {
  private import QVTSView::*;
  view mount : QueryResult {
    expose Observatory::telescope::mount;
    attribute :>> query = "Observatory::Subsystems";
    attribute :>> source = "observatory.sysml";
    attribute :>> outcome = Outcome::established;
    attribute :>> provenance = "urn:prov:bundle:mount";
  }
}`;
const EXPRESSION = 'Project(Named("Observatory::telescope::mount"), ("name"))';

test("queries return a result view as well as the regular selection", async () => {
  await using connection = await connect();
  const model = await connection.loads(SOURCE);
  const options = { oslc: 'oslc.where=sysml:name="optics"' };
  const result = await model.queryAsView(options);
  assert.equal(result.elements.length, 1);
  assert.deepEqual(result.elements, await model.query(options));
  assert.match(result.resultView, /expose Observatory::telescope::optics;/);
  const rows = await model.runInlineDocumentQuery(EXPRESSION, undefined, { asView: true });
  assert.equal(rows.length, 1);
  assert.match(rows.resultView, /expose Observatory::telescope::mount;/);
  assert.equal((await model.runInlineDocumentQuery(EXPRESSION)).resultView, "");
});

test("rendering options require a service that writes forms", async () => {
  await using connection = await fakeConnection(capabilitiesWithout(CAPABILITY_RENDER_VIEW_FORM));
  await assert.rejects(Model.adopt(connection, "held").renderView("view", { palette: "sysml" }), (error) =>
    error instanceof MissingCapabilityError && error.capability === CAPABILITY_RENDER_VIEW_FORM);
});

test("a refused query carries its typed result-view detail", async () => {
  await using connection = await connect();
  const model = await connection.loads(SOURCE);
  await assert.rejects(model.queryAsView({ oslc: 'oslc.where=sysml:nme="optics"' }), (error) =>
    error instanceof OpenSysMLError && error.resultView?.includes("Outcome::pathError") === true);
  const mistyped = EXPRESSION.replace("::mount", "::mnt");
  await assert.rejects(model.runInlineDocumentQuery(mistyped, undefined, { asView: true }), (error) =>
    error instanceof OpenSysMLError && error.resultView?.includes("expose Observatory::telescope;") === true);
});

test("renders a result view as a document with header and rows", async () => {
  await using connection = await connect();
  const model = await connection.loads(SOURCE);
  const result = await model.renderView("Answers::mount", { form: "markdown" });
  assert.deepEqual(result.header[2], { name: "outcome", value: "established" });
  assert.equal(result.rows[0]?.cells[0], "Observatory::telescope::mount");
  assert.match(result.text, /\| Observatory::telescope::mount \|/);
});

test("preflights query result views before sending the request", async () => {
  await using connection = await fakeConnection(capabilitiesWithout(CAPABILITY_QUERY_RESULT_VIEW));
  const model = Model.adopt(connection, "held");
  const missing = (error: unknown) => error instanceof MissingCapabilityError &&
    error.capability === CAPABILITY_QUERY_RESULT_VIEW;
  await assert.rejects(model.queryAsView({ oslc: 'oslc.where=sysml:name="optics"' }), missing);
  await assert.rejects(model.runDocumentQuery("named", undefined, { asView: true }), missing);
  await assert.rejects(model.runInlineDocumentQuery(EXPRESSION, undefined, { asView: true }), missing);
  await assert.rejects(model.renderView("Answers::mount", { form: "html" }), missing);
});
