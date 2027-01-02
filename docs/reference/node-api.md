# The Node/TypeScript client API

This page covers what `@openmbee/opensysml` exports, how its two entry points differ, and
where its surface stops. To choose between the clients, see
[client libraries](clients.md); for a task-oriented walkthrough, see
the [Node client guide](../clients/node.md). The client's own
notes on packaging and its conformance run are in
[client/node/README.md](../../client/node/README.md).

```bash
npm install @openmbee/opensysml
```

The package is published on npm. From a checkout, build it with
`npm install && npm run build` in `client/node`.

## The two entry points

| import | reaches | private child service |
| --- | --- | --- |
| `@openmbee/opensysml` | Node, over Connect with protobuf bodies | yes, by default |
| `@openmbee/opensysml/browser` | a page, over `fetch` (`@connectrpc/connect-web`) | no — a browser spawns nothing |

Both re-export the isomorphic core; the browser entry point requires an
`address`, since there is nothing to fall back to.
Both also export `connectWasm()` for the combined WebAssembly module; see
[WebAssembly, without a service](../../client/node/README.md#webassembly-without-a-service).

## Opening a connection

```ts
import { connect, load, loads } from "@openmbee/opensysml";

await using connection = await connect();          // private child of this process
const model = await connection.loads("package Demo { part def Car; }");
```

`load(path)` and `loads(source)` are the one-shot forms: each opens a connection
of its own and closes it with the model. `connect()` is the longer-lived form, and
every model parsed over it shares one service and one parse cache. `Connection`
and `Model` both implement `Symbol.asyncDispose`, so `await using` closes them;
`close()` is the explicit form and is safe to call twice. Closing a connection cancels
the calls still under way on it, which fail with `ClosedConnectionError`.

`ConnectOptions` extends `TransportOptions`:

| option | effect |
| --- | --- |
| `address` | `host:port` or a URL of a service to use; without it, a private child is started |
| `encoding` | `"protobuf"` (default) or `"json"`; JSON costs ~6x the service's CPU on large answers |
| `protocol` | `"connect"` (default) or `"grpc"`; `{ protocol: "grpc", encoding: "json" }` is refused, not downgraded |
| `timeoutMs` | deadline applied to every call the connection makes |
| `headers` | extra headers sent with every call |
| `onResponse` | called with each response, for logging, metrics or a conformance runner |
| `version` | the version the service must report, else connecting fails with `StaleServiceError` |
| `requireCapabilities` | capabilities the service must advertise, else connecting fails |

`$OPENSYSML_SERVICE=host:port` is the environment form of `address`, and
`$OPENSYSML_GRPC_TOKEN` of `token`, the bearer token a service that other
machines reach requires (`Authorization: Bearer` on every call; a wrong or
missing one is a `ServiceError` with code `UNAUTHENTICATED`). A private child
needs no token and is started without `$OPENSYSML_GRPC_TOKEN` in its environment.
The browser entry takes `token` too, and reads no environment. A connection
to a service this client did not start is only disconnected from on `close()`,
never stopped.

## Reading a model

```ts
const model = await connection.load("model.sysml");
model.hash;                                  // what the service holds it under
model.diagnostics;                           // in the order the service reported them
await model.refreshDiagnostics({ enableLint: ["rounded-real-literal"] }); // under a lint selection
model.hasErrors;                             // any error-severity diagnostic

const car = await model.symbol("Demo::Car"); // short name, FQN or id
await car.children();                        // its owned members, one call each
car.members;                                 // every member, own and inherited (MemberFacts)
car.inheritedMembers();                      // inheritedFrom names the declaring type
car.withheldLibraryMembers;                  // standard-library members counted, not listed, until
await car.withLibraryMembers();              // ... the symbol is fetched again with them
await model.symbolByName("Demo::Car", { includeLibraryMembers: true }); // a qualified name, never an id
await model.symbolByElementId(car.childIds[0]);                     // a reported id, never a name
const derived = await model.symbolByName("Demo::Car", { properties: ["owner"], allSupertypes: true });
derived.property("owner")?.elements;         // ElementProperty, as elementProperties answers it
derived.allSupertypes;                       // every direct and indirect supertype (TypeRef)
await model.elementProperties({ name: "Demo::Car" }, "inheritedFeature"); // metamodel properties by spec name
await model.elementProperties({ id: car.id });                            // ... of the element an id names
await model.invokeOperation("Demo::Car", "specializes", { supertype: "Demo::Vehicle" }); // a metamodel operation by spec name
for await (const symbol of model.walk()) {}  // breadth-first from the root

const value = await model.eval("2 + 2");                       // SysMLValue
const mass = await model.eval("mass", { subject: "Demo::sedan" });
const tree = await model.instantiate("Demo::Car");
tree.get("wheels");                          // a FeatureValue of the root object
const wheel = tree.byId(id);                 // any object the instantiation produced
wheel.reachedBy;                             // InstanceReach: owner id, feature, index, path; undefined for the root
wheel.ownerId; wheel.path;                   // 1n, "wheels[2]"
tree.owner(wheel);                           // the holding object
await model.instancePaths(wheel.id);         // InstancePaths: every root-relative path, aliases included
await model.getInstance(wheel.id);           // GetInstance: the held object and its graph
await model.instancePaths("Demo::Car.wheels[2]"); // by path, or by id
```

`memberSymbols()` fetches every member in `members` as a symbol, and `children()` the owned
ones. Each is read as a feature of the symbol that lists it, so its `metadata.direction` is the
direction relative to that symbol: `cmd`, declared `out` in `port def CmdPort`, reads `in` among
the members of `port pIn : ~CmdPort`. `model.symbolByName(name, { memberOf: typeId })` asks the same
of one symbol. Both need the `symbol_member_direction` capability: a listing from an older
service states the declared direction, and `memberOf` is refused before asking.

Members need the `symbol_members` capability (a symbol from an older service enumerates none,
and `includeLibraryMembers` is refused before asking), a lookup's `properties` and `allSupertypes`
need `symbol_derived_reads` (and `includeImplied: true` beside `properties` needs
`element_properties_implied`), `invokeOperation` needs `element_operations`, `elementProperties` needs
`element_properties` (and `element_properties_implied` for `includeImplied: true` beside
`{ name }`, `{ id }` or `{ element }`, which reads the implied relationships as elements) and
`instancePaths` needs `instance_paths`. `getInstance` takes a bigint ID or a string path
and needs `instance_fetch`; each refusal is a
`MissingCapabilityError` naming the capability.

`annotatingMetadataIds` names the metadata usages annotating a symbol: its own `#M` prefixes and
body `@M` usages, then the ones naming it in an `about` clause elsewhere, which `childIds` and
`members` leave out. `annotatingMetadata()` fetches them as symbols, each with its `type` and
`attributes`, and needs the `symbol_annotating_metadata` capability.

`connection.model(hash)` adopts a model the service already holds, which lets a
hash pass between processes; an adopted model has no root symbol, so symbols are
looked up by qualified name, and the service answers `NOT_FOUND` once it has
evicted the model. `symbol()` searches breadth-first when given a short name and
raises `SymbolNotFoundError` naming near misses for any name the model has not
got; `symbolByName()` is the single call for a qualified name the service
resolves, and `symbolByElementId()` for an id it reported, each reporting a miss
with no suggestions. A name and an id can be spelled alike (a package declared
`Col__V__c_pend0`, the id generated for an unnamed connector end; a member
`'@3'` beside the unnamed member `Owner::@3`), which is why there are two calls.
`symbolById()` and `elementProperties("…")` are the legacy forms taking one
string for either kind, where a declaration shadows the element an id of its
spelling was reported for; a service without `symbol_lookup_kind` is asked in
that form whichever call is made.

`ParseOptions` are `language` (`"sysml"` or `"kerml"` notation, or a graph of the model as
`"api-json"` or `"ttl"`, for inline content; a graph and a `.ttl` or `.turtle` path need
`parse_graph_formats`) and `strictConformance`; both are capability-gated, and the client checks before it
calls. The `strict` alias of `strictConformance` was removed in 0.12.0. To raise
on parse errors, call `model.raiseForErrors()` on the returned model.

## Values are discriminated unions

Every `oneof` the service answers with arrives as a union to switch on, rather
than a message with optional fields:

```ts
switch (value.kind) {
  case "int":      value.value;                  // bigint, never lossy, beyond int64 too
  case "real":     value.value;                  // number
  case "rational": value.numerator; value.denominator;  // bigint terms: exact; answered only when no double holds it, sent as rationalValue always
  case "complex":  value.value.real; value.value.imaginary;  // one value, not two floats
  case "boolean":
  case "string":   value.value;
  case "quantity": value.magnitude; value.unit;
  case "measurementRef": value.unit; value.unitTerm; value.unitId;  // a bare unit and its reduction
  case "array":    value.dimensions; value.elements;   // row-major SysMLValue[]
  case "vector":   value.components;             // Magnitude[]: int | real, kept apart
  case "vectorQuantity": value.components;       // QuantityValue[], one unit each
  case "set":      value.elements;               // SysMLValue[], each once, unordered
  case "tensorQuantity": value.dimensions; value.components;  // any rank, row-major QuantityValue[]
  case "function": value.calcId; value.selfId;  // a calc held as a value; selfId when read off an object
  case "metaobject": value.elementId; value.metaclassId;  // x meta KerML::Feature: the element reflected on
  case "enum":     value.value.name; value.value.value;  // literal/enumeration ids, and a `high = 3` literal's scalar
  case "instance": value.id;                     // an object in the same tree
  case "sequence": value.elements;               // SysMLValue[]
  case "undetermined": value.reason; value.countLower; value.countUpper;  // left open by the model
  case "infinity": break;                        // the unbounded `*`
  case "coordinateFrame": value.axes; value.transformation?.pose;   // answer only
  case "coordinateTransformation": value.source; value.target; value.shape; value.pose;
  case "null":     value.reason;                 // evaluated, no value
  case "unset":    break;                        // declared, never given one
  case "absent":   break;                        // the service sent no value at all
}
```

`unset`, `undetermined` and `absent` are distinct on purpose: the first is a feature the
model leaves without a value, the second an answer the model leaves open (read, never sent),
the third a field the answer did not carry. `SysMLVerdict`
(`holds` / `fails` / `undecided`) and `FeatureValue` (`single` / `many` / `error`)
are unions of the same shape; every verdict arm carries a `standing` (`engine`, `strength`,
`bounds`, plus `reported` and `reached` — the bounds the engine stopped at),
empty from a service without the `engines` capability, and the `notes` a solver's answer
rests on (`VerdictNote`: `kind` `assumed_one` or `uncovered`, `subject`, `text`), empty from
one without `verdict_notes`; `CalcResult`,
`AnalysisResult`, `Validation` and `SweepTable` read the same fields through
`engine`, `strength` and `bounds` getters. Integers are `bigint`,
because the service's `int64` does not fit a `number` and an exact comparison would
otherwise be a lie. `decodeValue`, `decodeVerdict`, `decodeStanding` and `formatValue` are
exported for a caller decoding a response it obtained itself.

## Errors

Everything derives from `OpenSysMLError`, so the family can be caught without
knowing its members.

| error | what happened |
| --- | --- |
| `ServiceError` | the service could not be reached, started, or answered nothing usable |
| `ServiceUnavailableError` | the service was unreachable, refused the stream, or died before answering; in a browser also a fetch that never answered (dead address, CORS refusal, mid-call loss), which arrives as `UNKNOWN` |
| `ServiceStartError` | a private child failed to start, or died while it was needed |
| `AuthenticationError` | the service refused the call's credentials: no bearer token, or not the one it expects (`UNAUTHENTICATED`) |
| `StaleServiceError` | the running service reports another version than `version` asked for |
| `ClosedConnectionError` | the connection was closed and cannot be used again, or was closed while the call was under way |
| `ParseError` | a file could not be read, or its content did not parse; carries `diagnostics` |
| `EvaluationError` | the call succeeded and the answer reports a model failure |
| `ExecutionError` | an execution the service ran failed; carries `diagnostics`; a failed traced `executeState` also carries its partial `trace` and `traceDropped` |
| `WrongKindError` | a verification or analysis named a symbol of another kind |
| `AnalysisRunError` | an analysis run failed before it could report |
| `ConversionError` | the service could not write the notation asked for |
| `MigrationError` | the service could not read the SysML v1 model, so nothing of it was migrated |
| `UnsupportedValueError` | the service sent a value this version of the client cannot decode |
| `QueryError` / `DocumentQueryError` | a `Query` or `runDocumentQuery` failed in-band |
| `EditError` | an edit was refused; subclasses (`NoEditsError`, `EditTargetError`, `InvalidEditError`, `IllegalMemberKindError`, `RenameReferencedError`, `OverlappingEditsError`, `EditResultError`, `OwnerNotFoundError`, `OwnerNotNamespaceError`, `MemberNameTakenError`, `DeleteReferencedError`, `OwnerInsideTargetError`, `MoveReferencedError`, `ReferencedElsewhereError`) catch one kind of refusal |
| `TypeMismatchError` / `InstanceTypeError` / `FeatureValueError` | a typed view read a feature of another kind, an instance of another type, or a slot that is an error |
| `SymbolNotFoundError` | the model declares no such symbol |
| `MissingCapabilityError` | the service does not advertise a capability the call needs |
| `DownloadError` | a release binary could not be downloaded or installed |
| `ChecksumMismatchError` | a download's digest contradicts the one expected of it |
| `UnpinnedReleaseError` / `UnsignedReleaseError` / `ManifestSignatureError` | nothing pins the release, nothing signs it, or a signature does not verify |

The `ParseError`/`EvaluationError` split against `ServiceError` is the one the
conformance suite draws: an expression that will not evaluate is a successful call
carrying an error, not a service problem.

## Capability negotiation

Clients negotiate on the capability names `GetServerInfo` reports, never on the
version string:

```ts
import { CAPABILITY_EVALUATE_SUBJECT } from "@openmbee/opensysml";

if (connection.info.has(CAPABILITY_EVALUATE_SUBJECT)) {
  await model.eval("mass", { subject: "Demo::sedan" });
}
```

The client checks the advertised list **before** making a gated call, so
`MissingCapabilityError` names the service, its version and how to get one that
has the capability, without a round trip. A service too old to answer
`GetServerInfo` at all is still usable: `connection.info.answered` is `false` and
its capability list is empty. Capabilities that only describe how a response is
populated omit the fields they name rather than refusing the call.

## The service binary

The binary comes from an optional per-platform npm package
(`@openmbee/opensysml-sysml-grpc-{linux-x64,linux-arm64,darwin-x64,darwin-arm64,win32-x64}`),
selected by npm from its `os`/`cpu` metadata, with no postinstall script.
Resolution order is `$OPENSYSML_BINARY`, that package,
`~/.opensysml/bin/sysml-grpc` (the cache the Python, Java and Rust clients share),
then `sysml-grpc` on `$PATH`. `resolveBinary()` downloads a release into that
cache when nothing above resolved, verifying it against the digests pinned in the
published `release-digests.json`, else against the release's sigstore-signed
`SHA256SUMS.txt`; a release neither pins nor signs is refused unless
`$OPENSYSML_ALLOW_UNPINNED_DOWNLOAD` accepts same-origin trust explicitly.
[client/node/README.md](../../client/node/README.md) documents the download and
its trust model in full.

A private child is started with `-port 0 -health-port 0 -report-address
-exit-with-parent`, and the client reads the address from its first stdout line,
so no port is chosen, probed or retried. One child serves every connection of a
**thread** — a `worker_threads` worker gets its own — and stops when the last
connection closes. It cannot be orphaned: the client holds the write end of the
child's stdin and never writes to it, so the kernel closes that pipe however this
process dies, `SIGKILL` included, and the child exits at end of file.

## In a browser

```ts
import { connect } from "@openmbee/opensysml/browser";

await using connection = await connect({ address: "https://sysml.example.com" });
```

Two limits to plan for: the service must allow the page's exact origin
(`-cors-allowed-origins https://app.example.com`, never `*`) and be served over
TLS for an HTTPS page to reach it; and `connect-go` does not implement the base64
`grpc-web-text` variant, which this `fetch`-based client does not need but a
`grpc-web` client requiring `-text` would.

## The rest of the surface

The Connect client uses `connection.rpc.getInstance` for `GetInstance`, which has no
dedicated wrapper. Other wrapped operations besides the model reads above include:

- **`connection.parseSources`** parses several documents as one model
  (`SourceDocument.file`/`inline` per document; `model.documents`, `model.roots`);
- **`connection.convert`** and Node's **`save(target, path, options?)`** write a
  model, file or conversion out in `sysml`, `kerml`, `turtle` or `api-json`; a
  SysML v1 model (`xmi`, `uml`, `mdzip`, by `fromFormat` or by extension) is
  refused with an `InvalidRequestError` naming `migrate`, since it is migrated,
  not converted; `idForm` (`"qualified"`, the default, or `"uuid"`) chooses how
  a graph spells its derived ids and `includeLibraryStubs` restores the
  pre-0.11.0 ownerless library stubs in API JSON, and `inheritedMembers` also
  writes there the derived lists that repeat each Namespace's and Type's
  inherited and imported members — `save` takes all three, with
  `toFormat` and `tolerateSyntaxErrors`, as its `SaveOptions` and hands them to
  `Model.convert` unchanged, so the same refusals and capability gates apply;
- **`connection.migrate`** migrates a SysML v1 model from a `path` or inline
  `content` bytes to `sysml` or `ttl`, with `fromFormat`, `report`, `results`,
  `layoutPath`/`layoutContent`, `imageBaseUrl`, `strict` and `projectId` as the command's
  companion flags; the `Migration` carries the content, a `MigrationReport`
  (`summary`, `mapped`/`approximated`/`unmapped`/`skipped`, `entries` and `text`
  when asked, `byVerdict(verdict)`), `results` and the image `files`, which
  `save(migration, path)` writes beside the notation; a v2 `fromFormat` is refused
  with a pointer at `convert`;
- **`model.query`** (OSLC or structured, with `scope`, `select`, `where` — all seven
  `PrimitiveConstraint` operators — and `orderBy`), **`model.runDocumentQuery`** with
  `ElementRef`/`ObjectRef` bindings, **`model.renderDocument`** to Markdown or
  HTML, and **`model.renderView`** for typed view data with minimal or full ports
  and the optional notation elements to `show` (its `shown` lists those drawn);
- **`model.importDiagram(drawio, { view, inline, dryRun, acceptDocuments, structure })`** to
  import an edited draw.io file of one of the model's views, as
  `sysml -import-diagram` does: the `DiagramImportResult` holds the `edits` (each
  a `DiagramEdit`), the `unmatched`, `unknown` and `deleted` cells left alone, the
  `notices`, the edited `content` or `documents`, and the `modelHash` of the
  imported model, empty on a dry run, which imports none. `structure` lets the file
  author the model as `sysml -import-structure` does, its `add`, `connect` and
  `delete` edits leading `edits`, and requires the `import_diagram_structure` capability;
- **`model.executeAction`/`executeState`** for runs and
  **`exploreAction`/`exploreState`/`exploreAnalysis`** for explorations of every
  schedule — the two families refuse each other's `schedule`, as the wire does.
  `model.executeState(symbolId, { trace: true })` requests typed `DocumentEvent`
  records in `trace` and reports discarded records in `traceDropped`; it requires
  `state_trace` and cannot be combined with an explore schedule;
  `model.executeAction(symbolId, {}, { trace: true, events: ["Go"], performer })` does the
  same for an action under `action_trace` — token steps, waits, accepts, decisions and
  assignments (`feature`, `value`) — posting each event once every token waits; both calls take
  the run options of the `sysml` command — `advance` (simulated seconds, reported
  back in `finalTime`), `seed`, `draws` (`"random"`, `"min"`, `"max"` or
  `"average"`) and `clockStep` — and `runAnalysis` takes `toolDryRun` to preview
  the first external tool call instead of making it;
- **`unitSystem`** (`"si"` or `"us-customary"`) on `evaluate`, `calc`, `executeAction`,
  `exploreAction`, `runAnalysis` and `exploreAnalysis` reports every computed quantity in
  that system; it is off by default, changes no value or verdict, and is refused before
  the call by a service without the `unit_system` capability;
- **`model.verifyConstraint`/`verifyRequirement`/`verifySatisfaction`/`satisfied`,
  `validateInstance`, `calc`, `runAnalysis`, `runSweep`** (ranges as
  `parameter → [from, to]` or `[from, to, step]`), all taking `engine`,
  `subject`, `question`, arguments or `namedArguments` as the call allows, and
  **`connection.listEngines`** names what the service answers with;
- **`model.edit()`** builds an `Editor`/`Body` batch of source-preserving edits,
  applied atomically by `apply()`, with per-operation capability gating and the
  typed `EditError` family for refusals; `connection.applyEdits(modelHash, ops)`
  is the wire form, taking `EditOperation` messages. A model of several
  documents is edited in one batch — the result's `documents` lists every
  document the batch rewrote by parse name and `applied[].document` names where
  each change landed — and `acceptDocuments`/`document` options on
  `applyEdits` map the request fields directly;
- **`opensysml-generate`** (the `bin` of the package) writes a module of typed
  views over a model's definitions, stamped with a hash of the source; a class
  `extends` its first base and re-declares the other bases' features as
  getters, `fromInstance` accepts subtypes, and `--check` fails on drift.

`connection.rpc` remains the escape hatch — the generated Connect client — and
`SysMLService` is exported for a caller building its own.

### Compact API JSON and the check's diagnostics

`connection.convert` writes notation to the compact API JSON document
(`api-json-compact/1`, see [the compact form](api-json-compact.md)) with
`compact: true`; `omitDerived: true` leaves out every derived property of the
metamodel and `keepDerived` names the ones still written. `includeCheckDiagnostics:
true` reports the semantic check's diagnostics in `Conversion.diagnostics` beside the
output, each with its own `severity`, so a conversion of a model with errors is told
apart from one of a clean model:

```ts
const result = await connection.convert("api-json", { content: source }, {
  compact: true,
  omitDerived: true,
  keepDerived: ["qualifiedName"],
  includeCheckDiagnostics: true,
});
const errors = result.diagnostics.filter((d) => d.severity === "error");
```

The compact options need the `convert_compact` capability and the check's diagnostics
`convert_check_diagnostics`; a service without them throws `MissingCapabilityError`
before anything is sent. The service refuses, as `InvalidRequestError`, `omitDerived` or
`keepDerived` without `compact`, `keepDerived` without `omitDerived` or naming a property
that is not derived, `compact` for other than notation to `api-json`, and
`includeCheckDiagnostics` for a graph source.

### Affected documents

`connection.parseSources(documents, { baseModelHash })` names a model of the same
documents the caller holds results of — typically the previous `parseSources` answer's
`hash` — and the new model's `affected` lists, in document order, the documents whose
analysis, diagnostics or conversion may differ from it, so results computed for the
others are kept. Every document is named when the service cannot compare the two, such
as for a set it has not seen before; a base the service no longer holds is not an error.
Needs the `parse_sources_affected` capability, refused as `MissingCapabilityError` before
the call.

### Transient parses

`connection.parseSources(documents, { keep: false })` answers the parse without keeping the
model in the service's cache, so a derived union read for its results neither evicts nor
promotes a model the caller holds. The answer is otherwise the one a kept parse gives. An
omitted `keep` keeps the model; stating either value needs the `parse_sources_keep` capability,
refused as `MissingCapabilityError` before the call when absent.

## Conformance

`npm run conformance -- --allow-skips --report report.json` runs the
language-neutral suite through the public API, and emits the report shape
`tools/cmd/conformance` emits. 166 scenarios per protocol over `grpc`, `connect` and
`connect-json`: 163 pass and 3 are skipped, being the requests the public API
refuses eagerly (a `ParseFile` naming no source, a `ParseSources` naming no
document or two alike); a refusal the client makes in the service's own words and
status (a v1 model offered to `convert`, a v2 one to `migrate`) runs as that status.
`--mutate <name>` corrupts a response on its way through the client and each
mutation must make a scenario fail, which is what keeps the run from being
vacuous.
