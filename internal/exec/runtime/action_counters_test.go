package runtime

import (
	"errors"
	"reflect"
	"testing"
	"unsafe"
)

// How a capture (Snapshot) and a held image each treat a field of ActionExecutor
// that actionCounters does not carry.
const (
	// eachCopies: both copy the field out and write it back, each in its own form.
	eachCopies = "each copies"
	// imageOnly: a capture is restored into the executor it was taken from, which
	// still holds the field; an image is materialized into a new one.
	imageOnly = "image only"
	// neither: set when the executor is built, or a cache worked out again.
	neither = "neither"
)

var actionExecutorFieldsOutsideCounters = map[string]string{
	"outputListeners":  eachCopies,
	"performances":     eachCopies,
	"dynamics":         eachCopies,
	"occurrence":       eachCopies,
	"tokens":           eachCopies,
	"firedBreakpoints": eachCopies,
	"traversals":       eachCopies,
	"driven":           eachCopies,
	"awaiting":         eachCopies,
	// An image refuses a token with a paused body, so it never holds a held run.
	"held":            eachCopies,
	"graph":           imageOnly,
	"breakpoints":     imageOnly,
	"breakpointNodes": imageOnly,
	"keepTraversals":  imageOnly,
	"inputs":          imageOnly,
	"performedAt":     neither,
	"asserted":        neither,
	"assertedKnown":   neither,
	"action":          neither,
	"performed":       neither,
	"declared":        neither,
	"tool":            neither,
	"dynamicsKind":    neither,
	"stepCounts":      neither,
	"divides":         neither,
	"features":        neither,
	"beginsRun":       neither,
}

// A field added to ActionExecutor is either one of the counters both capture
// mechanisms share or named above with how each treats it: it cannot be left
// out of one of them by oversight.
func TestEveryActionExecutorFieldIsACounterOrAccountedFor(t *testing.T) {
	executor, counters := reflect.TypeFor[ActionExecutor](), reflect.TypeFor[actionCounters]()
	seen := make(map[string]bool)
	for i := range executor.NumField() {
		name := executor.Field(i).Name
		seen[name] = true
		_, counter := counters.FieldByName(name)
		_, listed := actionExecutorFieldsOutsideCounters[name]
		switch {
		case counter && listed:
			t.Errorf("ActionExecutor.%s is a counter and is listed as handled apart", name)
		case !counter && !listed:
			t.Errorf("ActionExecutor.%s is neither in actionCounters nor accounted for in actionExecutorFieldsOutsideCounters", name)
		}
	}
	for name := range actionExecutorFieldsOutsideCounters {
		if !seen[name] {
			t.Errorf("actionExecutorFieldsOutsideCounters names %s, which ActionExecutor does not have", name)
		}
	}
	for i := range counters.NumField() {
		field := counters.Field(i)
		in, ok := executor.FieldByName(field.Name)
		if !ok || in.Type != field.Type {
			t.Errorf("actionCounters.%s (%s) is not a field of ActionExecutor of that type", field.Name, field.Type)
		}
	}
}

// Every counter is copied out of the executor and written back to one, a field
// at a time so that two swapped in either direction show.
func TestActionCountersRoundTripEveryField(t *testing.T) {
	counters := reflect.TypeFor[actionCounters]()
	for i := range counters.NumField() {
		name := counters.Field(i).Name
		t.Run(name, func(t *testing.T) {
			from := &ActionExecutor{}
			set := writable(reflect.ValueOf(from).Elem().FieldByName(name))
			if !fill(set) {
				t.Fatalf("no distinct value for a %s", set.Type())
			}
			want := &ActionExecutor{}
			writable(reflect.ValueOf(want).Elem().FieldByName(name)).Set(set)

			taken := from.counters()
			if got := writable(reflect.ValueOf(&taken).Elem().FieldByName(name)); !reflect.DeepEqual(got.Interface(), set.Interface()) {
				t.Fatalf("counters() took %v, the executor holds %v", got, set)
			}
			var onlyThis actionCounters
			writable(reflect.ValueOf(&onlyThis).Elem().FieldByName(name)).Set(set)
			if !reflect.DeepEqual(taken, onlyThis) {
				t.Fatalf("counters() = %+v, want only %s set: %+v", taken, name, onlyThis)
			}

			to := &ActionExecutor{}
			taken.restore(to)
			if !reflect.DeepEqual(to, want) {
				t.Fatalf("restore wrote %+v, want only %s set", to, name)
			}
		})
	}
}

// writable is v with its unexported fields open to Set.
func writable(v reflect.Value) reflect.Value {
	return reflect.NewAt(v.Type(), unsafe.Pointer(v.UnsafeAddr())).Elem()
}

// fill sets v to a value other than its zero, false when it has none to give.
func fill(v reflect.Value) bool {
	switch v.Kind() {
	case reflect.Bool:
		v.SetBool(true)
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		v.SetInt(7)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		v.SetUint(7)
	case reflect.String:
		v.SetString("set")
	case reflect.Interface:
		if !reflect.TypeFor[error]().AssignableTo(v.Type()) {
			return false
		}
		v.Set(reflect.ValueOf(errors.New("set")))
	case reflect.Struct:
		filled := false
		for i := range v.NumField() {
			filled = fill(writable(v.Field(i))) || filled
		}
		return filled
	default:
		return false
	}
	return true
}
