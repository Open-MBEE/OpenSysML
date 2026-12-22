import assert from "node:assert/strict";
import { before, test } from "node:test";
import { create } from "@bufbuild/protobuf";
import {
  CAPABILITY_GRAPH_CUTOFF_WARNINGS,
  CAPABILITY_INSTANCE_FETCH,
  CAPABILITY_INSTANCE_PATHS,
  InstanceNotFoundError,
  InstanceReferenceError,
  MissingCapabilityError,
  ModelNotFoundError,
  connect,
  instanceFromJson,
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

test("accepts an unnamed part instantiated by positional ID as a typed reference", async () => {
  await using connection = await connect();
  const model = await connection.loads("part;");
  const { root } = await model.instantiate("@0");
  assert.equal(root.typeId, "");
  const fetched = await model.getInstance(root.id);
  assert.equal(fetched.root.typeId, "");
  assert.deepEqual(await model.getInstance(root), fetched);
  const paths = await model.instancePaths(root.id);
  assert.equal(paths.paths[0]?.rootInstanceId, root.id);
  assert.deepEqual(await model.instancePaths(root), paths);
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

test("a satisfaction verdict can refer to an object the service holds", async () => {
  await using connection = await connect();
  const model = await connection.loads(`package Product {
    private import ScalarValues::Real;
    requirement def Budget {
      subject product : Product;
      require constraint { product.cost <= 100.0 }
    }
    requirement budget : Budget;
    part def Product { attribute cost : Real; satisfy budget; }
    part product : Product { attribute :>> cost = 80.0; }
  }`);
  const held = await model.instantiate("Product::product");
  const [verdict] = await model.verifySatisfaction();
  const object = verdict.instances.find((instance) => instance.id === held.root.id);
  assert.ok(object);
  assert.notEqual(object, held.root);
  assert.equal((await model.instancePaths(object)).paths[0]?.rootSymbolId, "Product::product");
  assert.equal((await model.getInstance(object)).root.typeId, held.root.typeId);
});

test("rejects same-name instances from different source models and edited reloads", async () => {
  await using connection = await connect();
  const modelA = await connection.loads(`package Garage { part car { part engine; } }`);
  const modelB = await connection.loads(`package Garage { part car { part motor; } }`);
  const car = await modelA.instantiate("Garage::car");
  const edited = await modelB.instantiate("Garage::car");

  assert.notEqual(modelA.hash, modelB.hash);
  assert.equal(car.root.id, edited.root.id);
  assert.equal(car.root.typeId, edited.root.typeId);
  await assert.rejects(modelB.getInstance(car.root), InstanceReferenceError);
  await assert.rejects(modelB.instancePaths(car.root), InstanceReferenceError);

  const modelC = await connection.loads(`package Different { part boat; }`);
  await modelC.instantiate("Different::boat");
  await assert.rejects(modelC.getInstance(car.root), InstanceReferenceError);
  await assert.rejects(modelC.instancePaths(car.root), InstanceReferenceError);

  const snapshot = instanceFromJson({ id: car.root.id.toString(), typeSymbolId: car.root.typeId });
  await assert.rejects(modelA.getInstance(snapshot), InstanceReferenceError);
});

test("accepts an instance from another connection to the same service", async () => {
  await using connection = await connect();
  await using other = await connect();
  const model = await connection.loads("package Garage { part car; }");
  const car = await model.instantiate("Garage::car");
  const adopted = other.model(model.hash);
  assert.equal((await adopted.getInstance(car.root)).root.typeId, car.root.typeId);
  assert.equal((await adopted.instancePaths(car.root)).paths[0]?.rootSymbolId, "Garage::car");
});

test("an older service only supports paths by verified ID or path", async () => {
  await using connection = await fakeConnection([CAPABILITY_INSTANCE_PATHS], (method) => {
    if (method === "Instantiate") {
      return create(InstantiateResponseSchema, { instance: { id: 1n, typeSymbolId: "Garage::car" } });
    }
    assert.equal(method, "InstancePaths");
    return create(InstancePathsResponseSchema, {});
  });
  const model = Model.adopt(connection, "held");
  const { root } = await model.instantiate("Garage::car");
  await assert.rejects(model.instancePaths(root), {
    name: "MissingCapabilityError",
    capability: CAPABILITY_INSTANCE_FETCH,
  });
  assert.equal((await model.instancePaths(root.id)).length, 0);
});

for (const [transport, options] of [
  ["gRPC", { protocol: "grpc" }],
  ["Connect protobuf", { protocol: "connect" }],
  ["Connect JSON", { protocol: "connect", encoding: "json" }],
] as const) {
  test(`refuses a reused ID after eviction and reload over ${transport}`, async () => {
    const cache = process.env.OPENSYSML_GRPC_CACHE_SIZE;
    process.env.OPENSYSML_GRPC_CACHE_SIZE = "1";
    const connection = await connect(options).finally(() => {
      if (cache === undefined) {
        delete process.env.OPENSYSML_GRPC_CACHE_SIZE;
      } else {
        process.env.OPENSYSML_GRPC_CACHE_SIZE = cache;
      }
    });
    await using service = connection;
    const source = "package Garage { part car; part boat; }";
    const old = await service.loads(source);
    const car = (await old.instantiate("Garage::car")).root;
    await service.loads("package Evict { part filler; }");
    await assert.rejects(old.getInstance(car.id), ModelNotFoundError);
    const current = await service.loads(source);
    const boat = (await current.instantiate("Garage::boat")).root;
    assert.equal(current.hash, old.hash);
    assert.equal(boat.id, car.id);
    for (const model of [current, old]) {
      assert.equal((await model.getInstance(car.id)).root.typeId, boat.typeId);
      await assert.rejects(model.getInstance(car), (error: unknown) =>
        error instanceof InstanceReferenceError && /use a verified held ID or path/.test(error.message));
      await assert.rejects(model.instancePaths(car), InstanceReferenceError);
    }

    const validation = await current.validateInstance("Garage::car");
    const transient = validation.instances[0];
    assert.ok(transient);
    assert.equal(transient.id, boat.id);
    await assert.rejects(current.getInstance(transient), InstanceReferenceError);
    await assert.rejects(current.instancePaths(transient), InstanceReferenceError);

    const edited = await service.loads("package Garage { part boat { part rudder; } }");
    await assert.rejects(current.getInstance(boat.id), ModelNotFoundError);
    const editedBoat = (await edited.instantiate("Garage::boat")).root;
    assert.equal(editedBoat.id, boat.id);
    assert.equal(editedBoat.typeId, boat.typeId);
    await assert.rejects(edited.getInstance(boat), InstanceReferenceError);
    await assert.rejects(edited.instancePaths(boat), InstanceReferenceError);
  });
}

test("rejects bigint instance ids outside signed 64-bit range", async () => {
  await using connection = await connect();
  const model = await connection.loads(`package Garage { part car; }`);
  await model.instantiate("Garage::car");

  for (const outOfRange of [18446744073709551617n, 2n ** 63n, -(2n ** 63n) - 1n]) {
    await assert.rejects(model.getInstance(outOfRange), RangeError);
    await assert.rejects(model.instancePaths(outOfRange), RangeError);
  }
});
