package lower

import (
	"github.com/Open-MBEE/OpenSysML/internal/ir/program"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// DefinitionKindOf is the IR's definition kind for the syntax tree's, which it mirrors by number.
func DefinitionKindOf(kind ast.DefinitionKind) program.DefinitionKind {
	return program.DefinitionKind(kind) // #nosec G115 -- far fewer than 256 kinds
}

// UsageKindOf is the IR's usage kind for the syntax tree's, which it mirrors by number.
func UsageKindOf(kind ast.UsageKind) program.UsageKind {
	return program.UsageKind(kind) // #nosec G115 -- far fewer than 256 kinds
}

// RelationshipKindOf is the IR's relationship kind for the syntax tree's, which it mirrors by number.
func RelationshipKindOf(kind ast.RelationshipKind) program.RelationshipKind {
	return program.RelationshipKind(kind) // #nosec G115 -- far fewer than 256 kinds
}

// DirectionOf is the IR's direction for the syntax tree's, which it mirrors by number.
func DirectionOf(dir ast.FeatureDirection) program.Direction {
	return program.Direction(dir) // #nosec G115 -- four directions
}

// PortionKindOf is the IR's portion kind for the syntax tree's, which it mirrors by number.
func PortionKindOf(kind ast.PortionKind) program.PortionKind {
	return program.PortionKind(kind) // #nosec G115 -- three kinds
}

// PseudostateKindOf is the IR's pseudostate kind for the syntax tree's, which it mirrors by number.
func PseudostateKindOf(kind ast.PseudostateKind) program.PseudostateKind {
	return program.PseudostateKind(kind) // #nosec G115 -- six kinds
}
