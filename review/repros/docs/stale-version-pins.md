# Finding 7 — Stale version pins in install snippets

**Location:** `docs/clients.md:52`, `docs/clients/rust.md:13`,
`docs/reference/rust-api.md:12`, `docs/guide/09-clients.md:85`, `README.md:473`.

**What/why:** Four Rust snippets tell users `opensysml = "0.9"` while the current release is
`v0.13.0` (`client/python/opensysml/_version.py`); for 0.x SemVer, `"0.9"` matches only the
0.9 series, so readers install an old client. `README.md:473` similarly tells Go users to pin
`@v0.3.0`.

**Run:**

```bash
python3 review/repros/docs/verify.py 7
```

**Expected failing output (current tree, exit 1):**

```text
REPRODUCED [7]: finding is present (expected failing/wrong output above)
  observed: current release version is 0.13.0 (series 0.13)
  observed: docs/clients.md:52: <p><code>opensysml = "0.9"</code> installs the client from crates.io.</p>
  observed: docs/clients/rust.md:13: opensysml = "0.9"
  observed: docs/reference/rust-api.md:12: opensysml = "0.9"
  observed: docs/guide/09-clients.md:85: opensysml = "0.9"
  observed: README.md:473: module, so a Go program pins it with `go get github.com/Open-MBEE/OpenSysML@v0.3.0`
  observed: Cargo "0.9" matches only 0.9.x, so the snippets install an old client
```

**Fix direction:** Update snippets to the current series (`"0.13"` / current tag) or use
`cargo add opensysml` / `@latest` forms that do not go stale.
