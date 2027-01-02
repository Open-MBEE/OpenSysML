package runtime

import (
	"fmt"
	"slices"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
)

// imagedOwnedRun is one run an object keeps as a value of a behavior's feature (see ownedRun).
type imagedOwnedRun struct {
	feature string
	// behavior is the position, among the object's behaviors, of the one whose execution the
	// run is; negative for an execution of its own, by value.
	behavior int
	replaced bool

	// action and declared are the body performed and the usage it was reached through, or
	// action is the machine.
	performed, action, declared *symbols.Symbol
	run                         *imagedAction
	machine                     *imagedState
}

// ownedRuns takes the runs inst keeps, reaching what they name.
func (t *imaging) ownedRuns(inst *Instance) ([]imagedOwnedRun, error) {
	var out []imagedOwnedRun
	for _, run := range inst.runs {
		img := imagedOwnedRun{feature: run.feature.Feature.Name, replaced: run.replaced, behavior: slices.IndexFunc(inst.behaviors, func(b *ObjectBehavior) bool {
			return run.action != nil && b.Action == run.action || run.state != nil && b.State == run.state
		})}
		var err error
		switch {
		case img.behavior >= 0:
		case run.state != nil:
			img.action = run.state.stateMachine
			img.machine, err = t.stateExecutor(run.state)
		default:
			img.performed, img.action, img.declared = run.action.performed, run.action.action, run.action.declared
			img.run, err = t.actionExecutor(run.action)
		}
		if err != nil {
			return nil, fmt.Errorf("run of %s: %w", img.feature, err)
		}
		out = append(out, img)
	}
	return out, nil
}

// ownedRuns has the object made for obj keep runs holding what the imaged ones held. Nothing
// drives one that is no behavior of the object: the run it was under stays with the context imaged.
func (m *materializing) ownedRuns(obj imagedObject) error {
	inst := m.made[obj.id]
	for _, img := range obj.runs {
		run := ownedRun{feature: inst.FeatureValues[img.feature], replaced: img.replaced}
		switch {
		case img.behavior >= 0:
			run.action, run.state = inst.behaviors[img.behavior].Action, inst.behaviors[img.behavior].State
		case img.machine != nil:
			run.state = newStateExecutorOn(m.dst, img.action, inst, nil, img.machine.graph)
			if err := m.stateExecutor(run.state, img.machine); err != nil {
				return err
			}
		default:
			body := actionBody{action: img.action, declared: img.declared, graph: img.run.graph}
			run.action = newActionExecutorOn(m.dst, img.performed, body, inst, nil)
			m.dst.clock.detach(run.action)
			if err := m.actionExecutor(run.action, img.run); err != nil {
				return err
			}
		}
		inst.runs = append(inst.runs, run)
	}
	return nil
}
