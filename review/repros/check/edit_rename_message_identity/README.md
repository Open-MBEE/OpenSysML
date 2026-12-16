# Rename refused on an already-invalid model because the diagnostic message changed

Run (expected to FAIL while the defect exists):

    go test ./review/repros/check/edit_rename_message_identity -v

The model `package P { part def A :> B; part def B :> A; }` already has two
`specialization-cycle` errors, whose messages embed the symbol name (`A
participates in a specialization cycle`, `B ...`). Renaming `P::A` to `C` leaves
the same two errors, but the first message now reads `C participates ...`.
`edit.Model.validate` compares diagnostics by `source + code + message`
(`internal/check/edit/validate.go:180-199`, `introduced`), so it treats the
pre-existing renamed error as newly introduced and refuses the edit with
`FailureResultInvalid`.

Expected failing output:

    reported as introduced: specialization-cycle: C participates in a specialization cycle
    rename refused on an already-invalid model: the edited model is not valid: C participates in a specialization cycle
