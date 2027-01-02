package runtime

import (
	"maps"
	"slices"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
)

// noteUnevaluated records that the satisfaction sym could not be evaluated at a state the run
// reached: err says why. The first per satisfaction is kept, also by a search rewinding the run.
func (ctx *Context) noteUnevaluated(sym *symbols.Symbol, err error) {
	if _, noted := ctx.unevaluated[sym]; noted {
		return
	}
	if ctx.unevaluated == nil {
		ctx.unevaluated = make(map[*symbols.Symbol]string)
	}
	ctx.unevaluated[sym] = err.Error()
}

// mergeUnevaluated adds to into what ctx noted unevaluated that it lacks, sorted.
func (ctx *Context) mergeUnevaluated(into []string) []string {
	return union(into, slices.Collect(maps.Values(ctx.unevaluated)))
}

// union adds to into what it lacks of more, sorted.
func union(into, more []string) []string {
	for _, s := range more {
		if !slices.Contains(into, s) {
			into = append(into, s)
		}
	}
	slices.Sort(into)
	return into
}

// describeUnevaluated spells what was left unevaluated after a status, empty for nothing.
func describeUnevaluated(unevaluated []string) string {
	if len(unevaluated) == 0 {
		return ""
	}
	return "; not evaluated: " + strings.Join(unevaluated, "; ")
}
