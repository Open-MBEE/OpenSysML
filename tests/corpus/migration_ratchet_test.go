//go:build !sysml_re && !sysml_nov1

package corpus

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/diag"
	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
	"github.com/Open-MBEE/OpenSysML/internal/translate/migrate"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/model"
)

// migrationFigures are the figures a migration ratchet records, in the order they are reported.
var migrationFigures = []string{"mapped", "approximated", "unmapped", "skipped", "validation-errors"}

// migrationRatchet migrates one downloaded SysML v1 model and holds the report's totals by
// verdict and the written notation's error count to a committed expectation file.
type migrationRatchet struct {
	gate   corpusGate
	source string // the v1 model, relative to this package
	header string // the expectation file's header, byte for byte
	update bool
	flag   string // the flag that regenerates the expectation file
}

func (r migrationRatchet) run(t *testing.T) {
	data, err := os.ReadFile(r.source)
	if os.IsNotExist(err) {
		r.gate.skip(t, r.source+" is missing")
	}
	if err != nil {
		t.Fatalf("read %s: %v", r.source, err)
	}
	if len(data) == 0 {
		r.gate.skip(t, r.source+" is empty")
	}

	// An empty semantic cache measures the implementation, not the machine.
	t.Setenv("XDG_CACHE_HOME", t.TempDir())

	got := migrationCounts(t, filepath.Base(r.source), data)

	if r.update {
		r.gate.writeExpected(t, r.header, nil, got)
		t.Logf("wrote %s: %v", r.gate.expected, got)
		return
	}

	_, want := r.gate.readExpected(t)
	for _, figure := range migrationFigures {
		if _, ok := want[figure]; !ok {
			t.Errorf("%s records no %s figure; regenerate with %s", r.gate.expected, figure, r.flag)
			continue
		}
		if got[figure] != want[figure] {
			direction := "more"
			if got[figure] < want[figure] {
				direction = "fewer"
			}
			t.Errorf("%s: %d, expected %d (%s than recorded); "+
				"adjudicate the change, then regenerate with %s",
				figure, got[figure], want[figure], direction, r.flag)
		}
	}
	for _, figure := range sortedKeys(want) {
		if _, ok := got[figure]; !ok {
			t.Errorf("%s records %q, which is not a figure this gate measures (%v)",
				r.gate.expected, figure, migrationFigures)
		}
	}
}

// migrationCounts migrates the model, asserts that the notation parses, and measures the
// ratcheted figures.
func migrationCounts(t *testing.T, name string, data []byte) map[string]int {
	t.Helper()

	m, err := convert.Migrate(context.Background(), name, data, convert.FormatSysML, migrate.Options{})
	var syntax *convert.SyntaxError
	switch {
	case errors.As(err, &syntax):
		t.Fatalf("the migrated notation must parse, but has %d syntax error(s); "+
			"a v1 shape is written in a form the parser rejects:\n  %s",
			len(syntax.Messages), strings.Join(syntax.Messages, "\n  "))
	case err != nil:
		t.Fatalf("migrate %s: %v", name, err)
	}

	counts := m.Report.Count()
	got := map[string]int{
		"mapped":       counts[migrate.Mapped],
		"approximated": counts[migrate.Approximated],
		"unmapped":     counts[migrate.Unmapped],
		"skipped":      counts[migrate.Skipped],
		// Recorded when it is zero as well: a clean model is a figure, not an absent one.
		"validation-errors": 0,
	}

	written := strings.TrimSuffix(name, filepath.Ext(name)) + ".sysml"
	ws := model.NewWorkspace()
	ws.Open(written, m.Output, 1)
	for _, d := range ws.Diagnostics(written) {
		if d.Severity == diag.SeverityError {
			got["validation-errors"]++
			t.Logf("%s: %s", written, d.Message)
		}
	}
	t.Logf("%s: %s; the notation analyses with %d error(s)",
		name, m.Report.Summary(), got["validation-errors"])
	return got
}
