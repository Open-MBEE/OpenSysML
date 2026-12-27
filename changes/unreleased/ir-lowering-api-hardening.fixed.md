- A join whose incoming transition leaves a junction or choice is refused when the state machine is
  lowered, rather than when a run reaches the join.
- Lowering one model's expressions and recursive action bodies from several goroutines no longer
  races, and the lowering and document-plan accessors answer a nil input instead of panicking.
- A cloned rendering and the notation elements of a diagram reference no longer share lanes,
  typings, origins or element sets with the value they were copied from.
