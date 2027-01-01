// The only copy of the layer table: the layers, the layers each may import, and the layer of every Go
// package under internal/ and cmd/ and of those they import from api/ and client/; tests/hygiene/layering_test.go reads it.
package OpenSysMLLayers {
    private import ScalarValues::*;

    // A layer imports only the layers it names, its own included.
    part def Layer {
        attribute directory : String;
        attribute mayImport : String;
    }

    // One Go package, named by its path from the module root.
    part def GoPackage;

    part def LayeredCodebase {
        part syntaxLayer : Layer {
            doc /* Source files and spans, diagnostics, the lexer, the parser, the immutable tree and its formatter. */
            attribute :>> directory = "internal/syntax";
            attribute :>> mayImport = "syntax";
            part 'internal/syntax/ast' : GoPackage;
            part 'internal/syntax/ast/astcodec' : GoPackage;
            part 'internal/syntax/diag' : GoPackage;
            part 'internal/syntax/format' : GoPackage;
            part 'internal/syntax/lexer' : GoPackage;
            part 'internal/syntax/nsmerge' : GoPackage;
            part 'internal/syntax/pack' : GoPackage;
            part 'internal/syntax/parser' : GoPackage;
            part 'internal/syntax/semtok' : GoPackage;
            part 'internal/syntax/source' : GoPackage;
        }
        part semanticLayer : Layer {
            doc /* Symbol tables, name resolution, suggestions, derived semantics, identity and queries over the tree. */
            attribute :>> directory = "internal/semantic";
            attribute :>> mayImport = "syntax, semantic";
            part 'internal/semantic/highlight' : GoPackage;
            part 'internal/semantic/identity' : GoPackage;
            part 'internal/semantic/metamodel' : GoPackage;
            part 'internal/semantic/naming' : GoPackage;
            part 'internal/semantic/query' : GoPackage;
            part 'internal/semantic/resolve' : GoPackage;
            part 'internal/semantic/semantics' : GoPackage;
            part 'internal/semantic/suggest' : GoPackage;
            part 'internal/semantic/symbols' : GoPackage;
        }
        part irLayer : Layer {
            doc /* The lowered execution IR, query and document plans, and views. */
            attribute :>> directory = "internal/ir";
            attribute :>> mayImport = "syntax, semantic, ir";
            part 'internal/ir/bir' : GoPackage;
            part 'internal/ir/docplan' : GoPackage;
            part 'internal/ir/docplan/markup' : GoPackage;
            part 'internal/ir/docplan/markup/markuptest' : GoPackage;
            part 'internal/ir/imagefile' : GoPackage;
            part 'internal/ir/lower' : GoPackage;
            part 'internal/ir/program' : GoPackage;
            part 'internal/ir/queryplan' : GoPackage;
            part 'internal/ir/subprocess' : GoPackage;
            part 'internal/ir/view' : GoPackage;
            part 'internal/ir/view/layout' : GoPackage;
            part 'internal/ir/view/route' : GoPackage;
        }
        part checkLayer : Layer {
            doc /* The tiered validation passes and the source edits they offer. */
            attribute :>> directory = "internal/check";
            attribute :>> mayImport = "syntax, semantic, ir, check";
            part 'internal/check/codes' : GoPackage;
            part 'internal/check/edit' : GoPackage;
            part 'internal/check/passes' : GoPackage;
            part 'internal/check/passes/behavior' : GoPackage;
            part 'internal/check/passes/diagram' : GoPackage;
            part 'internal/check/passes/document' : GoPackage;
            part 'internal/check/passes/identity' : GoPackage;
            part 'internal/check/passes/kit' : GoPackage;
            part 'internal/check/workspace' : GoPackage;
        }
        part execLayer : Layer {
            doc /* The execution engine, SMT solving and the analysis framework with its engines. */
            attribute :>> directory = "internal/exec";
            attribute :>> mayImport = "syntax, semantic, ir, exec";
            part 'internal/exec/analysis' : GoPackage;
            part 'internal/exec/analysis/enginewire' : GoPackage;
            part 'internal/exec/analysis/modelform' : GoPackage;
            part 'internal/exec/analysis/record' : GoPackage;
            part 'internal/exec/engines' : GoPackage;
            part 'internal/exec/fmi' : GoPackage;
            part 'internal/exec/hostcap' : GoPackage;
            part 'internal/exec/ingest' : GoPackage;
            part 'internal/exec/internal/progress' : GoPackage;
            part 'internal/exec/objref' : GoPackage;
            part 'internal/exec/runtime' : GoPackage;
            part 'internal/exec/runtrace' : GoPackage;
            part 'internal/exec/simresults' : GoPackage;
            part 'internal/exec/smt' : GoPackage;
            part 'internal/exec/solve' : GoPackage;
            part 'internal/exec/sweep' : GoPackage;
        }
        part translateLayer : Layer {
            doc /* RDF, XMI and notation conversion, code generation and interoperation. */
            attribute :>> directory = "internal/translate";
            attribute :>> mayImport = "syntax, semantic, ir, exec, translate";
            part 'internal/translate/codegen' : GoPackage;
            part 'internal/translate/convert' : GoPackage;
            part 'internal/translate/deferred' : GoPackage;
            part 'internal/translate/elementids' : GoPackage;
            part 'internal/translate/export' : GoPackage;
            part 'internal/translate/filename' : GoPackage;
            part 'internal/translate/fmi' : GoPackage;
            part 'internal/translate/interop/flexo' : GoPackage;
            part 'internal/translate/interop/modelsync' : GoPackage;
            part 'internal/translate/interop/reposync' : GoPackage;
            part 'internal/translate/interop/sysmlapi' : GoPackage;
            part 'internal/translate/interop/writethrough' : GoPackage;
            part 'internal/translate/migrate' : GoPackage;
            part 'internal/translate/mtip' : GoPackage;
            part 'internal/translate/rdf' : GoPackage;
            part 'internal/translate/rdf/ecore' : GoPackage;
            part 'internal/translate/rdf/ontology' : GoPackage;
            part 'internal/translate/xmi' : GoPackage;
            part 'internal/translate/xmi/sysmlv1' : GoPackage;
        }
        part docLayer : Layer {
            doc /* Query execution, the document tree and its Markdown, HTML and PDF backends. */
            attribute :>> directory = "internal/doc";
            attribute :>> mayImport = "syntax, semantic, ir, exec, translate, doc";
            part 'internal/doc/docir' : GoPackage;
            part 'internal/doc/docpdf' : GoPackage;
            part 'internal/doc/docrender' : GoPackage;
            part 'internal/doc/docset' : GoPackage;
            part 'internal/doc/queryexec' : GoPackage;
            part 'internal/doc/queryexec/elementids' : GoPackage;
            part 'internal/doc/querytranslate' : GoPackage;
        }
        part workspaceLayer : Layer {
            doc /* Workspace and document management, the bundled libraries, project files and environment variables. */
            attribute :>> directory = "internal/workspace";
            attribute :>> mayImport = "syntax, semantic, ir, check, exec, translate, doc, workspace";
            part 'internal/workspace/dataimport' : GoPackage;
            part 'internal/workspace/envvar' : GoPackage;
            part 'internal/workspace/libs' : GoPackage;
            part 'internal/workspace/libs/errata' : GoPackage;
            part 'internal/workspace/model' : GoPackage;
            part 'internal/workspace/modeldoc' : GoPackage;
            part 'internal/workspace/modelrt' : GoPackage;
            part 'internal/workspace/notebook' : GoPackage;
            part 'internal/workspace/editorconfig' : GoPackage;
            part 'internal/workspace/project' : GoPackage;
            part 'internal/workspace/reference' : GoPackage;
            part 'internal/workspace/selfcheck' : GoPackage;
        }
        part frontendLayer : Layer {
            doc /* The REPL, LSP, gRPC, stdio and MCP transports, the commands under cmd/ that serve them, and the generated wire contract and Go client they import. */
            attribute :>> directory = "internal/frontend";
            attribute :>> mayImport = "syntax, semantic, ir, check, exec, translate, doc, workspace, frontend";
            part 'api/proto' : GoPackage;
            part 'api/proto/protoconnect' : GoPackage;
            part 'client/opensysml' : GoPackage;
            part 'cmd/sysml' : GoPackage;
            part 'cmd/sysml-core' : GoPackage;
            part 'cmd/sysml-engine' : GoPackage;
            part 'cmd/sysml-grpc' : GoPackage;
            part 'cmd/sysml-jupyter-kernel' : GoPackage;
            part 'cmd/sysml-lsp' : GoPackage;
            part 'cmd/sysml-mcp' : GoPackage;
            part 'cmd/sysml-syntax' : GoPackage;
            part 'cmd/sysml-wasm' : GoPackage;
            part 'internal/frontend/buildinfo' : GoPackage;
            part 'internal/frontend/combined' : GoPackage;
            part 'internal/frontend/core' : GoPackage;
            part 'internal/frontend/engine' : GoPackage;
            part 'internal/frontend/grpc' : GoPackage;
            part 'internal/frontend/guard' : GoPackage;
            part 'internal/frontend/guard/apikey' : GoPackage;
            part 'internal/frontend/guard/flags' : GoPackage;
            part 'internal/frontend/guard/oidc' : GoPackage;
            part 'internal/frontend/jsonrpc' : GoPackage;
            part 'internal/frontend/jupyter' : GoPackage;
            part 'internal/frontend/lsp' : GoPackage;
            part 'internal/frontend/mcp' : GoPackage;
            part 'internal/frontend/mcp/catalog' : GoPackage;
            part 'internal/frontend/mcp/lsptools' : GoPackage;
            part 'internal/frontend/mcp/runtimetools' : GoPackage;
            part 'internal/frontend/mcp/sessiontools' : GoPackage;
            part 'internal/frontend/mcp/toolkit' : GoPackage;
            part 'internal/frontend/protoconv' : GoPackage;
            part 'internal/frontend/repl' : GoPackage;
            part 'internal/frontend/repl/replext' : GoPackage;
            part 'internal/frontend/repl/replext/all' : GoPackage;
            part 'internal/frontend/repl/replext/graphviz' : GoPackage;
            part 'internal/frontend/repl/replext/instancegraph' : GoPackage;
            part 'internal/frontend/repl/replext/notation' : GoPackage;
            part 'internal/frontend/repl/replext/positional' : GoPackage;
            part 'internal/frontend/repl/replext/repository' : GoPackage;
            part 'internal/frontend/report/junit' : GoPackage;
            part 'internal/frontend/report/sarif' : GoPackage;
            part 'internal/frontend/report/sarif/sariftest' : GoPackage;
            part 'internal/frontend/stdiorpc' : GoPackage;
            part 'internal/frontend/symbolfacts' : GoPackage;
            part 'internal/frontend/symbolfacts/elementform' : GoPackage;
            part 'internal/frontend/syntax' : GoPackage;
            part 'internal/frontend/usage' : GoPackage;
        }
    }

    part codebase : LayeredCodebase;
}
