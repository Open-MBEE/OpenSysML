- Looking up a qualified name no longer asks, for every candidate element, whether a workspace
  namespace replaces a library's root namespace: the question is asked once per name. Checking a
  large workspace with the standard library loaded is faster for it.
