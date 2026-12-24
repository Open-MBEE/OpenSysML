package identity

import (
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf"
)

// DerivedSpace is the base id whose derived id space (a membership id, an
// expression-node id) a declared id lands in.
type DerivedSpace struct{ Base, Space string }

// DerivedSpaces lists the derived id spaces a declared id lands in: the
// owner of `…_om`, and of each `…_p…` tail that is a chain of encoded positions.
func DerivedSpaces(id string) []DerivedSpace {
	var out []DerivedSpace
	if base, ok := strings.CutSuffix(id, rdf.OwningMembershipSuffix); ok {
		out = append(out, DerivedSpace{base, "the owning-membership id"})
	}
	for i := strings.Index(id, "_p"); i >= 0; {
		if expressionPositions(id[i+2:]) {
			out = append(out, DerivedSpace{id[:i], "an expression-node id"})
		}
		next := strings.Index(id[i+1:], "_p")
		if next < 0 {
			break
		}
		i += 1 + next
	}
	return out
}

// expressionPositions reports whether rest is a chain of `_p`-separated
// encoded positions, as rdf.ExpressionNodeID composes under an owner id; only
// then can an id land in an owner's expression-node id space.
func expressionPositions(rest string) bool {
	if rest == "" {
		return false
	}
	for _, part := range strings.Split(rest, "_p") {
		if _, ok := rdf.DecodeElementID(part); !ok {
			return false
		}
	}
	return true
}
