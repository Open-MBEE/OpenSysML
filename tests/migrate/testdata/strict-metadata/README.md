# Strict migration notation baselines

`notation-sha256.json` records the SHA-256 of the vehicle fixture's generated SysML
in each strict/portable combination before metadata-loss reporting was added.
The baseline was generated from OpenSysML commit
`f07e9c9e3d` with the CLI, using a fresh output directory for each mode.

These digests assert that adding report findings does not change notation. They
avoid copying the portable mode's inlined libraries into large golden fixtures.
An intentional notation change requires reviewing and regenerating the affected
mode's digest; a report-only change must leave all four unchanged.
