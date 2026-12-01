- **A name followed by a bare body is no longer an invocation.** `assign x := f { in i; i };` and
  `attribute z = f { in i; i };`, which 0.13.0 accepted, are now syntax errors, as they are in the
  pilot implementation 2026-09.1: braces after a name are the body of the declaration the name is a
  value in. Write the body in an argument list, `assign x := f({ in i; i });` and
  `attribute z = f({ in i; i });`, which is accepted before and after. The same holds before `else`,
  in parentheses or before an operator (`assign y := f { in i; } + 1;`), in a body's result
  (`f({ g { in i; } })`, which the pilot reads as a member named `g`) and for a member declared in
  a body (`f({ attribute a = g { in i; i }; })`); a body after `->` is unchanged.
  An assignment may end in a body (`assign x := 1 { … }`, `action a assign x := 1 { … }`), as the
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
  An attribute's value followed by its own body now parses where that body opens with a parameter
  (`attribute z = y { in a = 1; }`), and a definition named there (`attribute z = g { in a = 1; }`)
  is reported `Must be a valid feature`. Converting from RDF or the API element form writes
  `f({ … })` for a call with no receiver, so a graph stating the bare form still converts; read
  back, the argument's membership is no longer `private`, as in the pilot's own export.
  A member an expression's body declares (`f({ attribute a = 1; })`) is written back from RDF inside
  that body only: without stored text it was repeated as a member of the declaration holding the
  expression, or the conversion was refused.
  The relationship elements of such a member are checked as a plain member's are.
  In a body written as an argument, a `;` after a body parameter's own body
  (`{ in k = g {}; k }`, `{ in k = g { in a; }; k }`) is refused, as the pilot refuses it, with a
  message naming `g({ … })`: the braces are the parameter's body, not a call's. This tightens what
  was accepted before, in an attribute's value too: `attribute z = f({ in k {}; k });` and
  `attribute z = f({ in k = g {}; k });` parsed and are now refused; drop the `;`, or write
  `g({})` for a call. A parameter's body no longer needs the `;` (`{ in k {} k }`,
  `{ in k = y { in a; } k }`), and what it declares is written back from RDF, which was refused; an empty body
  (`in k {}`) is written back as one.
  A definition named as a value in a body written as an argument (`f({ in k = g; k })`,
  `f({ in k = g {} k })`, `f({ in k; g })`, `f({ attribute a = g; a })`) is reported
  `Must be a valid feature`, as the pilot reports it and as it already was outside an argument;
  a feature there is unaffected.
  One `;` before the closing brace of a body written as an argument states nothing, as the pilot
  reads it (`f({ attribute a = y { in a = 1; }; })`, `f({ ; })`), where it was a syntax error.
  An attribute stating no type and bound with `=` or `:=` to a feature typed by something other
  than a data type (`attribute a = c;` with `c` a calculation, a part or an action, or a chain to
  one, `attribute s = holder.scale;`), which 0.13.0 accepted, is now refused with
  `An attribute must be typed by attribute definitions.`, as the pilot refuses it: the attribute
  takes its bound value's types. Declare a reference instead (`ref s = holder.scale;`), which
  reads the same value. A `default`, an invocation `c()` and an operator are unaffected.
  The rule reads through a reference bound in between (`ref r = rig; attribute a = r;`), and a
  directed attribute (`in attribute a = c;`) keeps its warning, as the pilot has both.
  A body written as an argument declares a feature with no kind keyword, as the pilot reads it
  (`f({ a { attribute q = 1; } 1 })`, `f({ a; a })`, `f({ a = 1; a })`, `f({ a :> y; a })`,
  `f({ a : T default 1; a })`, `f({ a[1..*] ordered; a })`, `f({ a : T; b : T; a + b })`), where
  it was a syntax error, and a member's own body there reads its sibling members
  (`f({ attribute a { attribute q = 1; attribute r = q; } 1 })`).
  A succession between the members of a bare assignment's or send's body is accepted, a comment between an action's name and the `send` or assignment it is written as
  no longer hides the statement's parameters, a control node in such an action's body is reported
  once, and the library snapshot format is bumped for the assignment's body.
  An action with a comment before its `send` is written back from RDF.
  The editor outline and the workspace symbol search list the members of an unnamed assignment's or
  send's body, in a branch, a loop or an unnamed transition's effect too, and a named documentation
  after a parameter in such a body (`assign y := x { in p; doc Detail /* … */ }`) is read.
