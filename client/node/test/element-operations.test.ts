import assert from "node:assert/strict";
import { before, test } from "node:test";
import {
  CAPABILITY_ELEMENT_OPERATIONS,
  MissingCapabilityError,
  OperationResult,
  SymbolNotFoundError,
  connect,
} from "../src/node/index.js";
import { operationArgumentsOf } from "../src/core/element-operations.js";
import { useServiceBinary } from "./support/service.js";
import { fakeConnection } from "./support/fake.js";

before(() => {
  useServiceBinary();
});

const MODEL = `package EO {
    port def CmdPort { out attribute cmd : ScalarValues::Integer; }
    part def Unit { port p : CmdPort; }
    part def Pair :> Unit {
        part u1 : Unit;
        part u2 : Unit;
    }
}
`;

test("operations are invoked by their specification names", async () => {
  await using connection = await connect();
  assert.ok(connection.info.has(CAPABILITY_ELEMENT_OPERATIONS));
  const model = await connection.loads(MODEL);

  const specializes = await model.invokeOperation("EO::Pair", "specializes", {
    supertype: "EO::Unit",
  });
  assert.ok(specializes instanceof OperationResult);
  assert.equal(specializes.definingClass, "Type");
  assert.equal(specializes.value, true);
  assert.equal(specializes.element.metaclass, "PartDefinition");

  const supertypes = await model.invokeOperation(
    { name: "EO::Pair" },
    "allSupertypes",
  );
  assert.ok(supertypes.many);
  const names = supertypes.elements.map((element) => element.qualifiedName);
  for (const want of ["EO::Pair", "EO::Unit", "Parts::Part"]) {
    assert.ok(names.includes(want), `${want} in ${names.join(", ")}`);
  }

  const unit = supertypes.elements.find(
    (element) => element.qualifiedName === "EO::Unit",
  );
  assert.ok(unit !== undefined);
  const byIdentity = await model.invokeOperation("EO::Pair", "specializes", {
    supertype: unit,
  });
  assert.equal(byIdentity.value, true);

  const direction = await model.invokeOperation("EO::CmdPort", "directionOf", {
    feature: "EO::CmdPort::cmd",
  });
  assert.equal(direction.value, "out");

  const inherited = await model.invokeOperation(
    "EO::Pair",
    "inheritedMemberships",
    { excludeImplied: false },
  );
  assert.ok(inherited.elements.length > 0);
});

test("an operation that cannot be answered says why, and a missing element is refused by kind", async () => {
  await using connection = await connect();
  const model = await connection.loads(MODEL);
  const undeclared = await model.invokeOperation(
    "EO::Pair",
    "isSubactionUsage",
  );
  assert.equal(undeclared.supported, false);
  assert.match(undeclared.unsupported, /isSubactionUsage/);
  assert.deepEqual(undeclared.values, []);
  const unfit = await model.invokeOperation("EO::Pair", "inheritedMemberships");
  assert.match(unfit.unsupported, /excludeImplied/);
  await assert.rejects(
    model.invokeOperation("EO::Nowhere", "allSupertypes"),
    SymbolNotFoundError,
  );
  const older = await fakeConnection(["element_properties"]);
  await assert.rejects(
    older.invokeOperation("hash", "EO::Pair", "allSupertypes"),
    MissingCapabilityError,
  );
});

test("arguments are encoded by kind and a null argument is left out", () => {
  const encoded = operationArgumentsOf({
    supertype: { id: "EO::Unit" },
    excludedTypes: ["EO::Pair", "EO::Unit"],
    excludeImplied: true,
    upper: -1,
    ratio: 1.5,
    absent: undefined,
    none: null,
  });
  assert.deepEqual(
    encoded.map((argument) => [
      argument.name,
      argument.values.map((value) => value.value.case),
    ]),
    [
      ["supertype", ["element"]],
      ["excludedTypes", ["stringValue", "stringValue"]],
      ["excludeImplied", ["boolValue"]],
      ["upper", ["intValue"]],
      ["ratio", ["realValue"]],
    ],
  );
  assert.throws(() => operationArgumentsOf({ bad: {} as never }), TypeError);
});
