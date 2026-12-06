- **Completion inside a collection body offers the members of its parameter.** After `v.` in
  `vs.{ in v : Vehicle; v. }`, and after `u.` where `in u` declares no type and takes the
  collection's, the language server offered no member, as it never looked in the body's own
  scope; it now offers the members of `Vehicle`.
