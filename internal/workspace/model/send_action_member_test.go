package model

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/diag"
)

// A message bound to or subsetting a send action's sentMessage specializes a library flow whose ends
// are declared apart from Message's, so it has four; one bound to or subsetting a plain message has two.
//
//	pilot 0.63.1: lines 13 and 14, Cannot have more than two ends
func TestSendActionSentMessageAccess(t *testing.T) {
	ws := NewWorkspace()

	src := `package Test {
		private import Actions::*;
		item def SetSpeed;
		part driver_a {
			action driverBehavior {
				action sendSetSpeed send new SetSpeed() to vehicle_a;
			}
		}
		part vehicle_a;
		message other;
		occurrence cruiseControlInteraction_a {
			message plain;
			message testMessage = driver_a.driverBehavior.sendSetSpeed.sentMessage;
			message subsetting :> driver_a.driverBehavior.sendSetSpeed.sentMessage;
			message boundToPlain = other;
			message subsettingPlain :> other;
		}
	}`

	ws.Open("test.sysml", []byte(src), 1)

	// The reads of sentMessage through the send action resolve: the end counts are the only errors.
	var errs []string
	for _, d := range ws.Diagnostics("test.sysml") {
		if d.Severity == diag.SeverityError {
			errs = append(errs, fmt.Sprintf("%d %s", 1+strings.Count(src[:d.Span.Offset], "\n"), d.Code))
		}
	}
	if !slices.Equal(errs, []string{"13 connector-ends", "14 connector-ends"}) {
		t.Fatalf("errors = %v, want the two messages' end counts alone", errs)
	}
}
