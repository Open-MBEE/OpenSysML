- **Reading a standard-library element's properties no longer rebuilds the library catalog per
  unnamed member.** Converting a library document derived the catalog of library ids again for
  each unnamed member whose id it looked up; one catalog now serves the conversion, so
  `GetElementProperties` on a library element and the element form of a library document take
  about a third less time.
