- **An instance graph cut short says so, on `Instantiate` and on `%features ... json`.** A graph
  stops at 1000 objects, eight levels below the root, and at a part whose type is already on the
  path to it (`part def Node { part next : Node; }`); what it leaves out stayed in a feature value
  as an id the answer did not hold, and only the REPL's object bound was reported. Each reason is
  now a `warning` diagnostic (`graph-object-bound`, `graph-depth-bound`, `graph-recursive-type`)
  that counts the objects left out and names the first references to them
  (`next -> #2 (a Node within a Node)`), over gRPC, the in-browser engine and the REPL alike, and
  the Python client keeps them on `Instance.diagnostics` with `Instance.complete` saying whether
  the graph is whole — `None` where the service does not say: one without the new
  `graph_cutoff_warnings` capability, or the objects of a verification or analysis answer.
  Naming what the depth bound left out makes none of it. `%features <object> all` lifts the object and depth bounds but not the
  recursive-type stop, and the reference now says so.
