- `GetElementProperties` answers a connector's resolved ends when another end names nothing:
  `relatedFeature` and `relatedElement` hold the features the resolved ends reference, and
  `sourceFeature`, `targetFeature`, `source` and `target` derive from them (KerML 1.1 §8.3.4.5.3).
  It answered `unsupported` for all of them, on every connector kind, while the `api-json` export
  stated the resolved end.
- `GetElementProperties` answers the chain Feature a `first a then b.c;` succession's target end
  references, as it did for a `then b.c;` and as the `api-json` export states it; it answered
  `unsupported` for that succession's `relatedFeature`, `sourceFeature` and `targetFeature`.
- `-convert api-json` and `-convert ttl` state the target of a transition to `done`
  (`transition first s2 then done;`): the `States::StateAction::done` its state inherits is the
  transition's `target` and its succession's second `relatedFeature`, `targetFeature` and `target`
  (SysML 2.0 §8.3.18.9), as `GetElementProperties` answered. The export stated none.
- `GetElementProperties` answers the source end of a state body's `then` after `do action d;`,
  `exit action x;` or `entry action e;`: the action that member performs, as the exports state it. The end
  was answered as referencing nothing, so `relatedFeature` held the target alone and `sourceFeature` was the target.
