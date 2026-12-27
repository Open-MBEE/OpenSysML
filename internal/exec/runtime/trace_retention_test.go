package runtime

import "testing"

// A bounded trace recorder drops printed records past its limit and lets go of
// what they referred to, but never a line it has not printed yet.
func TestBoundedTraceRecorderHoldsABoundedPrintedHistory(t *testing.T) {
	tr := NewBoundedTraceRecorder(2)
	// Room for every record, so the dropped ones stay in the array still held.
	tr.records = make([]TraceRecord, 0, 8)
	object := &Instance{ID: 1}
	for i := range 5 {
		tr.RecordStateEntry(TraceOrigin{At: float64(i), Object: object}, "s", "s", "", false)
	}
	if got := len(tr.Entries()); got != 5 {
		t.Fatalf("unprinted entries = %d, want all 5 kept past the limit of 2", got)
	}
	backing := tr.records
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
	for i, record := range backing[:4] {
		if record.Origin.Object != nil {
			t.Errorf("dropped slot %d still refers to its object", i)
		}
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

// An event recorder's dropped slots let go of the objects they referred to.
func TestEventRecorderDroppedSlotsReleaseTheirObjects(t *testing.T) {
	tr := NewEventRecorder(1)
	// Room for both records, so the dropped one stays in the array still held.
	tr.records = make([]TraceRecord, 0, 4)
	tr.RecordStateEntry(TraceOrigin{At: 0, Object: &Instance{ID: 1}}, "a", "a", "", false)
	backing := tr.records
	tr.RecordStateEntry(TraceOrigin{At: 1, Object: &Instance{ID: 2}}, "b", "b", "", false)
	if backing[0].Origin.Object != nil {
		t.Error("the dropped record still refers to its object")
	}
	if records := tr.Records(); len(records) != 1 || records[0].Origin.Object.ID != 2 {
		t.Errorf("records = %+v, want the latest alone", records)
	}
}
