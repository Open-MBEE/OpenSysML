- A connector read from a library record relates the chain Feature of a chained end with no symbol of its own
  (`connect a.b to c`, `then b.c;`, `first a then b.c;`, `bind a.p = c.p`, a flow's `from a.b.x`), as one read
  from source does (KerML 8.3.4.5.3): `relatedFeature`, `sourceFeature`, `targetFeature` and the ends they
  redefine no longer answer the feature the chain reaches. The record names each chained end's chain, and the
  library record and snapshot format versions are bumped.
