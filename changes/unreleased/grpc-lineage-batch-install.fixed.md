- **Fixed slow workspace builds when a document set is parsed again.** The service installs the
  trees it parsed or restored from the parse cache as one batch, so wildcard imports are expanded
  once for the set instead of once per document.
