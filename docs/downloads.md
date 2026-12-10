---
description: Download OpenSysML release binaries, nightly builds and client packages.
---

# Downloads

Stable links below follow the latest release. The [install guide](guide/01-install.md)
covers checksum and signature verification, Gatekeeper on macOS, and the optional SMT solver.

## Install script

One command on every platform: it picks the bundle below for this machine, verifies it
against `SHA256SUMS.txt` and installs `sysml` and `sysml-lsp`. The
[install guide](guide/01-install.md#with-the-install-script) lists its options — a pinned
release or the nightly, `sysml-grpc` or `sysml-mcp` as well (`--tools sysml,sysml-lsp,sysml-mcp`,
or `--tools all`), another directory.

To install only the CLI and REPL (`sysml`) or only the language server (`sysml-lsp`), see
[installing a single tool](guide/01-install.md#with-the-install-script).

```bash
curl -fsSL https://opensysml.org/install.sh | sh        # Linux and macOS
```
```powershell
irm https://opensysml.org/install.ps1 | iex             # Windows
```

## Stable release

| Platform | Bundle | Note |
|---|---|---|
| Linux x64 | [opensysml-linux-amd64.tar.gz](https://github.com/Open-MBEE/OpenSysML/releases/latest/download/opensysml-linux-amd64.tar.gz) | Contains `sysml` and `sysml-lsp`. |
| Linux arm64 | [opensysml-linux-arm64.tar.gz](https://github.com/Open-MBEE/OpenSysML/releases/latest/download/opensysml-linux-arm64.tar.gz) | Contains `sysml` and `sysml-lsp`. |
| macOS Apple Silicon | [opensysml-darwin-arm64.tar.gz](https://github.com/Open-MBEE/OpenSysML/releases/latest/download/opensysml-darwin-arm64.tar.gz) | Contains `sysml` and `sysml-lsp`; Homebrew also installs Z3. |
| macOS Intel | [opensysml-darwin-amd64.tar.gz](https://github.com/Open-MBEE/OpenSysML/releases/latest/download/opensysml-darwin-amd64.tar.gz) | Contains `sysml` and `sysml-lsp`; Homebrew also installs Z3. |
| macOS · Homebrew | `brew install Open-MBEE/tap/opensysml` | Recommended; installs `sysml-mcp` and the SMT solver too. |
| Windows x64 | [MSI installer on the latest release page](https://github.com/Open-MBEE/OpenSysML/releases/latest) · [portable ZIP](https://github.com/Open-MBEE/OpenSysML/releases/latest/download/opensysml-windows-amd64.zip) | The MSI bundles Z3, installs `sysml-mcp` as its *MCP server* feature and adds `sysml` to `PATH`; the portable ZIP contains `sysml` and `sysml-lsp`. |

## Individual tools

Each archive contains only the named tool. The `sysml-mcp` archive, the
[MCP server](reference/sysml-mcp.md) for coding agents, also carries the LICENSE and, on Linux
and macOS, its manual page; `sysml-mcp -print-config <host>` then configures the agent. The `sysml-grpc` service
and the `sysml-jupyter-kernel` Jupyter kernel are separate downloads; most
[client libraries](reference/clients.md) fetch the service themselves, and
`pip install jupyter-opensysml-kernel` carries the kernel in its platform wheels and downloads
it otherwise (see the
[Jupyter chapter](guide/12-jupyter.md)). Both are raw binaries, each with a sidecar SHA-256 file.

| Tool | Linux x64 | Linux arm64 | macOS Intel | macOS Apple Silicon | Windows x64 |
|---|---|---|---|---|---|
| `sysml` | [tar.gz](https://github.com/Open-MBEE/OpenSysML/releases/latest/download/sysml-linux-amd64.tar.gz) | [tar.gz](https://github.com/Open-MBEE/OpenSysML/releases/latest/download/sysml-linux-arm64.tar.gz) | [tar.gz](https://github.com/Open-MBEE/OpenSysML/releases/latest/download/sysml-darwin-amd64.tar.gz) | [tar.gz](https://github.com/Open-MBEE/OpenSysML/releases/latest/download/sysml-darwin-arm64.tar.gz) | [ZIP](https://github.com/Open-MBEE/OpenSysML/releases/latest/download/sysml-windows-amd64.zip) |
| `sysml-lsp` | [tar.gz](https://github.com/Open-MBEE/OpenSysML/releases/latest/download/sysml-lsp-linux-amd64.tar.gz) | [tar.gz](https://github.com/Open-MBEE/OpenSysML/releases/latest/download/sysml-lsp-linux-arm64.tar.gz) | [tar.gz](https://github.com/Open-MBEE/OpenSysML/releases/latest/download/sysml-lsp-darwin-amd64.tar.gz) | [tar.gz](https://github.com/Open-MBEE/OpenSysML/releases/latest/download/sysml-lsp-darwin-arm64.tar.gz) | [ZIP](https://github.com/Open-MBEE/OpenSysML/releases/latest/download/sysml-lsp-windows-amd64.zip) |
| `sysml-mcp` | [tar.gz](https://github.com/Open-MBEE/OpenSysML/releases/latest/download/sysml-mcp-linux-amd64.tar.gz) | [tar.gz](https://github.com/Open-MBEE/OpenSysML/releases/latest/download/sysml-mcp-linux-arm64.tar.gz) | [tar.gz](https://github.com/Open-MBEE/OpenSysML/releases/latest/download/sysml-mcp-darwin-amd64.tar.gz) | [tar.gz](https://github.com/Open-MBEE/OpenSysML/releases/latest/download/sysml-mcp-darwin-arm64.tar.gz) | [ZIP](https://github.com/Open-MBEE/OpenSysML/releases/latest/download/sysml-mcp-windows-amd64.zip) |
| `sysml-grpc` | [binary](https://github.com/Open-MBEE/OpenSysML/releases/latest/download/sysml-grpc-linux-amd64) · [SHA-256](https://github.com/Open-MBEE/OpenSysML/releases/latest/download/sysml-grpc-linux-amd64.sha256) | [binary](https://github.com/Open-MBEE/OpenSysML/releases/latest/download/sysml-grpc-linux-arm64) · [SHA-256](https://github.com/Open-MBEE/OpenSysML/releases/latest/download/sysml-grpc-linux-arm64.sha256) | [binary](https://github.com/Open-MBEE/OpenSysML/releases/latest/download/sysml-grpc-darwin-amd64) · [SHA-256](https://github.com/Open-MBEE/OpenSysML/releases/latest/download/sysml-grpc-darwin-amd64.sha256) | [binary](https://github.com/Open-MBEE/OpenSysML/releases/latest/download/sysml-grpc-darwin-arm64) · [SHA-256](https://github.com/Open-MBEE/OpenSysML/releases/latest/download/sysml-grpc-darwin-arm64.sha256) | [EXE](https://github.com/Open-MBEE/OpenSysML/releases/latest/download/sysml-grpc-windows-amd64.exe) · [SHA-256](https://github.com/Open-MBEE/OpenSysML/releases/latest/download/sysml-grpc-windows-amd64.exe.sha256) |
| `sysml-jupyter-kernel` | [binary](https://github.com/Open-MBEE/OpenSysML/releases/latest/download/sysml-jupyter-kernel-linux-amd64) · [SHA-256](https://github.com/Open-MBEE/OpenSysML/releases/latest/download/sysml-jupyter-kernel-linux-amd64.sha256) | [binary](https://github.com/Open-MBEE/OpenSysML/releases/latest/download/sysml-jupyter-kernel-linux-arm64) · [SHA-256](https://github.com/Open-MBEE/OpenSysML/releases/latest/download/sysml-jupyter-kernel-linux-arm64.sha256) | [binary](https://github.com/Open-MBEE/OpenSysML/releases/latest/download/sysml-jupyter-kernel-darwin-amd64) · [SHA-256](https://github.com/Open-MBEE/OpenSysML/releases/latest/download/sysml-jupyter-kernel-darwin-amd64.sha256) | [binary](https://github.com/Open-MBEE/OpenSysML/releases/latest/download/sysml-jupyter-kernel-darwin-arm64) · [SHA-256](https://github.com/Open-MBEE/OpenSysML/releases/latest/download/sysml-jupyter-kernel-darwin-arm64.sha256) | [EXE](https://github.com/Open-MBEE/OpenSysML/releases/latest/download/sysml-jupyter-kernel-windows-amd64.exe) · [SHA-256](https://github.com/Open-MBEE/OpenSysML/releases/latest/download/sysml-jupyter-kernel-windows-amd64.exe.sha256) |

The combined WebAssembly module, `sysml-wasm.wasm` with its `wasm_exec.js`, is published the
same way; [WebAssembly builds](reference/wasm.md) says how to run it.

## Editor plugins

The VS Code extension, the Cameo Systems Modeler plugin and the Eclipse SysON integration are
release assets built from the same commit as the binaries above (the Cameo plugin around the
release's own `sysml-grpc`), and each is a line of `SHA256SUMS.txt`, so the manifest's
signature vouches for it.

| Plugin | Asset | Install |
|---|---|---|
| VS Code · [OpenSysML extension](../editors/vscode/README.md) | [opensysml.vsix](https://github.com/Open-MBEE/OpenSysML/releases/latest/download/opensysml.vsix) | `code --install-extension opensysml.vsix`, with the release's `sysml-lsp` on your `PATH` or named by `opensysml.server.path` ([editors guide](guide/08-editors.md#vs-code)). Not on a marketplace; side-loaded. |
| Cameo Systems Modeler · [Magic MDK](../editors/mdk/README.md) | [Magic_MDK.zip](https://github.com/Open-MBEE/OpenSysML/releases/latest/download/Magic_MDK.zip) | Import the zip with Cameo's Resource/Plugin Manager. It carries the five `sysml-grpc` binaries (its `bin/DIGESTS` lists the digests the manifest lists), so nothing else is installed; one jar runs on the 2024x and 2026x lines. |
| Eclipse SysON · [SysON MDK](../editors/syson/README.md) | [syson-mdk-backend.jar](https://github.com/Open-MBEE/OpenSysML/releases/latest/download/syson-mdk-backend.jar) · [syson-mdk-frontend.tgz](https://github.com/Open-MBEE/OpenSysML/releases/latest/download/syson-mdk-frontend.tgz) | Put the jar on the SysON application's classpath, add the tarball to the SysON frontend's build (`npm install ./syson-mdk-frontend.tgz`) and register its contributions, as the README says; the backend starts a `sysml-grpc` it downloads by pinned digest or is pointed at. |

The asset names do not change between releases, so these links follow the latest release; the
version is in the extension's manifest, the zip's descriptors and the jar's and tarball's own
manifests. These assets have no SBOM of their own. Verify a download like any other asset:

```bash
sha256sum -c --ignore-missing SHA256SUMS.txt
```

## Verify

| File | Purpose |
|---|---|
| [SHA256SUMS.txt](https://github.com/Open-MBEE/OpenSysML/releases/latest/download/SHA256SUMS.txt) | Digests for release assets, the SBOMs included. |
| [SHA256SUMS.txt.bundle](https://github.com/Open-MBEE/OpenSysML/releases/latest/download/SHA256SUMS.txt.bundle) | Signed checksum bundle. |
| [provenance.intoto.json](https://github.com/Open-MBEE/OpenSysML/releases/latest/download/provenance.intoto.json) | Build provenance. |
| [provenance.intoto.json.bundle](https://github.com/Open-MBEE/OpenSysML/releases/latest/download/provenance.intoto.json.bundle) | Signed provenance bundle. |
| `<asset>.spdx.json` | SPDX 2.3 software bill of materials of each archive, wheel, sdist, raw binary, WebAssembly module and npm tarball, naming the Go modules and toolchain (or the Python distribution, or the npm packages the lockfile resolves) it was built from. |
| Windows installer | Unsigned MSI digest: `SHA256SUMS-windows-msi.txt`; signed MSI digest: `SHA256SUMS-windows-signed.txt`. Both are on the release page, and each lists the installer's `<msi>.spdx.json` beside it — an SBOM derived from the installer's inputs: the Go executables and the bundled Z3 release, with its version and digests. |

After downloading release assets into the same directory, verify their checksums with:

```bash
sha256sum -c --ignore-missing SHA256SUMS.txt
```

To check the manifest's signature, the provenance statement, a package or the container image,
see [Security § Verifying a release](guide/security.md#verifying-a-release). That checks the
SBOMs too: each `<asset>.spdx.json` is a line of the manifest, so the signature over
`SHA256SUMS.txt` vouches for it.

For signature verification with cosign, see the [install guide](guide/01-install.md).

## Package managers

- **Python:** [`opensysml` on PyPI](https://pypi.org/project/opensysml/) — `pip install opensysml`.
- **Apache Airflow:** [`airflow-provider-opensysml`](https://github.com/Open-MBEE/airflow-provider-opensysml)
  — `pip install airflow-provider-opensysml`, released on the provider's own tags
  ([Airflow provider](reference/airflow-provider.md)).
- **Node:** [`@openmbee/opensysml` on npm](https://www.npmjs.com/package/@openmbee/opensysml) —
  `npm install @openmbee/opensysml`; its per-platform packages carry `sysml-grpc`.
- **MCP server:** [`@openmbee/sysml-mcp` on npm](https://www.npmjs.com/package/@openmbee/sysml-mcp) —
  `npx -y @openmbee/sysml-mcp` runs the release's `sysml-mcp` for the platform with nothing
  preinstalled but Node (also published as `@openmbee/opensysml-mcp`). Each release is listed
  in the [MCP Registry](https://registry.modelcontextprotocol.io) as `org.opensysml/sysml-mcp`,
  so a host that reads the registry offers it directly ([MCP server](reference/sysml-mcp.md)).
- **Rust:** [`opensysml` on crates.io](https://crates.io/crates/opensysml) —
  `cargo add opensysml`, at the core's version.
- **Go:** `go install github.com/Open-MBEE/OpenSysML/cmd/sysml@latest`, or use the
  [Go client](reference/api.md).
- **Java:** `org.openmbee:opensysml` on Maven Central at the core's version; for unreleased changes build from a checkout with
  `make build && mvn -f client/java/pom.xml install` ([Java client](reference/java-api.md)).
- **.NET:** [`OpenMBEE.OpenSysML` on NuGet](https://www.nuget.org/packages/OpenMBEE.OpenSysML) —
  `dotnet add package OpenMBEE.OpenSysML`, at the core's version; add
  `OpenMBEE.OpenSysML.Service` to carry `sysml-grpc` with the application
  ([.NET client](clients/dotnet.md)).
- **Julia:** not in the General registry; develop from a checkout with
  `Pkg.develop(path="client/julia/OpenSysML")` ([Julia client](reference/julia-api.md)).
- **MATLAB:** source files; add `client/matlab` to the MATLAB path
  ([MATLAB client](reference/matlab-api.md)).
- **VS Code:** the extension is not on a marketplace. Download the
  [release VSIX](https://github.com/Open-MBEE/OpenSysML/releases/latest/download/opensysml.vsix) (or the
  [nightly VSIX](https://github.com/Open-MBEE/OpenSysML/releases/download/nightly/opensysml.vsix), see
  [Editor plugins](#editor-plugins)) and run `code --install-extension opensysml.vsix`, or build
  and side-load it per the [editors guide](guide/08-editors.md).

See [all releases](https://github.com/Open-MBEE/OpenSysML/releases).

## Nightly

Nightly bundles rebuild `develop`. They contain `sysml` and `sysml-lsp` but have no MSI or provenance.
The install script installs one with `--version nightly` (`-Version nightly` on Windows). The
nightly also publishes the individual tools above at the same path, `sysml-mcp` included
([sysml-mcp-linux-amd64.tar.gz](https://github.com/Open-MBEE/OpenSysML/releases/download/nightly/sysml-mcp-linux-amd64.tar.gz),
`…-windows-amd64.zip`).

| Platform | Bundle |
|---|---|
| Linux x64 | [opensysml-linux-amd64.tar.gz](https://github.com/Open-MBEE/OpenSysML/releases/download/nightly/opensysml-linux-amd64.tar.gz) |
| Linux arm64 | [opensysml-linux-arm64.tar.gz](https://github.com/Open-MBEE/OpenSysML/releases/download/nightly/opensysml-linux-arm64.tar.gz) |
| macOS Apple Silicon | [opensysml-darwin-arm64.tar.gz](https://github.com/Open-MBEE/OpenSysML/releases/download/nightly/opensysml-darwin-arm64.tar.gz) |
| macOS Intel | [opensysml-darwin-amd64.tar.gz](https://github.com/Open-MBEE/OpenSysML/releases/download/nightly/opensysml-darwin-amd64.tar.gz) |
| Windows x64 | [opensysml-windows-amd64.zip](https://github.com/Open-MBEE/OpenSysML/releases/download/nightly/opensysml-windows-amd64.zip) |

The [editor plugins](#editor-plugins) are published the same way, built around the night's
binaries: [Magic_MDK.zip](https://github.com/Open-MBEE/OpenSysML/releases/download/nightly/Magic_MDK.zip),
[syson-mdk-backend.jar](https://github.com/Open-MBEE/OpenSysML/releases/download/nightly/syson-mdk-backend.jar) and
[syson-mdk-frontend.tgz](https://github.com/Open-MBEE/OpenSysML/releases/download/nightly/syson-mdk-frontend.tgz), beside the
[VS Code extension](https://github.com/Open-MBEE/OpenSysML/releases/download/nightly/opensysml.vsix). The nightly
manifest is signed by the workflow's GitHub identity, not the CircleCI one a release is signed
with ([verifying a snapshot](project/nightly.md#verifying-one)).

See the [nightly snapshot guide](project/nightly.md) and [all releases](https://github.com/Open-MBEE/OpenSysML/releases).
