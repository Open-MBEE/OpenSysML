- A sysml-toolkit export written back with `sysml -convert api-json` (with or without
  `-interchange`) reads back as the notation its direct read gives where it uses a library stub or
  an unnamed usage. A library stub whose id the bundled standard library lacks is kept where no
  library-reference table carries its name, so it is still resolved by its stated name, or refused
  as an unmatched library element rather than as a missing one, and one stated with a metaclass
  and a metaclass it specializes is written as the more specific; and the qualified name the element
  form derives for an unnamed usage (`perform a1;`) no longer places it as a named member. A
  toolkit export's `perform action charge : Charge;` is read with the type spelled as it resolves,
  not always qualified. The reference reported when a written reference does not read back is the
  same on every run.
