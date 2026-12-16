# Translation-area reproducers

Run all reproducers from the repository root:

    go test ./review/repros/translate -v -timeout 120s

They are intentionally failing tests on the current tree. Every test except the
control `TestTurtleSingleLineStatements` asserts the correct behavior and fails
on the defect named in `review/reports/translate.md` (all failing tests report
the wrong behavior output in their failure message):

- `codegen_ident_escape_test.go` / `TestCodegenEscapesNamesInDiagnostics`
  — generated C/Go embed raw calc and parameter names in string literals and
  comments; a legal unrestricted name with a quote breaks source compilation.
- `fmi_start_injection_test.go` / `TestFMIStartTextInjectsNotation`
  — FMU `start` text for Integer/Enumeration (and rejected Real) is inserted
  into SysML notation unchecked; a newline injects declarations.
- `fmi_string_escape_test.go` / `TestFMIStringStartIsNotGoQuoted`
  — `fmi.Notation` uses Go `strconv.Quote`, emitting `\uXXXX`/`\xNN` escapes
  KerML string literals do not admit.
- `migrate_literal_injection_test.go` / `TestMigrateLiteralIntegerInjectsNotation`
  — migrated UML `LiteralInteger`/`LiteralUnlimitedNatural` values inject raw
  notation through an embedded newline.
- `migrate_image_url_test.go` / `TestMigrateImageBaseURLAllowsProtocolRelativeHost`
  — `//host/path` image sources replace the configured `-image-base-url` host.
- `migrate_nonfinite_geometry_test.go` / `TestMigrateNonFiniteStreamGeometry`
  — MagicDraw stream geometry accepts `NaN`/`+Inf` and writes them as
  `DiagramLayout` coordinates.
- `sysmlapi_truncation_test.go` / `TestElementsSilentTruncation`
  — `sysmlapi.Client.Elements` pages past `maxPages` and returns a partial
  listing with a nil error.
- `turtle_lang_injection_test.go` / `TestTurtleLanguageTagIsNotEscaped`
  — an unvalidated RDF language tag injects a triple into `WriteTurtle` output.
- `turtle_prefix_escape_test.go` / `TestTurtlePrefixNamespaceInjection`
  — a parsed Turtle prefix namespace injects a triple when written back out.
- `turtle_parse_test.go` — `TestTurtleSingleLineStatements` (full IRIs) passes as
  a control; `TestTurtlePrefixedNameFollowedByDot` fails because legal Turtle
  with a prefixed-name statement ending in `.` before another same-line
  statement is rejected.
- `archive_stream_bounds_test.go` / `TestArchiveStreamBoundsAreNotEnforced`
  — archive symbol streams bypass the per-entry and cumulative size bounds;
  oversized/unreadable streams are silently skipped.
- `reposync_determinism_test.go` / `TestReposyncAmbiguousMetaclassDiagnosticIsNondeterministic`
  — the same ambiguous graph produces different diagnostic subjects across runs
  because `settleViews` iterates a map.
- `mtip_keyed_test.go` / `TestMTIPKeyedDoesNotSortNumericKeysAroundNonNumeric`
  — `mtip.keyed`'s invalid comparator leaves numeric placement keys unsorted
  around a non-numeric key.
- `api_json_collection_scaling_test.go` / `TestAPIJSONCollectionImportIsQuadratic`
  — doubling a collection from 2,000 to 4,000 members grows import time ~4x,
  demonstrating the quadratic duplicate scan in `apiJSONCollection`.
