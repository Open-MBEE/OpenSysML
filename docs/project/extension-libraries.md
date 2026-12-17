# Extension libraries — Go module requirement and engine contract

The non-normative OpenSysML extension libraries (`OpenSysMLMathFunctions`,
`DocumentQueries`, `IdentityMetadata`, `DiagramLayout`, `OOSEM`, `MOSA`,
`StateSpaceIntegration`, `Stochastic`, `RandomFunctions`, `Simulation`,
`AnalysisRecords`, `MigrationMetadata`, `OpenSysMLRenderings`, `StateActivity`,
`StateMachines`, `SysMLValidation` and `QVTSView`)
are maintained upstream at
[Open-MBEE/OpenSysML-Extensions-Library](https://github.com/Open-MBEE/OpenSysML-Extensions-Library),
with their history imported from this repository. Other tools get them from
that repository or from the `.kpar` project archive each upstream release
attaches.

OpenSysML bundles them from that repository's Go module and keeps no copy of
its own:

- `go.mod` and `tools/go.mod` require
  `github.com/Open-MBEE/OpenSysML-Extensions-Library` at one version, a
  commit on `develop` and a tagged release on a release branch. The module
  embeds its `libraries/`, `engine-contract.json`, the two project manifests
  and the `LICENSE`.
- `internal/workspace/libs` serves the module's units beside the OMG library
  under the names they have always had, `OpenSysML Libraries/<Unit>`, so
  diagnostics, cache keys and the library snapshot do not depend on where the
  text is embedded from. Every build path fetches the module like any other
  dependency; nothing is fetched at run time.
- `scripts/sync-extension-libraries.sh --ref REF` moves the requirement in
  both Go modules and the `ExtensionCommit` the reference tools link
  extension declarations at; `--source DIR` builds against a local upstream
  checkout through a `replace`, which is never committed. `--check` (run by
  `make extension-libraries-check`, which CI runs on every pull request)
  fails when the two modules require different versions, when either
  replaces the module, when `ExtensionCommit` is not the required commit, or
  when a copy of the libraries reappears in this repository. Edits are never
  made here: they go upstream and the requirement moves.
- Tools that need a directory rather than an embedded file system (the pilot
  validators' `--extension-library DIR`) are handed
  `build/extension-libraries/OpenSysML Libraries/`, which the referee tools
  write from the bundled text on each run; it is a build output and is not
  committed.
- `engine-contract.json`, carried by the module beside the libraries, is the machine-read
  contract: the qualified names the engine binds — the functions the runtime
  registry implements, the metadata and features it reads, the document
  elements the doc and query plans compile, and the names the SysML v1
  migrator writes. `internal/exec/runtime/engine_contract_test.go` holds the
  registry to the manifest's `function` entries;
  `tests/hygiene/engine_contract_test.go` derives every extension-qualified
  name the code binds and requires it to be a manifest entry. Breaking the
  contract upstream requires a `contract` bump, a coordinated OpenSysML pull
  request that moves the requirement, and a MAJOR upstream release.
- `.github/workflows/extension-libraries-upstream.yml` is the advisory
  nightly: it requires the upstream `main` (or a dispatch-given ref), checks the
  library snapshot and runs the whole suite in both Go modules (`./...` and
  `tools`), so an upstream change that
  breaks OpenSysML surfaces within a day. It is not a required check.

## The published project

Upstream is a KerML 10.3 project interchange. Its root holds the two manifests:

- `.project.json` (KerML 1.0 Table 12): `name` "OpenSysML Extensions Library",
  `publisher` "Open-MBEE", `version` equal to the release tag, `license`,
  `website`, and as `usage` the nine OMG 20250201 standard-library archives the
  units depend on.
- `.meta.json` (Table 13): `index` from each root namespace to its unit at
  `libraries/<Unit>.sysml|.kerml`, `metamodel`, `created`, and a SHA-256
  `checksum` per unit and for `LICENSE`.

The tagged tree is the project; the archive is derived from it.
`scripts/build-kpar.py` upstream writes `opensysml-extensions-library-<version>.kpar`
holding exactly the two manifests and the files `.meta.json` records, at their
repository paths (`libraries/…`, `LICENSE`), and a release attaches it to the
`v<version>` tag.

A consumer declares the library in its own `.project.json` by the repository's
IRI with the version after `@` — the ECMA-427 package URL a package manager
writes, or its `pkg:git/` alias, read alike:

```json
{"usage": [{"resource": "pkg:generic/OpenSysML-Extensions-Library?vcs_url=git%2Bhttps:%2F%2Fgithub.com%2FOpen-MBEE%2FOpenSysML-Extensions-Library%401.0.0"}]}
{"usage": [{"resource": "pkg:git/github.com/Open-MBEE/OpenSysML-Extensions-Library@1.0.0"}]}
```

Whatever installs it puts the tagged tree, or the archive, under `lib/` or
`.sysand/lib` beside that `.project.json` — conventionally
`lib/open-mbee-opensysml-extensions-library_1.0.0/` or
`lib/open-mbee-opensysml-extensions-library_1.0.0.kpar` — and OpenSysML reads
it from there with no flag: the usage is matched to the installed project by
the slugs of the IRI's last two path segments against the manifest's
`publisher` and `name`, which is why the project is named so that its slug is
the repository's. An archive's checksums are verified on reading; a changed
unit refuses the archive with a warning on its path. OpenSysML also bundles the
same twenty-two units, so an import resolves either way — the files a load lists
(`-validate` on the project, `:load` in the REPL) tell which copy answered.
`tests/kpar/extensions_test.go` lays this out end to end, in both forms, from
the module's files.

### The bundled units are the published project

The module carries the manifests and the `LICENSE` they record beside the
units, and `internal/workspace/libs/extensions_project_test.go` holds what the
loader serves to them: every bundled unit's SHA-256 equals the checksum
`.meta.json` records for `libraries/<Unit>`, every recorded unit is bundled,
and each unit declares exactly the root namespaces the `index` names for it.
`TestEmbeddedSourceServesTheExtensionsModule` holds the served bytes to the
module's, so the bundle is the project at the required version, not a copy
that resembles it.

The loader serves only the units and the engine contract; the manifests are
never a load input.
