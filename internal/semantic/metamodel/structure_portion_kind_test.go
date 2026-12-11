package metamodel

import (
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/libs"
)

// portionKind is a property of OccurrenceUsage alone (SysML 8.3.9): a structure stating one of
// an AttributeUsage, as a foreign graph may, gives the attribute no portion.
func TestStructurePortionKindIsReadOfAnOccurrenceUsageAlone(t *testing.T) {
	evaluator, root := newTestEvaluatorWithIndex(t, libs.NewModelIndex(), "portion.sysml", `package P {
	occurrence def Trip {
		snapshot attribute stamp;
		snapshot occurrence start;
	}
}`)
	trip := testSymbol(t, testSymbol(t, root, "P").Scope, "Trip")
	stamp, start := ElementOf(testSymbol(t, trip.Scope, "stamp")), ElementOf(testSymbol(t, trip.Scope, "start"))
	snapshot := Value{Kind: StringValue, String: "snapshot", Success: true}
	evaluator.options.Structure = testStructure{
		metaclasses: map[ElementKey]string{stamp.Key(): "AttributeUsage", start.Key(): "OccurrenceUsage"},
		attributes: map[testRelatedKey]Value{
			{element: stamp.Key(), property: "portionKind"}: snapshot,
			{element: start.Key(), property: "portionKind"}: snapshot,
		},
	}
	if got := evaluator.structurePortionKind(stamp); got != ast.PortionNone {
		t.Errorf("portion of an AttributeUsage = %v, want none", got)
	}
	if got := evaluator.structurePortionKind(start); got != ast.PortionSnapshot {
		t.Errorf("portion of an OccurrenceUsage = %v, want snapshot", got)
	}
}
