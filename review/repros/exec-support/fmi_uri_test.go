//go:build review_repro

package repro

import (
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/exec/analysis"
	"github.com/Open-MBEE/OpenSysML/internal/exec/fmi"
	"github.com/Open-MBEE/OpenSysML/internal/exec/runtime"
)

func fmiEngine() analysis.Engine {
	return fmi.New(func() (string, error) { return "/bin/true", nil })
}

// TestFMIRelativeURINilActionPanics: resolveURI dereferences call.Action.DocName
// for a relative URI without checking call.Action for nil, although Covers and
// Run only validate q.Compute.Call.
func TestFMIRelativeURINilActionPanics(t *testing.T) {
	cov := fmiEngine().Covers(nil, analysis.Question{
		Kind:    analysis.Compute,
		Compute: &analysis.ComputeAsk{Call: &runtime.ToolCall{ToolName: "fmi", URI: "ball.fmu"}},
	})
	if cov.Covered {
		t.Fatal("covered with no Action?")
	}
}

// TestFMIWindowsDrivePathRefusedAsScheme: resolveURI runs url.Parse and rejects
// any non-empty scheme before filepath.IsAbs, so a bare Windows absolute path
// like C:/fmus/ball.fmu is refused as "scheme C" (and on Windows every bare
// drive-letter path fails this way).
func TestFMIWindowsDrivePathRefusedAsScheme(t *testing.T) {
	cov := fmiEngine().Covers(nil, analysis.Question{
		Kind: analysis.Compute,
		Compute: &analysis.ComputeAsk{Call: &runtime.ToolCall{
			ToolName: "fmi",
			URI:      "C:/fmus/ball.fmu",
			Action:   nil,
		}},
	})
	if cov.Refusal == nil {
		t.Fatal("expected a refusal")
	}
	if strings.Contains(strings.ToLower(cov.Refusal.Error()), "names scheme") {
		t.Fatalf("bare Windows drive path refused as a URL scheme: %v", cov.Refusal)
	}
}
