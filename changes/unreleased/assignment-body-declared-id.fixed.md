- An assignment may end in a body (`assign x := 1 { … }`, `action a assign x := 1 { … }`), as the
  grammar gives it; the parser asked for `;`. Converting from RDF, an unnamed assignment whose
  element id is not the one its position implies states the id in that body instead of being
  refused, and an `about` annotation written in an `if` branch or a loop body, an `ElementId` one
  included, now annotates the element it names: it was ignored, so a node declared there lost its
  declared id. An unnamed `if`, `while` or `for` node with such an id is still refused, since the
  notation gives it neither a name nor a body of its own.
  Running an assignment whose body declares anything but annotations is refused, since those
  members are not performed.
