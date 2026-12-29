# Finding 1 — README client claims are stale

**Location:** `README.md:342`, `README.md:345-347`, `README.md:463-464`,
`README.md:613-614`, `README.md:668-671`.

**What/why:** The public README describes the Go, Rust, Java and Node clients as far smaller
than they are and says the Java client is not on Maven Central. This contradicts
`docs/reference/clients.md:56-103` and each client's README, and misleads readers choosing a
client or package.

**Run:**

```bash
python3 review/repros/docs/verify.py 1
```

**Expected failing output (current tree, exit 1):**

```text
REPRODUCED [1]: finding is present (expected failing/wrong output above)
  observed: README.md:342 says Go API edit/convert/verify/exec/Query are out of scope; client/opensysml implements Convert/ApplyEdits/Verify*/ExecuteAction/Query
  observed: README.md:345 calls Rust a v1 parse/eval/instantiate client; client/rust/README.md documents convert/verify/analysis/editing/queries
  observed: README.md:346 says Java edit/conversion/sweeps/documents are out of scope; client/java/README.md:373 says every RPC is a method
  observed: README.md:613 says only Go/Python/.NET cover every RPC and Node/Java/Rust are a v1 subset; docs/reference/clients.md:56 says Go/Java/Julia/MATLAB reach every RPC (and Python/Node/Rust/.NET too)
  observed: README.md:463 says no Java release is on Maven Central yet; client/java/README.md:14 and docs/reference/java-api.md:18 say it is on Central from 0.10.1
  observed: README.md:668 says Node version 1 covers only load/eval/lookup/instantiate; docs/clients/node.md documents verification, analysis, editing, conversion, documents
```

**Fix direction:** Regenerate/update the README status table, Clients section, per-client
summaries and Releases bullet from `docs/reference/clients.md` and the client READMEs.
