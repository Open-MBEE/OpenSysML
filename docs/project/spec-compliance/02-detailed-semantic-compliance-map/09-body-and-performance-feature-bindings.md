### Body and Performance Feature Bindings

The dependency-tracked `=` rule for object features also applies to run-owned
action, calculation, statement-block and state-machine features. A source write
invalidates a tracking cell; its next semantic read derives the value again
through the same dependency graph and declaration checks. `:=` initializes a
writable value once, `default` remains a fallback, and assigning a tracking cell
holds the assigned value and ends its tracking. Supplied action pins and call
arguments are writes. At the end of a performance, a tracking cell derives once
more if it has not materialized and then freezes; this end-of-performance value
is an OpenSysML policy because the language does not specify later reads of an
ended occurrence. State exit invalidates dependents of the exiting state's
attribute cells, so a later read observes the existing inactive-state behavior
rather than a cached value from before exit.
On state re-entry, each frozen unwritten `=` attribute restarts for lazy
rederivation; written values remain held.

The cells are journaled with their owning maps for snapshot/restore, carried in
held images (tracking values restore unmaterialized and rederive lazily), and
spelled in explore/check keys with both their held value or unset state and
their tracking, written or frozen status. Constraint-body declarations already
reevaluate through `evalNameGeneral`/`declaredValue`. A body-local calc usage
lowered as `DeclareUsage` remains one-shot: its input pins are captured on the
first read in an activation and do not track later changes to body `=` values.

An expression evaluated later than its owner — the body of a `select`, `.?`,
`reject`, `collect`, `selectOne`, `exists`, `forAll`, `minimize`, `maximize` or
`reduce` predicate — reads a copy of the enclosing bindings. While a tracking
cell is being derived, a read of that copy is recorded against the cell the copy
was taken from, so the derived value follows a later write to a feature it reads
only from inside a predicate.

A calculation invoked while a tracking cell is being derived reads on that
cell's behalf: a feature its body reads from around it, directly, through a
bound local or inside a predicate it was passed, is recorded against the cell.
What the body itself declares belongs to the invocation, so a write to it
leaves the cell current.

Implementation: `runtime/body_bindings.go` (`registerBodyBinding`, `deriveBodyCell`,
`writeBodyCell`, `freezeBodyCells`, `noteCopiedRead`), `runtime/frame.go`
(`frame.snapshot`, `frame.read`), `runtime/dependents.go` (`deriveWith`,
`noteRead`), `runtime/invoke_calc.go` (`runCalcSteps`),
`runtime/held_image_behavior.go`, `runtime/snapshot.go`, and
`runtime/check_state.go`. Tests: conformance `action_body_feature_binding`,
`action_body_feature_occurrence_mirror`,
`action_nested_body_feature_binding`, `calc_body_feature_binding`,
`action_block_body_feature_bindings`, `state_body_feature_binding_change_guard`,
`state_attribute_body_feature_binding`, `constraint_body_feature_binding`,
`action_body_feature_initial_binding`, `action_body_feature_written`,
`action_body_feature_read_only`, `state_behavior_body_feature_bindings`,
`action_step_multiplicity_shared_writers`, `action_inherited_default_root`,
`action_inherited_default_root_fallback`,
`action_inherited_supplied_parameter`,
`action_body_binding_reads_inside_predicate`,
`action_body_binding_predicate_read_scopes`,
`action_body_binding_reads_inside_calc_body`,
`action_body_binding_reads_inside_passed_predicate`,
`action_block_body_feature_bindings_predicate_read`,
`calc_body_feature_binding_predicate_read`,
`state_attribute_body_feature_binding_predicate_read`, and
`state_behavior_body_feature_bindings_predicate_read`; trace
`action_body_feature_binding.trace.golden`; robustness
`TestRuntimeRobustnessBodyFeatureBindings`. Status: ✅ Faithful for action,
calculation, statement-block and state-machine cells; ⚠️ body-local calc usages
remain one-shot.
