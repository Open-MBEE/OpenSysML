- `GetElementProperties` answers the chain Feature a `first a then b.c;` succession's target end
  references, as it did for a `then b.c;` and as the `api-json` export states it; it answered
  `unsupported` for that succession's `relatedFeature`, `sourceFeature` and `targetFeature`.
- `-convert api-json` and `-convert ttl` state the target of a transition to `done`
  (`transition first s2 then done;`): the `States::StateAction::done` its state inherits is the
  transition's `target` and its succession's second `relatedFeature`, `targetFeature` and `target`
  (SysML 2.0 §8.3.18.9), as `GetElementProperties` answered. The export stated none.
- `GetElementProperties` answers the source end of a state body's `then` after `entry action e;`: the
  action that member performs, as the exports state it. The end was answered as referencing nothing, so
  `relatedFeature` held the target alone and `sourceFeature` was the target.
- `GetElementProperties` and reflective queries leave a succession unanswered when one of its ends
  attaches to a member no element stands for here (an anonymous `decide` node, a `perform` with a
  body, an empty `entry;`): `relatedFeature`, `relatedElement`, `sourceFeature`, `targetFeature`,
  `source` and `target` alike. The other end was answered alone, one feature short and as the source.
- Reflective queries read a connector end declared with no reference (`connection k { end e1; end e2 ::> c; }`)
  as `GetElementProperties` and the exports do: it has no entry in `relatedFeature`, so `c` is the
  `sourceFeature` (KerML 1.1 §8.3.4.5.3). Only an end whose written name resolves to nothing keeps its position.
