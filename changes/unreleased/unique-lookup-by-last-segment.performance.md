- **A query no longer sorts every registered name to check two property names.**
  Building a query's property table looks up `isActive` and `annotations` by
  unique name, and that lookup sorted every fully-qualified name of the index
  each time. It now reads the names sharing the looked-up last segment, which
  the index already keeps sorted. The `OSLCQuery/basic/select-name` benchmark
  takes 0.53 ms per query where it took 18.3 ms.
