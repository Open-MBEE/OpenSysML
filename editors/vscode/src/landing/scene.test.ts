import assert from "node:assert/strict";
import { test } from "node:test";

import {
  BUCKET_SCENE,
  FLEXO_SCENE,
  MASS_ROLLUP_SCENE,
  LUNAR_MISSION_SCENE,
  MISSION_PHASES_SCENE,
  SCENES,
  chooseScene,
  forcedSceneId,
  programOf,
  requiredVariant,
  variantChain,
} from "./scene";

test("the scenes declare distinct ids, controls, programs and snapshots", () => {
  assert.deepEqual(SCENES.map(({ id }) => id), ["bucket", "flexo", "mass", "phases", "apollo"]);
  assert.equal(BUCKET_SCENE.program.kind, "dynamics");
  assert.equal(BUCKET_SCENE.form.kind, "plot");
  assert.deepEqual(BUCKET_SCENE.controls, ["run", "edit"]);
  assert.equal(FLEXO_SCENE.program.kind, "static");
  assert.deepEqual(FLEXO_SCENE.controls, ["edit", "download"], "a scene with nothing to run offers no Run");
  assert.equal(FLEXO_SCENE.view, "#interconnection:FlexoIntegration::system");
  assert.equal(MASS_ROLLUP_SCENE.program.kind, "rollup");
  assert.deepEqual(MASS_ROLLUP_SCENE.controls, ["run", "edit"]);
  assert.equal(MASS_ROLLUP_SCENE.form.kind, "table", "the roll-up is listed, not drawn as nested boxes");
  assert.equal(MASS_ROLLUP_SCENE.variants[0]?.rootSymbol, "MassRollup::saturnVWithIU");
  assert.equal(MISSION_PHASES_SCENE.program.kind, "clock");
  assert.equal(MISSION_PHASES_SCENE.view, "#state:MissionSequence::MissionPhases");
  assert.deepEqual(MISSION_PHASES_SCENE.controls, ["run", "edit", "debug", "download"]);
  assert.equal(LUNAR_MISSION_SCENE.program.kind, "action");
  assert.equal(LUNAR_MISSION_SCENE.view, "#action:MissionSequence::LunarMission");
  assert.equal(LUNAR_MISSION_SCENE.rootSymbol, "MissionSequence::apollo11", "the root is the object performing the action");
  for (const scene of SCENES) {
    assert.ok(scene.snapshot.hash.length > 0, `${scene.id} has a snapshot hash`);
    assert.ok(Array.isArray(scene.snapshot.instances) && scene.snapshot.instances.length > 0, `${scene.id} has instances`);
    if (scene.form.kind === "diagram") {
      assert.ok(scene.form.pngName.endsWith(".png"));
      const render = scene.snapshot.render as { text?: string };
      assert.match(render.text ?? "", /^\/\/ kind: /u, `${scene.id}'s snapshot carries the DOT form the first paint draws`);
    }
  }
});

test("the roll-up's second variant builds on the first, and the chain unwinds through it", () => {
  const [iu, valued] = MASS_ROLLUP_SCENE.variants;
  assert.equal(iu?.rootSymbol, "MassRollup::saturnVWithIU");
  assert.equal(valued?.rootSymbol, "MassRollup::saturnVComplete");
  assert.equal(valued?.requires, iu?.id);
  assert.equal(requiredVariant(MASS_ROLLUP_SCENE, iu!), undefined);
  assert.equal(requiredVariant(MASS_ROLLUP_SCENE, valued!), iu);
  assert.deepEqual(variantChain(MASS_ROLLUP_SCENE, undefined), []);
  assert.deepEqual(variantChain(MASS_ROLLUP_SCENE, iu), [iu]);
  assert.deepEqual(variantChain(MASS_ROLLUP_SCENE, valued), [valued, iu]);
  const scene = { ...MASS_ROLLUP_SCENE, variants: [{ ...iu!, requires: "missing" }, { ...valued!, requires: "iu" }] };
  assert.equal(requiredVariant(scene, scene.variants[0]), undefined, "a requirement that names no variant stands alone");
  assert.deepEqual(variantChain(scene, scene.variants[1]).map(({ id }) => id), ["iu-mass", "iu"]);
});

test("the clocked scene's variant keeps the root and the view but advances the clock further", () => {
  const [recovery] = MISSION_PHASES_SCENE.variants;
  assert.equal(recovery?.rootSymbol, MISSION_PHASES_SCENE.rootSymbol);
  assert.equal(recovery?.view, MISSION_PHASES_SCENE.view);
  assert.deepEqual(programOf(MISSION_PHASES_SCENE, undefined), {
    kind: "clock", symbol: "MissionSequence::MissionPhases", performer: "MissionSequence::mission", advance: 400000,
  });
  assert.deepEqual(programOf(MISSION_PHASES_SCENE, recovery), {
    kind: "clock", symbol: "MissionSequence::MissionPhases", performer: "MissionSequence::mission", advance: 800000,
  });
  const [iu, valued] = MASS_ROLLUP_SCENE.variants;
  assert.equal(programOf(MASS_ROLLUP_SCENE, valued), MASS_ROLLUP_SCENE.program, "a variant without a program runs the scene's");
  assert.equal(programOf(MASS_ROLLUP_SCENE, iu), MASS_ROLLUP_SCENE.program);
});

test("the mission scene's toggles post the event, change the performer, or perform the unordered action", () => {
  const [go, apollo8, unordered] = LUNAR_MISSION_SCENE.variants;
  assert.deepEqual(programOf(LUNAR_MISSION_SCENE, undefined), {
    kind: "action", symbol: "MissionSequence::LunarMission", performer: "MissionSequence::apollo11", events: [],
  });
  assert.equal(go?.rootSymbol, LUNAR_MISSION_SCENE.rootSymbol);
  assert.equal(go?.view, LUNAR_MISSION_SCENE.view);
  assert.deepEqual(programOf(LUNAR_MISSION_SCENE, go), {
    kind: "action", symbol: "MissionSequence::LunarMission", performer: "MissionSequence::apollo11", events: ["GoForDescent"],
  });
  assert.equal(apollo8?.rootSymbol, "MissionSequence::apollo8");
  assert.equal(apollo8?.view, LUNAR_MISSION_SCENE.view);
  assert.deepEqual(programOf(LUNAR_MISSION_SCENE, apollo8), {
    kind: "action", symbol: "MissionSequence::LunarMission", performer: "MissionSequence::apollo8", events: [],
  });
  assert.equal(unordered?.view, "#action:MissionSequence::LunarMissionUnordered");
  assert.deepEqual(programOf(LUNAR_MISSION_SCENE, unordered), {
    kind: "action", symbol: "MissionSequence::LunarMissionUnordered", performer: "MissionSequence::apollo11", events: [],
  });
  assert.ok(LUNAR_MISSION_SCENE.variants.every((variant) => variant.requires === undefined), "the toggles stand alone");
});

test("forcedSceneId reads the scene from the query or the fragment", () => {
  assert.equal(forcedSceneId(new URL("https://example.test/")), undefined);
  assert.equal(forcedSceneId(new URL("https://example.test/?scene=mass")), "mass");
  assert.equal(forcedSceneId(new URL("https://example.test/#scene=bucket")), "bucket");
  assert.equal(forcedSceneId(new URL("https://example.test/?scene=mass#scene=bucket")), "mass");
  assert.equal(forcedSceneId(new URL("https://example.test/#refereed")), undefined);
  assert.equal(forcedSceneId(new URL("https://example.test/?scene=")), undefined);
});

test("the bucket's variant performs the same dynamics on the bucket with the gentler tap", () => {
  const [gentle] = BUCKET_SCENE.variants;
  assert.equal(gentle.rootSymbol, "BucketDemo::gentleBucket");
  const base = programOf(BUCKET_SCENE, undefined);
  const turnedDown = programOf(BUCKET_SCENE, gentle);
  assert.ok(base.kind === "dynamics" && turnedDown.kind === "dynamics");
  assert.equal(base.performer, "BucketDemo::bucket");
  assert.deepEqual(turnedDown, { ...base, performer: "BucketDemo::gentleBucket" });
});

test("chooseScene honours a forced scene and otherwise opens on the first", () => {
  assert.equal(chooseScene(SCENES, new URL("https://example.test/?scene=mass")), MASS_ROLLUP_SCENE);
  assert.equal(chooseScene(SCENES, new URL("https://example.test/#scene=apollo")), LUNAR_MISSION_SCENE);
  assert.equal(chooseScene(SCENES, new URL("https://example.test/?scene=nonesuch")), BUCKET_SCENE);
  assert.equal(chooseScene(SCENES, new URL("https://example.test/")), BUCKET_SCENE);
  assert.equal(chooseScene([MISSION_PHASES_SCENE, BUCKET_SCENE], new URL("https://example.test/")), MISSION_PHASES_SCENE);
  assert.throws(() => chooseScene([], new URL("https://example.test/")), /no scene/u);
});
