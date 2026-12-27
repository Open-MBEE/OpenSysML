package runtime

import "testing"

// A bounded trace recorder drops printed records past its limit, but never a
// line it has not printed yet.
func TestBoundedTraceRecorderHoldsABoundedPrintedHistory(t *testing.T) {
	tr := NewBoundedTraceRecorder(2)
	object := &Instance{ID: 1}
	for i := range 5 {
		tr.RecordStateEntry(TraceOrigin{At: float64(i), Object: object}, "s", "s", "", false)
	}
	if got := len(tr.Entries()); got != 5 {
		t.Fatalf("unprinted entries = %d, want all 5 kept past the limit of 2", got)
	}
	tr.Clear()
	tr.RecordStateEntry(TraceOrigin{At: 5, Object: object}, "t", "t", "", false)
	if got := len(tr.Records()); got != 2 {
		t.Fatalf("records after a printed run = %d, want the limit of 2", got)
	}
	if got := len(tr.Entries()); got != 1 {
		t.Errorf("entries = %d, want the one recorded since Clear", got)
	}
	if dropped, upTo := tr.Dropped(); dropped != 4 || upTo != 3 {
		t.Errorf("dropped = %d up to %v, want 4 up to 3", dropped, upTo)
	}
}

// Clear keeps the records a rendering of the run reads; a recorder with no
// limit is the only one that keeps them all.
func TestTraceRecorderClearKeepsRecordsForQueries(t *testing.T) {
	tr := NewTraceRecorder()
	tr.RecordStateEntry(TraceOrigin{At: 0, Object: &Instance{ID: 1}}, "s", "s", "", false)
	tr.Clear()
	if len(tr.Entries()) != 0 || len(tr.Records()) != 1 {
		t.Errorf("after Clear entries = %d records = %d, want 0 and 1", len(tr.Entries()), len(tr.Records()))
	}
}

// A mark of the run taken before records were dropped still reads them when
// the run returns to it.
func TestEventRecorderMarkSurvivesLaterDrops(t *testing.T) {
	tr := NewEventRecorder(2)
	tr.records = make([]TraceRecord, 0, 8)
	object := &Instance{ID: 1}
	tr.RecordStateEntry(TraceOrigin{At: 0, Object: object}, "a", "a", "", false)
	tr.RecordStateEntry(TraceOrigin{At: 1, Object: object}, "b", "b", "", false)
	mark := captureTrace(tr)
	for i := range 3 {
		tr.RecordStateEntry(TraceOrigin{At: float64(2 + i), Object: object}, "c", "c", "", false)
	}
	mark.restore(tr)
	records := tr.Records()
	if len(records) != 2 || records[0].State != "a" || records[1].State != "b" || records[0].Origin.Object != object {
		t.Errorf("records after returning to the mark = %+v, want a and b as recorded", records)
	}
}

// Dropping a printed line, which carries no instant, after timed records does
// not move the horizon back: a query since before it still learns of the drop.
func TestBoundedTraceRecorderHorizonNeverMovesBack(t *testing.T) {
	tr := NewBoundedTraceRecorder(1)
	tr.RecordStateEntry(TraceOrigin{At: 5, Object: &Instance{ID: 1}}, "s", "s", "", false)
	tr.line("a line with no instant")
	tr.Clear()
	tr.line("another")
	tr.Clear()
	tr.line("a third")
	if dropped, upTo := tr.Dropped(); dropped < 2 || upTo != 5 {
		t.Errorf("dropped = %d up to %v, want the timed record and a line dropped, up to 5", dropped, upTo)
	}
}

// Clear brings a bounded recorder back to its limit at once: a command that
// recorded more than the limit does not keep it all until the next record.
func TestBoundedTraceRecorderClearTrimsToTheLimit(t *testing.T) {
	tr := NewBoundedTraceRecorder(2)
	object := &Instance{ID: 1}
	for i := range 5 {
		tr.RecordStateEntry(TraceOrigin{At: float64(i), Object: object}, "s", "s", "", false)
	}
	if got := len(tr.Records()); got != 5 {
		t.Fatalf("records before Clear = %d, want all 5 still to print", got)
	}
	tr.Clear()
	if got := len(tr.Records()); got != 2 {
		t.Errorf("records after Clear = %d, want the limit of 2", got)
	}
	if dropped, upTo := tr.Dropped(); dropped != 3 || upTo != 2 {
		t.Errorf("dropped = %d up to %v, want 3 up to 2", dropped, upTo)
	}
	if len(tr.Entries()) != 0 {
		t.Errorf("entries after Clear = %v, want none", tr.Entries())
	}
}
