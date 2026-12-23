# opensysml (Java)

Java client for OpenSysML: parse, inspect and evaluate SysML v2 models over the
`sysml-grpc` service, from inside a JVM host application it does not own — an
Eclipse-based tool, a Cameo plugin, a web service.

For a task-oriented walkthrough, see the
[Java client guide](https://runtime.opensysml.org/clients/java/).

```xml
<dependency>
  <groupId>org.openmbee</groupId>
  <artifactId>opensysml</artifactId>
  <version>0.14.1</version>
</dependency>
```

The client version follows the core release (`0.14.1`), and the artifact is on Maven Central from
0.10.1. To run against unreleased changes, build and install it into the local repository from a checkout:

```bash
make build-grpc                             # bin/sysml-grpc, which the tests start
mvn -f client/java/pom.xml install          # sources and javadoc jars included
```

```java
try (Connection connection = Connection.open()) {      // starts a private sysml-grpc
  Model model = connection.load(Path.of("model.sysml"));

  Value sum = model.eval("1 + 2 * 3");                 // Value.IntegerValue[value=7]
  Value mass = model.evalWithSubject("mass", "Demo::sedan");

  Symbol vehicle = model.symbol("Demo::Vehicle");      // findSymbol returns Optional
  vehicle.members();                                   // every member, own and inherited, with its provenance
  model.symbol("Demo::Vehicle", SymbolOptions.defaults().withLibraryMembers(true));
  ElementProperties read = model.elementProperties("Demo::Vehicle", "inheritedFeature");
  Instantiation built = model.instantiate("Demo::Vehicle");
  Instance engine = built.reachable().get(1);
  engine.reachedBy();                                  // owner, feature, index and path from the root
  built.owner(engine);                                 // the holding object
  InstancePaths paths = model.instancePaths(engine);   // every root-relative path to it
  Instantiation fetched = model.getInstance(engine);   // read its graph without creating a root
  RenderedView view = model.renderView("#tree:Demo::Vehicle", new RenderViewOptions("dot"));

  ActionRun run = model.executeAction("Test::addFive");           // outputs, final time, diagnostics, performer
  Verification v = model.verifyConstraint("Demo::Vehicle::massLight");
  boolean holds = v.holds();                                        // false is an answer, not a failure
  Analysis study = model.runAnalysis("Trade::lightest");            // outputs, verdicts, case evaluations
  List<QueryElement> parts = model.query(
      Query.all().where(Condition.equalTo("@type", List.of("PartUsage"))));

  connection.capabilities().require(Capabilities.FEATURE_VALUES);

  EditResult edited = model.edit()                     // a fluent builder over Edit records
      .setValue("Demo::sc::unitMass", "1050.0[SI::kg]")
      .addPart("Demo::Vehicle", "engine", m -> m.withType("Engine"))
      .apply();
  edited.save(Path.of("model.sysml"));
  Symbol engine = model.lookup("engine");              // SymbolNotFoundException suggests near names
  model.requireNoErrors();                             // ModelException naming the parse errors
}
```

Every value the API answers with is immutable: `Value` is a sealed interface over
records (`IntegerValue`, `BigIntegerValue` for an Integer beyond `long`, `RealValue`, `ComplexValue`, `QuantityValue`, `ArrayValue`,
`VectorValue`, `VectorQuantityValue`, `SetValue`, `TensorQuantityValue`, `MeasurementRefValue`,
`FunctionValue`, `MetaobjectValue`, `EnumerationValue` (whose `EnumLiteral` carries the scalar a
`high = 3` literal was given as `value()`), `InstanceReference`, `Sequence`, `NullValue`,
`UnsetValue`, `UndeterminedValue`, `InfinityValue`, and the answer-only `CoordinateFrameValue`
and `CoordinateTransformationValue` over the `CoordinateFrame` and `CoordinateTransformation`
records), and `Symbol`,
`Diagnostic`, `Instance` and `Instantiation` are records with copied collections, as are
the answers of execution (`ActionRun`, `StateRun`, `Exploration` of `Outcome`s),
verification (`Verification`, `Satisfaction`, `Validation`, each over `Verdict`s and
`VerificationVerdict`s), calculation and analysis (`Calculation`, `Analysis` of
`CaseEvaluation`s, with the engine `Standing`), query (`Query`, `Condition`,
`QueryElement`), conversion (`Conversion`), editing (`Edit`, `EditResult`,
`AppliedEdit`, `EditedDocument`, `Referrer`; `Editor` and `Editor.Body` build a batch), sweeps (`Sweep` of `SweepRow`s),
documents (`DocumentValue`, `DocumentRow`, `DocumentQueryResult`,
`RenderedDocument` in a `DocumentForm`, Markdown or HTML) and `EngineInfo`. `SourceDocument` names a document a
`parseSources` call reads; `Edit` is sealed over `SetValue`, `Rename`,
`AddMember`, `AddConnection`, `AddSequence`, `Delete`, `Move` and the other authoring kinds.
Every service RPC has a public wrapper.
No generated protobuf message or builder appears in the public API. A `Diagnostic`
is `(severity, message, code, span)`; `code()` is the identifier to branch on
(`"syntax"`, a validation code such as `"unresolved"`, `"choice-point"`,
`"guard-unevaluable"`; `""` when the service assigned none), `message()` is for reading. A
service that populates `code` advertises `Capabilities.DIAGNOSTIC_CODES`; without it every
code is `""`.

## Exceptions: unchecked, and the distinction that matters

Everything the client throws is unchecked and descends from `OpenSysMLException`.
A host application handling a model is not helped by checked exceptions on every
call, and `AutoCloseable`'s `close()` here throws nothing.

| exception              | what happened                                                     |
| ---------------------- | ----------------------------------------------------------------- |
| `ServiceException`     | the call was refused, with a `StatusCode` (`NOT_FOUND`, …)         |
| `ModelNotFoundException` / `ModelFileNotFoundException` | a `NOT_FOUND` `ServiceException`: no model of that hash, or an unreadable file |
| `SymbolNotFoundException` | a `ModelException` from `Model.lookup` with the `name()` and near `suggestions()` |
| `StaleServiceException` | a `ServiceStartException`: the service reports another release than the one asked for |
| `ModelException`       | the call succeeded and the answer reports a model failure; `failureReason()` classifies it |
| `ConversionException`  | a `ModelException` from a conversion the service could not write; its `diagnostics()` say why when the source did not parse |
| `MigrationException`   | a `ModelException` from a SysML v1 model the service could not migrate at all; an element it has no v2 form for is reported, not thrown |
| `AnalysisException`    | a `ModelException` from `runAnalysis` whose `partial()` holds what the run computed before it stopped |
| `EditException`        | a `ModelException` from `applyEdits` whose `failure()` names the `EditFailure` kind and whose `referringElements()`/`referrers()` name what a refused delete or move is referenced from |
| `TransportException`   | HTTP or IO failure (`UNAVAILABLE`), an expired `requestTimeout` (`DEADLINE_EXCEEDED`), or an oversized response (`RESOURCE_EXHAUSTED`) |
| `CapabilityException`  | the service does not advertise a capability the call needs; `remedy()` says how to reach one that does |
| `ServiceStartException`| no binary, a digest mismatch, or a child that would not start      |
| `ChecksumMismatchException` | a binary's bytes are not the digest required of them ([the service binary](#the-service-binary)) |

The `ServiceException`/`ModelException` split is the one the conformance suite
draws too: an expression that will not evaluate is a successful call carrying an
error, not a service problem. A verdict that is false is neither: the model has
answered, and `verifyConstraint` returns it with `Verdict.decided()` true. Only a
verdict carrying an `error` — the condition could not be evaluated, the symbol is
of another kind, the subject is ambiguous — is undecided.

## Maven, and a JDK 17 baseline

Maven, because a consumer of this ecosystem expects a POM: Eclipse tooling, Cameo
plugin builds and `mvn dependency:tree` all read one, and a Gradle consumer reads
the published POM as well.

`maven.compiler.release` is **17**, not the 21 this repository's environment has.
17 is the lowest baseline a realistic host can offer: Eclipse 2023-03 and later
require 17, so does IntelliJ 2023.2+, and Spring Boot 3 requires it. The client
uses records, sealed interfaces, switch patterns and text blocks — all 17 — and
nothing from 21, so 21 would exclude hosts for no gain.

## Dependency footprint

| Direct dependency | What it is for |
| --- | --- |
| `protobuf-java` | Required for the generated messages |
| `sigstore-java` | Required by the artifact for release verification; brings in `grpc-stub` and `grpc-netty-shaded` at runtime |
| `protobuf-java-util` | Declared optional by the client; used for `Encoding.JSON` and the in-process engine |
| `gson` | Declared optional by the client; used for JSON and publishing to or reading from a SysML v2 API server |
| Chicory `wasi` and `compiler` | Declared optional by the client; host the in-process engine |

The verifier's transitive dependencies can supply the JSON libraries even
when the host does not declare them directly.

Calls to the SysML service use the JDK's `java.net.http.HttpClient` and the
Connect protocol: unary `POST /sysml.SysMLService/<Method>` with an
`application/proto` body by default and `Connect-Protocol-Version: 1`.
The transitively installed gRPC and Netty libraries are for release verification,
not for the SysML service transport.

## Protobuf bodies by default

`Encoding.PROTOBUF` is the default. `docs/internals/design/transport-evaluation.md`
measured a 468 KB `Query` answer at ~6.5 ms with protobuf against ~42 ms with
JSON — that is JSON parsing cost, not bytes on the wire. `Encoding.JSON` exists
so an answer can be compared against `curl`, and it needs the optional
`protobuf-java-util`; the conformance suite runs over both.

## In-process WebAssembly engine

Add the optional Maven dependencies `com.dylibso.chicory:wasi:1.6.1`,
`com.dylibso.chicory:compiler:1.6.1`, and `com.google.protobuf:protobuf-java-util`
(the same version used by the client).
Then build the module with `make build-wasm-wasip1 WASM_COMMANDS=sysml-wasm`.
The module is not bundled with the Java artifact.

```java
var options = ConnectionOptions.builder()
    .inProcess(Path.of("bin/wasm/wasip1/sysml-wasm.wasm"))
    .build();
try (var connection = Connection.open(options)) {
    var model = connection.parse("package Demo { part def Vehicle; }");
}
```

Use `inProcess()` to read the module path from `OPENSYSML_WASM_WASIP1`.
This uses WASI preview 1 and JSON-RPC over Java streams, without opening a
port or starting a child process. Service address, token, and download
environment variables do not apply. An injected HTTP client and the cleartext
token override are service-only options. The available methods depend on the
module's reported capabilities.
The current WASI engine supports execution seeds, draw policies, and clock steps
for actions and states, as well as per-request lint selection for diagnostics.
Released modules through `v0.14.1` silently ignore these options, so Java refuses
explicit use with `UNIMPLEMENTED` when the module reports one of those releases.
As in Rust, the check compares `major.minor[.patch]` (a missing patch is zero),
ignoring an optional `v` or `V` prefix and prerelease or build metadata. It allows
newer releases, `dev`, unrecognized versions, and `git describe` builds with a
positive commit count after their tag (`-<N>-g<hex>[-dirty]`), even after older tags.
A post-tag build from before option support (for example, `v0.14.0-239-g<hex>`) is allowed and silently ignores these options.

Use a trusted module. The engine does not inherit the host environment or
filesystem. For file-based operations, explicitly expose a directory with
`wasmDirectory(Path)` and use paths relative to it as seen by the module.
Startup compiles the module to JVM bytecode and may take several minutes; the default
`startupTimeout` is five minutes in this mode. `requestTimeout` bounds each
subsequent RPC, including time in the queue. `maxResponseBytes(n)` bounds each reply
including its JSON-RPC envelope and cannot raise the protocol's 128 MiB frame limit.
`maxQueuedWasmCalls(n)` limits the number of waiting calls (16 by default, excluding
the active call). When the queue is full, new calls fail with `RESOURCE_EXHAUSTED`.
A timeout or interruption removes a still-queued call without closing the engine.
If the worker has already taken the call, the transport closes; open a new connection
to make further calls. This does not roll back work the module already performed.

Set `OPENSYSML_WASM_WASIP1` to the absolute path of the built module when
running Maven tests to include the real engine and its conformance run.

## Connect transport options

Responses are limited to 128 MiB per call. Set `maxResponseBytes(n)` on the
connection builder to change the limit; nonpositive values select the default.
An oversized response is rejected while reading it, for either body encoding.
Use `httpClient(client)` to supply a caller-owned `java.net.http.HttpClient`
for custom TLS, proxy, or connection settings. The connection keeps its
per-request timeout and does not shut down the supplied client or its executor.
With the bearer-token guard enabled, the supplied client must use
`HttpClient.Redirect.NEVER` (the default) so redirects cannot bypass the guard.
For loopback HTTP with a bearer token, the built-in client connects directly;
a supplied client must explicitly use `HttpClient.Builder.NO_PROXY`.
A supplied client cannot use an `Authenticator` with a bearer token because
Java 17 does not send the explicit `Authorization` header in that configuration.

## Service ownership

A connection uses a service of its own and never stops one it did not start.

- `Connection.open()` starts a **private child**: `sysml-grpc -port 0
  -health-port 0 -report-address -exit-with-parent`. The kernel assigns the port
  and the child prints the address it was given on its first stdout line, so no
  port is chosen, probed or retried.
- **One child per classloader.** The registry holding it is static, so the copy
  of the client an Eclipse plugin loaded, the copy a web application loaded and a
  copy shaded inside a third library each own one child, while every connection
  made through one copy shares a child — and therefore its parse cache, which is
  what makes a second connection and a repeat parse cheap. Per-instance would
  spawn a service per connection and reparse every model; a JVM-wide singleton
  would put one tenant's models in another tenant's cache and would outlive an
  undeployed application.
- A host that must not share a cache across tenants passes
  `ConnectionOptions.builder().isolatedService(true)`, which starts a child for
  that connection alone and stops it when that connection closes.
- A private child stops when the **last** connection holding it closes.
  `Connection.close()` is idempotent, and `Connection.stopSharedServices()` stops
  what this classloader still owns — call it from a plugin's `stop()` or a
  `ServletContextListener`, since unloading a classloader does not by itself stop
  a child (below).
- Reaching a service the client did not start is explicit: `service(host, port)`,
  `service(URI.create("https://sysml.example.com"))`, or `$OPENSYSML_SERVICE`
  (host:port or an HTTP(S) origin). Use `autoStart(false)` to require one. HTTPS
  uses the JVM's normal trust store and hostname verification. A service
  other machines reach requires a bearer token: `token(...)` (or
  `$OPENSYSML_GRPC_TOKEN`) puts `Authorization: Bearer` on every call; a wrong or
  missing one is a `ServiceException` with status `UNAUTHENTICATED`. With a token
  configured, opening a non-loopback HTTP endpoint fails with `INVALID_ARGUMENT`.
  Use HTTPS, or opt in with `allowInsecureTokenTransport(true)` only if a proxy
  or tunnel encrypts the connection. Closing such a connection leaves it running,
  always. A private child needs no token
  and is started without `$OPENSYSML_GRPC_TOKEN` in its environment.

### No orphans

The client holds the write end of the child's **stdin pipe** and never writes to
it; the child exits at end of file. Nothing else holds that write end, so the
kernel closes it when the owning JVM goes away — which is what survives
`SIGKILL`, `Runtime.halt`, an `OutOfMemoryError` during shutdown and a JVM crash.
`ProcessHandle.onExit()` and shutdown hooks do not. On an orderly close the
client closes stdin itself and then destroys the process it started, so exit is
prompt rather than eventual, and it only ever signals the `Process` object of a
child it started — never a pid read from disk.

`OrphanSafetyTest` proves it: a child JVM opens a connection, prints the service
pid, and is killed with `kill -9`; the test then waits for that pid to be gone.

Per platform:

- **Linux**, **macOS**: as above. The JVM does not leak the write end into other
  children, since `ProcessBuilder` does not pass a parent's pipe endpoints on.
- **Windows**: the same anonymous pipe is closed by the OS when the owning
  process exits however it exits, so the guarantee is unchanged; `taskkill /F` is
  the `kill -9` of the test. The `-exit-with-parent` flag adds a job-object tie
  on the service side.
- **A classloader that is unloaded**: the child is not tied to the classloader,
  so a host that undeploys an application without closing its connections would
  leave a service running until its JVM exits. `ClassLoaderTest` loads three
  isolated copies of the client, checks each owns a different child, checks that
  closing the connections leaves none, and checks the copies are collectable.
  Nothing the client starts is a non-daemon thread, so an unloaded copy holds no
  thread either: the HTTP executor and the child's output pumps are daemon threads
  (`opensysml-http-*`, `opensysml-service-*`). Collection is not instant, though —
  on 17 the JDK's own `HttpClient-N-SelectorManager` thread outlives a closed
  client until the client is collected, and pins the loader meanwhile.

## Thread safety

`Connection` and `Model` are safe for concurrent use by many threads: a
connection holds one `HttpClient`, the shared-service registry is guarded by a
single lock, and `close()` is a compare-and-set. `LifecycleTest` opens
connections from eight threads at once and asserts one child was started and the
reference count reaches zero. Value types are immutable and therefore shareable.

## The service binary

The client resolves an installed binary, in order:

1. `ConnectionOptions.binaryPath(...)`;
2. `$OPENSYSML_GRPC_BINARY`;
3. `~/.opensysml/bin/sysml-grpc` (`.exe` on Windows) — the cache it shares with the
   Python client;
4. `PATH`.

`expectedBinarySha256("<hex>")` verifies the file's digest before it is executed
and refuses it otherwise, whichever binary is resolved and whether it was
downloaded or installed. An external service needs no binary at all.

### Downloading a release

Ask for a release and the client downloads it into that shared cache:

```java
ConnectionOptions.builder().downloadVersion("v0.3.0").build();   // or "latest"
```

The version is the caller's, else `$OPENSYSML_GRPC_VERSION`, else the release
this client was built against. `latest` is resolved through the GitHub releases
API. An executable cache without release metadata is treated as a hand-installed
binary and kept. The repository is
`Open-MBEE/OpenSysML`, overridable with `ConnectionOptions.githubRepo(...)` or
`$OPENSYSML_GITHUB_REPO`. Every request times out after 15 seconds, and a
response body that stops arriving for that long is abandoned too, so a release
of any size may be downloaded but a hung origin never hangs a connection.

The release asset for the running platform (`sysml-grpc-linux-amd64`,
`-linux-arm64`, `-darwin-amd64`, `-darwin-arm64`, `-windows-amd64.exe`; any
other pair fails naming itself) is downloaded to a temporary file, verified, and
only then moved over the cached path, `chmod 0700` where the filesystem keeps
POSIX modes. A download that fails or does not verify leaves the cached binary
untouched and removes the temporary file. A response is read to a bound — 512
MiB for a binary, 8 MiB for a checksum, manifest, bundle or release listing —
so an origin cannot answer a download with an endless body. Deciding whether the
cache is the release asked for and replacing it when it is not is done holding
`~/.opensysml/bin/sysml-grpc.lock`, so concurrent connections — in this JVM, in
another, or in the Python or Rust clients, which take the same lock over the same
span — do not install over each other.

What a service is started from is not the shared path but a hard link to it
named for its digest, `~/.opensysml/bin/sysml-grpc-<first 16 hex>`, made while
the lock is held. A release installed over the cache afterwards is therefore not
the one a connection already resolved runs; a filesystem without hard links gets
a copy, and one that gives neither falls back to the shared path with a warning.

The cache is read and written exactly as the Python client does, so the two
share one binary: `~/.opensysml/bin/sysml-grpc.json` beside it records
`{"version": ..., "sha256": ..., "repo": ...}`. A cached binary of another
release, or one from another repository, is replaced with a warning rather than
silently used, and its digest is re-checked so a binary swapped in by hand is
not read as the release it displaced. A release that cannot be reached, or that
nothing vouches for, is no reason to lose a working binary: the installed one is
kept with a warning that it may be older than the release asked for. A download
that contradicts a pin or a signature is never answered from the cache — it
fails.

### What a download is verified against

In order, and each step is a refusal rather than a fallback:

1. **A pinned digest.** `release-digests.json` — this jar's synced copy of
   `client/release-digests.json`, loaded from the classpath — pins a SHA-256
   per (repository, release, asset). The release job stamps the release it
   publishes into the jar's copy before packaging it, so a published jar pins
   its own release. Where a pin exists it is what the bytes must hash to, and a
   served `.sha256` that disagrees with it is a release republished with
   another binary: the download is refused.
2. **The signed checksum manifest.** For a release nothing is pinned for, the
   client downloads `SHA256SUMS.txt` and its sigstore bundle
   `SHA256SUMS.txt.bundle` and verifies the bundle with
   `dev.sigstore:sigstore-java` against the manifest's digest, requiring the
   release pipeline's identity — CircleCI OIDC issuer
   `https://oidc.circleci.com/org/1169df8b-0b59-400f-82d2-c9d8e98bdb62` and a
   pipeline definition of project
   `https://circleci.com/api/v2/projects/eeb0dddd-237f-4f02-9e51-8e24caef589d`.
   The asset's digest then comes from that verified manifest. A bundle that does
   not verify, another signer, an expired certificate or a manifest changed
   after signing is refused — never a quiet fall back to the served checksum.
3. **Nothing.** With no pin and no signature, the download is refused, naming
   the version, because the only checksum left is the one served beside the
   binary, which a compromised release would serve too.

The last step is the one opt-out: `$OPENSYSML_ALLOW_UNPINNED_DOWNLOAD=1`, or set
to a comma-separated list naming `owner/repo`, accepts that served `.sha256`
with a warning. That is **same-origin trust** — it detects a corrupted transfer,
and nothing at all about a compromised release origin.

Excluding the `dev.sigstore:sigstore-java` dependency does not weaken any of
this: without it nothing verifies, which is refused exactly as an unsigned
release is, so only pinned releases install.

### Limitations

- A release other than the jar's own, published after its
  `release-digests.json` was synced, is installed on its signature, so a jar
  built with `sigstore-java` excluded needs a client whose table pins that
  release.
- `latest` is one unauthenticated call to `api.github.com`, so a rate-limited
  host should name the version instead.
- The cache is one path per user, so two applications asking for different
  releases replace one another's cached binary — each still runs the release it
  asked for, from the digest-named link, but the next start re-downloads. Name
  the binary with `ConnectionOptions.binaryPath()` where that matters.
- The digest-named links are never collected: a cache that has held many
  releases keeps a link per release until `~/.opensysml/bin` is cleared.

## Capability negotiation

`Connection.open` calls `GetServerInfo` once and keeps what it reported.
`connection.capabilities().require(Capabilities.EVALUATE_SUBJECT)` throws
`CapabilityException` when a capability is absent. Negotiation is on the
advertised **names**, never on the version string. The service does refuse a
request that needs a capability it lacks — `UNIMPLEMENTED`, naming the
capability, which arrives here as a `ServiceException` — but a capability that
only describes how a response is populated omits its fields instead, so a call
that relied on failure alone would silently read an answer computed without
them. That is why `Model.evalWithSubject` checks before it calls: a
`CapabilityException` names the missing capability and the service that lacks
it, before a round trip.
`ConnectionOptions.builder().requireCapabilities(...)` checks a list at open
instead, and a connection asked for a release (`downloadVersion` or
`$OPENSYSML_GRPC_VERSION`) refuses a service reporting another version with
`StaleServiceException`.

## What the client does not do

Deliberately out of scope, rather than half-implemented: **generated
model-ergonomics types** — no code generation from a model into Java classes
(the Python client's `opensysml.generate` writes Python modules; a Java host
reads the same answers through `Symbol` and `Value`), and **no FMI runner** (the
Python `opensysml.fmi_runner` is the process the service's `tool:fmi` engine starts
through `$OPENSYSML_FMI_RUNNER`, built on `fmpy`; it is a separate program, not a client call).

## Generated messages

`org.openmbee.opensysml.proto` is not committed: the Maven build generates it
from `api/proto/sysml.proto` into `target/generated-sources/protobuf`, with the
`protoc` release pinned to the `protobuf-java` version in `client/java/pom.xml`
(`protobuf-maven-plugin`, which needs Maven 3.9.6 or later, fetches the binary
for the build's platform from Maven Central). The schema declares no Java file options, so the build appends
`java_package` and `java_multiple_files` to a copy of it under `target/`, the
same two options `api/proto/buf.gen.yaml` sets for the committed Go stubs.
Only the message classes are generated; the client's Connect transport does not
use generated gRPC service stubs.

## Conformance

The runner in `opensysml-conformance` reads `conformance/scenarios/*.json` and
`conformance/fixtures/`, makes each call **through the public API** and compares
what the client read out of the answer, by the rules in `conformance/README.md`.
It writes the report shape `tools/cmd/conformance` writes:

```bash
make build
mvn -f client/java/pom.xml install -DskipTests
mvn -f client/java/pom.xml -pl opensysml-conformance -q \
  dependency:build-classpath -Dmdep.outputFile=/tmp/cp.txt
java -cp "client/java/opensysml-conformance/target/classes:$(cat /tmp/cp.txt)" \
  org.openmbee.opensysml.conformance.Main -binary bin/sysml-grpc -allow-skips \
  -protocols connect,connect-json -report bin/conformance-report-java.json
```

`-run <regexp>` selects scenarios by id, `-service host:port` runs against a
service the runner did not start, `-mutate` is below, and without `-allow-skips`
a skipped scenario is an exit code, so a shrinking API surface cannot go
unnoticed.

Or as a test, which is what CI runs: `mvn -f client/java/pom.xml test`.

Per protocol, of 206 scenarios:

| protocol       | ran | passed | failed | skipped |
| -------------- | --: | -----: | -----: | ------: |
| `connect`      | 201 |    201 |      0 |       5 |
| `connect-json` | 201 |    201 |      0 |       5 |

**5 skipped**: only the requests the public API cannot express —
`parse/naming_no_source_is_invalid` (the API always names a
source), a `Query` carrying both a structured and an OSLC query and one whose
comparison has no operator (`Query` and `Condition` are values that cannot be built
that way), and two `EvaluateCalc` arguments malformed on the wire, which the
client's own `Value` reader refuses before any request could carry them. A model
of several documents is parsed by `Connection.parseSources`, which names each
document as the fixture file named it, so the `ApplyEdits` scenarios over several
documents run rather than skip. The suite
test asserts that no scenario of a covered RPC is skipped as uncovered, so a
shrinking surface cannot pass quietly. gRPC is not run at all: this client does not speak it.

The runner is not vacuous. `-mutate` corrupts every answer before it is compared,
and `SuiteTest.aCorruptedAnswerIsCaught` asserts each corruption is caught:

| `-mutate`         | what it does to every answer     | scenarios that fail |
| ----------------- | -------------------------------- | ------------------: |
| `perturb-reals`   | moves each real by a millionth   |                  24 |
| `truncate-lists`  | drops the last repeated element  |                  50 |
| `rewrite-strings` | replaces each string            |                  70 |

`Edit.AddMember` exposes `withAbstract`, `withRedefines`, `withDefault` and
`Edit.addMetadataPrefix(target, metadataType)` adds a prefix to an existing declaration and
requires `metadata_prefix_authoring` alongside `authoring`.
`withDirection` and `withMetadataPrefixes`; `Edit.AddSatisfy`,
`Edit.AddRequirementConstraint`, `Edit.AddTransition`, `Edit.AddVerify` and
`Edit.AddMetadata` expose requirement, state-transition, verification and
metadata authoring. `Edit.AddTransition.entry` constructs an entry transition.
`AddMetadata` supports ordered feature values, `about` references and `@`
shorthand. The client checks `member_modifiers`, `satisfy_authoring`,
`requirement_constraint_authoring`, `transition_authoring`,
`verification_objective_authoring` or `metadata_authoring` before sending
those additions.
`Edit.AddSequence` authors action-body sequencing. Its `.first`, `.then` and
`.thenMember` methods write `first`/`then` members. The client checks
`sequence_authoring` and `implicit_parameters` as applicable. `Edit.AddSequence`
also exposes `withCondition`, `withValue`,
`withTarget`, `withVia`, `withUntil`, `withBody`, `withElseBody`,
`withMultiplicity` and `withParameter` for recursive action-body items. An
empty else body means no else; an explicit empty `else { }` is not authorable.
These items and source-end multiplicities require
`action_body_statement_authoring`; generated `AddSequenceEdit` fields carry
recursive bodies without another edit-operation case. The forms follow
SysML.xtext:1607 ActionBodyParameter, 1442 AcceptNode, 1499 SendNode,
1535 AssignmentNode, 1596 IfNode, 1615 WhileLoopNode, 1624 ForLoopNode and
1641 TerminateNode; formal/2026-03-02.
An `Edit.AddMember` with an empty `kind` writes a directed usage with no kind
keyword (`in x : T;`) and requires `implicit_parameters`.
`Edit.AddMember.withBodyExpression` writes a body expression in `{ ... }`,
distinct from `withValue`, which writes a feature value with `= ...`; calc/case/
analysis/verification/use-case expressions are result expressions. Reference-form
`assert` and `assert not` members are anonymous, and post-edit analysis checks
that their feature reference denotes a constraint. Constraint-body and assertion
additions require `constraint_body_authoring`; exhibit and state subaction kinds
require `state_action_authoring`, alongside `authoring`.
`Edit.AddImport` authors import declarations. `Edit.AddMember.withDoc` and
`Edit.AddDocumentation.of(target, body)` (with `withName`, `withLocale` and `withReplace`)
write documentation on a new or existing declaration, after checking
`documentation_authoring`. `Edit.AddComment.of(owner, body)` (with `withName`, `withAbout` and
`withLocale`) writes a `comment`, and `new Edit.AddNote(target, text)` a `// text` line note above
a declaration, after checking `comment_authoring`.
`Edit.addMetadataPrefix(target, metadataType)` adds a prefix to an existing declaration and
requires `metadata_prefix_authoring` alongside `authoring`.

## Running the tests

```bash
make build-grpc                              # bin/sysml-grpc, required: the build fails without it
mvn -f client/java/pom.xml test             # client and conformance tests
mvn -f client/java/pom.xml test -Dopensysml.requireService=true   # CI: absence fails
```

## Publishing

The Java artifacts are on Maven Central from 0.10.1. The core `v*` tag's `release` workflow signs,
uploads and publishes `org.openmbee:opensysml` and its `opensysml-parent`
pom at the core's version — the client is released in lockstep with the core, and `autoPublish`
releases the validated deployment without a portal step. For unreleased changes, build with `mvn install` from
a checkout. The
procedure, and the credentials the job needs, are in
[docs/project/releasing.md](../../docs/project/releasing.md#releasing-the-java-client-to-maven-central).
