- **`sysml-grpc` logs a cancelled or expired call by its code.** The access line of a call whose
  client cancelled it or whose deadline passed read `code=unknown` on every transport; it now reads
  `code=canceled` or `code=deadline_exceeded`, the code the client is answered with.
