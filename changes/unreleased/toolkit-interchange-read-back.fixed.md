- A sysml-toolkit export written back with `sysml -convert api-json` (with or without
  `-interchange`) reads back as the notation its direct read gives where it uses a library stub or
  an unnamed usage. A library stub whose id the bundled standard library lacks is kept where no
  library-reference table carries its name, so it is still resolved by its stated name, or refused
  as an unmatched library element rather than as a missing one; with `-interchange` it states
  every property the schema requires of its metaclass, a derived flag by its rule and the empty
  ones as `[]` or `null`, and its qualified name keeps the quoting of a name that needs it; and one
  stated with a metaclass and a metaclass it specializes is written as the more specific; and the
  qualified name the element
  form derives for an unnamed usage (`perform a1;`) no longer places it as a named member. A
  toolkit export's `perform action charge : Charge;` is read with the type spelled as it resolves,
  not always qualified. The reference reported when a written reference does not read back is the
  same on every run.
- A KerML feature's `chains a.b` clause is no longer dropped when the model is read back from
  `sysml -convert api-json -interchange`: the feature now owns one `FeatureChaining` element per
  link in every RDF form, and the clause is read from them where nothing else states it.
  A nameless `feature chains a.b;` reads back from `-interchange` too: a document recording no
  grammar whose notation does not parse as SysML is read as KerML.
- A KerML `feature` is written to RDF and the element form as a `Feature`, as the pilot
  implementation writes it, not as the SysML `AttributeUsage`; a standard-library `feature` a
  model references is typed the same way. A SysML `feature` is still an `AttributeUsage`.
- A terminate action's target (`terminate process;`) is read back from
  `sysml -convert api-json -interchange`, where it had been dropped.
