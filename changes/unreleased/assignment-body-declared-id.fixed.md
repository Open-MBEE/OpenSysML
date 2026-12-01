- An assignment may end in a body (`assign x := 1 { … }`, `action a assign x := 1 { … }`), as the
  grammar gives it; the parser asked for `;`. A transition's effect takes the same body
  (`do assign x := 1 { … } then Ready;`, SysML v2 §8.2.2.18.3 `TransitionAssignmentActionUsage`),
  after which the transition goes on to its `then`. The pilot implementation 2026-09.1 accepts
  both forms. Converting from RDF, an unnamed assignment whose
  element id is not the one its position implies states the id in that body instead of being
  refused, and an `about` annotation written in an `if` branch or a loop body, an `ElementId` one
  included, now annotates the element it names: it was ignored, so a node declared there lost its
  declared id. An unnamed `if`, `while` or `for` node with such an id is still refused, since the
  notation gives it neither a name nor a body of its own.
  Running an assignment whose body declares steps performs them and then makes the write, so the
  value reads what they left; it was refused. A parameter such a body declares (`in item s;`,
  `out attribute r = 7;`) is a feature its steps may read, not a step or a result.
  A member of an unnamed assignment's or send's body that holds a reference (`assign x := 1 { part q : P; }`,
  the transition-effect form included) is now written back from RDF: the body's members had no
  qualified name on the reading side, so the conversion was refused.
  In an assignment's body, an `in` parameter after a value ending in a name
  (`assign y := x { in item s; }`) is the assignment's parameter rather than a syntax error, a control
  node is accepted as it is in any action's body, and a `send` in the body of an action written as
  an assignment is a node of its own that keeps the id it declares.
  A value invoked with a body that yields a result (`assign y := f { in i; i };`, in a conditional
  too) is still that invocation, a succession between the members of a bare assignment's or send's
  body is accepted, a comment between an action's name and the `send` or assignment it is written as
  no longer hides the statement's parameters, a control node in such an action's body is reported
  once, and the library snapshot format is bumped for the assignment's body.
  A body that ends in documentation or a member rather than a result (`assign y := x { in p; doc /* … */ }`)
  is the assignment's own, decided by looking ahead instead of by parsing the body twice, and an action
  with a comment before its `send` is written back from RDF. A body with no result that the value goes on
  after (`assign y := F { in i : Integer; };`, or the same before `else`) is the invocation's, as before.
  The editor outline and the workspace symbol search list the members of an unnamed assignment's or
  send's body, in a branch, a loop or an unnamed transition's effect too, and a named documentation
  after a parameter in such a body (`assign y := x { in p; doc Detail /* … */ }`) is read.
