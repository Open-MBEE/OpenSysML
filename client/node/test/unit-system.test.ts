// Reporting computed quantities in one unit system, and refusing the option to a
// service that would ignore it and answer in the default units.

import assert from "node:assert/strict";
import { before, test } from "node:test";
import { create } from "@bufbuild/protobuf";
import { EvaluateResponseSchema, ExecuteActionResponseSchema, RunAnalysisResponseSchema } from "../src/generated/sysml_pb.js";
import {
  CAPABILITY_UNIT_SYSTEM,
  CAPABILITY_VERIFICATION,
  MissingCapabilityError,
  connect,
} from "../src/node/index.js";
import type { SysMLValue } from "../src/node/index.js";
import { fakeConnection } from "./support/fake.js";
import { useServiceBinary } from "./support/service.js";

before(() => {
  useServiceBinary();
});

const MODEL = `package U {
    private import SI::*;
    private import ISQ::*;
    calc def Total { return : LengthValue = 1 [m] + 1 [m]; }
    action def Sum { out total : LengthValue = 1 [m] + 1 [m]; }
    analysis def Reach { out reach : LengthValue = 1 [m] + 1 [m]; }
}
`;

function unitOf(value: unknown): string {
  const first = Array.isArray(value) ? (value[0] as SysMLValue) : (value as SysMLValue);
  const quantity = first as { kind: string; unit?: string; elements?: SysMLValue[] };
  if (quantity.kind === "sequence" && quantity.elements?.length === 1) {
    return unitOf(quantity.elements[0]);
  }
  assert.equal(quantity.kind, "quantity");
  return quantity.unit ?? "";
}

test("evaluate, calc, action and analysis results are reported in the unit system named", async () => {
  await using connection = await connect();
  assert.ok(connection.info.has(CAPABILITY_UNIT_SYSTEM));
  const model = await connection.loads(MODEL);
  for (const [unitSystem, unit] of [
    ["si", "m"],
    ["us-customary", "USCustomaryUnits::ft"],
    ["", "m"],
  ] as const) {
    const evaluated = await model.eval("1 [m] + 1 [m]", { context: "U", unitSystem });
    assert.equal(unitOf(evaluated), unit, `evaluate under ${unitSystem}`);
    const calc = await model.calc("U::Total", { unitSystem });
    assert.equal(unitOf(calc.value), unit, `calc under ${unitSystem}`);
    const action = await model.executeAction("U::Sum", { unitSystem });
    assert.equal(unitOf(action.outputs.get("total")), unit, `action under ${unitSystem}`);
    const analysis = await model.runAnalysis("U::Reach", { unitSystem });
    assert.equal(unitOf(analysis.outputs.get("reach")), unit, `analysis under ${unitSystem}`);
  }
  await assert.rejects(model.calc("U::Total", { unitSystem: "imperial" }), /unit system/);
});

test("a unit system is refused by a service that does not report in one", async () => {
  const asked: string[] = [];
  const answer = (method: string, input: unknown) => {
    asked.push((input as { unitSystem: string }).unitSystem);
    if (method === "Evaluate") {
      return create(EvaluateResponseSchema, {});
    }
    return create(method === "RunAnalysis" ? RunAnalysisResponseSchema : ExecuteActionResponseSchema, {});
  };
  const without = (await fakeConnection([CAPABILITY_VERIFICATION], answer)).model("hash");
  const unitSystem = "us-customary";
  await assert.rejects(without.eval("1 [m] + 1 [m]", { unitSystem }), MissingCapabilityError);
  await assert.rejects(without.calc("U::Total", { unitSystem }), MissingCapabilityError);
  await assert.rejects(without.executeAction("U::Sum", { unitSystem }), MissingCapabilityError);
  await assert.rejects(without.exploreAction("U::Sum", { unitSystem }), MissingCapabilityError);
  await assert.rejects(without.runAnalysis("U::Reach", { unitSystem }), MissingCapabilityError);
  await assert.rejects(without.exploreAnalysis("U::Reach", { unitSystem }), MissingCapabilityError);
  assert.deepEqual(asked, []);
  await without.executeAction("U::Sum");
  const reporting = (await fakeConnection([CAPABILITY_VERIFICATION, CAPABILITY_UNIT_SYSTEM], answer)).model("hash");
  await reporting.executeAction("U::Sum", { unitSystem });
  await reporting.runAnalysis("U::Reach", { unitSystem });
  await reporting.eval("1 [m] + 1 [m]", { unitSystem });
  assert.deepEqual(asked, ["", unitSystem, unitSystem, unitSystem]);
});
