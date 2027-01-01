package parser

import "github.com/Open-MBEE/OpenSysML/internal/syntax/lexer"

// TokenRole is the reading the grammar gave a token whose kind alone does not settle it:
// `-` negates or subtracts, `<` opens a short name or compares, `[` opens a multiplicity or a unit.
type TokenRole uint8

const (
	// RolePrefixOperator is a `+` or `-` applied to the operand after it.
	RolePrefixOperator TokenRole = iota + 1
	// RoleShortNameOpen is the `<` of an identification's `<shortName>`.
	RoleShortNameOpen
	// RoleShortNameClose is the `>` closing that short name.
	RoleShortNameClose
	// RoleMultiplicityOpen is the `[` of a multiplicity, `part wheels[4]`, as
	// against the `[` an expression applies to its operand, `9.81 [m/s^2]`.
	RoleMultiplicityOpen
	// RoleBinaryOperator is an operator between two operands: `a - b`, `a < b`.
	RoleBinaryOperator
	// RoleIndexOpen is the `[` an expression applies to its operand: `9.81 [m/s^2]`.
	RoleIndexOpen
)

// RoledToken is a token, by its byte offset in the source, and its role.
type RoledToken struct {
	Offset int
	Role   TokenRole
}

// RecordTokenRoles makes the parse keep the role of every such token it reads; call it before ParseFile.
// Tokens the parser skipped while recovering from a syntax error have no role.
func (p *Parser) RecordTokenRoles() { p.recordRoles = true }

// TokenRoles returns the recorded roles in source order.
func (p *Parser) TokenRoles() []RoledToken { return p.roles }

// markRole records role for tok. A speculative parse that is abandoned drops
// what it recorded (see restore).
func (p *Parser) markRole(tok lexer.Token, role TokenRole) {
	if p.recordRoles {
		p.roles = append(p.roles, RoledToken{Offset: tok.Span.Offset, Role: role})
	}
}

// expectShortNameClose consumes the `>` that closes a short name, reporting
// its absence.
func (p *Parser) expectShortNameClose() {
	if tok, ok := p.expect(lexer.Gt, msgExpectedCloseAngle); ok {
		p.markRole(tok, RoleShortNameClose)
	}
}
