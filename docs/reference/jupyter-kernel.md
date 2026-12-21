# Jupyter kernel

`sysml-jupyter-kernel` is a native Jupyter kernel over the OpenSysML REPL session; the
[guide chapter](../guide/12-jupyter.md) shows it in use. This page is the reference: the
command, the kernelspec, what the kernel reports and renders, and how the package installs
it.

## The command

```
sysml-jupyter-kernel -connection-file FILE [-verbose]
sysml-jupyter-kernel -install [-user | -prefix DIR] [-name NAME] [-display-name NAME]
sysml-jupyter-kernel -print-kernelspec
sysml-jupyter-kernel -version | -man
```

| Flag | Meaning |
|---|---|
| `-connection-file FILE` | Serve the connection the file describes. Jupyter passes it. |
| `-install` | Write the kernelspec that starts this binary where Jupyter finds kernels, and exit. |
| `-user` | With `-install`: for this user alone (the default without `-prefix`), under `$JUPYTER_DATA_DIR` when set. |
| `-prefix DIR` | With `-install`: under `DIR/share/jupyter/kernels`, as into a virtual environment. |
| `-name NAME` | With `-install`: the kernelspec's directory name, which notebooks bind to; `sysml` by default. |
| `-display-name NAME` | With `-install`: the name front ends list the kernel under; `SysML v2 (OpenSysML)` by default. |
| `-print-kernelspec` | Write the `kernel.json` `-install` would write to stdout. |
| `-verbose` | Log protocol traffic that is dropped or fails to stderr (the server's log). |
| `-version`, `-man` | The version; the manual page in roff. |

Exit status `0` is a kernel the front end shut down, or a request answered; `1` a channel
that could not be bound; `2` a command line or connection file that could not be acted on.

The bounds and engine settings the `sysml` REPL reads from the environment —
`OPENSYSML_MAX_STEPS`, `OPENSYSML_MAX_ACTION_STEPS`, `OPENSYSML_JOBS`, `OPENSYSML_TOOLS` and the
rest listed in [environment variables](environment.md) — apply to the kernel, read when it
starts. `make build-jupyter-kernel` builds the binary; `make install` installs it with the
other commands and its manual page.

## The kernelspec

`-install` writes this `kernel.json`, naming the binary by its absolute path:

```json
{
  "argv": ["/usr/local/bin/sysml-jupyter-kernel", "-connection-file", "{connection_file}"],
  "display_name": "SysML v2 (OpenSysML)",
  "language": "sysml",
  "interrupt_mode": "message",
  "metadata": { "implementation": "sysml-jupyter-kernel" }
}
```

The pip package installs a kernelspec holding the binary itself and naming it through
`{resource_dir}`, so the spec can be copied or installed into any prefix:

```json
{
  "argv": ["{resource_dir}/sysml-jupyter-kernel", "-connection-file", "{connection_file}"],
  "display_name": "SysML v2 (OpenSysML)",
  "language": "sysml",
  "interrupt_mode": "message",
  "metadata": {
    "implementation": "sysml-jupyter-kernel",
    "package": "jupyter-opensysml-kernel",
    "package_version": "0.10.0"
  }
}
```

Beside `kernel.json`, both installs write `logo-32x32.png` and `logo-64x64.png`, the
OpenMBEE icon (the OpenSysML badge is not legible at these sizes), which the launcher and the kernel indicator show.

`interrupt_mode: "message"` makes the front end interrupt through the protocol's control
channel rather than with a signal, so a kernel on Windows is interrupted the same way. The
kernelspec's name, `sysml`, is what a notebook's metadata binds to; `language: "sysml"` is
what a front end falls back to when a notebook names a kernel that is not installed.

## What the kernel reports

`kernel_info_reply` carries:

| Field | Value |
|---|---|
| `protocol_version` | `5.3` |
| `implementation` | `sysml-jupyter-kernel` |
| `implementation_version` | The build's version, as `-version` prints it |
| `language_info.name` | `sysml` |
| `language_info.version` | `2.0` |
| `language_info.mimetype` | `text/x-sysml` |
| `language_info.file_extension` | `.sysml` |
| `language_info.codemirror_mode` | `sysml` |
| `banner` | The REPL's greeting |

`codemirror_mode` names the language the bundled JupyterLab extension registers, so a front
end highlights the cells of a `sysml` notebook with it.

## Syntax highlighting

Every distribution of the pip package carries `jupyterlab-opensysml`, a prebuilt (federated)
JupyterLab 4 and Notebook 7 extension built from `editors/jupyterlab`, installed as shared data
at `<prefix>/share/jupyter/labextensions/jupyterlab-opensysml`. A front end in the same
environment loads it from there: `jupyter labextension list` shows it enabled with no Node.js,
no `jupyter labextension install` and no build. It registers two CodeMirror 6 languages with
JupyterLab's editor language registry:

| Name | MIME type | Files | Used for |
|---|---|---|---|
| `sysml` | `text/x-sysml` | `.sysml` | Cells of a notebook on the `sysml` kernel, which reports these in `language_info`; the file editor; Markdown fences tagged `sysml` |
| `kerml` | `text/x-kerml` | `.kerml` | The file editor; Markdown fences tagged `kerml` |

The tokenizer marks reserved keywords, the words that are keywords only in context (`chain`,
`deep`, `done`, `history`, `junction`, `shallow`, …), the literals `true`, `false` and `null`,
`//` and `/* */` comments, the bodies of `doc` and `comment` as documentation, strings with
their escapes, numbers, `'unrestricted names'`, the `A::B` of qualified names, operators and
punctuation, and a cell's first token when it is a kernel command (`%help`, `%render`, …). The
keyword tables are generated from the lexer's keyword list by the same tool that generates the
VS Code grammars (`make vscode-grammar`), and a test holds the committed table to the lexer.
The same extension folds `{ … }` blocks in both languages, reading past the braces inside
strings, `'quoted names'` and comments.

In VS Code the Jupyter extension gives a cell the kernel's `language_info.name` as its
language, so the OpenSysML extension's grammar colors it and `sysml-lsp` serves it: the
notebook is synchronized as one document of its code cells, with the limitations of reading
source order rather than the session's execution order described in the
[guide](../guide/12-jupyter.md#editing-a-notebook-in-vs-code) and the protocol in
[LSP extensions](lsp.md#notebook-documents).

## Cells and the protocol

The kernel serves the shell, control, stdin and IOPub channels and the heartbeat over
ZeroMQ, signs and verifies messages with the connection file's HMAC-SHA256 key, and drops a
message whose signature or framing is wrong, logging it under `-verbose`. It answers:

| Request | Answered by |
|---|---|
| `execute_request` | The cell split as the prompt splits input: each `%` command, declaration and bare expression in order, through the REPL session's own `RunMeta`, `Submit` and `EvalBare`. `execute_input`, `stream`, `display_data`, `execute_result` and `error` are published as the parts run; the first failure ends the cell with `status: error`. With `stop_on_error` (the default) the execute requests already queued behind the failure are answered `aborted`. `silent` cells publish nothing and are not counted. |
| `complete_request` | The REPL's completer over the cursor's line, with `cursor_start` and `cursor_end` as offsets into the cell in code points. |
| `is_complete_request` | `incomplete` while a brace, bracket or parenthesis is open, as the prompt's continuation rule says; `complete` otherwise. |
| `inspect_request` | What `%print` prints for the qualified name at the cursor; `found: false` when it names nothing. |
| `history_request`, `comm_info_request` | Empty: the kernel keeps no history of its own and opens no comms. |
| `interrupt_request` | Stops the cell under way: the run it drives ends at its next step with `KeyboardInterrupt`. Served on the control channel, so it does not wait behind the cell. |
| `shutdown_request` | Ends the kernel, or with `restart` starts an empty session. |
| `kernel_info_request` | The table above. |

`stdin_request` is not used: no REPL command reads from the terminal.

A cell may load another notebook: `%load other.ipynb` submits the other notebook's code cells
for what they declare, skipping their `%` command lines and expressions and reporting the count,
each cell a source named `other.ipynb cell <n>` in diagnostics; `--cells 1,3-5` or
`--cells tag:<tag>` picks cells, a cell tagged `skip-load` is skipped, and a notebook whose
kernel language is not `sysml` is refused. See
[Reusing another notebook](../guide/12-jupyter.md#reusing-another-notebook).

A `%quit` in a cell is noted — the notebook's shutdown ends the kernel — and an unknown
`%` command is an error (`UnknownCommand`), where the prompt would print guidance.

A `%` command given wrong arguments is a `UsageError` whose traceback is the command's usage;
a command that fails — a repository server that cannot be reached, a project that does not exist
— is a `CommandError` with the message the prompt would print, the HTTP status and the server's
message included.

The repository commands `%repo`, `%projects`, `%load` and `%publish` address the SysML v2 API
server `FLEXO_SYSMLV2_URL` names, with the bearer token `FLEXO_INTEROP_TOKEN` when the server wants
one and Flexo's organization `FLEXO_SYSMLV2_ORG`, all read from the kernel's environment; a token
is never echoed and no state is written. See [Working with a repository](../guide/12-jupyter.md#working-with-a-repository).

## Rich output

Output with a richer form than plain text is a `display_data` carrying that form beside
`text/plain`; a front end shows the richest form it renders.

| Output | MIME types |
|---|---|
| `%viz [--view=<VIEW>] [--style=<STYLE>...] <name> [<name>...]` | `text/vnd.mermaid`, and `text/vnd.graphviz` where the rendering kind has a DOT form, with `image/svg+xml` when a Graphviz `dot` is on the kernel's `PATH` |
| `%viz [--view=<VIEW>] [--style=<STYLE>...] <form> <name> [<name>...]` | What `%render <view> <form>` carries |
| `%render <view> mermaid` | `text/vnd.mermaid` |
| `%render <view> dot` | `text/vnd.graphviz`, and `image/svg+xml` when a Graphviz `dot` is on the kernel's `PATH` |
| `%render <view> svg`, `svg-animated` | `image/svg+xml` |
| `%render <view> markdown` | `text/markdown` |
| `%render <view> csv` | `text/csv` |
| `%render <view> tsv` | `text/tab-separated-values` |
| `%render <view> plantuml`, `d2`, `drawio` | `text/plain` — the diagram source |
| `%render-run <timeline\|sequence> [form] [link=...] [limit=...]` | What `%render <view> <form>` carries for that form (`text/vnd.mermaid`, `image/svg+xml`, `text/plain`, …) |
| `%render-document <doc> [form [style]]` | `text/markdown` |
| `%render-document <doc> [form [style]] html` | `text/html`, the HTML backend's fragment for the host page |
| `%render-document <doc> [form [style]] asciidoc` | `text/asciidoc` |
| `%features <instance> json`, `%graphs <action>`, `%optimize ... -json`, `%configure ... -json` | `application/json` |
| A bare expression | `execute_result` with `text/plain` |
| Everything else | `stream` on `stdout`; a failure is an `error` |

## Installing with pip

```bash
pip install jupyter-opensysml-kernel
```

The package is published as one wheel per released platform — `manylinux_2_17_x86_64`
(also tagged `musllinux_1_1`), `manylinux_2_17_aarch64`, `macosx_11_0_x86_64`,
`macosx_11_0_arm64` and `win_amd64` — plus an sdist. A platform wheel bundles that
platform's `sysml-jupyter-kernel` as `jupyter_opensysml_kernel/bin/sysml-jupyter-kernel`
and installs the kernelspec as shared data at `<prefix>/share/jupyter/kernels/sysml`
(`kernel.json`, `logo-32x32.png`, `logo-64x64.png`), a path every Jupyter front end searches
for the Python environment it runs in. That `kernel.json` starts
`python -m jupyter_opensysml_kernel -connection-file {connection_file}`; given the kernel's
own single-dash flags, the module replaces itself with the bundled binary (`execv`; a child
process on Windows), so the kernel runs with no second step and no network. It passes on
only `-connection-file FILE` (the file must exist), `-verbose`, `-version`, `-man` and
`-print-kernelspec`, and refuses any other argument; the native `-install` flags have no
place there, as the `install` subcommand below is the package's way to the same end. The
sdist, which `pip` builds where no wheel applies, bundles no kernel and registers no
kernelspec. Every wheel and the sdist install the JupyterLab extension as shared data at
`<prefix>/share/jupyter/labextensions/jupyterlab-opensysml` (see
[Syntax highlighting](#syntax-highlighting)); `pip uninstall` removes it with the package.

```bash
python -m jupyter_opensysml_kernel install [--user | --sys-prefix | --prefix DIR | --system]
                                           [--binary PATH | --release TAG]
                                           [--name NAME] [--display-name NAME]
python -m jupyter_opensysml_kernel uninstall [--name NAME]
python -m jupyter_opensysml_kernel kernelspec
```

`install` writes a kernelspec that holds its own copy of the binary, `kernel.json` naming
`{resource_dir}/sysml-jupyter-kernel`. From a platform wheel the copy is the bundled kernel.
From the sdist it is a download: the kernel binary for the host platform from the GitHub
release the package was built against, verified against the SHA-256 digest the package ships
(`jupyter_opensysml_kernel/release-digests.json`, stamped by the release pipeline from the
binaries it built), fetching the release's `.sha256` sidecar as well and requiring it to
agree; a release the package has no pin for is refused rather than trusted, as is a mismatch,
and nothing is written until the bytes have been verified. `--binary` registers a binary
already on disk instead; `--release` downloads another pinned release, bundled kernel or not.
Without a location, an install inside a virtual or conda environment goes to that
environment's prefix, and elsewhere to the user's Jupyter data directory (`JUPYTER_DATA_DIR`
when set). `uninstall` removes what `install` wrote, not the wheel's shared-data kernelspec,
which `pip uninstall` removes with the package.

The package's version is the core release's, and it bundles and pins only that release:
`jupyter-opensysml-kernel 0.10.0` installs `sysml-jupyter-kernel` from `v0.10.0`. Nightly
snapshots are published as development versions carrying the night's prerelease.
`OPENSYSML_GITHUB_REPO` points the download at a fork that publishes the same assets.

## Installing with conda

The conda-forge recipe is kept under `packaging/conda` and rendered for a release with
`scripts/render-conda-recipe.sh`. The conda package is per platform: it carries the release's
`sysml-jupyter-kernel` binary and installs the kernelspec under the environment's prefix at
build time, so nothing is downloaded when it is installed. Until the recipe is on
conda-forge, `pip install jupyter-opensysml-kernel` inside the conda environment installs the
same kernel there, from the platform wheel.

## Release assets

Each release publishes `sysml-jupyter-kernel-<os>-<arch>` for `linux-amd64`, `linux-arm64`,
`darwin-amd64`, `darwin-arm64` and `windows-amd64.exe`, raw with a `.sha256` sidecar and
listed in the signed `SHA256SUMS.txt`, beside the five `jupyter_opensysml_kernel` platform
wheels that bundle them and the sdist that pins them. `install.sh --tools
sysml-jupyter-kernel` (`install.ps1 -Tools sysml-jupyter-kernel` on Windows) installs the
binary and verifies it against the manifest; see [downloads](../downloads.md).
