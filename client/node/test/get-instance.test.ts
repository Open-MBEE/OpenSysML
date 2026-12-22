import assert from "node:assert/strict";
import { before, test } from "node:test";
import { create } from "@bufbuild/protobuf";
import {
  CAPABILITY_GRAPH_CUTOFF_WARNINGS,
  CAPABILITY_INSTANCE_FETCH,
  CAPABILITY_INSTANCE_PATHS,
  InstanceNotFoundError,
  MissingCapabilityError,
  ModelNotFoundError,
  connect,
} from "../src/node/index.js";
import { Model } from "../src/core/model.js";
import {
  GetInstanceResponseSchema,
  InstancePathsResponseSchema,
  InstantiateResponseSchema,
} from "../src/generated/sysml_pb.js";
import { fakeConnection } from "./support/fake.js";
import { useServiceBinary } from "./support/service.js";

before(useServiceBinary);

test("fetches a held object by path and ID without creating another", async () => {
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
  // @ts-expect-error Graph fetch accepts an explicit ID or path, not an Instance.
  await assert.rejects(model.getInstance(engine), TypeError);
  await assert.rejects(model.getInstance(999n), InstanceNotFoundError);
  await assert.rejects(Model.adopt(connection, "missing").getInstance(1n), ModelNotFoundError);
});

test("fetches an unnamed part and its paths by held ID", async () => {
  await using connection = await connect();
  const model = await connection.loads("part;");
  const { root } = await model.instantiate("@0");
  assert.equal(root.typeId, "");
  const fetched = await model.getInstance(root.id);
  assert.equal(fetched.root.typeId, "");
  assert.equal(fetched.root.id, root.id);
  const paths = await model.instancePaths(root.id);
  assert.deepEqual(paths.paths, [{ rootInstanceId: root.id, rootSymbolId: "", path: "", steps: [] }]);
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

test("looks up paths on a service without instance_fetch", async () => {
  await using connection = await fakeConnection([CAPABILITY_INSTANCE_PATHS], (method) => {
    if (method === "Instantiate") {
      return create(InstantiateResponseSchema, { instance: { id: 1n, typeSymbolId: "Garage::car" } });
    }
    assert.equal(method, "InstancePaths");
    return create(InstancePathsResponseSchema, {});
  });
  const model = Model.adopt(connection, "held");
  const { root } = await model.instantiate("Garage::car");
  assert.equal((await model.instancePaths(root)).length, 0);
  assert.equal((await model.instancePaths(root.id)).length, 0);
  assert.equal((await model.instancePaths("Garage::car")).length, 0);
});

test("rejects bigint instance ids outside signed 64-bit range", async () => {
  await using connection = await connect();
  const model = await connection.loads(`package Garage { part car; }`);
  await model.instantiate("Garage::car");

  for (const outOfRange of [18446744073709551617n, 2n ** 63n, -(2n ** 63n) - 1n]) {
    await assert.rejects(model.getInstance(outOfRange), RangeError);
  }
});
