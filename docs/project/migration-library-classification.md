# SysML v1 migration library-classification cache

The migrator memoizes whether each source element belongs to library content within one
migration. Both true and false classifications are retained, and an ownership walk stops
at a previously classified ancestor. Standard profiles, user profiles, explicit library
markers and packages whose names resemble libraries retain their existing classification.
No cache is shared between migrations.

## TMT comparison

Measured on 11 December 2026 (Asia/Kolkata), Linux amd64, Intel Core Ultra 9 185H.
The source was the June 2018 TMT XMI extracted from the
[pinned public archive](https://github.com/Open-MBEE/TMT-SysML-Model/blob/bf2063e0a918e519c016f0232616c3907eb0ea86/TMT.mdzip).
The archive SHA-256 was `175cfd88f5d1402775414a5cd3def6fd8272f0d277dad07f1297d51977f5444a`.
The input matched its `com.nomagic.magicdraw.uml_model.model` member byte-for-byte,
with SHA-256 `5a0cfbefaedf4eafae25ebd2b851323c613dd479f51f03c7a6312eda6dba1e1e`.

The baseline was commit `f07e9c9e3d6f45c874c697f8c29a05facdce8240`; the candidate was
that commit with the per-migration library cache. Both binaries used Go 1.27.4,
`CGO_ENABLED=1`, `GOAMD64=v1`, and `go build -o <binary> ./cmd/sysml`, without
additional compiler or linker flags. Both embedded the same generated standard-library
snapshot and used the same default PGO profile:

- `cmd/sysml/default.pgo`: `6ad8347f5a48a77db9d31d8514e76e3d3345bdc83671626c377a070419f807be`.
- `internal/workspace/libs/stdlib.snapshot`: `db1f783cee8e33e5009c059d22253490b1f9fbf74c7616bd7a9ae30479b89bd2`.

The CLIs ran sequentially, baseline first, with the same source path and these options,
in separate output directories. `OPENSYSML_LIBRARY_PATH` and `SYSML_LIBRARY_PATH`
were unset for both:

```sh
<binary> <tmt-2018.xmi> -from xmi -migrate sysml \
  -o <output-directory>/candidate.sysml \
  -migration-report <output-directory>/report.txt
```

| Build | End-to-end elapsed seconds | Exit status |
| --- | ---: | ---: |
| Baseline | 590.64 | 0 |
| With cache | 80.42 | 0 |

Other compilation and tests ran on the host during this single paired measurement;
load varied. These timings are descriptive evidence from this host, not a controlled
speedup estimate or a CI threshold.

Both outputs were compared byte-for-byte and were identical:

| Artifact | Bytes | SHA-256, identical for both builds |
| --- | ---: | --- |
| Generated SysML | 35,689,595 | `b92bbba7743990e9b9ee7863c0f5d473382672db42cb8c45264d3cd5422c31e4` |
| Text migration report | 37,425,758 | `85c1fc65e956c64c85ec41cbe9a0c3d4af9c3955f26f90a1bcd4d0a05cf010d3` |

The report records its input path, so a reproduction using another source path can have a
different report digest; the two builds in a comparison must use the same path.

## Regression checks

`TestLibraryClassificationOwnership` checks positive and negative decisions, nested
ownership, cached parents, user profiles within libraries and ordinary packages with
library-like names. `TestLibraryClassificationIndependentMigrations` migrates bundled
libraries, user libraries and user profiles in different orders and compares complete
results. `BenchmarkLibraryClassificationDepth` exercises repeated queries at different
ownership depths and reports allocations without imposing a wall-clock threshold.

Run the focused checks and the existing migration fixture suite with:

```sh
go test ./internal/translate/migrate ./tests/migrate
go test ./internal/translate/migrate -run '^$' \
  -bench BenchmarkLibraryClassificationDepth -benchmem
```

CI does not need the TMT archive to run these regression tests. Repeat the matched CLI
comparison separately when evaluating end-to-end performance.
