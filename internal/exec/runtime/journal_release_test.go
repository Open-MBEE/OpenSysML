package runtime

import "testing"

// TestReleasedJournalHoldsNoObject: the journal's arrays outlive a snapshot, so what a
// snapshot journaled is zeroed when it is restored or released, not only cut off.
func TestReleasedJournalHoldsNoObject(t *testing.T) {
	for _, restore := range []bool{false, true} {
		ctx, idx := libraryShapeContext(t, occurrenceInFlightSrc)
		snapshot, err := ctx.Snapshot()
		if err != nil {
			t.Fatalf("Snapshot: %v", err)
		}
		mustInstantiate(t, ctx, oneSymbol(t, idx, "Probe::Sender"))
		if len(ctx.journalWrites) == 0 || len(ctx.journalUndos) == 0 {
			t.Fatalf("journal = %d writes, %d undos, want both journaled", len(ctx.journalWrites), len(ctx.journalUndos))
		}
		if restore {
			snapshot.Restore()
		}
		snapshot.Release()
		for i, w := range ctx.journalWrites[:cap(ctx.journalWrites)] {
			if w.fv != nil {
				t.Fatalf("restore=%v: write %d still holds its feature value", restore, i)
			}
		}
		for i, undo := range ctx.journalUndos[:cap(ctx.journalUndos)] {
			if undo != nil {
				t.Fatalf("restore=%v: undo %d is still held", restore, i)
			}
		}
	}
}
