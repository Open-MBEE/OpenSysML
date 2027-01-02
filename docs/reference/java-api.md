# The Java client API

This page covers what `org.openmbee:opensysml` exposes, what it deliberately keeps
out of its public surface, and where it stops. To choose between the clients, see
[client libraries](clients.md); for a task-oriented walkthrough, see
the [Java client guide](../clients/java.md). The client's own notes on its
dependency footprint, service ownership and release verification are in
[client/java/README.md](../../client/java/README.md).

```xml
<dependency>
  <groupId>org.openmbee</groupId>
  <artifactId>opensysml</artifactId>
  <version>0.14.1</version>
</dependency>
```

The Java artifact is on Maven Central from 0.10.1. For unreleased changes, a checkout installs it:
`make build` for the service binary the tests start, then
`mvn -f client/java/pom.xml install`. The compiler
release is **17**. The JDK's `java.net.http.HttpClient` speaks Connect to the
service. `protobuf-java` provides the message types, and the required
`sigstore-java` dependency verifies releases and brings in `grpc-stub` and
`grpc-netty-shaded` at runtime.

## Connection

```java
try (Connection connection = Connection.open()) {          // private child service
  Model model = connection.load(Path.of("model.sysml"));
  Model inline = connection.parse("package Demo { part def Car; }");
  Model adopted = connection.model(hashFromAnotherProcess);
}
```

| member | what it does |
| --- | --- |
| `open()` / `open(ConnectionOptions)` | connects, and starts a private service unless one was named |
| `load(Path)`, `load(Path, ParseOptions)` | parses a file the service can read |
| `parse(String)`, `parse(String, ParseOptions)` | parses inline content |
| `parseSources(List<SourceDocument>)`, `parseSources(List, ParseOptions)` | parses several documents as one model |
| `convert(String content, String toFormat[, ConversionOptions])`, `convertFile(Path, ...)` | translates source between notations (`sysml`, `kerml`, `ttl`, `api-json`); refuses a SysML v1 model, which is migrated |
| `migrate(byte[] content, String toFormat, MigrationOptions)`, `migrateFile(Path, String[, MigrationOptions])` | migrates a SysML v1 model (`xmi`, `uml`, `mdzip`) to v2, answering a `Migration` with its element-by-element `MigrationReport` |
| `model(String modelHash)` | adopts a model the service already holds |
| `capabilities()` | what `GetServerInfo` reported, asked once at open |
| `listEngines()` | the analysis engines the service can put a question to, as `EngineInfo` |
| `address()`, `ownsService()` | where this connection talks, and whether it started that service |
| `close()` | idempotent; releases a private child, only disconnects from an external one |
| `Connection.stopSharedServices()` | stops what this classloader still owns; returns how many |

`Connection` and `Model` are safe for concurrent use by many threads: one
`HttpClient` per connection, a single lock over the shared-service registry, and a
compare-and-set `close()`.

`ConnectionOptions.builder()` covers `service(host, port)`, `autoStart(false)` to
require a service someone else runs, `isolatedService(true)` for a child that is
not shared, `encoding(Encoding.JSON)` for bodies `curl` can read,
`requestTimeout`/`startupTimeout`, `requireCapabilities(...)` to refuse at open a
service that lacks what the caller needs, and the binary controls `binaryPath`,
`expectedBinarySha256`, `downloadVersion`, `githubRepo` and
`allowUnpinnedDownload`. Each has an environment form —
`OPENSYSML_SERVICE`, `OPENSYSML_GRPC_BINARY`, `OPENSYSML_GRPC_VERSION`,
`OPENSYSML_GITHUB_REPO`, `OPENSYSML_ALLOW_UNPINNED_DOWNLOAD` — named as constants
on `ConnectionOptions`. `token(...)` (environment form `OPENSYSML_GRPC_TOKEN`) is
the bearer token a service other machines reach requires, sent as
`Authorization: Bearer` on every call; a wrong or missing one is a
`ServiceException` with status `UNAUTHENTICATED`. A private child needs no token
and is started without `OPENSYSML_GRPC_TOKEN` in its environment. A connection asked for a release — `downloadVersion` or
`$OPENSYSML_GRPC_VERSION`, `"latest"` resolved once — refuses at open a service
that reports another version with `StaleServiceException`, whose `reason()` and
`remedy()` say what was found and how to reach the release asked for.

One private child is started **per classloader**, so an Eclipse plugin, a web
application and a copy shaded inside a third library each own one, while every
connection made through one copy shares a child and therefore its parse cache. It
cannot be orphaned: the client holds the write end of the child's stdin and never
writes to it, so the kernel closes that pipe however the JVM dies — `SIGKILL`
included — and the child exits at end of file.

## Model

```java
Model model = connection.load(Path.of("model.sysml"));
model.hash();                                   // what the service holds it under
model.parseDiagnostics();                       // from the parse that produced it
model.diagnostics();                            // asked of the service now
model.roots();                                  // one Symbol per document; empty for an adopted model

Symbol vehicle = model.symbol("Demo::Vehicle"); // throws if the model has no such symbol
model.findSymbol("Demo::Vehicle");              // Optional, for a name that may be absent
model.symbol("Demo::Vehicle", SymbolOptions.defaults().lookup(Lookup.QUALIFIED_NAME)); // only as a name
model.symbol("Demo::Vehicle::@3", SymbolOptions.defaults().lookup(Lookup.ELEMENT_ID)); // only as a reported id
model.elementProperties(Lookup.ELEMENT_ID, "Demo::Vehicle::@3");
model.find("Vehicle");                          // Optional, by short name or qualified id
model.get("Demo::Vehicle");                     // Optional, by qualified id only
model.lookup("Vehicle");                        // throws SymbolNotFoundException with suggestions
model.contains("Vehicle");                      // whether find answers
model.documents();                              // the document names it was parsed from
model.ok();                                     // no error among parseDiagnostics()
model.errors();                                 // the error diagnostics
model.requireNoErrors();                        // the model itself, or a ModelException naming the errors

Value sum = model.eval("1 + 2 * 3");                        // Value.IntegerValue[value=7]
Value here = model.evalInContext("radius", "Demo::Wheel");  // resolved in a scope
Value mass = model.evalWithSubject("mass", "Demo::sedan");  // with a `self`
Instantiation built = model.instantiate("Demo::Vehicle");
```

### Members, element properties and object paths

```java
Symbol m = model.symbol("Demo::m");
m.childIds();                    // the owned members' ids, as before
m.members();                     // every member, own then inherited: Symbol.Member records
m.ownMembers();                  // the ones m declares
m.inheritedMembers();            // the inherited ones; inheritedFrom() names the declaring type
m.withheldLibraryMembers();      // standard-library members counted rather than listed, until:
Symbol full = model.symbol("Demo::m", SymbolOptions.defaults().withLibraryMembers(true));
full.members().stream().filter(Symbol.Member::library).toList();

Symbol.WrittenFacts facts = m.writtenFacts();   // what the declaration writes (symbol_written_facts):
facts.shortName(); facts.ownerId(); facts.metaclass();   // read without deriving anything
facts.composite(); facts.reference(); facts.end(); facts.individual();   // empty when the metaclass has none
facts.value();                   // Optional<DeclaredValue>: isDefault, isInitial, expressionId
facts.documentation(); facts.comments(); facts.textualRepresentations();   // Symbol.Annotation records
Symbol derived = model.symbol("Demo::m",         // derived only when named (symbol_derived_reads);
                                                 // withImplied with properties: element_properties_implied
    SymbolOptions.defaults().withProperties(List.of("ownedMember")).withImplied(true).withAllSupertypes(true));
derived.property("ownedMember"); derived.allSupertypes(); derived.excludedDocuments();

ElementProperties read = model.elementProperties("Demo::Pair", "inheritedFeature", "isAbstract");
read.element();                  // ElementRef: id, qualifiedName, metaclass
read.get("inheritedFeature").orElseThrow().elements();   // ElementRefs, whose ids the call accepts back
read.get("isAbstract").orElseThrow().value();            // Optional<PropertyValue>: Bool, Text, Integer, Real, Number, Element
read.get("connectorEnd").orElseThrow().unsupported();    // why a property has no values, when it cannot be answered
model.elementProperties("Demo::Pair::@2");               // an unnamed member by position; no names reads every property
model.elementPropertiesWithImplied(Lookup.ELEMENT_ID, endId, "ownedReferenceSubsetting");  // implied relationships read as elements (element_properties_implied)

OperationResult result = model.invokeOperation(          // a metamodel operation by its specification name (element_operations)
    "Demo::Pair", "specializes", OperationResult.Argument.elements("supertype", "Demo::Unit"));
result.value();                  // Optional<PropertyValue>; values() and elements() for a collection
result.unsupported();            // why there is no answer; empty when answered
model.invokeOperation(Lookup.ELEMENT_ID, endId, "allSupertypes");

Instantiation built = model.instantiate("Demo::sedan");
Instance engine = built.resolve(reference).orElseThrow();
engine.reachedBy();              // Optional<Instance.Reach>: owner id, feature, index, path; empty for the root
engine.owner();                  // Optional<Value.InstanceReference>, resolved by built.owner(engine)
engine.path();                   // "engine"
InstancePaths paths = model.instancePaths(engine);       // or by id, or by path "Demo::sedan.engine"
paths.paths().get(0).steps();    // InstancePaths.Step records; paths.truncated() when the search was bounded
```

`model.members(symbol)` fetches every member `symbol.members()` lists as a `Symbol`. Each is read
as a feature of the symbol that lists it, so its `metadata().get("direction")` is the direction
relative to that symbol: `cmd`, declared `out` in `port def CmdPort`, reads `in` among the members
of `port pIn : ~CmdPort`. `SymbolOptions.defaults().asMemberOf(typeId)` asks the same of one
lookup. Both need the `symbol_member_direction` capability: a listing from an older service states
the declared direction, and `asMemberOf` is refused with a `CapabilityException` before anything
is sent.

`members()` is populated by a service advertising `symbol_members` and empty from one that
does not; asking for library members, `elementProperties`, `invokeOperation` and `instancePaths`
are each refused with a `CapabilityException` before anything is sent when the service lacks
`symbol_members`, `element_properties`, `element_operations` or `instance_paths`. `annotatingMetadataIds()` names the metadata usages
annotating the symbol: its own `#M` prefixes and body `@M` usages, then the ones naming it in an
`about` clause elsewhere, which `childIds()` and `members()` leave out; look each up with
`model.symbol(id)` for its type and attributes. It is empty from a service without
`symbol_annotating_metadata`.

`ParseOptions` is a record of `Language` (`SYSML` or `KERML`) and
`strictConformance`, with `defaults()` and `withLanguage`/`withStrictConformance`.

### Execution

```java
ActionRun run = model.executeAction("Test::addFive");                 // declared values as inputs
run.outputs().get("result");                                          // every attribute, when it stopped
ActionRun seeded = model.executeAction("Test::addFive",
    Map.of("result", new Value.IntegerValue(10)));
ActionRun ordered = model.executeAction("Test::race", Map.of(),
    ExecutionOptions.defaults().withSchedule("declared"));            // or "seed:7", "random"
StateRun machine = model.executeState("Test::Machine", List.of("go"));
machine.statesVisited();                                              // ["init", "Running", "done"]
machine.finalState();                                                 // Optional: the last of them

Exploration all = model.exploreAction("Test::race");                  // every schedule
all.complete();                                                       // false when a budget stopped it
for (Outcome outcome : all.outcomes()) {
  outcome.outputs(); outcome.witness(); outcome.linearizations();     // one order that reaches it
}
```

`executeAction`/`executeState` run once and answer an `ActionRun` (`outputs`,
`finalTime`, `diagnostics`) or a `StateRun` (`statesVisited`, `finalContext`,
`finalTime`, `diagnostics`). `finalTime` is filled only by a service advertising
`final_time`. `ExecutionOptions` carries a `schedule`, a `performer`, `withTrace()` and, for an
action, `withEvents(...)` — signals posted to the performer in order, each once
every token waits. The client checks their respective capabilities (`schedule`,
`performer`, `state_trace` or `action_trace`) before the call; an unknown
schedule or trace with exploration is refused as `INVALID_ARGUMENT`. A requested
trace is returned as typed `DocumentEvent` values in `StateRun.trace()` or
`ActionRun.trace()` (token steps, waits, accepts, decisions, assignments with
`feature()` and `value()`) with `traceDropped()` reporting records discarded by
the service's bound.
`ExecutionOptions` also carries the run options of the `sysml` command: `withAdvance(seconds)`
runs for a simulated duration and reports the clock in `finalTime`, `withSeed(n)` seeds the
model's own draws, `withDraws("min")` (or `"max"`, `"average"`, `"random"`) chooses how they
resolve and `withClockStep(seconds)` ticks the clock in fixed steps; `AnalysisOptions` carries
`withToolDryRun()`, whose answer carries the previewed tool call in `Analysis.toolDryRun()` (a
`ToolDryRun`), and `Connection.listEngines(true)` probes each external engine before listing it.
`Model.diagnostics(DiagnosticsOptions)` selects the lints of one answer
(`DiagnosticsOptions.defaults().disabling("undeclared-signal")`, `.enabling("rounded-real-literal")`).
A run that `withAdvance` stops before completion is a `ModelException` whose `finalTime()` is the
clock it stopped at.
A failed traced run remains a `ModelException`; its `trace()` and
`traceDropped()` carry the records made before failure and the discarded count.
`exploreAction`/`exploreState` take an exploration schedule (`explore`,
`explore:runs=N,depth=M`; a non-exploring schedule is an `IllegalArgumentException`)
and answer an `Exploration` of `Outcome`s, each a distinct end state with the
`witness` order that reached it and how many `linearizations` do, plus whether the
search was `complete`, how many `runs` it made and which `budgetsHit`. Its `coverage()`
is the `Coverage` of every run, not only each outcome's witness: the states entered and
transitions taken as `Coverage.Entry`s (`path` under the running instance, `declaration`
under the machine, `runs` that did); `CheckResult.Search.coverage()` carries the same
over every schedule of a check.

### Verification

```java
Verification v = model.verifyConstraint("Demo::Vehicle::massLight");   // over declared values
Verification about = model.verifyConstraint("Demo::Vehicle::massLight", "Demo::sedan");
Verification req = model.verifyRequirement("Demo::Vehicle::lightEnough");
Satisfaction all = model.verifySatisfaction();                          // every `assert satisfy`
Satisfaction scoped = model.verifySatisfaction("Demo::analysis");
Validation checked = model.validateInstance("Demo::sedan");             // every constraint of one object

v.holds();                       // false here: mass is 1500, the constraint asks < 100
v.verdict().decided();           // true — a false answer is an answer
v.verdict().condition();         // Optional: the condition that was false
v.verdict().error();             // Optional: why no answer could be reached, when decided() is false
v.verdict().failureReason();     // EVALUATION, WRONG_KIND, AMBIGUOUS_SUBJECT, …
```

A `Verdict` records `kind` (`constraint`, `requirement`, `satisfy`, …),
`elementId`/`element`, `holds`, the `condition` it evaluated, the instance it was
checked on (`instanceId`, `instanceTypeId`, `instancePath`), the `requirementId` a
satisfaction stands for, and the engine `standing` that produced it. **A false
verdict with no error is a decided answer, and is returned, not thrown**: the model
says the constraint does not hold. `decided()` is false only when `error` is filled
— the condition could not be evaluated, the symbol is of another kind, the subject
is ambiguous — and `failureReason` classifies which. `Verification` carries one
verdict; `Satisfaction` carries one per assertion, with `violated()` and
`undecided()` selecting among them; `Validation` carries a `summary` over one
object's constraints beside every `verdict`, and `bounded` says whether the check
ran out of budget. Each also carries the `instances` it materialised (to follow
`instanceId`), the `verifications` — a `VerificationVerdict` per verification-case
body that verifies the requirement, `PASS`/`FAIL`/`INCONCLUSIVE`/`ERROR` — and
`diagnostics`. A request that cannot be verified at all (no such symbol, a symbol of
another kind asked of `validateInstance`) is a `ModelException` whose
`failureReason()` says why.

### Calculation and analysis

```java
Calculation sum = model.evaluateCalc("Demo::add",
    List.of(new Value.IntegerValue(2), new Value.IntegerValue(3)));
sum.value();                     // Optional: the direct result, or the sole `out`
sum.outputs();                   // every named `out`, when there are several

Analysis study = model.runAnalysis("Trade::lightest");
study.holds();                   // every verdict the objective reached
study.outputs().get("selectedAlternative");
study.selected();                // Optional<CaseEvaluation>: the alternative the objective chose
study.evaluations();             // one CaseEvaluation per alternative: arguments, result, error, selected, tied
Analysis bound = model.runAnalysis("Trade::perOffset",
    AnalysisOptions.defaults()
        .withNamedArguments(Map.of("offset", new Value.IntegerValue(3)))
        .withSubject("Trade::sedan"));
model.withUnitSystem("us-customary").evaluateCalc("Demo::reach");  // computed quantities reported in one unit system (unit_system)
```

`Model.withUnitSystem("si")` or `("us-customary")` returns a model whose `evaluate`,
`evaluateCalc`, `executeAction`, `exploreAction`, `runAnalysis` and `exploreAnalysis` report
every computed quantity in that system. A model has none by default, the setting changes no
value or verdict, and a service without the `unit_system` capability
(`Capabilities.UNIT_SYSTEM`) refuses it before the call.

`Calculation`, `Analysis` and every `Verdict` carry the `Standing` of the answer:
which `engine` answered (`run`, `explore`, `solve`, `sweep`), the `strength` of
its answer (`observed`, `witnessed`, `bounded`, `proved`, or `not covered`) and
the `bounds` it ran under, each `reached` or not. A `Verdict` also lists the `notes`
a solver's answer rests on, each a `VerdictNote` of kind `KIND_ASSUMED_ONE` (a feature
read as one value or object while only the default `0..*` multiplicity governs it) or
`KIND_UNCOVERED` (an object-holding feature whose own assertions the question does not
state), with the feature as `subject` and the note's `text`; a service without the
`verdict_notes` capability answers with none. `model.withEngine("solve")` (or
`Standing.ENGINE_AUTO`/`ENGINE_ALL`) binds every question the model is asked to an
engine, and `connection.listEngines()` names what is available; both need the
`engines` capability. A run whose objective stops on an error throws an `AnalysisException`
carrying, in `partial()`, the outputs, verdicts, evaluations and instances the run
left behind — including the `CaseEvaluation` whose `error` stopped it — so a
caller can still show what was computed; a run that produced nothing throws the
plain `ModelException`.

### Query

```java
List<QueryElement> parts = model.query(
    Query.all()
        .withScope(List.of("Demo::vehicle"))                        // beneath these elements
        .withSelect(List.of("name", "owner"))                       // properties to read
        .where(Condition.all(List.of(
            Condition.equalTo("@type", List.of("PartUsage")),
            Condition.greater("mass", "1000").negated()))));
parts.get(0).id(); parts.get(0).type(); parts.get(0).properties();  // qualified name, metaclass, selected values
List<QueryElement> same = model.queryOslc("oslc.where=rdf:type=\"PartUsage\"&oslc.select=sysml:name");
```

`Condition` is sealed over `Comparison` (`equalTo`, `in`, `instanceOf`, `greater`,
`greaterOrEqual`, `less`, `lessOrEqual`, each `negated()`) and `Combination` (`all`,
`any`, of at least two conditions), so the query is a value a caller can build and
inspect; `Query.orderBy(List.of("@type", "name"))` sorts the answer by each property
in turn, ascending. `queryOslc` needs the `oslc_query` capability; a scope naming
no element is refused as `INVALID_ARGUMENT`, and an unknown property as a
`QueryOutcomeException` (see [Document queries](#document-queries-and-rendering)).

`queryAsView(query)` and `queryOslcAsView(text)` return a `QuerySelection`: the same
`elements()` and, in `resultView()`, the answer written as a `QVTSView::QueryResult` view (see
[The answer as a view](#the-answer-as-a-view)).

### Several documents, and conversion

`Connection.parseSources` reads a list of `SourceDocument`s — `file(Path)` for
what the service can read, `inline(name, content)` for what it cannot — as **one
model**, so the references between them resolve:

```java
Model model = connection.parseSources(List.of(
    SourceDocument.inline("library.sysml", librarySource),
    SourceDocument.inline("use.sysml", useSource)));
model.roots();   // one Symbol per document, in request order
```

`Connection.convert`/`convertFile` translate source text between notations and
answer a `Conversion` (`content`, the resolved `fromFormat`/`toFormat`,
`experimental`/`experimentalNotice`, `diagnostics`, and for `api-json` the
`libraryReferences` — each a `LibraryReference` with `id`, `qualifiedName` (or
`libraryPath` for an unnamed member) and `type` — named outside the element array); `Model.convert` converts the
parsed model itself. `ConversionOptions` carries a `fromFormat` (else the service
sniffs it), `tolerateSyntaxErrors` — without it, a syntax error throws a
`ModelException` carrying the diagnostics rather than converting anyway —
`idForm` (`ID_FORM_QUALIFIED`, the default, or `ID_FORM_UUID`) for the derived
element ids of a graph notation (`ttl`, `api-json`), and `includeLibraryStubs`,
which restores in `api-json` the ownerless library stubs releases before 0.11.0
wrote (needs the service's `convert_library_stubs` capability), and `inheritedMembers`,
which also writes in `api-json` the derived lists that repeat each Namespace's and Type's
inherited and imported members (needs `convert_inherited_members`). `Conversion.write(Path)`
saves the content as UTF-8, `Conversion.formatOf(Path)` names a notation by its
extension, and `EditResult.save(Path)` writes a one-document edit and refuses one whose
`severalDocuments()` is set, whose text is in `documents()` alone; a model
adopted by hash first edits without reading documents, which the service refuses
for a model of several, and only then with them.

For notation converted to `api-json`, `withCompact(true)` writes the compact document
(`api-json-compact/1`, see [the compact form](api-json-compact.md)) in place of the
element array; `withOmitDerived(true)` leaves out every derived property of the metamodel
and `withKeepDerived(List.of("qualifiedName"))` names the ones still written. These need
the service's `convert_compact` capability, and the service refuses, as a
`ServiceException` of `INVALID_ARGUMENT`, `omitDerived` or `keepDerived` without `compact`,
`keepDerived` without `omitDerived` or naming a property that is not derived, and `compact`
for any other direction. `withIncludeCheckDiagnostics(true)` (capability
`convert_check_diagnostics`, notation sources only) reports the semantic check's
diagnostics in the `Conversion`'s `diagnostics` beside the output, each `Diagnostic` with
its own `severity`, so a conversion of a model with errors is told apart from one of a
clean model.

Parsing a set of documents again after an edit, `ParseOptions.withBaseModelHash(model.hash())`
relates the parse to the previous model and the new `Model.affected()` names, in document
order, the documents whose analysis, diagnostics or conversion may differ from it, so results
computed for the others are kept; every document when the service could not compare the two,
such as for a set it had not seen before. It needs the `parse_sources_affected` capability,
and a one-document `load`/`parse` refuses the option with an `IllegalArgumentException`.

```java
Model edited =
    connection.parseSources(documents, ParseOptions.defaults().withBaseModelHash(model.hash()));
for (String name : edited.affected()) {
  rerun(name);
}
```

`ParseOptions.defaults().withKeep(false)` answers a transient parse: the model is not inserted
into the service's cache, so a derived union read for its results neither evicts nor promotes a
model the caller holds. The answer is otherwise the one a kept parse gives. It needs the
`parse_sources_keep` capability, and a one-document `load`/`parse` refuses the option with an
`IllegalArgumentException`.

A SysML v1 model — UML XMI, an Eclipse UML2 `.uml` file or a `.mdzip` archive — is **migrated,
not converted**: `convert`/`convertFile` refuse it with a `ServiceException` of
`INVALID_ARGUMENT` whose message says so and names `migrate`, since a migration is ledgered
rather than lossless. `Connection.migrate(byte[] content, String toFormat, MigrationOptions)` and
`migrateFile(Path, String[, MigrationOptions])` answer a `Migration` (`content`, the canonical
`fromFormat`/`toFormat`, `experimental`/`experimentalNotice`, the `report`, the `results` index and the image
`files`). `MigrationReport` always carries the `summary` and the `mapped`, `approximated`,
`unmapped` and `skipped` counts; `MigrationOptions.withReport(true)` adds every element's
`MigrationEntry` (`byVerdict("unmapped")` selects them) and the `text` the `sysml
-migration-report` flag writes. The other options are the command's companion flags:
`withFromFormat` (inline content must name `xmi`, `uml` or `mdzip`), `withResults`,
`withLayoutFile`/`withLayoutContent` for an MTIP export, `withImageBaseUrl` and `withStrict`.
Inline content is `byte[]`, since a `.mdzip` archive is binary.

```java
Migration migration =
    connection.migrateFile(
        Path.of("Vehicle.mdzip"), "sysml", MigrationOptions.defaults().withReport(true));
Files.writeString(Path.of("Vehicle.sysml"), migration.content());
MigrationReport report = migration.report();
System.err.println(report.summary());
for (MigrationEntry left : report.byVerdict("unmapped")) {
  System.err.println(left.name() + ": " + left.note());
}
```

### Edits

```java
EditResult result = model.applyEdits(List.of(
    new Edit.SetValue("Demo::sc::unitMass", "1200.0[SI::kg]"),
    new Edit.Rename("Demo::sc", "subsystem"),
    Edit.AddMember.of("Demo::SC", "attribute", "margin")
        .withType("ISQ::MassValue"),
    new Edit.Delete("Demo::old", true),      // cascade the referred declarations
    new Edit.Move("Demo::helper", "Demo::Internal")),
    EditOptions.defaults().withAcceptDocuments(true));
result.content();        // the rewritten source of a one-document model
result.documents();      // EditedDocument per rewritten document, by parse name
result.applied();        // AppliedEdit per operation: the span it rewrote, old/new text
```

`EditOptions` `acceptDocuments` defaults to **true**: a batch that reaches
documents beyond the one the first edit touched is refused unless the caller
accepts a multi-document answer, and `document` limits the batch to one named
document. A batch the service refuses — an unknown target, a delete of an
element still referred to — throws `EditException`, a `ModelException` whose
`failure()` is an `EditFailure` (`UNKNOWN_TARGET`, `TARGET_REFERRED`, …) and
whose `referringElements()`/`referrers()` name the references that refused it.

`Model.edit()` returns an `Editor`, a fluent builder over the same `Edit`
records that is applied once:

```java
EditResult result = model.edit()
    .setValue("Demo::sc::unitMass", "1050.0[SI::kg]")
    .addPart("Demo::Vehicle", "engine", m -> m.withType("Engine"))
    .addRequireConstraint("Demo::R", "mass < 2000")
    .addDocumentation("Demo::Vehicle", "The vehicle under study.")
    .addIf("Demo::Drive", "speed > 0",
        new Editor.Body().addAssign("distance", "distance + speed"),
        new Editor.Body().addTerminate())
    .apply();
```

Its `add*` shorthands name the declaration kinds (`addPackage`, `addPartDef`,
`addAttribute`, `addActionDef`/`addCalcDef` with `Editor.Parameter`s,
`addConstraint`, `addRequirement`, `addState`, …), the relationships
(`addSatisfy`, `addVerify`, `addObjective`, `addTransition`, `addConnection`,
`addAllocation`, `addFlow`, `addSuccession`, `addImport`), the annotations
(`addMetadata`, `addMetadataPrefix`, `addDocumentation`, `addComment`, `addNote`)
and the action-body statements (`addFirst`, `addThen`, `addAccept`, `addSend`,
`addAssign`, `addIf`, `addWhile`, `addLoop`, `addFor`, `addTerminate`,
`addGuardedThen`, `addElse`); an `Editor.Body` collects nested statements, the
first written without `then`. `add(Edit)` takes any record, `edits()` shows the
batch, and each gated kind is checked against the capabilities before the call.

### Parameter sweeps

```java
Sweep sweep = model.runSweep("Sw::CostAnalysis",
    List.of(SweepRange.of("count",
        new Value.IntegerValue(1), new Value.IntegerValue(5)).withStep(new Value.IntegerValue(1))),
    SweepOptions.defaults().withSamples(0));            // or .withSamples(50).withSeed(7)
sweep.rows();                // one SweepRow per run: inputs, outputs, verdicts, elapsed
sweep.holds();               // every row's verdicts all held, no row failed
sweep.failures();            // the rows that carried an error
```

A `SweepRange` is `of(parameter, start, end)` plus an optional `withStep` — a
discrete grid the sweep runs once per value; `SweepOptions` carries `subject`,
`arguments`/`namedArguments`, and `samples`/`seed` for a sampled rather than
enumerated sweep (the answer's `sampled` and `seed` echo what ran). A run that
fails is a row carrying `error` and `failureReason` — a row is an answer, not an
exception — while a sweep that cannot start at all throws a `ModelException`.

### Document queries and rendering

```java
DocumentQueryResult table = model.runDocumentQuery(
    "Observatory::SubsystemTable",
    Map.of("root", List.of(new DocumentValue.ElementRef("Observatory::telescope", "PartUsage"))));
table.columns();             // the declared columns
for (DocumentRow row : table.rows()) {
  row.element().elementId(); // the element the row is about
  row.cells();               // List<List<DocumentValue>>, one per column
}
RenderedDocument page = model.renderDocument("Observatory::MassReport");
page.markdown();             // the rendered notation
RenderedDocument html = model.renderDocument("Observatory::MassReport", DocumentForm.HTML);
html.html();                 // the same document as HTML
html.fileName();             // "Observatory-MassReport.html": the file a rendered set writes it
                             // to, which the other documents' links to it name
```

`model.renderView("Demo::Overview")` returns a typed `RenderedView` with
ordered nodes, edges, ports, source spans, table data and notes. Optional
geometry, style and canvas remain `Optional` when the view does not state them.
Use `RenderViewPorts.FULL` to include every declared port; the default is
`MINIMAL`, and `renderView(name, ports, List.of("edge-labels", "typings"))` to draw
those [optional notation elements](../project/view-rendering-forms.md#optional-notation-elements)
besides the ones the view's rendering shows (`"all"` for every one); the
`RenderedView`'s `shown()` lists the elements drawn. The five-argument form adds
`compartments`, how a tree rendering folds owned members into compartment rows
(`"positioned"`, the default, `"most"` or `"ports"`), each folded node naming
its `compartment`, and the six-argument form `roles`, how the actors and subjects of
cases are drawn: `RenderViewRoles.SEPARATE` (the default) each a node of its own,
`RenderViewRoles.SHARED` those with the same name and type in several cases one node. This call requires the `render_view` capability, and `SHARED` the `render_view_roles` capability too.

`model.importDiagram(drawio)` imports an edited draw.io file of one of the model's
views, as `sysml -import-diagram` does, and returns a `DiagramImportResult`: its
`edits()` (each a `DiagramEdit`), the `unmatched()`, `unknown()` and `deleted()`
cells left alone, the `notices()`, the edited `content()` or `documents()`, and the
`modelHash()` of the imported model. `DiagramImportOptions.defaults()` with
`withView`, `withInline`, `withDryRun`, `withAcceptDocuments` and `withStructure` is the
second argument; `withStructure(true)` lets the file author the model as `sysml -import-structure`
does, its `add`, `connect` and `delete` edits leading `edits()`, and requires the
`import_diagram_structure` capability; a dry run reports the edits and imports no model. A rename the model refuses is a notice and the other edits are still made; a file of a view the model lacks is refused as a failed precondition, and the call requires the `import_diagram` capability.

#### The answer as a view

```java
DocumentQueryResult cabin = model.runDocumentQueryAsView("QVTSDemo::CabinMass", Map.of());
cabin.resultView();          // "package CabinMassResult { … view cabinMass : QueryResult { … } }"
QuerySelection found = model.queryOslcAsView("oslc.where=sysml:name=\"cabin\"");
found.elements(); found.resultView();
```

`runDocumentQueryAsView`, `runInlineDocumentQueryAsView`, `queryAsView` and `queryOslcAsView`
ask the service to write the answer as one view typed by `QVTSView::QueryResult`
([QVTS guide](../guide/qvts.md#write-the-answer-as-a-view)); `resultView()` is its SysML text,
and `""` from the calls that did not ask. A query the model has no answer for still has a
view, of its path or model error: `QueryOutcomeException.resultView()`. These calls need the
`query_result_view` capability (`Capabilities.QUERY_RESULT_VIEW`).

`model.renderView(name, DocumentForm.MARKDOWN)` (or `HTML`, `ASCIIDOC`) renders a result view
that is part of the model as a document: `RenderedView.header()` holds its four attributes as
`HeaderField`s, `rows()` the exposed elements, and `text()` the rendered document. It needs
the `render_view_form` capability too, and `HTML` or `ASCIIDOC` for a view that is not a
`QVTSView::QueryResult` is refused as `INVALID_ARGUMENT`.

`DocumentValue` is sealed over `ElementRef`, `ObjectRef` (an object the service
holds, by id or by path, with the `ElementRef` it is held under), `DocumentVerdict`,
`DocumentState`, `DocumentEvent`, the literal kinds `StringValue`, `IntegerValue`,
`BigIntegerValue`, `RealValue`, `RationalValue` and `BooleanValue`, `InfinityValue`
(an unbounded multiplicity) and `QuantityValue` — the kinds a
native document's cells and bindings speak. A `DocumentRow` carries its subject
whichever kind it is — `element()` for an element row, `verdict()`/
`state()`/`event()`/`object()` as `Optional`s for the typed rows — beside the
cells. `runDocumentQuery` needs the `document_query` capability and
`renderDocument` the `render_document` capability, and `render_document_html`
besides for `DocumentForm.HTML`; an unknown query or document
id is a `ServiceException` `NOT_FOUND`.

A query the model has no answer for fails with a `QueryOutcomeException`, a
`ServiceException` whose `outcome()` is the structured record the service attaches
to the status — the one the CLI's `-json` prints and the [QVTS guide](../guide/qvts.md)
describes:

```java
try {
  model.runDocumentQuery("QVTSDemo::MissingMassProject");
} catch (QueryOutcomeException e) {
  e.serviceMessage();                       // "... reads feature mass of Lander::lander::cabinEngine ..."
  QueryOutcome outcome = e.outcome();
  outcome.kind();                           // "pathError" (QueryOutcome.PATH_ERROR) or "modelError"
  outcome.step();                           // "Feature(mass)": the step the outcome is reported at
  outcome.failuresTotal();                  // how many failures there are; failures() holds the first
  for (QueryOutcome.Failure failure : outcome.failures()) {   // a path error, one per failing element
    failure.step();                         // "Feature(mass)"
    failure.expected();                     // "a feature named mass on the element"
    failure.frontier().at();                // "Lander::lander::cabinEngine", "" when nothing resolved
    failure.frontier().members();           // the candidates there, when a name was expected
    failure.frontier().features();          //   … when a feature was expected
    failure.frontier().kinds();             //   … when a relationship kind was expected
    failure.frontier().nearest();           // the closest spelling, "" when none
    failure.frontier().membersTotal();      // how many members the element has; members() holds a few
    failure.frontier().featuresTotal();     //   … and features
    failure.frontier().kindsTotal();        //   … and kinds
  }
  for (QueryOutcome.Finding finding : outcome.findings()) {   // a model error
    finding.element(); finding.constraint(); finding.observed();
  }
  outcome.findingsTotal();                  // how many findings there are; findings() holds the first
  outcome.pathFailures();                   // a model error's path failures from the same step
  outcome.pathFailuresTotal();              // how many of those there are
}
```

The service bounds the record so it fits a status: `failures()`, `findings()` and
`pathFailures()` hold the first eight entries of a step that failed on more elements,
and a frontier's `members()`, `features()` and `kinds()` hold at most eight
candidates. Each list has a total beside it — `failuresTotal()`, `findingsTotal()`,
`pathFailuresTotal()` on the outcome, `membersTotal()`, `featuresTotal()`,
`kindsTotal()` on the frontier — counting every entry there was, so
`total - list.size()` is how many were left out. A total is never below its list's
size: a record built without totals, or decoded from a service that sends none,
counts its lists whole. `nearest()` is reported apart from the lists and need not be
among the members listed.

`QueryOutcome` and its nested `Failure`, `Frontier` (with `Member` and `Feature`)
and `Finding` are serializable records. `query` and `queryOslc` fail the same way
when they name an unknown property: a path error whose frontier lists the properties
the query could have named, with the nearest spelling.

## Values and the rest of the domain

Every answer is immutable, and no generated protobuf message or builder appears in
the public API. `Value` is a **sealed** interface over records, so its variants are
closed and a caller can enumerate them exhaustively. The snippets here stay inside
the JDK 17 baseline, so they use type patterns rather than a pattern `switch`,
which JDK 17 offers only as a preview:

```java
String rendered;
if (value instanceof Value.IntegerValue v)              rendered = Long.toString(v.value());
else if (value instanceof Value.RealValue v)            rendered = Double.toString(v.value());
else if (value instanceof Value.RationalValue v)        rendered = v.value().toString();      // exact; numerator()/denominator() as BigInteger
else if (value instanceof Value.ComplexValue v)         rendered = v.real() + " + " + v.imaginary() + "i";  // one value
else if (value instanceof Value.BooleanValue v)         rendered = Boolean.toString(v.value());
else if (value instanceof Value.StringValue v)          rendered = v.value();
else if (value instanceof Value.QuantityValue v)        rendered = v.quantity().toString();
else if (value instanceof Value.ArrayValue v)           rendered = v.dimensions() + v.elements().toString();
else if (value instanceof Value.VectorValue v)          rendered = v.components().toString();   // IntegerValue | RealValue
else if (value instanceof Value.VectorQuantityValue v)  rendered = v.components().toString();   // one Quantity each
else if (value instanceof Value.MeasurementRefValue v)  rendered = v.unit();                    // a bare unit and its reduction
else if (value instanceof Value.FunctionValue v)        rendered = v.calcId();                  // a calc held as a value; selfId() when read off an object
else if (value instanceof Value.SetValue v)             rendered = v.elements().toString();     // each member once, unordered
else if (value instanceof Value.TensorQuantityValue v)  rendered = v.dimensions() + v.components().toString();  // any rank, row-major
else if (value instanceof Value.MetaobjectValue v)      rendered = v.elementId();               // x meta KerML::Feature; metaclassId() is the element's own
else if (value instanceof Value.EnumerationValue v)     rendered = v.literal().name();          // literal().value() is the scalar a `high = 3` literal carries
else if (value instanceof Value.InstanceReference v)    rendered = "instance " + v.instanceId();
else if (value instanceof Value.Sequence v)             rendered = v.elements().toString();
else if (value instanceof Value.UndeterminedValue v)    rendered = "<undetermined>: " + v.reason();  // left open by the model
else if (value instanceof Value.InfinityValue v)        rendered = "*";       // unbounded
else if (value instanceof Value.CoordinateFrameValue v) rendered = v.frame().name();   // axes, scale, transformation
else if (value instanceof Value.CoordinateTransformationValue v)
  rendered = v.transformation().pose().map(Object::toString).orElse("unposed");        // source, target, shape, pose
else if (value instanceof Value.NullValue v)            rendered = "null";    // evaluated, no value
else                                                    rendered = "unset";   // declared, never given one
```

On a host running JDK 21 or later the same variants are a pattern `switch` needing
no default, since the interface is sealed.

`Symbol` is a record of `id`, `name`, `kind`, `metadata`, `childIds`,
`attributes`, `typeFacts`, `multiplicity`, `specializations` and
`withheldLibraryAttributes`; children are followed by looking their ids up, which
keeps the record a value rather than a handle on a connection. `Instantiation`
carries the `root` instance, everything `reachable` from it and its `diagnostics`,
with `instance(long)` and `resolve(Value.InstanceReference)` to follow a reference.
`Diagnostic` is `severity`, `message` and an optional `Span` of file and 1-based
line/column pairs.

## Exceptions: unchecked, and one distinction that matters

Everything thrown is unchecked and descends from `OpenSysMLException`; `close()`
throws nothing.

| exception | what happened |
| --- | --- |
| `ServiceException` | the call was refused, carrying a `StatusCode` (`NOT_FOUND`, …) |
| `ModelNotFoundException` / `ModelFileNotFoundException` | a `ServiceException` `NOT_FOUND`: the service holds no model of that hash, or cannot read the named file |
| `QueryOutcomeException` | a `ServiceException` from a query the model has no answer for; `outcome()` is the decoded `QueryOutcome` (kind, step, failures with their frontiers, findings, and the total behind each bounded list) |
| `SymbolNotFoundException` | a `ModelException` from `Model.lookup` naming the missing `name()` and near `suggestions()` |
| `StaleServiceException` | a `ServiceStartException`: the service is not the release asked for |
| `ModelException` | the call succeeded and the answer reports a model failure; `failureReason()` classifies it and `diagnostics()` carry what the service said |
| `ConversionException` | a `ModelException` from a conversion the service could not write; its `diagnostics()` say why when the source did not parse |
| `MigrationException` | a `ModelException` from a SysML v1 model the service could not migrate at all; an element it has no v2 form for is reported in the `MigrationReport`, not thrown |
| `AnalysisException` | a `ModelException` from `runAnalysis` whose `partial()` holds what the run computed before it stopped |
| `EditException` | a `ModelException` from `applyEdits` carrying the `EditFailure` kind and the `referrers` a refused edit named |
| `TransportException` | HTTP or IO failure; the service was not reached or answered |
| `CapabilityException` | the service does not advertise a capability the call needs; `remedy()` says how to reach one that does |
| `ServiceStartException` | no binary, a digest mismatch, or a child that would not start |
| `ChecksumMismatchException` | a binary's bytes are not the digest required of them |
| `UnpinnedReleaseException` / `UnsignedReleaseException` / `ManifestSignatureException` | nothing pins the release, nothing signs it, or a signature does not verify |

The `ServiceException`/`ModelException` split is the one the conformance suite
draws too: an expression that will not evaluate is a successful call carrying an
error, not a service problem. A verdict that is *false* is neither: it is an answer,
and `verifyConstraint` returns it.

## Capability negotiation

`Connection.open` calls `GetServerInfo` once and keeps what it reported.
Negotiation is on the advertised **names** — the constants on `Capabilities`, such
as `EVALUATE_SUBJECT`, `FEATURE_VALUES`, `STRICT_CONFORMANCE`, `INLINE_LANGUAGE`,
`PARSE_SOURCES`, `QUERY`, `QUERY_ORDER_BY`, `DOCUMENT_QUERY`, `RENDER_DOCUMENT`,
`RENDER_DOCUMENT_HTML` —
never on the version string:

```java
connection.capabilities().require(Capabilities.FEATURE_VALUES);
if (connection.capabilities().has(Capabilities.ENUM_VALUES)) { }
```

An exact `Rational` sent as an input, argument or document binding crosses as
`rationalValue` to a service advertising `RATIONAL_VALUES`, one a double holds
(`Rational.of(1, 4)`) included, and the service reads it as that Rational; a
`RealValue` is always a binary64 Real. To a service without the capability a
Rational a double holds is sent as that `realValue` and any other is refused
before the call. An answered Rational is canonical: one a double holds arrives as
a `RealValue`.

The client checks before a gated call rather than relying on the refusal, because
a capability that only describes how a response is *populated* omits its fields
instead of failing, and a call that relied on failure alone would read an answer
computed without them.

## The service binary

Resolution is `ConnectionOptions.binaryPath(...)`, then `$OPENSYSML_GRPC_BINARY`,
then `~/.opensysml/bin/sysml-grpc` — the cache the Python, Node and Rust clients
share, read and written in the same format — then `$PATH`.
`downloadVersion("v0.3.0")` or `"latest"` installs a release into that cache, and
**no version means no download**: without one the client only runs what is already
there. A download must match either the digest pinned in the jar's
`release-digests.json` or the release's sigstore-signed `SHA256SUMS.txt`, verified
against the release pipeline's own identity; a release with neither is refused
rather than trusted from the checksum served beside it.
[client/java/README.md](../../client/java/README.md) states the trust model, its
opt-out and its limitations in full.

## What the client does not do

Deliberately out of scope, rather than half-implemented: **generated
model-ergonomics types** — no code generation from a model into Java classes.
There is no public wrapper for `GetInstance` and no public raw call. The generated messages stay
what they are — `org.openmbee.opensysml.proto` carries every request and
response the service speaks, but no public call sends one directly: the
transport that would is `org.openmbee.opensysml.internal`, which is internal and
not a compatibility promise.

## Conformance

`opensysml-conformance` runs the language-neutral scenarios **through the public
API** and writes the report shape `tools/cmd/conformance` writes; `mvn -f
client/java/pom.xml test` is what CI runs. Of 166 scenarios, 161 run and pass over
both `connect` and `connect-json`, and 5 are skipped — the requests the public API
cannot express: a
`ParseFile` naming no source, a `Query` with both a structured and an OSLC query or
a comparison with no operator, and an `EvaluateCalc` argument the client's own
`Value` reader would refuse. gRPC is not run at all: this client does not speak it. `-mutate` corrupts
every answer before it is compared, and a test asserts each corruption is caught,
which is what keeps the run from being vacuous.
