- Behavior statements read back from `sysml -convert api-json -interchange` (and under `-id uuid`)
  where the conversion had been refused: a state's entry action (a bare `entry;` included), a
  message between parts, the condition of an `if` and a `while`, the variable, collection and body
  of a `for`, a transition with or without an effect, and a succession from `start` or to a member
  declared later. A named `if`, `while` or `for`, a named loop body and a named branch read back
  too.
- An action written as the branch of an `if`, an `else if` included, is exported as the
  conditional's own parameter, as the pilot implementation exports it, not as a wrapper action
  owning the one written. With `-interchange` an unnamed `action { … }` branch reads back as
  `{ … }`.
