- A rename is no longer refused when the model already has an error whose message quotes the
  renamed element (`unresolved reference: A::nope`): the edited model words the same error with
  the new name, which the edit's validation took for an error the rename introduced.
  An edit that renames and also changes the model respells an original error only in an
  element where the rename wrote the new name and no other operation of the edit wrote, so an
  error another operation removed or worded does not pass for the renamed one. The new name is
  compared as a message quotes it, so a rename to a quoted name (`'my name'`) is accepted too.
