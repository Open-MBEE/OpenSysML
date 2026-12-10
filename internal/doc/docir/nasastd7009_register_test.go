package docir

import (
	"errors"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/doc/queryexec"
)

// A NASA-STD-7009 register bound to a negative depth plans, and its table fails to render:
// the register's Descendants refuses the depth.
func TestNASASTD7009RegisterWithANegativeDepthRendersNoTable(t *testing.T) {
	fixture := loadEvaluationFixture(t, `
		private import NASASTD7009::*;
		private import NASASTD7009::MSRequirements::*;
		part entries {
			requirement a : MS40 { @Applicability { applicable = Applicable::yes; recordLocation = "docs/intended-use.md"; } }
		}
		part def Matrix :> RequirementsIdentificationMatrix {
			part rows : Section {
				:>> title = "Requirements identification matrix";
				part table : Table {
					calc register : RequirementsIdentificationRegister { in :>> root = entries; in :>> depth = -1; }
				}
			}
		}
	`)
	document, err := fixture.evaluate(t, "Matrix")
	var execution *queryexec.Error
	if !errors.As(err, &execution) || execution.Kind != queryexec.ErrorInvalidArgument {
		t.Fatalf("want the register's query refused for its maxDepth, got document %v, error %v", document, err)
	}
}
