- **A `#M` prefix reads back from a graph without `sysx:` keys.** The interchange form states the
  declaration a prefix is written ahead of as the metadata usage's `annotatedElement`, which the
  reader took for an `about` clause and refused; it now reads that restatement as the prefix it
  is, and still refuses a prefix that annotates any other element. The 909-file read-back
  baseline does not move: each file that was refused here is next refused for a reference whose
  spelling cannot be checked.
