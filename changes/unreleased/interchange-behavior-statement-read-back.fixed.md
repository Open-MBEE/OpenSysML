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
- An unnamed branch or loop body that states a type, a subsetting or a short name
  (`if c action : A { … }`, `for i in s action <b> { … }`) keeps that declaration when read back
  from `-interchange`, and `else { if c { … } }` stays a block instead of becoming `else if`.
- An element form whose memberships make an element one of its own owners is refused, naming
  the cycle, where reading it back beside a named `if`, `while` or `for` did not end.
- Read back from `-interchange`, `first start;` written after other members keeps its place, a
  `loop` whose body is declared (`loop action l { … } until c;`) stays that loop instead of
  gaining an `in attribute;` member, and a named `if` whose named branch refers to a member
  outside it (`action t if c action a { perform q; }`) is no longer refused.
- A succession to an unnamed member inside a branch or loop body (`if c { perform q; action r;
  first r then q; }`) reads back from `-interchange`, where it was refused.
- A branch or loop body that declares only a short name and refers to a member outside it
  (`if c action <t> { perform q; }`, and the same for an `else` branch and a `while`, `for` or
  `loop` body) reads back from `-interchange -id uuid`, where it was refused.
- A reference to an element that declares only a short name (`action <t> { perform t; }`, also as a
  branch or loop body) reads back from `-interchange` by that short name. It was written as
  `perform '@0';`, which does not validate, or refused.
