- A state body's `then done;` after a state is the transition it reads as (SysML 2.0 §8.2.2.18.1
  TargetTransitionUsage): a `TransitionUsage` from that state to the `States::StateAction::done` the state
  inherits, owning its succession, on the `api-json` and `ttl` exports and in `GetElementProperties`.
  It was a bare succession to a `done` feature minted in the body. A body that declares its own `done`
  still targets that one, and an action body's `then done;` is unchanged.
- A state body's `then done;` after `entry` or `entry action e;` is a succession to the
  `States::StateAction::done` the state inherits: its target end references that feature, and no `done`
  feature is minted in the body (KerML 1.0 §8.3.4.5.3). It targeted a `done` reference usage added to the body.
