- **The types OpenSysML infers for collection operations no longer decide what is an error.** The
  specification types the result of `collect` and `reduce` and a body parameter declaring no type
  `Anything`; OpenSysML types them by the body and by the collection's elements, and judged models
  by that. A mismatch only the inferred type shows (`part b : Boat = vs.{ in v : Vehicle; v };`,
  `attribute s : String = counts.{ in n : Integer; n };`), which was an error, is now a warning, as
  no constraint of the specification is violated. A model accepted only through an inferred type
  (`vs.{ in v; v.mass }`, `accept when flags.{ in f : Boolean; f }`) is still accepted and still
  resolves for hover, completion and evaluation, but now draws a warning saying another tool will
  refuse it, with a quick fix that writes the parameter's type (`in v : Vehicle`); under `-strict`
  it is an error. A mismatch the specification's typing confirms stays an error, and so does one it
  cannot judge while an untyped parameter in the same document leaves a member unresolved; typing
  that parameter makes it a warning. A selection `xs.?{ … }` and an indexed element `xs#(1)`, which
  the specification does type by the collection, are checked as before.
