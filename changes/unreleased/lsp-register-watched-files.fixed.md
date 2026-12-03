- **The language server asks the editor to watch the model files on disk.** When the client
  accepts dynamic registration, `sysml-lsp` registers `workspace/didChangeWatchedFiles` for
  `**/*.sysml`, `**/*.kerml`, `**/*.kpar` and `**/.project.json`. Editors that only watch files
  a server registers, such as Eglot, now see changes made outside the editor (a `git checkout`,
  a script, another editor) instead of serving the files' contents from the server's start until
  it restarts. The VS Code extension no longer runs a watcher of its own.
