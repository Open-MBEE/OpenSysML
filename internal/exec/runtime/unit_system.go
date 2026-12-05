package runtime

import "github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"

// UnitSystem returns the unit system this context reports computed quantities in.
func (ctx *Context) UnitSystem() semantics.UnitSystem { return ctx.unitSystem }

// SetUnitSystem selects the unit system computed quantities are reported in, none
// leaving each result in the unit its operation gives it. It rejects an unknown name.
func (ctx *Context) SetUnitSystem(system semantics.UnitSystem) error {
	if _, err := semantics.ParseUnitSystem(string(system)); err != nil {
		return err
	}
	ctx.unitSystem = system
	return nil
}
