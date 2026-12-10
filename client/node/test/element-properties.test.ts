import assert from "node:assert/strict";
import { before, test } from "node:test";
import {
  CAPABILITY_ELEMENT_PROPERTIES,
  CAPABILITY_ELEMENT_PROPERTIES_IMPLIED,
  ElementIdentity,
  ElementProperties,
  MissingCapabilityError,
  SymbolNotFoundError,
  connect,
} from "../src/node/index.js";
import { useServiceBinary } from "./support/service.js";
import { fakeConnection } from "./support/fake.js";

before(() => {
  useServiceBinary();
});

const MODEL = `package EP {
    port def CmdPort { out attribute cmd : ScalarValues::Integer; }
    part def Unit { port p : CmdPort; }
    part def Pair :> Unit {
        part u1 : Unit;
        part u2 : Unit;
        connect u1 to u2;
    }
}
`;

test("derived properties are read by their specification names", async () => {
  await using connection = await connect();
  assert.ok(connection.info.has(CAPABILITY_ELEMENT_PROPERTIES));
  const model = await connection.loads(MODEL);
  const read = await model.elementProperties("EP::Pair", "inheritedFeature", "isAbstract", "connectorEnd");
  assert.ok(read instanceof ElementProperties);
  assert.equal(read.element.qualifiedName, "EP::Pair");
  assert.equal(read.element.metaclass, "PartDefinition");
  const inherited = read.get("inheritedFeature");
  assert.ok(inherited?.many && inherited.derived && inherited.supported);
  assert.equal(inherited.definingClass, "Type");
  assert.equal(String(inherited.elements[0]), "EP::Unit::p");
  assert.ok(inherited.elements.some((element) => element.qualifiedName.startsWith("Parts::")));
  assert.equal(read.get("isAbstract")?.value, false);
  assert.match(read.get("connectorEnd")?.unsupported ?? "", /declares no property connectorEnd/);
  assert.equal(read.has("name"), false);
  assert.deepEqual([...read].map((property) => property.name), ["inheritedFeature", "isAbstract", "connectorEnd"]);
});

test("an unnamed connector is read by position and walked by form id", async () => {
  await using connection = await connect();
  const model = await connection.loads(MODEL);
  const connector = await model.elementProperties("EP::Pair::@2", "relatedFeature", "sourceFeature");
  assert.equal(connector.element.metaclass, "ConnectionUsage");
  assert.equal(connector.element.qualifiedName, "");
  assert.deepEqual(
    connector.get("relatedFeature")?.elements.map(String),
    ["EP::Pair::u1", "EP::Pair::u2"],
  );
  const source = connector.get("sourceFeature")?.value;
  assert.ok(source instanceof ElementIdentity);
  const again = await model.elementProperties(source.id);
  assert.equal(again.element.qualifiedName, "EP::Pair::u1");
  assert.ok(again.properties.length > 10);
  assert.equal(again.get("isComposite")?.value, true);
});

test("a missing element and a missing capability are refused by kind", async () => {
  await using connection = await connect();
  const model = await connection.loads(MODEL);
  await assert.rejects(model.elementProperties("EP::Nowhere", "name"), SymbolNotFoundError);
  const older = await fakeConnection(["query"]);
  await assert.rejects(older.elementProperties("hash", "EP::Pair"), MissingCapabilityError);
});

test("an element beside a document with a syntax error is answered, and the document is listed", async () => {
  await using connection = await connect();
  const model = await connection.parseSources([
    ["a.sysml", "package A { part x; }"],
    ["c.sysml", "package C { part y }"],
  ]);
  const read = await model.elementProperties("A::x", "name");
  assert.deepEqual(read.get("name")?.values, ["x"]);
  assert.deepEqual(
    read.excludedDocuments.map((excluded) => excluded.document),
    ["c.sysml"],
  );
  assert.match(read.excludedDocuments[0]?.error ?? "", /syntax error/);
  await assert.rejects(model.elementProperties("C", "name"), /syntax error/);
});

test("implied relationships are read as elements only when asked for", async () => {
  await using connection = await connect();
  assert.ok(connection.info.has(CAPABILITY_ELEMENT_PROPERTIES_IMPLIED));
  const model = await connection.loads(
    "package P { action def Shorthand { action a1; action a2; first a1; then a2; } }\n",
  );
  const elements = async (
    element: { name: string } | { id: string },
    property: string,
    includeImplied = false,
  ): Promise<ElementIdentity[]> => {
    const read = await model.elementProperties({ ...element, includeImplied }, property);
    return read.get(property)?.elements ?? [];
  };
  const members = await elements({ name: "P::Shorthand" }, "ownedMember");
  const succession = members.find((member) => member.metaclass === "SuccessionAsUsage");
  assert.ok(succession);
  const ends = await elements({ id: succession.id }, "connectorEnd");
  assert.equal(ends.length, 2);
  const first = ends[0]?.id ?? "";
  assert.deepEqual(await elements({ id: first }, "ownedReferenceSubsetting"), []);
  const implied = await elements({ id: first }, "ownedReferenceSubsetting", true);
  assert.equal(implied.length, 1);
  const referenced = await elements({ id: implied[0]?.id ?? "" }, "referencedFeature", true);
  assert.deepEqual(referenced.map((feature) => feature.qualifiedName), ["P::Shorthand::a1"]);
});

test("implied relationships are refused by a service that does not report them", async () => {
  const asked: boolean[] = [];
  const answer = (_method: string, input: unknown) => {
    asked.push((input as { includeImplied: boolean }).includeImplied);
    return { element: { id: "P", qualifiedName: "P", metaclass: "Package" }, properties: [], excludedDocuments: [], error: "" };
  };
  const without = (await fakeConnection([CAPABILITY_ELEMENT_PROPERTIES], answer)).model("hash");
  await assert.rejects(without.elementProperties({ name: "P", includeImplied: true }), MissingCapabilityError);
  await without.elementProperties({ name: "P" });
  const reporting = await fakeConnection([CAPABILITY_ELEMENT_PROPERTIES, CAPABILITY_ELEMENT_PROPERTIES_IMPLIED], answer);
  await reporting.model("hash").elementProperties({ name: "P", includeImplied: true });
  await reporting.model("hash").elementProperties({ element: "P", includeImplied: true });
  assert.deepEqual(asked, [false, true, true]);
});
