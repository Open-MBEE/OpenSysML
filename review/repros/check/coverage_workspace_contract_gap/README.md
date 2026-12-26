# Coverage gap: no workspace test checks removing the flagged document resolves a grouped `library-declared-twice` finding

Run:

    ./review/repros/check/coverage_workspace_contract_gap/check.sh

`Finding.Document` (`internal/check/workspace/duplicate_library.go:26-29`)
promises that removing or renaming the document resolves the finding. The
existing multi-file grouping test only checks the finding's fields, never removes
`f.Document`; the only `ws.Remove` assertion is the single-file case
`TestDuplicateLibrariesReportsAUserLibraryDeclaredTwice`. The missed defect is
reproduced by `../duplicate_library_grouped_document` (expected to fail).
