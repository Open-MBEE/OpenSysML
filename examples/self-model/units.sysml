// The units the other files do not describe in their own terms: one part def for each
// Go package under internal/ that carries no stage, engine, surface or oracle of its own.
// ../self_model_layers_test.go fails when a package of the module is named by no unit.
package OpenSysMLUnits {
    private import ScalarValues::*;
    private import OpenSysMLArtifacts::CodeUnit;

    // --- Syntax ----------------------------------------------------------

    part def NamespaceMerger :> CodeUnit {
        doc /* Folds a namespace declaration stated again into the same-named declaration a document
         * already holds.
         */
        attribute :>> goPackage = "internal/syntax/nsmerge";
    }

    part def SemanticTokenVocabulary :> CodeUnit {
        doc /* The semantic-token classes and modifiers, the lexical half of the classification, and
         * the relative UTF-16 encoding the Language Server Protocol transmits.
         */
        attribute :>> goPackage = "internal/syntax/semtok";
    }

    // --- Semantic --------------------------------------------------------

    part def DerivedProperties :> CodeUnit {
        doc /* Evaluates the derived SysML and KerML metamodel properties over a resolved model. */
        attribute :>> goPackage = "internal/semantic/metamodel";
    }

    part def QualifiedNamer :> CodeUnit {
        doc /* Derives the qualified names the export, the query API and the symbol facts share: a
         * declared name per segment, @N for an unnamed member.
         */
        attribute :>> goPackage = "internal/semantic/naming";
    }

    // --- Lowered forms ---------------------------------------------------

    part def ExecutionIdentity :> CodeUnit {
        doc /* The identity every lowered record carries independent of the syntax tree, assigned by
         * lowering and read by the executors.
         */
        attribute :>> goPackage = "internal/ir/program";
    }

    part def ClosedBehaviorForm :> CodeUnit {
        doc /* The closed form of a lowered action or state machine: tables whose every reference is
         * an index into a table of the same artifact, with its canonical encoding and digest.
         */
        attribute :>> goPackage = "internal/ir/bir";
    }

    part def PictureFiles :> CodeUnit {
        doc /* Tells what picture some bytes are and the file name to write them under. */
        attribute :>> goPackage = "internal/ir/imagefile";
    }

    part def Subprocesses :> CodeUnit {
        doc /* Runs external tool process trees and bounds the output kept in memory. */
        attribute :>> goPackage = "internal/ir/subprocess";
    }

    part def DiagramLayout :> CodeUnit {
        doc /* Places the nodes of a drawing with Graphviz's layered engine and reads back the boxes
         * it settles on.
         */
        attribute :>> goPackage = "internal/ir/view/layout";
    }

    part def EdgeRouter :> CodeUnit {
        doc /* Routes a rendering's edges orthogonally around its boxes with libavoid, run in-process
         * as WebAssembly.
         */
        attribute :>> goPackage = "internal/ir/view/route";
    }

    part def RecordedMarkupConverter :> CodeUnit {
        doc /* Stands in for the AsciiDoc converter in tests, answering each body from a recording. */
        attribute :>> goPackage = "internal/ir/docplan/markup/markuptest";
    }

    // --- Checking --------------------------------------------------------

    part def DiagnosticCodes :> CodeUnit {
        doc /* The registry of every diagnostic code, with the rule it names, how to satisfy it and
         * the specification clause behind it; the diagnostics reference is generated from it.
         */
        attribute :>> goPackage = "internal/check/codes";
    }

    part def PassFramework :> CodeUnit {
        doc /* The framework a validation pass is written against: its context, scopes and shared
         * helpers.
         */
        attribute :>> goPackage = "internal/check/passes/kit";
    }

    part def BehaviorPasses :> CodeUnit {
        doc /* The validation passes over state machines, successions and control nodes. */
        attribute :>> goPackage = "internal/check/passes/behavior";
    }

    part def DiagramPasses :> CodeUnit {
        doc /* The validation passes over view renderings and diagram layout annotations. */
        attribute :>> goPackage = "internal/check/passes/diagram";
    }

    part def DocumentPasses :> CodeUnit {
        doc /* The validation passes over document definitions and queries. */
        attribute :>> goPackage = "internal/check/passes/document";
    }

    part def IdentityPass :> CodeUnit {
        doc /* The validation pass over declared element identities and the workspace-wide gather it
         * reads.
         */
        attribute :>> goPackage = "internal/check/passes/identity";
    }

    // --- Execution -------------------------------------------------------

    part def EngineAssembly :> CodeUnit {
        doc /* Assembles the registry of every analysis engine the build knows, the framework's own
         * and those it cannot import.
         */
        attribute :>> goPackage = "internal/exec/engines";
    }

    part def EngineWire :> CodeUnit {
        doc /* The JSON-RPC 2.0 messages an external engine and the host exchange over standard input
         * and output, one per line.
         */
        attribute :>> goPackage = "internal/exec/analysis/enginewire";
    }

    part def ModelForms :> CodeUnit {
        doc /* The forms of a model an external engine reads: its sources, and the versioned graphs
         * form of the lowered action and state graphs.
         */
        attribute :>> goPackage = "internal/exec/analysis/modelform";
    }

    part def RunRecorder :> CodeUnit {
        doc /* Generates the declarations that record an analysis run, a sweep or a Monte-Carlo
         * sample into the model it ran on.
         */
        attribute :>> goPackage = "internal/exec/analysis/record";
    }

    part def FmuReader :> CodeUnit {
        doc /* Reads the description of a Functional Mock-up Unit and computes a tool-annotated calc
         * or action by handing the FMU to the runner the operator names.
         */
        attribute :>> goPackage = "internal/exec/fmi";
    }

    part def HostCapabilities :> CodeUnit {
        doc /* Reports what the host a build runs on can do beyond the language, so an absent
         * capability is named.
         */
        attribute :>> goPackage = "internal/exec/hostcap";
    }

    part def DataReader :> CodeUnit {
        doc /* Reads CSV, TSV, JSON and JSON Lines into the feature values a row assigns to a model
         * element.
         */
        attribute :>> goPackage = "internal/exec/ingest";
    }

    part def ProgressAnalysis :> CodeUnit {
        doc /* Finds stalled obligations in an observed transition graph. */
        attribute :>> goPackage = "internal/exec/internal/progress";
    }

    part def ObjectReferences :> CodeUnit {
        doc /* Reads the references every surface names a held object by, and walks such a path
         * through the object's feature values.
         */
        attribute :>> goPackage = "internal/exec/objref";
    }

    part def RunRenderings :> CodeUnit {
        doc /* Renders a recorded execution run as a timeline or a sequence. */
        attribute :>> goPackage = "internal/exec/runtrace";
    }

    part def ResultSidecar :> CodeUnit {
        doc /* The schema of the result sidecar a SysML v1 migration writes and the comparison of a
         * migrated run with its tool's stored runs reads.
         */
        attribute :>> goPackage = "internal/exec/simresults";
    }

    part def SmtTransitionSystem :> CodeUnit {
        doc /* An action's token flow as a transition relation over SMT terms, queried for a
         * violation or deadlock within a bound of moves, every witness replayed.
         */
        attribute :>> goPackage = "internal/exec/smt";
    }

    part def SweepPlanner :> CodeUnit {
        doc /* The plan, rows and worker queue of a parameter sweep or a Monte-Carlo run. */
        attribute :>> goPackage = "internal/exec/sweep";
    }

    // --- Translation -----------------------------------------------------

    part def Converter :> CodeUnit {
        doc /* Names the formats a model is read from and written to and drives each conversion. */
        attribute :>> goPackage = "internal/translate/convert";
    }

    part def DeferredSignalEncoding :> CodeUnit {
        doc /* Writes the standard SysML v2 encoding of a deferred signal: a buffer item, an
         * accepting do action and a resending exit action.
         */
        attribute :>> goPackage = "internal/translate/deferred";
    }

    part def ElementIdBook :> CodeUnit {
        doc /* Addresses a model's elements by the ids its element form writes, one book per model
         * for lookups and renderings alike.
         */
        attribute :>> goPackage = "internal/translate/elementids";
    }

    part def MetamodelOperations :> CodeUnit {
        doc /* Evaluates the operations the KerML and SysML metamodels declare, by their specified
         * bodies, over a model read through its specification-named properties.
         */
        attribute :>> goPackage = "internal/translate/metaops";
    }

    part def FileNamer :> CodeUnit {
        doc /* Fits the file names derived from qualified names into what every common filesystem
         * takes, and keeps a set of them apart.
         */
        attribute :>> goPackage = "internal/translate/filename";
    }

    part def FmuImporter :> CodeUnit {
        doc /* Writes the notation an FMU imports as: a calc def computed by the fmi tool, with the
         * FMU's parameters, inputs and outputs as members.
         */
        attribute :>> goPackage = "internal/translate/fmi";
    }

    part def ModelSync :> CodeUnit {
        doc /* What a sync with a repository shares: reading a model as the graph it compares,
         * cutting it at one element, and applying a change set.
         */
        attribute :>> goPackage = "internal/translate/interop/modelsync";
    }

    part def SysmlApiClient :> CodeUnit {
        doc /* Drives any server speaking the standard SysML v2 API: its projects, branches, commits
         * and elements.
         */
        attribute :>> goPackage = "internal/translate/interop/sysmlapi";
    }

    part def MtipReader :> CodeUnit {
        doc /* Reads the diagram records of an Open-MBEE MTIP export, so a SysML v1 migration can lay
         * out the views it writes.
         */
        attribute :>> goPackage = "internal/translate/mtip";
    }

    part def EcoreReader :> CodeUnit {
        doc /* Reads the classes, properties and enumerations of the SysML v2 metamodel out of its
         * Ecore model.
         */
        attribute :>> goPackage = "internal/translate/rdf/ecore";
    }

    part def MetamodelTerms :> CodeUnit {
        doc /* The SysML v2 metamodel term table generated from the Ecore model, and the domain and
         * range check built on it.
         */
        attribute :>> goPackage = "internal/translate/rdf/ontology";
    }

    part def XmiParser :> CodeUnit {
        doc /* Parses an XMI document into an immutable element tree indexed by xmi:id. */
        attribute :>> goPackage = "internal/translate/xmi";
    }

    part def SysmlV1Reader :> CodeUnit {
        doc /* Interprets an XMI element tree as the UML model with stereotype applications that
         * SysML v1 tools export.
         */
        attribute :>> goPackage = "internal/translate/xmi/sysmlv1";
    }

    // --- Documents -------------------------------------------------------

    part def DocumentSet :> CodeUnit {
        doc /* Renders one document of a model's set end to end, for the service, the engine and the
         * workspace alike.
         */
        attribute :>> goPackage = "internal/doc/docset";
    }

    part def QueryElementIds :> CodeUnit {
        doc /* Gives queries and renderings the elementId a conversion writes for each element, in
         * the binaries that link it.
         */
        attribute :>> goPackage = "internal/doc/queryexec/elementids";
    }

    part def QueryTranslator :> CodeUnit {
        doc /* Compiles OSLC Query text and the SysML v2 API Query into document-query plans. */
        attribute :>> goPackage = "internal/doc/querytranslate";
    }

    // --- Workspace -------------------------------------------------------

    part def DataImport :> CodeUnit {
        doc /* Lowers the rows of a data file to the edits that set the feature values they assign. */
        attribute :>> goPackage = "internal/workspace/dataimport";
    }

    part def EnvironmentVariables :> CodeUnit {
        doc /* Resolves the OPENSYSML_ environment variables, falling back to their legacy SYSML_
         * names.
         */
        attribute :>> goPackage = "internal/workspace/envvar";
    }

    part def WorkspaceDocuments :> CodeUnit {
        doc /* Renders a workspace's document definitions, so the workspace model links neither the
         * document evaluator nor the runtime.
         */
        attribute :>> goPackage = "internal/workspace/modeldoc";
    }

    part def WorkspaceRuntimes :> CodeUnit {
        doc /* Builds execution runtimes over a workspace's documents, so the workspace model does
         * not link the runtime.
         */
        attribute :>> goPackage = "internal/workspace/modelrt";
    }

    part def NotebookReader :> CodeUnit {
        doc /* Reads the code cells of a Jupyter notebook, so a model written in one loads where a
         * model file does.
         */
        attribute :>> goPackage = "internal/workspace/notebook";
    }

    part def ReleaseReference :> CodeUnit {
        doc /* Looks up one OMG release's metamodel and standard library, each answer with the
         * release and upstream source it was read from.
         */
        attribute :>> goPackage = "internal/workspace/reference";
    }

    part def SelfCheck :> CodeUnit {
        doc /* Applies the reflective validation constraints, and those of any rule packages, to
         * every element of a model.
         */
        attribute :>> goPackage = "internal/workspace/selfcheck";
    }

    // --- Front ends ------------------------------------------------------

    part def BuildInfo :> CodeUnit {
        doc /* Resolves what a binary reports about its own build: version, commit, build time and Go
         * version.
         */
        attribute :>> goPackage = "internal/frontend/buildinfo";
    }

    part def AccessGuard :> CodeUnit {
        doc /* Whom a bearer credential speaks for, and that a listener off loopback requires one. */
        attribute :>> goPackage = "internal/frontend/guard";
    }

    part def AccessKeys :> CodeUnit {
        doc /* Authenticates the access keys a service hands out, checked against a file of hashed
         * records.
         */
        attribute :>> goPackage = "internal/frontend/guard/apikey";
    }

    part def GuardFlags :> CodeUnit {
        doc /* Declares the command-line flags that configure a service's authenticators, so every
         * command reads the same ones.
         */
        attribute :>> goPackage = "internal/frontend/guard/flags";
    }

    part def OidcTokens :> CodeUnit {
        doc /* Authenticates the access tokens an OpenID provider issues. */
        attribute :>> goPackage = "internal/frontend/guard/oidc";
    }

    part def JsonRpcFraming :> CodeUnit {
        doc /* Content-Length-delimited frames carrying JSON-RPC 2.0 bodies over a pipe, with the
         * gRPC status codes numbering a refused call.
         */
        attribute :>> goPackage = "internal/frontend/jsonrpc";
    }

    part def McpToolCatalog :> CodeUnit {
        doc /* The one list of the tools the MCP server serves: each tool's name, group, the RPC and
         * CLI operation it stands for, and a summary.
         */
        attribute :>> goPackage = "internal/frontend/mcp/catalog";
    }

    part def McpWorkspaceTools :> CodeUnit {
        doc /* The language server's workspace as MCP tools: documents, diagnostics, navigation,
         * editing and rendering.
         */
        attribute :>> goPackage = "internal/frontend/mcp/lsptools";
    }

    part def McpRuntimeTools :> CodeUnit {
        doc /* The one-shot operations of the model service as MCP tools, each tool one RPC with the
         * RPC's contract.
         */
        attribute :>> goPackage = "internal/frontend/mcp/runtimetools";
    }

    part def McpSessionTools :> CodeUnit {
        doc /* Named REPL sessions as MCP tools, keeping a model, its instances and a running
         * behavior across calls.
         */
        attribute :>> goPackage = "internal/frontend/mcp/sessiontools";
    }

    part def McpToolkit :> CodeUnit {
        doc /* What every MCP tool group shares: the annotations a tool declares and the coordinate
         * conventions of its arguments.
         */
        attribute :>> goPackage = "internal/frontend/mcp/toolkit";
    }

    part def ProtoConversion :> CodeUnit {
        doc /* Converts between the runtime's values and instances and the protobuf messages of the
         * API.
         */
        attribute :>> goPackage = "internal/frontend/protoconv";
    }

    part def ReplExtensions :> CodeUnit {
        doc /* Where REPL features that need a translator or a transport register themselves, so a
         * bare REPL links neither.
         */
        attribute :>> goPackage = "internal/frontend/repl/replext";
    }

    part def ReplExtensionSet :> CodeUnit {
        doc /* Links every REPL extension, so a REPL built with it serves every command. */
        attribute :>> goPackage = "internal/frontend/repl/replext/all";
    }

    part def ReplGraphviz :> CodeUnit {
        doc /* Registers the drawer the REPL's document rendering draws DOT diagrams with. */
        attribute :>> goPackage = "internal/frontend/repl/replext/graphviz";
    }

    part def ReplInstanceGraph :> CodeUnit {
        doc /* Registers the REPL's object graph written as the API's Instantiate response. */
        attribute :>> goPackage = "internal/frontend/repl/replext/instancegraph";
    }

    part def ReplNotation :> CodeUnit {
        doc /* Registers the REPL's printing and saving of the session's model, as notation or
         * converted by file name.
         */
        attribute :>> goPackage = "internal/frontend/repl/replext/notation";
    }

    part def ReplPositionalNamer :> CodeUnit {
        doc /* Registers the namer that names the unnamed members of a query as the export and the
         * symbol facts do.
         */
        attribute :>> goPackage = "internal/frontend/repl/replext/positional";
    }

    part def ReplRepository :> CodeUnit {
        doc /* Links the REPL's repository commands to a SysML v2 API server. */
        attribute :>> goPackage = "internal/frontend/repl/replext/repository";
    }

    part def JunitReport :> CodeUnit {
        doc /* Renders test results as the JUnit XML that CI systems show as test reports. */
        attribute :>> goPackage = "internal/frontend/report/junit";
    }

    part def SarifReport :> CodeUnit {
        doc /* Renders findings as the SARIF 2.1.0 that code-scanning services ingest. */
        attribute :>> goPackage = "internal/frontend/report/sarif";
    }

    part def SarifSchemaCheck :> CodeUnit {
        doc /* Validates SARIF documents against the SARIF 2.1.0 schema in a writer's tests. */
        attribute :>> goPackage = "internal/frontend/report/sarif/sariftest";
    }

    part def SymbolFacts :> CodeUnit {
        doc /* The facts the services report about a symbol: its type, attributes, bounds, members
         * and metadata.
         */
        attribute :>> goPackage = "internal/frontend/symbolfacts";
    }

    part def SymbolElementForm :> CodeUnit {
        doc /* Gives the symbol facts the exporter's element form ids, in the front ends that link
         * the exporter.
         */
        attribute :>> goPackage = "internal/frontend/symbolfacts/elementform";
    }

    part def CommandUsage :> CodeUnit {
        doc /* A command's help as data, so the help a binary prints and its man page are rendered
         * from one source.
         */
        attribute :>> goPackage = "internal/frontend/usage";
    }
}
