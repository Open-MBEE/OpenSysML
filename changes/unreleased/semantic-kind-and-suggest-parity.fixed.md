- A "did you mean" hint for a simple name declared in more than 200 namespaces offers the same
  shortest qualified names from every reader: the one-off scan no longer keeps the first 200 in
  name order, which dropped a short name behind long ones the indexed table still offered.
- A KerML document whose name has no `.kerml` extension (an editor buffer, a document recorded
  as KerML) is read as KerML where it was read as SysML: a metadata feature nested in an
  annotation is a `MetadataFeature` for the `annotatedElement` check, and a derived property of
  a type is not computed while the KerML library base of its kind is absent.
