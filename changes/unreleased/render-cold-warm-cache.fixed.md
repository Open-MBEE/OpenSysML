- **A render and its diagnostics are the same over an empty and a populated library cache.** A
  feature an annotation body declares was drawn as inherited (`attribute ^text`) on the first run
  and as its own on later ones, and a `diagram-layout-unplaced` warning about an element the view
  does draw appeared only once the document defining it was served from the cache. Both now
  answer as the first run of a loaded workspace does.
