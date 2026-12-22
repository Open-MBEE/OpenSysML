import assert from "node:assert/strict";
import { before, test } from "node:test";
import { create } from "@bufbuild/protobuf";
import {
  CAPABILITY_FEATURE_VALUES,
  CAPABILITY_GRAPH_CUTOFF_WARNINGS,
  CAPABILITY_INSTANCE_FETCH,
  CAPABILITY_INSTANCE_PATHS,
  CAPABILITY_VERIFICATION,
  InstanceNotFoundError,
  MissingCapabilityError,
  ModelNotFoundError,
  connect,
  instanceFromJson,
} from "../src/node/index.js";
import { Model } from "../src/core/model.js";
import {
  GetInstanceResponseSchema,
  InstancePathsResponseSchema,
  VerifySatisfactionResponseSchema,
} from "../src/generated/sysml_pb.js";
import { fakeConnection } from "./support/fake.js";
import { useServiceBinary } from "./support/service.js";

before(useServiceBinary);

test("fetches a held object by path, id and instance without creating another", async () => {
  await using connection = await connect();
  const model = await connection.loads(`package Garage {
    part def Engine { part pump; }
    part def Car { part engine : Engine; }
    part car : Car;
  }`);
  const car = await model.instantiate("Garage::car");
  assert.equal(car.complete, true);
  const engine = car.all.find((object) => object.path === "engine");
  assert.ok(engine);
  const fetched = await model.getInstance("Garage::car.engine");
  assert.equal(fetched.root.id, engine.id);
  assert.equal(fetched.root.reachedBy, undefined);
  const pump = fetched.all.find((object) => object.path === "pump");
  assert.ok(pump);
  assert.equal(fetched.owner(pump), fetched.byId(engine.id));
  assert.deepEqual(await model.getInstance(engine.id), fetched);
  assert.deepEqual(await model.getInstance(engine), fetched);
  await assert.rejects(model.getInstance(999n), InstanceNotFoundError);
  await assert.rejects(Model.adopt(connection, "missing").getInstance(1n), ModelNotFoundError);
});

test("distinguishes truncated graphs from graphs whose completeness is unknown", async () => {
  for (const warns of [false, true]) {
    const capabilities = [CAPABILITY_INSTANCE_FETCH];
    if (warns) {
      capabilities.push(CAPABILITY_GRAPH_CUTOFF_WARNINGS);
    }
    await using connection = await fakeConnection(capabilities, () => create(GetInstanceResponseSchema, {
      instance: { id: 1n },
      diagnostics: warns ? [
        { code: "graph-depth-bound" },
        { code: "other-warning" },
      ] : [],
    }));
    const fetched = await Model.adopt(connection, "held").getInstance(1n);
    assert.equal(fetched.complete, warns ? false : undefined);
    assert.deepEqual(fetched.cutoffs.map((d) => d.code), warns ? ["graph-depth-bound"] : []);
  }
});

test("does not fetch an instance from a service without instance_fetch", async () => {
  await using connection = await fakeConnection([]);
  const model = Model.adopt(connection, "held");
  await assert.rejects(model.getInstance(1n), (error) =>
    error instanceof MissingCapabilityError && error.capability === CAPABILITY_INSTANCE_FETCH);
});

test("instances returned by satisfaction verdicts can be read on their model", async () => {
  const instance = { id: 42n, typeSymbolId: "Garage::car" };
  const capabilities = [
    CAPABILITY_FEATURE_VALUES, CAPABILITY_INSTANCE_FETCH, CAPABILITY_INSTANCE_PATHS, CAPABILITY_VERIFICATION,
  ];
  const calls: unknown[] = [];
  await using connection = await fakeConnection(capabilities, (method, input) => {
    if (method === "VerifySatisfaction") {
      return create(VerifySatisfactionResponseSchema, {
        verdicts: [{ kind: "satisfy", holds: true }],
        instances: [instance],
      });
    }
    calls.push(input);
    if (method === "InstancePaths") {
      return create(InstancePathsResponseSchema, { paths: [{ root: { instanceId: instance.id } }] });
    }
    if (method === "GetInstance") {
      return create(GetInstanceResponseSchema, { instance });
    }
    throw new Error(`unexpected call to ${method}`);
  });
  const model = Model.adopt(connection, "held");
  const [verdict] = await model.verifySatisfaction();
  const object = verdict.instances[0];
  assert.ok(object);
  assert.equal((await model.instancePaths(object)).paths[0]?.rootInstanceId, instance.id);
  assert.equal((await model.getInstance(object)).root.id, instance.id);
  assert.deepEqual(calls.map((call) => {
    const { modelHash, object } = call as { modelHash: string; object: { instanceId: bigint } };
    return [modelHash, object.instanceId];
  }), [["held", instance.id], ["held", instance.id]]);
});

test("rejects instances from another model, another connection, or snapshots", async () => {
  await using connection = await connect();
  const modelA = await connection.loads(`package Garage { part car; }`);
  const modelB = await connection.loads(`package Different { part boat; }`);
  const car = await modelA.instantiate("Garage::car");
  await modelB.instantiate("Different::boat");

  await assert.rejects(modelB.getInstance(car.root), RangeError);
  await assert.rejects(modelB.instancePaths(car.root), RangeError);

  await using otherConnection = await connect();
  const sameHashOtherConn = await otherConnection.loads(`package Garage { part car; }`);
  await sameHashOtherConn.instantiate("Garage::car");
  await assert.rejects(sameHashOtherConn.getInstance(car.root), RangeError);

  const snapshot = instanceFromJson({ id: "1", typeSymbolId: "Garage::car" });
  await assert.rejects(modelA.getInstance(snapshot), RangeError);
});

test("rejects bigint instance ids outside signed 64-bit range", async () => {
  await using connection = await connect();
  const model = await connection.loads(`package Garage { part car; }`);
  await model.instantiate("Garage::car");

  for (const outOfRange of [18446744073709551617n, 2n ** 63n, -(2n ** 63n) - 1n]) {
    await assert.rejects(model.getInstance(outOfRange), RangeError);
    await assert.rejects(model.instancePaths(outOfRange), RangeError);
  }
});
