- A rename is no longer refused when the model already has an error whose message quotes the
  renamed element (`unresolved reference: A::nope`): the edited model words the same error with
  the new name, which the edit's validation took for an error the rename introduced.
  An edit that renames and also changes the model respells an original error only in the
  element it was reported in, so an error another operation removed does not stand for a new one.
