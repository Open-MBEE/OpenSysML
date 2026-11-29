- Validating an object as a whole (`validate_instance`, the `ValidateInstance` RPC, `%validate`,
  `-validate=<object>`) checks the asserted constraints of the structured attribute values the
  object and the objects it holds own, each named by its path (`sample`, `spares[2]`). An
  attribute typed by an `attribute def` with features was skipped, so a false assertion on it left
  the object reported valid.
- Validating an object as a whole also checks the objects its `ref` usages are bound to, and what
  those hold and reference in turn, each once under the first path that reaches it. A plain `ref`
  was skipped where a `ref part` was followed, so a false assertion on a referenced object left the
  object reported valid.
