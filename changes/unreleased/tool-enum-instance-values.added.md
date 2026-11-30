- **External tools take enumeration literals and objects.** A calculation or action run by an
  external tool can now pass an enumeration literal in and get one back: the literal is sent as
  an object naming it (`literalId`, `enumerationId`, `name`), and an output typed by an
  enumeration accepts that object or the bare name of one of its literals. An input holding an
  object is sent as a snapshot of its feature values, nested to a depth of 8, with an object sent
  twice referred to by its `instanceId` the second time. Both were refused before as values the
  protocol does not carry.
