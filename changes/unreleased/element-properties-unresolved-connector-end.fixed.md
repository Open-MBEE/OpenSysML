- `GetElementProperties` answers a connector's resolved ends when another end names nothing:
  `relatedFeature` and `relatedElement` hold the features the resolved ends reference, and
  `sourceFeature`, `targetFeature`, `source` and `target` derive from them (KerML 1.1 §8.3.4.5.3).
  It answered `unsupported` for all of them, on every connector kind, while the `api-json` export
  stated the resolved end.
- `GetElementProperties` answers the chain Feature a `first a then b.c;` succession's target end
  references, as it did for a `then b.c;` and as the `api-json` export states it; it answered
  `unsupported` for that succession's `relatedFeature`, `sourceFeature` and `targetFeature`.
