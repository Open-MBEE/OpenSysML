- A `then <target>;` written right after a state's `do` or `exit` action is reported as `nonstandard-notation`:
  a warning by default, an error under strict conformance. `StateBodyItem` admits a transition after an
  `entry` action alone (SysML 2.0 §8.2.2.18), and the pinned pilot rejects the form as a syntax error.
