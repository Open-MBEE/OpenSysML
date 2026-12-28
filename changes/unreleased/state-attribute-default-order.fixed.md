- A default of a state machine's own attribute that reads another attribute of the machine reads
  that attribute's first value wherever it is declared, so an inherited default sees a
  redefinition's value, and each default is evaluated once. An attribute the machine holds
  (not one of a state inside it) redefining a same-named attribute of several generals takes the
  place of each, also where a namesake of the machine hides it, provided it has a value of its
  own. Compatibility: defaults that a redefinition closes into a cycle
  (`attribute b default = a + 1;` beside `attribute :>> a default = b;`) are now reported as a
  cyclic feature value, where the machine used to start on the redefined attribute's superseded
  default. Known wrong values, unchanged: a redefinition under another name
  (`attribute z :>> a default = 5;`) leaves the inherited `b` at `2`, not `6`; `Base::v` read
  after a namesake `v` of the machine has its value reads the namesake; attributes of a state
  inside the machine keep declaration order; and a default reading `x.n` through an inherited
  `x` with no value of its own does not read the redefining `x` (`4`, not `7`); and two
  inherited defaults or bindings reading an attribute that the machine redefines without a value
  (`item :>> a;`), from a single general or from the last listed of several, each build their
  own `new X()`.
