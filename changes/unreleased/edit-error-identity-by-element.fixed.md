- An edit is now refused when it removes an error from one element and leaves an identically
  worded error in another (correcting `bad = A::nope` while setting `good = A::nope`): the
  edit's validation told an error by its words alone and took the second for the first. An
  error is now told by its words and the named element it is reported in, followed through the
  renames and moves of the edit.
