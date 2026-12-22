import assert from "node:assert/strict";
import { mkdtemp, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { before, test } from "node:test";
import {
  CAPABILITY_ENGINES_EXTERNAL,
  CAPABILITY_USER_LIBRARY,
  InvalidRequestError,
  MissingCapabilityError,
  connect,
} from "../src/node/index.js";
import { fakeConnection } from "./support/fake.js";
import { useServiceBinary } from "./support/service.js";

before(useServiceBinary);

test("uses a private service for a user library and reports its diagnostics", async () => {
  const directory = await mkdtemp(join(tmpdir(), "opensysml-user-library-"));
  try {
    await writeFile(join(directory, "library.sysml"), "package MyLibrary { part def Item; }");
    await using ordinary = await connect();
    await using withLibrary = await connect({ userLibraryPath: directory });
    assert.equal(ordinary.info.userLibraryConfigured, false);
    assert.equal(withLibrary.info.userLibraryConfigured, true);
    assert.equal((await withLibrary.serverInfo()).userLibraryConfigured, true);
    const model = await withLibrary.loads("package Demo { private import MyLibrary::*; part item : Item; }");
    assert.equal((await model.symbolById("Demo::item")).type?.resolvedQualifiedName, "MyLibrary::Item");
    assert.deepEqual(await withLibrary.userLibraryDiagnostics({ strictConformance: true }), []);
  } finally {
    await rm(directory, { recursive: true, force: true });
  }
});

test("checks backend capability and configuration before reading a user library", async () => {
  await using old = await fakeConnection([]);
  await assert.rejects(old.userLibraryDiagnostics(), MissingCapabilityError);
  await using unconfigured = await fakeConnection([CAPABILITY_USER_LIBRARY, CAPABILITY_ENGINES_EXTERNAL]);
  assert.equal(old.info.servesExternalEngines, false);
  assert.equal(unconfigured.info.servesExternalEngines, true);
  await assert.rejects(unconfigured.userLibraryDiagnostics(), InvalidRequestError);
  await assert.rejects(connect({ address: "localhost:1", userLibraryPath: "/user/library" }), /only to a private service/);
});
