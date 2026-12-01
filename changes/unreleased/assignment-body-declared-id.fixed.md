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
  Braces after a name in an assignment's value are the assignment's own body, as the pilot
  implementation 2026-09.1 reads them, so no name there is invoked with a bare body:
  `assign y := f { in i; i };`, the same before `else`, in parentheses or before an operator
  (`assign y := f { in i; } + 1;`) are syntax errors where they were invocations. Write the body in
  an argument list (`assign y := f({ in i; i });`); a body after `->` and an attribute's value
  (`attribute z = f { in i; i };`) are unchanged. Converting from RDF or the API element form writes
  an assignment's value that way, so a graph stating the bare form still converts; read back, the
  argument's membership is no longer `private`, as in the pilot's own export of `f({ … })`.
  A bare call as the result of a body in such a value (`assign y := f({ g { in i; } });`) is refused
  too, the pilot reading it as a member named `g`; write `g({ … })`. A member declared in that body
  keeps its own value's rule (`assign y := f({ attribute a = g { in i; i }; });`).
  A member an expression's body declares (`f({ attribute a = 1; })`) is written back from RDF inside
  that body only: without stored text it was repeated as a member of the declaration holding the
  expression, or the conversion was refused.
  The relationship elements of such a member are checked as a plain member's are. A body stated as a
  name's bare argument that does not begin with `in` (`g {}`) is written `g({})` from RDF: the braces
  were written after the name, where they are not read as its body, so the call was lost.
  In notation, a `;` after a body parameter's own body (`{ in k = g {}; k }`) is refused, as the pilot
  refuses it, with a message naming `g({ … })`: the braces are the parameter's body, not a call's,
  and the text was read as one call fewer than it appears to state. This tightens what was accepted
  before, in an attribute's value too: `attribute z = f({ in k {}; k });` and
  `attribute z = f({ in k = g {}; k });` parsed and are now refused; drop the `;`, or write
  `g({})` for a call. A parameter's empty body no longer needs the `;` (`{ in k {} k }`).
  Braces after a name in a body parameter's value are the parameter's body whatever they hold, as
  the pilot reads them: `{ in k = y { in a; } k }` was refused and parses, and `{ in k = g { in a; }; k }`,
  read as a call before, is refused like the empty form; write `g({ in a; })`, which RDF now writes too.
  A definition named as a value in a body written as an argument (`f({ in k = g; k })`,
  `f({ in k = g {} k })`, `f({ in k; g })`) is reported `Must be a valid feature`, as the pilot
  reports it and as it already was outside an argument; a feature there is unaffected.
  A succession between the members of a bare assignment's or send's body is accepted, a comment between an action's name and the `send` or assignment it is written as
  no longer hides the statement's parameters, a control node in such an action's body is reported
  once, and the library snapshot format is bumped for the assignment's body.
  An action with a comment before its `send` is written back from RDF.
  The editor outline and the workspace symbol search list the members of an unnamed assignment's or
  send's body, in a branch, a loop or an unnamed transition's effect too, and a named documentation
  after a parameter in such a body (`assign y := x { in p; doc Detail /* … */ }`) is read.
