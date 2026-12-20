// What a failing call raises: the status a service error carries, the name a
// lookup could not find, and the options refused before anything is opened.

import assert from "node:assert/strict";
import { join } from "node:path";
import { tmpdir } from "node:os";
import { before, test } from "node:test";
import {
  AuthenticationError,
  ModelFileNotFoundError,
  SourceDocument,
  ModelNotFoundError,
  OpenSysMLError,
  ServiceCancelledError,
  ServiceError,
  ServiceTimeoutError,
  ServiceUnavailableError,
  SymbolNotFoundError,
  connect,
  fromRpcError,
  statusName,
} from "../src/node/index.js";
import { Code, ConnectError } from "@connectrpc/connect";
import { SAMPLE, useServiceBinary } from "./support/service.js";
import { fakeConnection } from "./support/fake.js";

before(() => {
  useServiceBinary();
});

test("a model the service no longer holds is a ModelNotFoundError with its status", async () => {
  await using connection = await connect();
  const missing = connection.model("0".repeat(64));
  const error = await missing.eval("2 + 2").then(
    () => undefined,
    (reason: unknown) => reason,
  );
  assert.ok(error instanceof ModelNotFoundError);
  assert.equal(error.code, "NOT_FOUND");
  assert.match(error.message, /model not found/);
  assert.ok(error.cause instanceof ConnectError);
});

test("a source file the service cannot read is a ModelFileNotFoundError", async () => {
  await using connection = await connect();
  await assert.rejects(
    () => connection.load(join(tmpdir(), "opensysml-no-such-model.sysml")),
    ModelFileNotFoundError,
  );
});

test("a lookup that fails names what it looked for and what the model has instead", async () => {
  await using connection = await connect();
  await using model = await connection.loads(SAMPLE);
  const error = await model.symbol("Wheeel").then(
    () => undefined,
    (reason: unknown) => reason,
  );
  assert.ok(error instanceof SymbolNotFoundError);
  assert.equal(error.symbolName, "Wheeel");
  assert.equal(error.suggestions[0], "Wheel");
  assert.match(error.message, /did you mean Wheel/);
});

test("a qualified name the model has not got reports that name, not the service's text", async () => {
  await using connection = await connect();
  await using model = await connection.loads(SAMPLE);
  const error = await model.symbol("Sample::Nope").then(
    () => undefined,
    (reason: unknown) => reason,
  );
  assert.ok(error instanceof SymbolNotFoundError);
  assert.equal(error.symbolName, "Sample::Nope");
  assert.deepEqual(error.suggestions, ["Sample::Wheel", "Sample::Car"]);
  assert.match(error.message, /did you mean Sample::Wheel/);
});

test("options that are no options are refused before a service is started", async () => {
  await assert.rejects(() => connect({ encoding: "yaml" as "json" }), OpenSysMLError);
  await assert.rejects(() => connect({ timeoutMs: 0 }), OpenSysMLError);
  await assert.rejects(() => connect({ timeoutMs: -1 }), OpenSysMLError);
  await assert.rejects(() => connect({ timeoutMs: Number.NaN }), OpenSysMLError);
});

test("a handshake nothing answers names the service and the status it failed with", async () => {
  const error = await connect({ address: "127.0.0.1:1", timeoutMs: 2000 }).then(
    () => undefined,
    (reason: unknown) => reason,
  );
  assert.ok(error instanceof ServiceUnavailableError);
  assert.equal(error.code, "UNAVAILABLE");
  assert.match(error.message, /127\.0\.0\.1:1.* did not answer/);
});

test("an RPC failure becomes the error its status names, and this client's errors pass through", () => {
  assert.equal(statusName(Code.Unauthenticated), "UNAUTHENTICATED");
  const unauthenticated = fromRpcError(new ConnectError("no token", Code.Unauthenticated));
  assert.ok(unauthenticated instanceof AuthenticationError);
  assert.equal(unauthenticated.code, "UNAUTHENTICATED");
  assert.equal(statusName(Code.Unavailable), "UNAVAILABLE");
  const unavailable = fromRpcError(new ConnectError("nothing there", Code.Unavailable));
  assert.ok(unavailable instanceof ServiceUnavailableError);
  assert.equal(unavailable.code, "UNAVAILABLE");
  assert.match(unavailable.message, /service unavailable: nothing there/);

  // A rejected fetch — the browser's dead address, CORS refusal and mid-call
  // loss — arrives as UNKNOWN carrying the TypeError as its cause; the shape,
  // not the message, names an unreachable service. An UNKNOWN of another
  // cause stays a plain ServiceError.
  const refused = fromRpcError(ConnectError.from(new TypeError("Failed to fetch")));
  assert.ok(refused instanceof ServiceUnavailableError);
  assert.equal(refused.code, "UNKNOWN");
  assert.match(refused.message, /service unavailable: Failed to fetch/);
  const late = fromRpcError(new ConnectError("too slow", Code.DeadlineExceeded));
  assert.ok(late instanceof ServiceTimeoutError);
  assert.ok(!(late instanceof ServiceCancelledError));
  assert.equal(late.code, "DEADLINE_EXCEEDED");

  const cancelled = fromRpcError(new ConnectError("stopped", Code.Canceled));
  assert.ok(cancelled instanceof ServiceCancelledError);
  assert.ok(cancelled instanceof ServiceTimeoutError);
  assert.equal(cancelled.code, "CANCELLED");

  const unknown = fromRpcError(new ConnectError("odd", Code.Unknown));
  assert.ok(unknown instanceof ServiceError);
  assert.ok(!(unknown instanceof ServiceUnavailableError));

  const file = fromRpcError(new ConnectError("file not found: /nope", Code.NotFound));
  assert.ok(file instanceof ModelFileNotFoundError);

  const symbol = fromRpcError(new ConnectError("symbol not found: Demo::Nope", Code.NotFound));
  assert.ok(symbol instanceof SymbolNotFoundError);
  assert.equal(symbol.symbolName, "Demo::Nope");

  const own = new SymbolNotFoundError("Wheel");
  assert.equal(fromRpcError(own), own);
});

test("a language that names no language is refused before the call", async () => {
  await using connection = await connect();
  await assert.rejects(
    () => connection.loads("package P {}", { language: "vhdl" }),
    (error: unknown) => {
      assert.ok(error instanceof RangeError);
      assert.match((error).message, /language must be "sysml", "kerml", "api-json" or "ttl", got "vhdl"/);
      return true;
    },
  );
  assert.throws(
    () => SourceDocument.inline("p", "package P {}", { language: "json" }),
    (error: unknown) => {
      assert.ok(error instanceof RangeError);
      assert.match((error).message, /language must be "sysml", "kerml", "api-json" or "ttl", got "json"/);
      return true;
    },
  );
});

// A missed qualified lookup walks the model twice — once to find, once to
// score near names — and no more: symbolById() alone walks nothing.
test("a qualified miss searches for near names exactly once", async () => {
  let getSymbolCalls = 0;
  const bare = (id: string, name: string) => ({
    id,
    name,
    kind: "PartUsage",
    metadata: {},
    childIds: [],
    attributes: [],
    specializations: [],
    withheldLibraryAttributes: 0,
    properties: [],
    allSupertypes: [],
    members: [],
    withheldLibraryMembers: 0,
    annotatingMetadataIds: [],
  });
  await using connection = await fakeConnection([], (method, input) => {
    if (method === "ParseFile") {
      return {
        modelHash: "fake",
        diagnostics: [],
        error: "",
        root: { ...bare("", ""), kind: "RootNamespace", childIds: ["Demo::a", "Demo::b"] },
      };
    }
    if (method === "GetSymbol") {
      getSymbolCalls += 1;
      const id = (input as { symbolId: string }).symbolId;
      return id === "Demo::a" || id === "Demo::b" ? { symbol: bare(id, id.split("::")[1] ?? id), excludedDocuments: [] } : {};
    }
    throw new Error(`the fake service answers nothing for ${method}`);
  });
  const model = await connection.loads("package Demo {}");
  await assert.rejects(() => model.symbol("Demo::Vehicel"), SymbolNotFoundError);
  // One miss through symbolById, then two walks of two children — the find
  // pass and the near-names pass — not a third walk inside symbolById.
  assert.equal(getSymbolCalls, 5);
});
