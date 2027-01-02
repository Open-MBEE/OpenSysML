// The only copy of the layer table: the layers, the layers each may import, the layer of every Go
// package, and the imports excepted from the rule. conformance.sysml holds the built import graph to it.
package OpenSysMLLayers {
    private import ScalarValues::*;

    // One Go package, named by its path from the module root.
    part def GoPackage {
        attribute path : String;
    }

    // A layer imports only the layers it names, its own included.
    part def Layer {
        attribute directory : String;
        ref mayImport : Layer[1..*];
        part packages : GoPackage[*];
    }

    part def LayeredCodebase {
        part layers : Layer[9];

        // An import is written `importer -> imported`, both paths from the module root.

        doc toleratedDoc /* The imports the layers do not permit and that still exist. One that is gone
         * moves to removed, so this list only shrinks.
         */
        attribute tolerated : String[*] = (
            "internal/exec/analysis/modelform -> internal/workspace/libs",
            "internal/translate/codegen -> internal/check/passes",
            "internal/translate/export -> internal/workspace/libs",
            "internal/translate/export -> internal/check/passes",
            "internal/semantic/identity -> internal/translate/rdf",
            "internal/translate/migrate -> internal/workspace/libs",
            "internal/exec/runtime -> internal/workspace/envvar"
        );

        doc removedDoc /* The imports the layering took out. Reintroducing one fails even where the layers
         * would permit it.
         */
        attribute removed : String[*] = (
            "internal/exec/analysis -> internal/translate/export",
            "internal/exec/analysis -> internal/syntax/ast",
            "internal/exec/analysis/enginewire -> internal/translate/export",
            "internal/translate/export -> internal/translate/migrate",
            "internal/translate/export -> internal/exec/runtime",
            "internal/translate/export -> internal/ir/lower",
            "internal/workspace/model -> internal/exec/runtime",
            "internal/workspace/model -> internal/doc/queryexec",
            "internal/workspace/model -> internal/doc/docir",
            "internal/workspace/model -> internal/doc/docrender",
            "internal/workspace/model -> internal/translate/filename",
            "internal/check/passes/kit -> internal/check/passes",
            "internal/check/passes/document -> internal/check/passes",
            "internal/check/passes/diagram -> internal/check/passes",
            "internal/check/passes/identity -> internal/check/passes",
            "internal/check/passes/identity -> internal/translate/rdf",
            "internal/check/passes/behavior -> internal/check/passes",
            "internal/exec/runtime -> internal/syntax/parser",
            "internal/exec/runtime -> internal/check/passes",
            "internal/semantic/query -> internal/translate/rdf",
            "internal/frontend/repl -> internal/frontend/grpc",
            "internal/ir/program -> internal/syntax/ast",
            "internal/ir/bir -> internal/syntax/ast",
            "internal/ir/bir -> internal/syntax/source",
            "internal/ir/bir -> internal/semantic/symbols",
            "internal/ir/bir -> internal/semantic/semantics",
            "internal/ir/bir -> internal/ir/program",
            "internal/ir/bir -> internal/ir/lower",
            "internal/exec/smt -> internal/syntax/ast",
            "internal/exec/solve -> internal/syntax/ast",
            "internal/exec/analysis/modelform -> internal/syntax/ast",
            "internal/exec/sweep -> internal/syntax/ast"
        );

        part syntaxLayer :> layers {
            doc /* Source files and spans, diagnostics, the lexer, the parser, the immutable tree and its formatter. */
            attribute :>> directory = "internal/syntax";
            ref :>> mayImport = syntaxLayer;
            part 'internal/syntax/ast' :> packages { :>> path = "internal/syntax/ast"; }
            part 'internal/syntax/ast/astcodec' :> packages { :>> path = "internal/syntax/ast/astcodec"; }
            part 'internal/syntax/diag' :> packages { :>> path = "internal/syntax/diag"; }
            part 'internal/syntax/format' :> packages { :>> path = "internal/syntax/format"; }
            part 'internal/syntax/lexer' :> packages { :>> path = "internal/syntax/lexer"; }
            part 'internal/syntax/nsmerge' :> packages { :>> path = "internal/syntax/nsmerge"; }
            part 'internal/syntax/pack' :> packages { :>> path = "internal/syntax/pack"; }
            part 'internal/syntax/parser' :> packages { :>> path = "internal/syntax/parser"; }
            part 'internal/syntax/semtok' :> packages { :>> path = "internal/syntax/semtok"; }
            part 'internal/syntax/source' :> packages { :>> path = "internal/syntax/source"; }
        }
        part semanticLayer :> layers {
            doc /* Symbol tables, name resolution, suggestions, derived semantics, identity and queries over the tree. */
            attribute :>> directory = "internal/semantic";
            ref :>> mayImport = (syntaxLayer, semanticLayer);
            part 'internal/semantic/highlight' :> packages { :>> path = "internal/semantic/highlight"; }
            part 'internal/semantic/identity' :> packages { :>> path = "internal/semantic/identity"; }
            part 'internal/semantic/metamodel' :> packages { :>> path = "internal/semantic/metamodel"; }
            part 'internal/semantic/naming' :> packages { :>> path = "internal/semantic/naming"; }
            part 'internal/semantic/query' :> packages { :>> path = "internal/semantic/query"; }
            part 'internal/semantic/resolve' :> packages { :>> path = "internal/semantic/resolve"; }
            part 'internal/semantic/semantics' :> packages { :>> path = "internal/semantic/semantics"; }
            part 'internal/semantic/suggest' :> packages { :>> path = "internal/semantic/suggest"; }
            part 'internal/semantic/symbols' :> packages { :>> path = "internal/semantic/symbols"; }
        }
        part irLayer :> layers {
            doc /* The lowered execution IR, query and document plans, and views. */
            attribute :>> directory = "internal/ir";
            ref :>> mayImport = (syntaxLayer, semanticLayer, irLayer);
            part 'internal/ir/bir' :> packages { :>> path = "internal/ir/bir"; }
            part 'internal/ir/docplan' :> packages { :>> path = "internal/ir/docplan"; }
            part 'internal/ir/docplan/markup' :> packages { :>> path = "internal/ir/docplan/markup"; }
            part 'internal/ir/docplan/markup/markuptest' :> packages { :>> path = "internal/ir/docplan/markup/markuptest"; }
            part 'internal/ir/imagefile' :> packages { :>> path = "internal/ir/imagefile"; }
            part 'internal/ir/lower' :> packages { :>> path = "internal/ir/lower"; }
            part 'internal/ir/program' :> packages { :>> path = "internal/ir/program"; }
            part 'internal/ir/queryplan' :> packages { :>> path = "internal/ir/queryplan"; }
            part 'internal/ir/subprocess' :> packages { :>> path = "internal/ir/subprocess"; }
            part 'internal/ir/view' :> packages { :>> path = "internal/ir/view"; }
            part 'internal/ir/view/layout' :> packages { :>> path = "internal/ir/view/layout"; }
            part 'internal/ir/view/route' :> packages { :>> path = "internal/ir/view/route"; }
        }
        part checkLayer :> layers {
            doc /* The tiered validation passes and the source edits they offer. */
            attribute :>> directory = "internal/check";
            ref :>> mayImport = (syntaxLayer, semanticLayer, irLayer, checkLayer);
            part 'internal/check/codes' :> packages { :>> path = "internal/check/codes"; }
            part 'internal/check/edit' :> packages { :>> path = "internal/check/edit"; }
            part 'internal/check/passes' :> packages { :>> path = "internal/check/passes"; }
            part 'internal/check/passes/behavior' :> packages { :>> path = "internal/check/passes/behavior"; }
            part 'internal/check/passes/diagram' :> packages { :>> path = "internal/check/passes/diagram"; }
            part 'internal/check/passes/document' :> packages { :>> path = "internal/check/passes/document"; }
            part 'internal/check/passes/identity' :> packages { :>> path = "internal/check/passes/identity"; }
            part 'internal/check/passes/kit' :> packages { :>> path = "internal/check/passes/kit"; }
            part 'internal/check/workspace' :> packages { :>> path = "internal/check/workspace"; }
        }
        part execLayer :> layers {
            doc /* The execution engine, SMT solving and the analysis framework with its engines. */
            attribute :>> directory = "internal/exec";
            ref :>> mayImport = (syntaxLayer, semanticLayer, irLayer, execLayer);
            part 'internal/exec/analysis' :> packages { :>> path = "internal/exec/analysis"; }
            part 'internal/exec/analysis/enginewire' :> packages { :>> path = "internal/exec/analysis/enginewire"; }
            part 'internal/exec/analysis/modelform' :> packages { :>> path = "internal/exec/analysis/modelform"; }
            part 'internal/exec/analysis/record' :> packages { :>> path = "internal/exec/analysis/record"; }
            part 'internal/exec/engines' :> packages { :>> path = "internal/exec/engines"; }
            part 'internal/exec/fmi' :> packages { :>> path = "internal/exec/fmi"; }
            part 'internal/exec/hostcap' :> packages { :>> path = "internal/exec/hostcap"; }
            part 'internal/exec/ingest' :> packages { :>> path = "internal/exec/ingest"; }
            part 'internal/exec/internal/progress' :> packages { :>> path = "internal/exec/internal/progress"; }
            part 'internal/exec/objref' :> packages { :>> path = "internal/exec/objref"; }
            part 'internal/exec/runtime' :> packages { :>> path = "internal/exec/runtime"; }
            part 'internal/exec/runtrace' :> packages { :>> path = "internal/exec/runtrace"; }
            part 'internal/exec/simresults' :> packages { :>> path = "internal/exec/simresults"; }
            part 'internal/exec/smt' :> packages { :>> path = "internal/exec/smt"; }
            part 'internal/exec/solve' :> packages { :>> path = "internal/exec/solve"; }
            part 'internal/exec/sweep' :> packages { :>> path = "internal/exec/sweep"; }
        }
        part translateLayer :> layers {
            doc /* RDF, XMI and notation conversion, code generation and interoperation. */
            attribute :>> directory = "internal/translate";
            ref :>> mayImport = (syntaxLayer, semanticLayer, irLayer, execLayer, translateLayer);
            part 'internal/translate/codegen' :> packages { :>> path = "internal/translate/codegen"; }
            part 'internal/translate/convert' :> packages { :>> path = "internal/translate/convert"; }
            part 'internal/translate/deferred' :> packages { :>> path = "internal/translate/deferred"; }
            part 'internal/translate/elementids' :> packages { :>> path = "internal/translate/elementids"; }
            part 'internal/translate/export' :> packages { :>> path = "internal/translate/export"; }
            part 'internal/translate/filename' :> packages { :>> path = "internal/translate/filename"; }
            part 'internal/translate/fmi' :> packages { :>> path = "internal/translate/fmi"; }
            part 'internal/translate/interop/flexo' :> packages { :>> path = "internal/translate/interop/flexo"; }
            part 'internal/translate/interop/modelsync' :> packages { :>> path = "internal/translate/interop/modelsync"; }
            part 'internal/translate/interop/reposync' :> packages { :>> path = "internal/translate/interop/reposync"; }
            part 'internal/translate/interop/sysmlapi' :> packages { :>> path = "internal/translate/interop/sysmlapi"; }
            part 'internal/translate/interop/writethrough' :> packages { :>> path = "internal/translate/interop/writethrough"; }
            part 'internal/translate/metaops' :> packages { :>> path = "internal/translate/metaops"; }
            part 'internal/translate/migrate' :> packages { :>> path = "internal/translate/migrate"; }
            part 'internal/translate/mtip' :> packages { :>> path = "internal/translate/mtip"; }
            part 'internal/translate/rdf' :> packages { :>> path = "internal/translate/rdf"; }
            part 'internal/translate/rdf/ecore' :> packages { :>> path = "internal/translate/rdf/ecore"; }
            part 'internal/translate/rdf/ontology' :> packages { :>> path = "internal/translate/rdf/ontology"; }
            part 'internal/translate/xmi' :> packages { :>> path = "internal/translate/xmi"; }
            part 'internal/translate/xmi/sysmlv1' :> packages { :>> path = "internal/translate/xmi/sysmlv1"; }
        }
        part docLayer :> layers {
            doc /* Query execution, the document tree and its Markdown, HTML and PDF backends. */
            attribute :>> directory = "internal/doc";
            ref :>> mayImport = (syntaxLayer, semanticLayer, irLayer, execLayer, translateLayer, docLayer);
            part 'internal/doc/docir' :> packages { :>> path = "internal/doc/docir"; }
            part 'internal/doc/docpdf' :> packages { :>> path = "internal/doc/docpdf"; }
            part 'internal/doc/docrender' :> packages { :>> path = "internal/doc/docrender"; }
            part 'internal/doc/docset' :> packages { :>> path = "internal/doc/docset"; }
            part 'internal/doc/queryexec' :> packages { :>> path = "internal/doc/queryexec"; }
            part 'internal/doc/queryexec/elementids' :> packages { :>> path = "internal/doc/queryexec/elementids"; }
            part 'internal/doc/querytranslate' :> packages { :>> path = "internal/doc/querytranslate"; }
        }
        part workspaceLayer :> layers {
            doc /* Workspace and document management, the bundled libraries, project files and environment variables. */
            attribute :>> directory = "internal/workspace";
            ref :>> mayImport = (syntaxLayer, semanticLayer, irLayer, checkLayer, execLayer, translateLayer, docLayer, workspaceLayer);
            part 'internal/workspace/dataimport' :> packages { :>> path = "internal/workspace/dataimport"; }
            part 'internal/workspace/envvar' :> packages { :>> path = "internal/workspace/envvar"; }
            part 'internal/workspace/libs' :> packages { :>> path = "internal/workspace/libs"; }
            part 'internal/workspace/libs/errata' :> packages { :>> path = "internal/workspace/libs/errata"; }
            part 'internal/workspace/model' :> packages { :>> path = "internal/workspace/model"; }
            part 'internal/workspace/modeldoc' :> packages { :>> path = "internal/workspace/modeldoc"; }
            part 'internal/workspace/modelrt' :> packages { :>> path = "internal/workspace/modelrt"; }
            part 'internal/workspace/notebook' :> packages { :>> path = "internal/workspace/notebook"; }
            part 'internal/workspace/editorconfig' :> packages { :>> path = "internal/workspace/editorconfig"; }
            part 'internal/workspace/project' :> packages { :>> path = "internal/workspace/project"; }
            part 'internal/workspace/reference' :> packages { :>> path = "internal/workspace/reference"; }
            part 'internal/workspace/selfcheck' :> packages { :>> path = "internal/workspace/selfcheck"; }
        }
        part frontendLayer :> layers {
            doc /* The REPL, LSP, gRPC, stdio and MCP transports, the commands under cmd/ that serve them, and the generated wire contract and Go client they import. */
            attribute :>> directory = "internal/frontend";
            ref :>> mayImport = (syntaxLayer, semanticLayer, irLayer, checkLayer, execLayer, translateLayer, docLayer, workspaceLayer, frontendLayer);
            part 'api/proto' :> packages { :>> path = "api/proto"; }
            part 'api/proto/protoconnect' :> packages { :>> path = "api/proto/protoconnect"; }
            part 'client/opensysml' :> packages { :>> path = "client/opensysml"; }
            part 'cmd/sysml' :> packages { :>> path = "cmd/sysml"; }
            part 'cmd/sysml-core' :> packages { :>> path = "cmd/sysml-core"; }
            part 'cmd/sysml-engine' :> packages { :>> path = "cmd/sysml-engine"; }
            part 'cmd/sysml-grpc' :> packages { :>> path = "cmd/sysml-grpc"; }
            part 'cmd/sysml-jupyter-kernel' :> packages { :>> path = "cmd/sysml-jupyter-kernel"; }
            part 'cmd/sysml-lsp' :> packages { :>> path = "cmd/sysml-lsp"; }
            part 'cmd/sysml-mcp' :> packages { :>> path = "cmd/sysml-mcp"; }
            part 'cmd/sysml-syntax' :> packages { :>> path = "cmd/sysml-syntax"; }
            part 'cmd/sysml-wasm' :> packages { :>> path = "cmd/sysml-wasm"; }
            part 'internal/frontend/buildinfo' :> packages { :>> path = "internal/frontend/buildinfo"; }
            part 'internal/frontend/combined' :> packages { :>> path = "internal/frontend/combined"; }
            part 'internal/frontend/core' :> packages { :>> path = "internal/frontend/core"; }
            part 'internal/frontend/engine' :> packages { :>> path = "internal/frontend/engine"; }
            part 'internal/frontend/grpc' :> packages { :>> path = "internal/frontend/grpc"; }
            part 'internal/frontend/guard' :> packages { :>> path = "internal/frontend/guard"; }
            part 'internal/frontend/guard/apikey' :> packages { :>> path = "internal/frontend/guard/apikey"; }
            part 'internal/frontend/guard/flags' :> packages { :>> path = "internal/frontend/guard/flags"; }
            part 'internal/frontend/guard/oidc' :> packages { :>> path = "internal/frontend/guard/oidc"; }
            part 'internal/frontend/jsonrpc' :> packages { :>> path = "internal/frontend/jsonrpc"; }
            part 'internal/frontend/jupyter' :> packages { :>> path = "internal/frontend/jupyter"; }
            part 'internal/frontend/lsp' :> packages { :>> path = "internal/frontend/lsp"; }
            part 'internal/frontend/mcp' :> packages { :>> path = "internal/frontend/mcp"; }
            part 'internal/frontend/mcp/catalog' :> packages { :>> path = "internal/frontend/mcp/catalog"; }
            part 'internal/frontend/mcp/lsptools' :> packages { :>> path = "internal/frontend/mcp/lsptools"; }
            part 'internal/frontend/mcp/runtimetools' :> packages { :>> path = "internal/frontend/mcp/runtimetools"; }
            part 'internal/frontend/mcp/sessiontools' :> packages { :>> path = "internal/frontend/mcp/sessiontools"; }
            part 'internal/frontend/mcp/toolkit' :> packages { :>> path = "internal/frontend/mcp/toolkit"; }
            part 'internal/frontend/protoconv' :> packages { :>> path = "internal/frontend/protoconv"; }
            part 'internal/frontend/repl' :> packages { :>> path = "internal/frontend/repl"; }
            part 'internal/frontend/repl/replext' :> packages { :>> path = "internal/frontend/repl/replext"; }
            part 'internal/frontend/repl/replext/all' :> packages { :>> path = "internal/frontend/repl/replext/all"; }
            part 'internal/frontend/repl/replext/graphviz' :> packages { :>> path = "internal/frontend/repl/replext/graphviz"; }
            part 'internal/frontend/repl/replext/instancegraph' :> packages { :>> path = "internal/frontend/repl/replext/instancegraph"; }
            part 'internal/frontend/repl/replext/notation' :> packages { :>> path = "internal/frontend/repl/replext/notation"; }
            part 'internal/frontend/repl/replext/positional' :> packages { :>> path = "internal/frontend/repl/replext/positional"; }
            part 'internal/frontend/repl/replext/repository' :> packages { :>> path = "internal/frontend/repl/replext/repository"; }
            part 'internal/frontend/report/junit' :> packages { :>> path = "internal/frontend/report/junit"; }
            part 'internal/frontend/report/sarif' :> packages { :>> path = "internal/frontend/report/sarif"; }
            part 'internal/frontend/report/sarif/sariftest' :> packages { :>> path = "internal/frontend/report/sarif/sariftest"; }
            part 'internal/frontend/stdiorpc' :> packages { :>> path = "internal/frontend/stdiorpc"; }
            part 'internal/frontend/symbolfacts' :> packages { :>> path = "internal/frontend/symbolfacts"; }
            part 'internal/frontend/symbolfacts/elementform' :> packages { :>> path = "internal/frontend/symbolfacts/elementform"; }
            part 'internal/frontend/syntax' :> packages { :>> path = "internal/frontend/syntax"; }
            part 'internal/frontend/usage' :> packages { :>> path = "internal/frontend/usage"; }
        }
    }

    part codebase : LayeredCodebase;
}
