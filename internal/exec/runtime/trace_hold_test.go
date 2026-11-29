package runtime

import (
	"fmt"
	"testing"
)

// A withdrawn creation loses the records of the objects gone and regains those
// they pushed past the limit; a survivor's records and an ended creation's stay.
func TestTraceRecorderWithdrawsAFailedCreation(t *testing.T) {
	old, survivor, abandoned := &Instance{ID: 1}, &Instance{ID: 2}, &Instance{ID: 3}
	enter := func(tr *TraceRecorder, obj *Instance, at float64, state string) {
		tr.RecordStateEntry(TraceOrigin{At: at, Object: obj}, state, "", "", false)
	}
	history := func(tr *TraceRecorder) string {
		dropped, upTo := tr.Dropped()
		out := fmt.Sprintf("dropped %d up to %v:", dropped, upTo)
		for _, r := range tr.Records() {
			out += fmt.Sprintf(" #%d %s", r.Origin.Object.ID, r.State)
		}
		return out
	}
	gone := func(obj *Instance) bool { return obj == abandoned }

	tr := NewEventRecorder(3)
	for i, state := range []string{"a", "b", "c", "d"} {
		enter(tr, old, float64(i), state)
	}
	before := history(tr)
	older := func(obj *Instance) bool { return obj != abandoned }
	hold := tr.beginHold(older)
	for _, state := range []string{"e", "f", "g", "h", "i"} {
		enter(tr, abandoned, 9, state)
	}
	tr.withdraw(hold, gone)
	if got := history(tr); got != before {
		t.Errorf("after a withdrawn creation: %s, want %s", got, before)
	}

	hold = tr.beginHold(older)
	enter(tr, abandoned, 9, "e")
	enter(tr, survivor, 9, "s")
	enter(tr, abandoned, 9, "f")
	tr.withdraw(hold, gone)
	if got, want := history(tr), "dropped 2 up to 1: #1 c #1 d #2 s"; got != want {
		t.Errorf("after a withdrawn creation a survivor answered: %s, want %s", got, want)
	}

	// A survivor's records the abandoned ones pushed out are kept, and counted when over the limit.
	hold = tr.beginHold(older)
	for _, state := range []string{"t", "u"} {
		enter(tr, survivor, 10, state)
	}
	for _, state := range []string{"e", "f", "g", "h"} {
		enter(tr, abandoned, 11, state)
	}
	tr.withdraw(hold, gone)
	if got, want := history(tr), "dropped 4 up to 3: #2 s #2 t #2 u"; got != want {
		t.Errorf("after a withdrawn creation that pushed a survivor's records out: %s, want %s", got, want)
	}

	hold = tr.beginHold(older)
	enter(tr, abandoned, 12, "e")
	tr.endHold(hold)
	if got, want := history(tr), "dropped 5 up to 9: #2 t #2 u #3 e"; got != want {
		t.Errorf("after a kept creation: %s, want %s", got, want)
	}
	if tr.beginHold(older) == nil {
		t.Error("no creation can be held after one ended")
	}
	if printing := NewTraceRecorder(); printing.beginHold(older) != nil {
		t.Error("a printed trace was held: it shows what ran")
	}
}
