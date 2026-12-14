import assert from "node:assert/strict";
import { before, test } from "node:test";
import {
  CAPABILITY_SYMBOL_MEMBERS,
  CAPABILITY_SYMBOL_MEMBER_DIRECTION,
  MissingCapabilityError,
  connect,
  type ModelSymbol,
} from "../src/node/index.js";
import { useServiceBinary } from "./support/service.js";
import { fakeConnection } from "./support/fake.js";

before(() => {
  useServiceBinary();
});

const PORTS = `package P {
    port def CmdPort {
        out attribute cmd;
        in attribute ack;
    }
    part def Device {
        port pOut : CmdPort;
        port pIn : ~CmdPort;
    }
}
`;

/** The direction each of the port definition's two features states, by name. */
function directions(symbols: readonly ModelSymbol[]): Record<string, string | undefined> {
  return Object.fromEntries(
    symbols
      .filter((symbol) => symbol.name === "cmd" || symbol.name === "ack")
      .map((symbol) => [symbol.name, symbol.metadata["direction"]]),
  );
}

test("a conjugated port's members state their direction relative to the port", async () => {
  await using connection = await connect();
  assert.ok(connection.info.has(CAPABILITY_SYMBOL_MEMBER_DIRECTION));
  const model = await connection.loads(PORTS);

  const pIn = await model.symbolByName("P::Device::pIn");
  assert.deepEqual(directions(await pIn.memberSymbols()), { cmd: "in", ack: "out" });
  const pOut = await model.symbolByName("P::Device::pOut");
  assert.deepEqual(directions(await pOut.memberSymbols()), { cmd: "out", ack: "in" });

  // The declaring definition's own listing keeps the directions as written.
  const def = await model.symbolByName("P::CmdPort");
  assert.deepEqual(directions(await def.children()), { cmd: "out", ack: "in" });
  assert.deepEqual(directions(await def.memberSymbols()), { cmd: "out", ack: "in" });
});

test("a member fetched again with its library members keeps the direction it was read with", async () => {
  await using connection = await connect();
  const model = await connection.loads(PORTS);

  const pIn = await model.symbolByName("P::Device::pIn");
  const cmd = (await pIn.memberSymbols()).find((symbol) => symbol.name === "cmd");
  assert.ok(cmd);
  assert.equal(cmd.metadata["direction"], "in");
  assert.equal((await cmd.withLibraryMembers()).metadata["direction"], "in");
  const looked = await model.symbolByName("P::CmdPort::cmd", { memberOf: "P::Device::pIn" });
  assert.equal((await looked.withLibraryMembers()).metadata["direction"], "in");
  const declared = await model.symbolByName("P::CmdPort::cmd");
  assert.equal((await declared.withLibraryMembers()).metadata["direction"], "out");
});

test("a document root lists its declarations as members", async () => {
  await using connection = await connect();
  assert.ok(connection.info.has(CAPABILITY_SYMBOL_MEMBERS));
  const model = await connection.loads(PORTS);
  const [root] = model.roots;
  assert.ok(root);
  assert.deepEqual(root.members, []);
  assert.deepEqual(
    (await root.memberSymbols()).map((symbol) => symbol.name),
    ["P"],
  );
});

test("a lookup naming the type it reads a member of reports the relative direction", async () => {
  await using connection = await connect();
  const model = await connection.loads(PORTS);

  const declared = await model.symbolByName("P::CmdPort::cmd");
  assert.equal(declared.metadata["direction"], "out");
  const byName = await model.symbolByName("P::CmdPort::cmd", { memberOf: "P::Device::pIn" });
  assert.equal(byName.metadata["direction"], "in");
  const byElementId = await model.symbolByElementId("P::CmdPort::ack", { memberOf: "P::Device::pIn" });
  assert.equal(byElementId.metadata["direction"], "out");
  const legacy = await model.symbolById("P::CmdPort::cmd", { memberOf: "P::Device::pOut" });
  assert.equal(legacy.metadata["direction"], "out");
});

test("a member direction is not asked of a service that does not report it", async () => {
  const asked: { symbolId: string; memberOf: string }[] = [];
  const answer = (_method: string, input: unknown) => {
    const request = input as { symbolId: string; memberOf?: string };
    asked.push({ symbolId: request.symbolId, memberOf: request.memberOf ?? "" });
    const port = request.symbolId === "P::Device::pIn";
    return {
      symbol: {
        id: request.symbolId,
        name: port ? "pIn" : "cmd",
        kind: port ? "portUsage" : "attributeUsage",
        metadata: {},
        childIds: port ? ["P::Device::pIn::own"] : [],
        attributes: [],
        specializations: [],
        withheldLibraryAttributes: 0,
        members: port
          ? [
              { id: "P::Device::pIn::own", name: "own", kind: "attributeUsage" },
              { id: "P::CmdPort::cmd", name: "cmd", kind: "attributeUsage", inherited: true, inheritedFrom: "P::CmdPort" },
            ]
          : [],
        withheldLibraryMembers: 0,
        annotatingMetadataIds: [],
        properties: [],
        allSupertypes: [],
      },
      excludedDocuments: [],
    };
  };

  const older = (await fakeConnection([CAPABILITY_SYMBOL_MEMBERS], answer)).model("hash");
  await assert.rejects(
    older.symbolByName("P::CmdPort::cmd", { memberOf: "P::Device::pIn" }),
    (error: unknown) =>
      error instanceof MissingCapabilityError && error.capability === CAPABILITY_SYMBOL_MEMBER_DIRECTION,
  );
  await assert.rejects(older.symbolByElementId("P::CmdPort::cmd", { memberOf: "P::Device::pIn" }), MissingCapabilityError);
  await assert.rejects(older.symbolById("P::CmdPort::cmd", { memberOf: "P::Device::pIn" }), MissingCapabilityError);
  assert.equal(asked.length, 0, "a refused lookup reaches no service");

  // A listing still works there, stating the declared direction: nothing names the listing symbol.
  const olderPort = await older.symbolByName("P::Device::pIn");
  await olderPort.memberSymbols();
  await olderPort.children();
  assert.deepEqual(
    asked.map((request) => request.memberOf),
    ["", "", "", ""],
  );

  asked.length = 0;
  const current = (await fakeConnection([CAPABILITY_SYMBOL_MEMBERS, CAPABILITY_SYMBOL_MEMBER_DIRECTION], answer)).model(
    "hash",
  );
  const port = await current.symbolByName("P::Device::pIn");
  await port.memberSymbols();
  await port.children();
  await current.symbolByName("P::CmdPort::cmd", { memberOf: "P::Device::pOut" });
  await current.symbolByName("P::CmdPort::cmd", { memberOf: "" });
  assert.deepEqual(asked, [
    { symbolId: "P::Device::pIn", memberOf: "" },
    { symbolId: "P::Device::pIn::own", memberOf: "P::Device::pIn" },
    { symbolId: "P::CmdPort::cmd", memberOf: "P::Device::pIn" },
    { symbolId: "P::Device::pIn::own", memberOf: "P::Device::pIn" },
    { symbolId: "P::CmdPort::cmd", memberOf: "P::Device::pOut" },
    { symbolId: "P::CmdPort::cmd", memberOf: "" },
  ]);

  // Without symbol_members the service lists no members, so the owned ones are walked.
  asked.length = 0;
  const unlisted = (await fakeConnection([CAPABILITY_SYMBOL_MEMBER_DIRECTION], answer)).model("hash");
  await (await unlisted.symbolByName("P::Device::pIn")).memberSymbols();
  assert.deepEqual(asked.slice(1), [{ symbolId: "P::Device::pIn::own", memberOf: "P::Device::pIn" }]);
});
