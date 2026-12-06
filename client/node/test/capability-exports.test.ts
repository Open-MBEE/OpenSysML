// Capability constants must be reachable from the package entry points, not only from the module that declares them.
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { test } from "node:test";
import * as browser from "../src/browser/index.js";
import {
  CAPABILITY_CHECK,
  CAPABILITY_EXPORT_GRAPHS,
  CAPABILITY_PARSE_SOURCES_AFFECTED,
  CAPABILITY_PARSE_SOURCES_KEEP,
} from "../src/node/index.js";
import { ALL_CAPABILITIES } from "./support/fake.js";

test("the node entry point publishes the capability constants", () => {
  assert.equal(CAPABILITY_PARSE_SOURCES_AFFECTED, "parse_sources_affected");
  assert.equal(CAPABILITY_PARSE_SOURCES_KEEP, "parse_sources_keep");
  assert.equal(CAPABILITY_CHECK, "check");
  assert.equal(CAPABILITY_EXPORT_GRAPHS, "export_graphs");
});

test("the browser entry point publishes the same capability constants", () => {
  assert.equal(browser.CAPABILITY_PARSE_SOURCES_AFFECTED, CAPABILITY_PARSE_SOURCES_AFFECTED);
  assert.equal(browser.CAPABILITY_PARSE_SOURCES_KEEP, CAPABILITY_PARSE_SOURCES_KEEP);
  assert.equal(browser.CAPABILITY_CHECK, CAPABILITY_CHECK);
  assert.equal(browser.CAPABILITY_EXPORT_GRAPHS, CAPABILITY_EXPORT_GRAPHS);
});

test("the fake service advertises exactly the capabilities the client declares", () => {
  const source = readFileSync(new URL("../../src/core/capabilities.ts", import.meta.url), "utf8");
  const declared = [...source.matchAll(/^export const CAPABILITY_\w+ = "([^"]+)";$/gm)].map((match) => match[1]);
  assert.ok(declared.length > 0, "no capability constant was read from the source");
  assert.equal(new Set(declared).size, declared.length, "two capability constants share one name");
  assert.deepEqual([...ALL_CAPABILITIES].sort(), [...declared].sort());
});
