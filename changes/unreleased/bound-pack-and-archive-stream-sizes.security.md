- **A recorded syntax tree that claims more nodes than its bytes could describe is refused before
  any node is allocated.** Every decoder of the packed tree now checks the declared node counts
  against the field data that follows them, so a corrupt or hostile record of a few kilobytes no
  longer allocates hundreds of megabytes before it is reported as corrupt.
- **A MagicDraw archive's diagram streams are held to the same size bounds as its model entries.**
  A stream entry over the per-entry limit, or streams that pass the archive's total with the model
  entries, now fail the import with the entry named instead of being read or silently skipped.
