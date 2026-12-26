# Grouped workspace finding names packages from other files than the one it is attached to

Run (expected to FAIL while the defect exists):

    go test ./review/repros/check/duplicate_library_grouped_document -v

Two copies of two library packages live in two different files under two trees
(`/ws/used/{P,Q}.sysml` and `/ws/copy/{P,Q}.sysml`). `WorkspaceFindings` reports
one finding attached to the lexicographically first shadowed file listing both
`P` and `Q`, although that file declares only one; removing the flagged file
leaves another finding on the other file. This contradicts
`workspace.Finding.Document` (`internal/check/workspace/duplicate_library.go:26-29`):
"the one holding the declaration references do not resolve to, where removing
or renaming it resolves the finding".

Expected failing output:

    finding attached to /ws/used/P.sysml (span {Offset:16 Len:1}) listing packages [P Q]: library packages P, Q are declared both under /ws/used and under /ws/copy; ...
    finding on /ws/used/P.sysml lists 2 packages [P Q] although the document declares one
    removing the flagged document /ws/used/P.sysml did not resolve the finding: 1 finding(s) remain: [{Document:/ws/used/Q.sysml ...
