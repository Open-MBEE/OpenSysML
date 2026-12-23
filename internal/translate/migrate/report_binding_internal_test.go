package migrate

import (
	"bytes"
	"encoding/json"
	"testing"
)

// The JSON report is stamped with its format version and names the bytes of
// the run: the input, the model, and each file written beside the model.
func TestReportJSONIsVersionedAndBound(t *testing.T) {
	report := &Report{Source: "v1.xmi", Entries: []Entry{{ID: "a", Kind: "Class", Name: "A", Verdict: Mapped}}}
	report.Bind([]byte("in"), []byte("out"), map[string][]byte{"images/a.png": []byte("png")})
	var body bytes.Buffer
	if err := report.WriteJSON(&body); err != nil {
		t.Fatal(err)
	}
	var got struct {
		FormatVersion int
		Input, Output Fingerprint
		Files         map[string]Fingerprint
		Entries       []Entry
	}
	if err := json.Unmarshal(body.Bytes(), &got); err != nil {
		t.Fatalf("%v\n%s", err, body.Bytes())
	}
	if got.FormatVersion != ReportFormatVersion || len(got.Entries) != 1 {
		t.Errorf("version %d with %d entries:\n%s", got.FormatVersion, len(got.Entries), body.Bytes())
	}
	// SHA-256 of "out", as sha256sum prints it.
	const out = "762069bc07a6e1b5df123a5ae7bd91c10daa04694fbaa17fba0cd6a8dcce8f22"
	if got.Output != (Fingerprint{SHA256: out, Bytes: 3}) {
		t.Errorf("output fingerprint %+v", got.Output)
	}
	if got.Input != FingerprintOf([]byte("in")) || got.Files["images/a.png"] != FingerprintOf([]byte("png")) || len(got.Files) != 1 {
		t.Errorf("input %+v, files %+v", got.Input, got.Files)
	}

	// A rebind replaces the earlier run's files; a report never bound names none.
	report.Bind(nil, nil, nil)
	if report.Files != nil || report.Output.Bytes != 0 {
		t.Errorf("rebound report keeps %+v, %+v", report.Files, report.Output)
	}
	body.Reset()
	if err := (&Report{}).WriteJSON(&body); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(body.Bytes(), []byte("sha256")) || !bytes.Contains(body.Bytes(), []byte(`"formatVersion": 1`)) {
		t.Errorf("unbound report:\n%s", body.Bytes())
	}
}
