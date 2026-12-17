# Coverage gap: edit tests do not cover a rename when an existing diagnostic message embeds the renamed symbol

Run:

    ./review/repros/check/coverage_edit_rename_gap/check.sh

The script statically shows that existing "pre-existing errors do not refuse an
edit" tests cover only `SetValue` on a name-resolution error whose message does
not contain the edited declaration's name, and that no edit test mentions
`specialization-cycle` diagnostics, where messages embed `sym.Name`. The
verifiable defect this gap misses is `../edit_rename_message_identity` (expected
to fail).
