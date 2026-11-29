- Validating an object as a whole (`validate_instance`, the `ValidateInstance` RPC, `%validate`,
  `-validate=<object>`) checks the asserted constraints of the structured attribute values the
  object and the objects it holds own, each named by its path (`sample`, `spares[2]`). An
  attribute typed by an `attribute def` with features was skipped, so a false assertion on it left
  the object reported valid. Solving an object (`%solve <object>`) states those assertions too.
