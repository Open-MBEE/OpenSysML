# 1. Install

This chapter covers installing `sysml`, `sysml-lsp`, `sysml-grpc`, `sysml-jupyter-kernel` and `sysml-mcp` and checking that they
work. Nothing else is needed for the rest of this guide.

## From a release build (recommended)

### With the install script

One command installs the current release's `sysml` and `sysml-lsp` on any supported
platform. The script works out the operating system and architecture, downloads the matching
bundle with the release's `SHA256SUMS.txt`, refuses to install anything whose digest does not
match, and runs each installed binary's `--version` before reporting where it went.

**Linux and macOS:**
```bash
curl -fsSL https://opensysml.org/install.sh | sh
```
Binaries go to `/usr/local/bin` when it is writable and to `~/.local/bin` otherwise, with the
manual pages beside them under `share/man/man1`; the script says so when the directory is not
on your `PATH`. It needs `curl` or `wget`, `tar`, and `sha256sum`, `shasum` or `openssl` —
all present on a stock Linux or macOS system — and it never edits a shell profile. On macOS
the download is made by `curl`, so Gatekeeper raises none of the prompts described in
[macOS: Gatekeeper](#macos-gatekeeper).

**Windows (PowerShell 5.1 or later, no administrator rights):**
```powershell
irm https://opensysml.org/install.ps1 | iex
```
The portable ZIP is installed to `%LOCALAPPDATA%\Programs\OpenSysML`, which is added to the
*user* `PATH` (new terminals see it; `-NoPath` leaves `PATH` alone). When the release carries
the SignPath-signed build, `opensysml-windows-amd64-signed.zip` is installed in preference to
the unsigned one, and every executable's Authenticode signature must verify first
(`Get-AuthenticodeSignature`: valid, the project's SignPath Foundation certificate, a
`VERSIONINFO` naming the release); `SHA256SUMS-windows-signed.txt` only says which bytes to
expect. Staged from Linux or macOS with `-Os windows`, where that check is impossible, the
unsigned build that `SHA256SUMS.txt` covers is used instead. The ZIP has no solver; the [MSI](#windows-msi) remains the route to a
system-wide install with Z3 bundled.

Options are passed after `sh -s --` on Unix and as parameters on Windows; each also has an
environment variable for unattended installs:

| Choice | `install.sh` | `install.ps1` | Environment |
|---|---|---|---|
| Release: a tag, `latest` or `nightly` | `--version v0.14.1` | `-Version v0.14.1` | `OPENSYSML_VERSION` |
| Tools: `sysml`, `sysml-lsp`, `sysml-grpc`, `sysml-jupyter-kernel`, `sysml-mcp`, or `all` for every tool the chosen release published | `--tools sysml` | `-Tools sysml` | `OPENSYSML_TOOLS` |
| Where to install | `--prefix ~/opt` or `--bin-dir ~/bin` | `-InstallDir D:\Tools\OpenSysML` | `OPENSYSML_PREFIX`, `OPENSYSML_BIN_DIR`, `OPENSYSML_INSTALL_DIR` |
| A mirror of the GitHub release tree | `--base-url URL` | `-BaseUrl URL` | `OPENSYSML_DOWNLOAD_BASE` |
| Show the choice, install nothing | `--dry-run` | `-DryRun` | |
| Also verify the manifest's cosign signature | `--verify-signature` | | |

A release is marked `latest` when it is published, a few minutes before its assets are uploaded. Until
they are, `latest` installs the newest earlier release that has a `SHA256SUMS.txt`, and says so; a release
named with `--version` is never substituted. The earlier releases are read from GitHub's releases API
(`GITHUB_TOKEN` or `GH_TOKEN`, when set, authenticates that request); a mirror names its own copy of the
list in `OPENSYSML_RELEASES_API`.

Only the assets the named tools come from are downloaded and verified: `sysml` and `sysml-lsp` from the
`opensysml-<platform>` bundle, `sysml-grpc` and `sysml-jupyter-kernel` from their own per-platform binaries.

```bash
# the language server alone, into a directory of your own, from the nightly snapshot
curl -fsSL https://opensysml.org/install.sh | sh -s -- --tools sysml-lsp --bin-dir ~/bin --version nightly

# everything the release publishes, with the checksum manifest's signature checked by cosign
curl -fsSL https://opensysml.org/install.sh | sh -s -- --tools all --verify-signature
```
```powershell
# the REPL alone, pinned to a release
& ([scriptblock]::Create((irm https://opensysml.org/install.ps1))) -Tools sysml -Version v0.14.1
```

`all` is resolved against the chosen release's `SHA256SUMS.txt`: it installs the tools that
release published for this platform, and says which of the five it lacks (`sysml-grpc` is
published from v0.9.0, `sysml-jupyter-kernel` from v0.10.0, `sysml-mcp` from the first release
after v0.10.1). Naming such a tool explicitly on an older release fails instead.

`--verify-signature` checks `SHA256SUMS.txt` against the signature the release pipeline
publishes beside it (see [the signed checksum manifest](../project/releasing.md#the-signed-checksum-manifest)); it needs
[cosign](https://docs.sigstore.dev/cosign/system_config/installation/) on `PATH`. Without it
the script still verifies every download against the manifest; the signature additionally
proves the manifest itself came from the project's CI. The same manifest lists an SPDX
software bill of materials per asset, `<asset>.spdx.json`, so once the signature is verified
`sha256sum -c SHA256SUMS.txt --ignore-missing` also vouches for a downloaded SBOM (see
[the software bills of materials](../project/releasing.md#the-software-bills-of-materials)).

The scripts are [`install.sh`](https://github.com/Open-MBEE/OpenSysML/blob/main/install.sh)
and [`install.ps1`](https://github.com/Open-MBEE/OpenSysML/blob/main/install.ps1) at the root
of the repository, so a checkout runs `./install.sh`, and `--os`/`--arch` (`-Os`/`-Arch`)
stage another platform's build into a directory without running it, for an image or an
offline machine.

### By hand

Download the latest release for your platform from [GitHub Releases](https://github.com/Open-MBEE/OpenSysML/releases)
— the [downloads page](../downloads.md) summarizes every artifact and package-manager
route, including the prebuilt VS Code extension:

**Linux (x64; use `opensysml-linux-arm64.tar.gz` on arm64):**
```bash
wget https://github.com/Open-MBEE/OpenSysML/releases/latest/download/opensysml-linux-amd64.tar.gz
tar xzf opensysml-linux-amd64.tar.gz
sudo mv sysml sysml-lsp /usr/local/bin/
chmod +x /usr/local/bin/sysml /usr/local/bin/sysml-lsp
```

**macOS (Intel or Apple Silicon) — Homebrew is the recommended path:**
```bash
brew install Open-MBEE/tap/opensysml
```
This avoids the Gatekeeper prompt described in [macOS: Gatekeeper](#macos-gatekeeper).

Use the fully qualified name rather than tapping first. Homebrew 6 requires third-party taps
to be trusted before their code is loaded. Installing by fully qualified name trusts only this
formula; the two-step form needs an explicit trust step in between:
```bash
brew tap Open-MBEE/tap
brew trust --formula Open-MBEE/tap/opensysml   # or: brew trust Open-MBEE/tap, for the whole tap
brew install opensysml
```

**macOS, direct download (fallback):** use `curl`, not a browser.
```bash
# Apple Silicon; use opensysml-darwin-amd64.tar.gz on Intel
curl -fL -o opensysml.tar.gz https://github.com/Open-MBEE/OpenSysML/releases/latest/download/opensysml-darwin-arm64.tar.gz
tar xzf opensysml.tar.gz
sudo mv sysml sysml-lsp /usr/local/bin/
```

<a id="windows-msi"></a>
**Windows — use the installer.** Download `opensysml-<x.y.z>-windows-amd64.msi` from
[releases](https://github.com/Open-MBEE/OpenSysML/releases/latest) and run it. A setup wizard
lets you pick the destination folder and the optional components; by default it installs
`sysml.exe`, `sysml-lsp.exe`, `sysml-grpc.exe` and `sysml-mcp.exe` into `C:\Program Files\OpenSysML`, puts that
directory on the system `PATH`, and installs the [Z3](https://github.com/Z3Prover/z3) SMT solver
under `C:\Program Files\OpenSysML\z3` (also on `PATH`) as the optional *SMT solver (Z3)*
feature, so the `%check`/`%explain` commands work out of the box. Deselect the
bundled solver or the gRPC service on the wizard's *Choose components* page, or from an elevated
prompt with `msiexec /i opensysml-<x.y.z>-windows-amd64.msi REMOVE=Z3` (or `REMOVE=Z3,GrpcService`); to use
another solver, point `OPENSYSML_SMT` at it (see [Installing a solver](#installing-a-solver-optional)).
A newer installer upgrades an older one in place, and *Apps & features* uninstalls it. Windows
SmartScreen may warn that the publisher is unrecognized: the installer is not yet
Authenticode-signed. Once the project's [SignPath Foundation](https://signpath.org) application
is approved, releases also carry `opensysml-<x.y.z>-windows-amd64-signed.msi`, whose executables
and the MSI itself are signed through SignPath (the bundled `z3.exe` stays unsigned) — prefer it
when it is there (see the [Code signing policy](../../README.md#code-signing-policy)).

**Windows — zip.** Download `opensysml-windows-amd64.zip` (or `opensysml-windows-amd64-signed.zip`
when present) instead, extract, and add the directory to `PATH`; the zip has `sysml.exe` and
`sysml-lsp.exe` only and no solver. [Scoop](https://scoop.sh) and
[winget](https://learn.microsoft.com/windows/package-manager/) manifests are maintained under
[`packaging/`](https://github.com/Open-MBEE/OpenSysML/tree/main/packaging) and will be listed
here once accepted into the public bucket / `winget-pkgs`; both install the zip and declare Z3
as a dependency.

**Available binaries:**
- `sysml` — Interactive REPL
- `sysml-lsp` — Language Server Protocol server
- `sysml-mcp` — Model Context Protocol server for coding agents. `npx -y @openmbee/sysml-mcp` (or `npx -y @openmbee/opensysml-mcp`, the same package under the name the other npm packages share)
  runs it from npm with nothing preinstalled (the package pins the release binary for the
  platform); it is also in its own `sysml-mcp-<os>-<arch>.tar.gz` (`.zip` on Windows) with its
  manual page and the LICENSE, which `--tools sysml-mcp` installs, and
  `sysml-mcp -print-config <host>` configures the agent either way
  ([MCP server reference](../reference/sysml-mcp.md))

`sysml-grpc`, the service the Python bindings talk to, is published as a bare
`sysml-grpc-<os>-<arch>` file with a `.sha256` sidecar rather than inside an archive, because
the `opensysml` Python package downloads and verifies it itself (see [client/python/DEVELOPING.md](../../client/python/DEVELOPING.md)).
`make build-grpc` builds it from source.

`sysml-jupyter-kernel`, the Jupyter kernel, is published the same way, as a bare
`sysml-jupyter-kernel-<os>-<arch>` file with a `.sha256` sidecar: `pip install
jupyter-opensysml-kernel` carries it in its platform wheels, and downloads and verifies it when it
registers the kernel from the source distribution (see
[Jupyter notebooks](12-jupyter.md)). `make build-jupyter-kernel` builds it from source, and
`sysml-jupyter-kernel -install` registers a binary installed by hand.

**Archive layout:** the `opensysml-<os>-<arch>.tar.gz` bundles contain both binaries under their
plain names (`sysml`, `sysml-lsp`). The older single-binary `sysml-<os>-<arch>.tar.gz` and
`sysml-lsp-<os>-<arch>.tar.gz` archives are still published, and `sysml-mcp` has its own
`sysml-mcp-<os>-<arch>.tar.gz`/`.zip`. The bundles and
`SHA256SUMS.txt` exist from v0.0.4 onward; for earlier releases use the
single-binary archives. The `sysml-jupyter-kernel` binaries, their sidecars and the
WebAssembly module are published from 0.10.0 onward. `SHA256SUMS.txt` covers every archive and
every published `sysml-grpc` and `sysml-jupyter-kernel` binary:

```bash
curl -fLO https://github.com/Open-MBEE/OpenSysML/releases/latest/download/SHA256SUMS.txt
shasum -a 256 -c SHA256SUMS.txt --ignore-missing   # macOS; use sha256sum -c on Linux
```

**Ahead of the next release:** the same archives are built from `develop` every night and
published as the prerelease `nightly-<yyyymmdd>-<commit>`, kept for 14 days, with `nightly`
as the moving alias of the newest; the Python and Node clients go to PyPI and npm as
development versions. It is a development build, never the `latest` release;
[Nightly snapshots](../project/nightly.md) says what it contains, how to verify one, and what
to expect from it.

## macOS: Gatekeeper

If macOS refuses to run a downloaded binary with **"cannot be opened because the developer
cannot be verified"**, the binary is not broken. Browsers attach a `com.apple.quarantine`
extended attribute to downloads, and these binaries are not signed with an Apple Developer ID
or notarized, so Gatekeeper blocks them.

Ways to avoid it, best first:

1. **Install with Homebrew** (`brew install Open-MBEE/tap/opensysml`). Homebrew
   downloads with `curl` and does not quarantine formula binaries. This is the recommended
   path until the releases are signed and notarized.
2. **Download with `curl` or `wget`** (as shown above). They do not set the quarantine
   attribute, so no prompt appears.
3. **Install with a Go toolchain** — built locally, never quarantined:
   ```bash
   go install github.com/Open-MBEE/OpenSysML/cmd/sysml@latest
   go install github.com/Open-MBEE/OpenSysML/cmd/sysml-lsp@latest
   ```
   `sysml -version` reports the module version for a tagged build and the commit
   when that information was recorded by a checkout build.
4. **Clear the attribute** if you already downloaded the archive in a browser. Verify the
   checksum first: clearing the attribute disables a security check, so make sure the file
   really is the published one:
   ```bash
   shasum -a 256 opensysml-darwin-arm64.tar.gz   # compare against SHA256SUMS.txt
   xattr -d com.apple.quarantine /usr/local/bin/sysml /usr/local/bin/sysml-lsp
   ```
   `xattr -d: No such xattr` means the file was never quarantined. Use
   `xattr -c <file>` to clear all attributes, or `xattr -dr com.apple.quarantine <dir>` for a
   directory.

See [MACOS_DISTRIBUTION.md](../project/macos-distribution.md) for the root-cause analysis and for what
signing and notarizing the releases would take.

## Installing a solver (optional)

Nothing above needs an SMT solver. The whole guide, and every normative check
(`%constraint`, `%requirement`, `%satisfy`, `%eval`), runs on the concrete evaluator, which is
the normative implementation. A solver is needed only by the solving
commands (`%check`, `%explain`, `%solve`, `%configure`, `%optimize`), the MCP tools of the same names, the `holds` and `satisfiable` verification questions and the `smt` engine (`-engine smt`, `%engine smt`, verified against z3 only and is not covered under cvc5): an OpenSysML extension that asks whether a constraint *can* be satisfied rather than
whether it holds for a given object (see [reference/repl-commands.md](../reference/repl-commands.md)).

The solver is a separate program. OpenSysML runs it as a child process and talks to it in
SMT-LIB2; nothing is linked in and nothing is bundled in the release archives, which stay single
static binaries. Either [z3](https://github.com/Z3Prover/z3) (MIT) or [cvc5](https://github.com/cvc5/cvc5)
works; install z3 unless you have a specific reason to prefer cvc5. The solving commands
follow the design of the `ConstraintSolverService` in OpenMBEE's
[HMF](https://github.com/hivecore-dev/hmf) (Apache 2.0); see
[Acknowledgements](../../README.md#acknowledgements).

**macOS and Linux, Homebrew — automatic:** z3 is a dependency of the formula, so the
recommended install already gives you a working `%check`:
```bash
brew install Open-MBEE/tap/opensysml   # installs z3 too
brew install z3                        # or just the solver, next to a non-brew sysml
```

**Debian and Ubuntu:**
```bash
sudo apt install z3          # provides /usr/bin/z3
```

**Other Linux distributions** — each of these packages provides a `z3` executable:
```bash
sudo dnf install z3          # Fedora
sudo pacman -S z3            # Arch (extra/z3)
sudo apk add z3              # Alpine (community repository)
nix-shell -p z3              # nixpkgs, for one shell; or: nix profile install nixpkgs#z3
```
Only the apt command above was run during testing; the others come from the
distributions' package indexes (Fedora's `z3`, Arch's `extra/z3`, Alpine's `community/z3` and nixpkgs'
`z3`, each of which ships a `z3` program). If one of them fails, the most likely reason is that
the distribution has since renamed or dropped the package.

**Windows:** download the official prebuilt archive from
[z3's releases](https://github.com/Z3Prover/z3/releases): `z3-<version>-x64-win.zip` (for
example `z3-5.1.0-x64-win.zip`; `arm64` and `x86` builds are published too). Unzip it and
either add the archive's `bin` directory to `PATH`, or point `OPENSYSML_SMT` at the executable:
```powershell
$env:OPENSYSML_SMT = "C:\tools\z3-5.1.0-x64-win\bin\z3.exe"
```
[Scoop](https://scoop.sh) packages the same archive, so `scoop install z3` places `z3.exe` on
`PATH` automatically. The OpenSysML MSI installer bundles this same release under
`C:\Program Files\OpenSysML\z3` (on `PATH`) as its *SMT solver (Z3)* feature; deselect the
feature (`REMOVE=Z3`) if you want a different solver, or just set `OPENSYSML_SMT`, which takes
precedence over `PATH`.
The bundled z3 5.1.0 on Windows was verified by one run of the solver suites rather than by the
gates that verify 4.8.12; the compliance page's support statement says what that run covered.

**Any platform with Python — the `pip` fallback:** the `z3-solver` wheels (MIT) are published
for Linux, macOS and Windows and include the executable, not just the Python module:
```bash
python3 -m venv .venv
.venv/bin/pip install z3-solver     # z3 lands in .venv/bin/z3
```
Activating the virtual environment puts `z3` on `PATH`, and nothing else is needed. If you
prefer not to activate it, point at the executable instead:
```bash
OPENSYSML_SMT=$PWD/.venv/bin/z3 sysml model.sysml
```

**cvc5, the alternative backend:** there is no Homebrew formula and no Debian/Ubuntu package.
Download a prebuilt archive from [cvc5's releases](https://github.com/cvc5/cvc5/releases)
(`cvc5-Linux-x86_64-static.zip`, `cvc5-macOS-arm64-static.zip`, `cvc5-Win64-x86_64-static.zip`
and so on) and put its `bin/cvc5` on `PATH`. cvc5 is under a modified BSD licence, but
its default build links GMP under LGPL-3, and it can be built against GPL libraries (the
`*-gpl` archives are those builds). Those terms govern **redistributing** cvc5; they
do not affect the terms under which you may use OpenSysML, because OpenSysML links neither
solver.

An FMI runner is an optional extra of the same kind: `pip install opensysml[fmi]` installs the
`opensysml-fmi-runner` executable, and `OPENSYSML_FMI_RUNNER` points the `tool:fmi` engine at it
for `calc def`s imported from FMUs (see [reference/fmi.md](../reference/fmi.md)).

### Solver compatibility — pointing the driver at another solver

`OPENSYSML_SMT` accepts **any** executable that reads SMT-LIB2 on standard input and answers on
standard output, not only z3 and cvc5. The backend has to support the subset of SMT-LIB the
generated scripts use:

| Feature | What is emitted | z3 4.8.12 | cvc5 1.3.4 |
|---|---|---|---|
| Model output | `(set-option :produce-models true)` with `(get-value …)` | yes | yes |
| Unsat cores | `(set-option :produce-unsat-cores true)`, `:named` assertions, `(get-unsat-core)` | yes | yes |
| Incremental dialogue | more than one `(check-sat)` in a script, for `%configure … all` | yes | yes |
| Enumerations and variants | `(declare-datatypes …)` with nullary constructors | yes | yes |
| Strings | the `String` sort, compared for equality | yes | yes |
| Integer remainder | `div` and `mod` from the Ints theory | yes | yes |
| Nonlinear arithmetic | a product or quotient of two non-literal terms | yes | yes |
| Mixed arithmetic | the `AUFLIRA`/`AUFNIRA` logics, for a query over `Int` and `Real` | yes | yes |
| Non-standard logic | `(set-logic ALL)`, which datatypes and strings need | yes | yes |
| Objective optimization | `(maximize …)`/`(minimize …)`, for `%optimize` | yes | **no** — parse error |
| Objective priority | `:opt.priority`, a z3 extension | yes | **no** — answers `unsupported` |

The two columns record what each solver actually answered when probed on the test machine, not
what its documentation claims. Those two versions, z3 4.8.12 and cvc5 1.3.4, are the supported ones: the
solver gates run against them and refuse another version, which may work but is not promised. The last two rows are the only things cvc5
lacks, and `%optimize` is the only command that needs them: on cvc5 it declines and names
the missing extension. Every other command works on either solver. The `smt` engine (`-engine smt`, `%engine smt`) is not a command of this table: it is verified against z3 only and is not covered under cvc5, where cvc5 1.3.4 answers some of the engine's questions as z3 4.8.12 does and leaves others undecided, reported `not covered`, where z3 decides them.

Apart from the non-standard `ALL`, every logic a script sets is a standard SMT-LIB 2.6 logic
([the logic list](https://smt-lib.org/logics.shtml)): `QF_UF`, `QF_LIA`, `QF_NIA`, `QF_LRA`,
`QF_NRA`, `AUFLIRA`, `AUFNIRA`, whichever is the narrowest that covers what the query uses. `ALL`
is used only where the standard defines no logic for the feature at all (datatypes, strings),
and the script says so in a comment on the line above `(set-logic ALL)`.

A backend is probed the first time it is used, with one small script per feature the query
needs, and the results are cached for the process. Anything the backend refuses is reported
rather than worked around:

```
sysml> %explain P::C
error: the SMT solver does not support a feature this query needs: mysolver does not support
SMT-LIB 2.6 unsat cores: `:produce-unsat-cores` with `:named` assertions and `(get-unsat-core)`
(unsat-cores), which explaining a conflict needs: it rejected the script: unsupported;
install a solver that supports it or set OPENSYSML_SMT to one
```

This is one of three ways a solver run can end without a verdict. A solver
that crashes, exits or answers unreadably produces a solver *process* error naming the stage at
which it failed, and a solver that answers without deciding produces the verdict `unknown`
together with the reason it gave. In none of these cases is a verdict guessed.

To validate another solver end to end, run the portability harness against it. The harness
reports each feature as `pass`, `refuse` (the backend said it does not support the feature) or
`fail` (the backend rejected a script, which you should report as a bug):

```bash
OPENSYSML_SMT=/path/to/mysolver go test ./internal/exec/solve -run TestPortability -v
```

### Verifying the solver is found

`%check` names the solver it used, so the verdict line tells you which one was found:

```
sysml> %check P::C
✗ Constraint C is unsatisfiable (z3, 8ms)
```

The solver is found in this order: `OPENSYSML_SMT` first (an executable name or a path; if it
names something that does not exist, that is an error, not a silent fallback), then `z3` on
`PATH`, then `cvc5`. When both are installed, z3 wins regardless of where they sit in `PATH`.
An executable whose name contains `z3` or `cvc5` is started with that solver's arguments and any
other with none; `OPENSYSML_SMT_DIALECT` (`z3`, `cvc5` or `stdin`) states it for a wrapper or a
renamed binary whose name does not.
`OPENSYSML_SMT_TIMEOUT` (default `10s`) limits a single query; when it expires the verdict is
`unknown` rather than an error. See [reference/environment.md](../reference/environment.md).

If no solver is installed anywhere, `%check` and `%explain` say so instead of giving a verdict, and
every other command is unaffected:

```
sysml> %check P::C
error: no SMT solver found: install z3 (`apt install z3`, `brew install z3`) or cvc5, or set OPENSYSML_SMT to a solver executable; looked for [z3 cvc5] on PATH
```

## Container image

Every release publishes `openmbee/opensysml` to Docker Hub for `linux/amd64`
and `linux/arm64`, tagged with the release version (`openmbee/opensysml:0.14.1`)
and, for the newest release that is not a pre-release, `latest`. The image runs
`sysml-grpc` as its entrypoint, and carries `sysml` and `sysml-lsp` beside it in
`/usr/local/bin`, so a service that talks to `sysml-grpc` as a sidecar and then
calls `sysml -convert` needs one image. It is built on
`gcr.io/distroless/static`: static binaries, CA certificates, a non-root user
and nothing else — no shell and no package manager.

```bash
docker run --rm -p 50051:50051 -p 8081:8081 \
  -e OPENSYSML_GRPC_TOKEN="$(openssl rand -base64 32)" \
  -v "$PWD/tls:/run/tls:ro" openmbee/opensysml:latest \
  -host 0.0.0.0 -port 50051 -health-port 8081 \
  -tls-cert /run/tls/server.crt -tls-key /run/tls/server.key
curl -fsS http://localhost:8081/health
# {"service":"sysml-grpc","status":"ok","version":"v0.14.1"}
```

Port 50051 serves gRPC, Connect and gRPC-Web (see
[Service transports](../reference/service-transports.md)); port 8081 answers
`GET /health`, which is also served on 50051, so a deployment that probes the
main port can pass `-health-port 0` and expose one port. The image binds every
interface of the container (`-host 0.0.0.0`, which is what makes `-p` work),
and an address other machines reach is served only with a bearer token: give
one as `OPENSYSML_GRPC_TOKEN`, or mount a file and name it with `-token-file`,
and every client call carries it as `Authorization: Bearer` (each client's
token option or `$OPENSYSML_GRPC_TOKEN` on its side). Without one the
container exits at once, saying so. The token crosses the network only over
TLS: mount a certificate and key and name them with `-tls-cert` and
`-tls-key`, as above, or — behind a proxy that terminates TLS in front of the
container — accept the clear transport explicitly with
`-allow-insecure-token-transport`; without either the container exits at once
too. `GET /health` needs no token. The arguments after the image name replace
the defaults (`-host 0.0.0.0 -port 50051 -health-port 8081`):

```bash
docker run --rm -p 9000:9000 -v "$PWD/grpc.token:/run/secrets/grpc.token:ro" \
  openmbee/opensysml:latest -host 0.0.0.0 -port 9000 -health-port 0 \
  -token-file /run/secrets/grpc.token -allow-insecure-token-transport
```

A deployment behind a proxy that authenticates callers itself, on a network
that is trusted, can decline the token explicitly; nothing implies it:

```bash
docker run --rm -p 50051:50051 openmbee/opensysml:latest \
  -host 0.0.0.0 -port 50051 -health-port 8081 -allow-unauthenticated
```

The knobs a deployment sets, as arguments or environment:

- `-host`, `-token-file`, `-token`, `OPENSYSML_GRPC_TOKEN`, `-tls-cert`,
  `-tls-key`, `-allow-insecure-token-transport` and `-allow-unauthenticated`,
  above.

- `-cors-allowed-origins <origin,…>` names the exact browser origins a Connect
  or gRPC-Web client may call from; native clients need no entry.
- `-file-root <dir>` confines the files a request names by path (`file_path`,
  `layout_path`) to that directory: a relative path is taken from it, and a path
  elsewhere, or a symbolic link that leads out of it, even on the way
  to a file inside it, is refused with
  `PERMISSION_DENIED`. Without it the service reads any path its own privileges
  reach, so set it on a service that other machines can call.
- `-serve-external-engines <name,…>` (or `all`) names the engines of the
  [`OPENSYSML_ENGINES` manifest](../reference/external-engines.md) this service
  runs for its clients. Without it
  they are listed by `ListEngines` but a request naming one is refused, since
  it would run a program on the server; pass the manifest with `-e
  OPENSYSML_ENGINES=…` and the tools it names must be in the image's
  filesystem, which carries none.
- `OPENSYSML_LIBRARY_PATH` replaces the embedded standard library with a
  directory, a `.kpar` archive, or a directory of archives; mount it into the
  container and name the mount: `-v /srv/sysml-lib:/lib/sysml:ro -e
  OPENSYSML_LIBRARY_PATH=/lib/sysml`.
- `XDG_CACHE_HOME` (`/home/nonroot/.cache` in the image) holds the standard
  library's symbol cache. Under a read-only root filesystem, mount a writable
  volume there or the service runs uncached and logs so once.

The other binaries run through `--entrypoint`:

```bash
docker run --rm -v "$PWD:/work" -w /work --entrypoint sysml \
  openmbee/opensysml:latest -convert ttl model.sysml
```

`make docker` builds the same image locally as `openmbee/opensysml:dev`, with
the version `git describe` reports, for the local platform.

## From source

**Prerequisites:**
- Go 1.26 or later
- Git
- Make (optional but recommended)

**Build:**
```bash
git clone https://github.com/Open-MBEE/OpenSysML.git
cd OpenSysML
make build       # builds bin/sysml, bin/sysml-lsp, bin/sysml-grpc, bin/sysml-jupyter-kernel and bin/sysml-mcp
# OR
go build -o sysml ./cmd/sysml
go build -o sysml-lsp ./cmd/sysml-lsp
```

**Install (optional):**
```bash
make install     # installs to $GOBIN, or $GOPATH/bin when GOBIN is unset
# OR
sudo mv bin/sysml bin/sysml-lsp bin/sysml-grpc bin/sysml-jupyter-kernel bin/sysml-mcp /usr/local/bin/
```

**Install binaries and manual pages, the way a package does:**
```bash
sudo make install-tree prefix=/usr/local
man sysml
```

`install-tree` honours the usual GNU variables — `DESTDIR`, `prefix`,
`exec_prefix`, `bindir`, `datarootdir`, `mandir`, `man1dir` — so a distribution
package stages it without writing outside its build root:

```bash
make install-tree DESTDIR="$pkgdir" prefix=/usr
```

It installs `sysml`, `sysml-lsp` and `sysml-grpc` into `$(bindir)`, and
`sysml.1`, `sysml-lsp.1` and `sysml-grpc.1` into `$(man1dir)`. The pages are
committed under `packaging/man/man1`, so building a package needs no documentation
converter and no network. They are generated from each command's own
description: `make man` rewrites them and `make man-check` (which CI runs)
fails if a committed page is not what the command renders. Each binary can also
write its own page, which is what `make man` calls:

```bash
sysml -man > sysml.1
```

Homebrew installs the pages for the binaries it ships, from the release bundle,
so `man sysml` and `man sysml-lsp` work after
`brew install Open-MBEE/tap/opensysml`. `sysml-grpc` is published raw for the
Python client rather than in the bundle, so its page comes from a source
install.

## WebAssembly builds (optional)

Releases ship the combined `sysml-wasm.wasm` module with its `wasm_exec.js` (see
[WebAssembly builds](../reference/wasm.md)); the same source builds for both of Go's
WebAssembly targets, for a host that runs modules rather than executables:

```bash
make build-wasm
```

They run under a WASI preview 1 runtime or through the toolchain's `wasm_exec`.
What works there, what a WebAssembly host refuses and the reason it gives, and
the constraints a Node run has are in
[WebAssembly builds](../reference/wasm.md).

---

Next: [2. Your first model](02-first-model.md).
