- A rename is no longer refused when the model already has an error whose message quotes the
  renamed element (`unresolved reference: A::nope`): the edited model words the same error with
  the new name, which the edit's validation took for an error the rename introduced.
  This holds for an edit made of renames only: one that also changes the model is still held to
  the wording of its errors, since another operation may have removed the original one.
