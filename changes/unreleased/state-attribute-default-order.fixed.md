- A default of a state machine's own attribute that reads another attribute of the machine reads
  that attribute's first value wherever it is declared, so an inherited default sees a
  redefinition's value, and each default is evaluated once. An attribute redefining a same-named
  attribute of two generals takes the place of both. Compatibility: defaults that a
  redefinition closes into a cycle (`attribute b default = a + 1;` beside
  `attribute :>> a default = b;`) are now reported as a cyclic feature value, where the machine
  used to start on the redefined attribute's superseded default.
