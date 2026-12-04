# Reference

Lookup documentation: every flag, command, symbol and triple, without the
surrounding explanation. [The guide](../guide/) covers the same material in
reading order.

- **[CLI](cli.md)** — every flag of `sysml`, the modes, and the exit status
- **[REPL commands](repl-commands.md)** — every `%` command and its arguments
- **[Language server](lsp.md)** — the custom render requests `sysml-lsp` serves to a diagram client
- **[MCP server](sysml-mcp.md)** — `sysml-mcp`, the Model Context Protocol server that gives a
  coding agent the OpenSysML tools
- **[Jupyter kernel](jupyter-kernel.md)** — `sysml-jupyter-kernel`, its kernelspec, what it reports
  and renders, and how the package installs it
- **[Airflow provider](airflow-provider.md)** — `airflow-provider-opensysml`: model assets,
  analysis and verification operators, requirement sensors and gates, and DAGs generated from an
  `action def`, all over the `sysml-grpc` service
- **[Diagnostics: lints](diagnostics.md)** — the codes of the advisory lints, what each reports and
  how each surface switches one off
- **[Environment variables](environment.md)** — the resource limits for a single run, and paths
- **[External engines](external-engines.md)** — the `OPENSYSML_ENGINES` manifest entry, the
  protocol an engine speaks over its standard input and its JSON Schema, the `sources` and
  `graphs:1` model forms, what stands of an engine's answer and how each failure is reported
- **[Client libraries](clients.md)** — the seven ways to reach the engine from a program, what each
  covers, and how to choose between them
- **[Client feature parity](client-parity.md)** — per client, the request options and
  cross-cutting features each wrapper covers, and the test behind each cell
- **[Go packages](api.md)** — `client/opensysml` and the packages behind it, type by type
- **[Python API](python-api.md)** — `opensysml`, its generated typed classes and latency
- **[Node API](node-api.md)** — `@openmbee/opensysml`, its two entry points and its typed unions
- **[Java API](java-api.md)** — `opensysml`, its immutable records and its exceptions
- **[Rust API](rust-api.md)** — the `opensysml` crate, blocking, and its one error enum
- **[.NET API](dotnet-api.md)** — `OpenMBEE.OpenSysML`, asynchronous, referenced from a checkout
- **[Julia API](julia-api.md)** — the `OpenSysML` package, Connect-JSON over `HTTP.jl`
- **[MATLAB API](matlab-api.md)** — the `+opensysml` package, for MATLAB and GNU Octave
- **[Service transports](service-transports.md)** — what `sysml-grpc` serves on one port, which
  body encoding a client should choose, and the flags for CORS, TLS and health
- **[Wire contract](wire-contract.md)** — Connect + JSON field by field, for a MATLAB, R, Julia,
  C or shell client with no generated library: the session, every `Value` arm, errors, answers
- **[RDF mapping](rdf-mapping.md)** — which triples a model becomes, what is not mapped, and
  why the mapping is experimental
- **[SysML v1 migration](sysml-v1-migration.md)** — reading OMG UML/SysML XMI, Eclipse `.uml` and `.mdzip`, what
  each v1 construct becomes, and the migration report
- **[FMI models](fmi.md)** — importing a `.fmu` as a `calc def` and the FMI runner that evaluates it
- **[Compact API JSON](api-json-compact.md)** — the `api-json-compact/1` form and how it maps to
  the API element array
- **[OSLC Query text](oslc-query.md)** — element-identification query syntax and semantics
- **[Grammar](grammar/README.md)** — how each grammar production maps to the parser
- **[Grammar conformance audit](grammar/conformance-audit.md)** — the reserved-word and
  state/action notation findings against the OMG grammars
- **[WebAssembly builds](wasm.md)** — the two targets, how to build and run them, what works,
  and what a WebAssembly host refuses with
