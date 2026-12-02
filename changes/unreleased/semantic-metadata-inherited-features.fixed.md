- **A type annotated with semantic metadata lists the features it inherits through the
  `baseType`.** `GetElementProperties` (`Model.element_properties` in Python) and
  `sysml -convert api-json -inherited-members` left them out of `inheritedFeature`, `feature`,
  `inheritedMembership` and the other derived member lists, although the symbol's inherited
  members included them: `part def Marked { @Marker; }`, with `Marker` binding `baseType` to
  `Base`, now inherits `Base`'s features as `part def Explicit :> Base;` does (SysML v2 §7.27.3).
  The export still writes no specialization element for the implied general.
