- **The language server ends when the editor closes its stream mid-load.** `sysml-lsp` stayed
  alive at full CPU after the client closed stdin while `initialized` was still indexing a large
  workspace, until the whole load had finished (#3010). The session now ends as soon as the
  stream can no longer be read and the load is cancelled; an `exit` read just before the end of
  the stream still decides the exit status.
