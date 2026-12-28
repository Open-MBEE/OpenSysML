- A state machine's attribute default that reads another attribute of the machine reads that
  attribute's first value wherever it is declared, so an inherited default sees a redefinition's
  value, and each default is evaluated once. Defaults that a redefinition closes into a cycle are
  reported as a cyclic feature value instead of reading the redefined default.
