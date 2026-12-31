# Finding 8 — `service-transports.md` RPC count and capability table are stale

**Location:** `docs/reference/service-transports.md:23`,
`docs/reference/service-transports.md:52-54`; also `client/rust/README.md:46` repeats the count.

**What/why:** The page says "the same twenty-five RPCs of `api/proto/sysml.proto`", but the
proto has 33 `rpc` declarations. Its capability table omits three capabilities defined and
served in `internal/frontend/grpc`: `instance_paths`, `query_result_view`,
`symbol_member_direction` (all documented by other reference pages). A client author using the
reference could ignore a capability the service advertises.

**Run:**

```bash
python3 review/repros/docs/verify.py 8
```

**Expected failing output (current tree, exit 1):**

```text
REPRODUCED [8]: finding is present (expected failing/wrong output above)
  observed: api/proto/sysml.proto defines 33 rpc declarations; service-transports.md:23 says 'same twenty-five RPCs'
  observed: capabilities defined in internal/frontend/grpc but absent from the capability table: instance_paths, query_result_view, symbol_member_direction
```

**Fix direction:** Regenerate/update the count from the proto and add the missing capabilities
to the right rows; correct the Rust README count.
