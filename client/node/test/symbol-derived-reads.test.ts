import assert from "node:assert/strict";
import { before, test } from "node:test";
import {
  CAPABILITY_ELEMENT_PROPERTIES_IMPLIED,
  CAPABILITY_SYMBOL_DERIVED_READS,
  MissingCapabilityError,
  connect,
} from "../src/node/index.js";
import { useServiceBinary } from "./support/service.js";
import { fakeConnection } from "./support/fake.js";

before(() => {
  useServiceBinary();
});

const MODEL = `package SD {
    part def Base;
    part def Mid :> Base;
    part def Leaf :> Mid { part inner : Base; }
}
`;

test("a symbol lookup derives the properties it names and every supertype it asks for", async () => {
  await using connection = await connect();
  assert.ok(connection.info.has(CAPABILITY_SYMBOL_DERIVED_READS));
  const model = await connection.loads(MODEL);

  const plain = await model.symbolByName("SD::Leaf");
  assert.deepEqual(plain.properties, []);
  assert.deepEqual(plain.allSupertypes, []);
  assert.equal(plain.property("owner"), undefined);

  const leaf = await model.symbolByName("SD::Leaf", { properties: ["owner", "isAbstract"], allSupertypes: true });
  assert.deepEqual(leaf.properties.map((property) => property.name), ["owner", "isAbstract"]);
  assert.deepEqual(leaf.property("owner")?.elements.map((element) => element.qualifiedName), ["SD"]);
  assert.equal(leaf.property("isAbstract")?.value, false);
  assert.deepEqual(leaf.excludedDocuments, []);
  const supertypes = leaf.allSupertypes.map((type) => type.id);
  assert.ok(supertypes.includes("SD::Mid"));
  assert.ok(supertypes.includes("SD::Base"));

  const inner = await model.symbolByElementId(leaf.childIds[0] ?? "", { properties: ["owner"] });
  assert.deepEqual(inner.property("owner")?.elements.map((element) => element.qualifiedName), ["SD::Leaf"]);
  const byId = await model.symbolById("SD::Mid", { properties: ["owner"] });
  assert.deepEqual(byId.property("owner")?.elements.map((element) => element.qualifiedName), ["SD"]);
});

test("derived symbol reads are refused by a service that does not report them", async () => {
  const asked: { properties: string[]; includeImplied: boolean; allSupertypes: boolean }[] = [];
  const answer = (_method: string, input: unknown) => {
    const request = input as { properties: string[]; includeImplied: boolean; allSupertypes: boolean };
    asked.push({
      properties: [...request.properties],
      includeImplied: request.includeImplied,
      allSupertypes: request.allSupertypes,
    });
    return {
      symbol: {
        id: "P",
        name: "P",
        kind: "package",
        metadata: {},
        childIds: [],
        attributes: [],
        specializations: [],
        withheldLibraryAttributes: 0,
        members: [],
        withheldLibraryMembers: 0,
        annotatingMetadataIds: [],
        properties: [],
        allSupertypes: [],
      },
      excludedDocuments: [],
    };
  };
  const without = (await fakeConnection([], answer)).model("hash");
  await assert.rejects(without.symbolByName("P", { properties: ["owner"] }), MissingCapabilityError);
  await assert.rejects(without.symbolByElementId("P", { allSupertypes: true }), MissingCapabilityError);
  await without.symbolByName("P");

  const derived = (await fakeConnection([CAPABILITY_SYMBOL_DERIVED_READS], answer)).model("hash");
  await assert.rejects(
    derived.symbolByName("P", { properties: ["owner"], includeImplied: true }),
    MissingCapabilityError,
  );
  await derived.symbolByName("P", { properties: ["owner"], allSupertypes: true });

  const implied = await fakeConnection(
    [CAPABILITY_SYMBOL_DERIVED_READS, CAPABILITY_ELEMENT_PROPERTIES_IMPLIED],
    answer,
  );
  await implied.model("hash").symbolByName("P", { properties: ["owner"], includeImplied: true });
  assert.deepEqual(asked, [
    { properties: [], includeImplied: false, allSupertypes: false },
    { properties: ["owner"], includeImplied: false, allSupertypes: true },
    { properties: ["owner"], includeImplied: true, allSupertypes: false },
  ]);
});

test("a lookup that names no property keeps the documents the service read the model without", async () => {
  const connection = await fakeConnection([], () => ({
    symbol: {
      id: "e1",
      name: "",
      kind: "Subclassification",
      metadata: {},
      childIds: [],
      attributes: [],
      specializations: [],
      withheldLibraryAttributes: 0,
      members: [],
      withheldLibraryMembers: 0,
      annotatingMetadataIds: [],
      properties: [],
      allSupertypes: [],
    },
    excludedDocuments: [{ document: "broken.sysml", error: "the parser could not read it whole" }],
  }));
  const symbol = await connection.model("hash").symbolByElementId("e1");
  assert.deepEqual(
    symbol.excludedDocuments.map((excluded) => [excluded.document, excluded.error]),
    [["broken.sysml", "the parser could not read it whole"]],
  );
});
