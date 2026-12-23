import assert from "node:assert/strict";
import { before, test } from "node:test";
import { CAPABILITY_SYMBOL_WRITTEN_FACTS, connect } from "../src/node/index.js";
import { useServiceBinary } from "./support/service.js";

before(useServiceBinary);

test("symbols decode written declarations and annotations", async () => {
  await using connection = await connect();
  assert.ok(connection.info.has(CAPABILITY_SYMBOL_WRITTEN_FACTS));
  const model = await connection.loads(`package P {
    part def <PD> D {
      doc locale "en" /* what D is */
      comment note /* note */
      rep language "text" /* representation */
      attribute mass default = 4;
    }
    comment external about D /* elsewhere */
  }`);
  const definition = await model.symbolById("P::D");
  assert.equal(definition.shortName, "PD");
  assert.equal(definition.ownerId, "P");
  assert.equal(definition.metaclass, "PartDefinition");
  assert.equal(definition.isIndividual, false);
  assert.equal(definition.isComposite, undefined);
  assert.equal(definition.documentation[0]?.body.trim(), "what D is");
  assert.equal(definition.documentation[0]?.locale, "en");
  assert.equal(definition.comments[0]?.body.trim(), "note");
  assert.equal(definition.textualRepresentations[0]?.language, "text");
  assert.equal(definition.textualRepresentations[0]?.body.trim(), "representation");
  const external = await model.symbolById("P::external");
  assert.equal(external.annotating, true);
  assert.deepEqual(external.annotatedElementIds, ["P::D"]);
  const mass = await model.symbolById("P::D::mass");
  assert.equal(mass.isEnd, false);
  assert.equal(mass.value?.isDefault, true);
  assert.equal(mass.value.isInitial, false);
  assert.ok(mass.value.expressionId);
});
