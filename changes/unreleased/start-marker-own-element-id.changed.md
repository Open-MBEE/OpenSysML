- **A `first x;` start marker answers under its position, not under the name of the member it starts at.**
  In `action def A { action a; first a; }` the marker and the action `a` both answered to `P::A::a`:
  `GetSymbol` listed that id twice among the members of `A`, and no symbol id read the
  marker. The marker is the Membership of the member it starts at and declares no name of its own,
  so its id is now positional, as the id of `first a then b;` already is: `P::A::@1` here, where it
  was `P::A::a`, and `P::A::@0` for `first start;`, where it was `P::A::start`. `P::A::a` reads the
  action alone, and `P::A::start` reads the inherited `Actions::Action::start` by name and is not
  found as an element id. This holds for `GetSymbol`, its `childIds` and members, and
  `GetElementProperties`; the element-form `@id` (`P__A___401`) is unchanged. A client that kept the
  old id of a start marker reads the marker under the new one.
