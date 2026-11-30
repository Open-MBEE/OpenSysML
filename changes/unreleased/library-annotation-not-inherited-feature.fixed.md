- **A type that inherits from an annotated library type no longer lists the annotations as
  features.** `GetElementProperties` and `sysml -convert api-json -inherited-members` put the
  metadata usages a library type's body owns into `feature`, `inheritedFeature` and
  `featureMembership` of every type inheriting from it: `item typed :
  NPR7123::StakeholderIdentificationAndExpectationsDefinition;` listed that definition's five
  `@MaturityExpectation` usages. They are now inherited as memberships alone, as for an
  annotated type of the model itself (KerML 8.3.3.1.10).
