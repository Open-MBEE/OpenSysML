import assert from "node:assert/strict";
import { test } from "node:test";

import * as manifest from "../package.json";
import { SERVER_SETTING_SECTIONS, serverSettings } from "./settings";

function configuration(values: Record<string, unknown>) {
  return {
    get<T>(key: string, defaultValue: T): T {
      return key in values ? (values[key] as T) : defaultValue;
    },
  };
}

test("serverSettings defaults to the statement layout and ten owned members", () => {
  assert.deepEqual(serverSettings(configuration({})), {
    sysml: {
      keepLineBreaks: false,
      hoverMemberLimit: 10,
      hoverInheritedMembers: false,
      enabledLints: [],
      disabledLints: [],
    },
  });
});

test("serverSettings forwards opensysml.format.keepLineBreaks", () => {
  assert.deepEqual(serverSettings(configuration({ "format.keepLineBreaks": true })).sysml.keepLineBreaks, true);
});

test("serverSettings forwards the hover member settings", () => {
  const settings = serverSettings(configuration({ "hover.memberLimit": 0, "hover.inheritedMembers": true }));
  assert.equal(settings.sysml.hoverMemberLimit, 0);
  assert.equal(settings.sysml.hoverInheritedMembers, true);
});

test("serverSettings forwards the lint selections", () => {
  const settings = serverSettings(
    configuration({ "lints.enabled": ["missing-doc", "empty-enum"], "lints.disabled": ["undeclared-signal"] }),
  );
  assert.deepEqual(settings.sysml.enabledLints, ["missing-doc", "empty-enum"]);
  assert.deepEqual(settings.sysml.disabledLints, ["undeclared-signal"]);
});

test("the lint settings offer the codes the server takes and default to none", () => {
  const properties = manifest.contributes.configuration.properties;
  const optIn = ["rounded-real-literal", "unused-definition", "missing-doc", "naming-convention", "empty-enum", "untyped-usage", "unused-parameter", "redefinition-outside-inheritance", "unit-precedence"];
  assert.deepEqual(properties["opensysml.lints.enabled"].items.enum, optIn);
  assert.deepEqual(properties["opensysml.lints.disabled"].items.enum, [
    "undeclared-signal",
    "deferred-keeper-unmarked",
    ...optIn,
  ]);
  assert.deepEqual(properties["opensysml.lints.enabled"].default, []);
  assert.deepEqual(properties["opensysml.lints.disabled"].default, []);
});

test("the hover settings are declared with the defaults serverSettings falls back to", () => {
  const properties = manifest.contributes.configuration.properties;
  assert.equal(properties["opensysml.hover.memberLimit"].default, serverSettings(configuration({})).sysml.hoverMemberLimit);
  assert.equal(properties["opensysml.hover.memberLimit"].minimum, 0);
  assert.equal(properties["opensysml.hover.inheritedMembers"].default, false);
  for (const key of Object.keys(properties).filter((name) => /^opensysml\.(format|hover|lints)\./.test(name))) {
    assert.ok(SERVER_SETTING_SECTIONS.some((section) => key.startsWith(section + ".")), key);
  }
});
