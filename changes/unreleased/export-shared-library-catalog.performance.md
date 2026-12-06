- **Reading a standard-library element's properties no longer rebuilds the library catalog per
  unnamed member.** Converting a library document derived the catalog of library ids again for
  each unnamed feature it named, so `GetElementProperties` on a library element and the element
  form of a library document took about a third longer than in 0.13.0; one catalog now serves the
  conversion.
