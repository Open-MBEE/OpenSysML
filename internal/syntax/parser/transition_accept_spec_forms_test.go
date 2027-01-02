package parser

import (
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

func parseSpecForm(t *testing.T, src string) (*ast.RootNamespace, *Parser) {
	t.Helper()
	p := New(source.New("form.sysml", []byte(src)))
	return p.ParseFile(), p
}

func findNode[T ast.Node](t *testing.T, root ast.Node) T {
	t.Helper()
	var found T
	var ok bool
	ast.Inspect(root, func(n ast.Node) bool {
		if v, is := n.(T); is && !ok {
			found, ok = v, true
		}
		return !ok
	})
	if !ok {
		t.Fatalf("no %T in the tree", found)
	}
	return found
}

// SysML v2 8.2.2.17.4 PayloadParameter: `Identification
// PayloadFeatureSpecializationPart? TriggerValuePart`.
func TestTransitionAcceptsNamedPayloadWithTrigger(t *testing.T) {
	src := "state def C { attribute key; state off; state engaged; transition engage first off accept Engage when key then engaged; }"
	file, p := parseSpecForm(t, src)
	if len(p.Diagnostics) != 0 {
		t.Fatalf("diagnostics = %v, want none", p.Diagnostics)
	}
	tm := findNode[*ast.TransitionMember](t, file)
	payload, ok := tm.Trigger.(*ast.Usage)
	if !ok {
		t.Fatalf("trigger = %T, want the payload parameter", tm.Trigger)
	}
	if payload.Ident.Name != "Engage" || len(payload.Relationships) != 0 {
		t.Fatalf("payload = %q with %d relationships, want the name Engage and no typing", payload.Ident.Name, len(payload.Relationships))
	}
	if payload.Value == nil {
		t.Fatal("payload has no trigger value, want the `when key` change trigger")
	}
	if tm.Guard != nil {
		t.Fatalf("guard = %v, want none: `when key` is the payload's trigger", tm.Guard)
	}
}

// The trigger of an accept is one clause: a second `when` is still a repeat.
func TestTransitionRejectsSecondTriggerAfterNamedPayload(t *testing.T) {
	src := "state def C { state a; state b; transition first a accept E when x when y then b; }"
	_, p := parseSpecForm(t, src)
	if len(p.Diagnostics) == 0 {
		t.Fatal("no diagnostics, want the repeated trigger reported")
	}
	if got := p.Diagnostics[0].Message; got != "a transition has at most one 'when' clause" {
		t.Fatalf("diagnostic = %q, want the repeated-trigger message", got)
	}
}

// SysML v2 8.2.2.18.3 TransitionUsage: `( UsageDeclaration 'first' )?`.
func TestTransitionDeclarationSpecializes(t *testing.T) {
	src := "state def S { state e1; state s2; transition <t> t1 : T [1] :> base first e1 then s2; }"
	file, p := parseSpecForm(t, src)
	if len(p.Diagnostics) != 0 {
		t.Fatalf("diagnostics = %v, want none", p.Diagnostics)
	}
	tm := findNode[*ast.TransitionMember](t, file)
	if tm.Name != "t1" || tm.ShortName != "t" {
		t.Fatalf("identification = <%s> %s, want <t> t1", tm.ShortName, tm.Name)
	}
	if len(tm.Relationships) != 2 || tm.Relationships[0].Kind != ast.RelTyping || tm.Relationships[1].Kind != ast.RelSubsets {
		t.Fatalf("relationships = %v, want a typing then a subsetting", tm.Relationships)
	}
	if tm.Multiplicity == nil {
		t.Fatal("multiplicity missing")
	}
	if tm.Source == nil || tm.Source.Text() != "e1" || tm.Target == nil || tm.Target.Text() != "s2" {
		t.Fatalf("ends = %v -> %v, want e1 -> s2", tm.Source, tm.Target)
	}
}

// A declaration with no ends stays an ordinary usage, and one whose `first`
// is missing is not read as a transition between states.
func TestTransitionDeclarationWithoutEndsIsAUsage(t *testing.T) {
	file, p := parseSpecForm(t, "state def S { transition t : T; }")
	if len(p.Diagnostics) != 0 {
		t.Fatalf("diagnostics = %v, want none", p.Diagnostics)
	}
	if u := findNode[*ast.Usage](t, file); u.Kind != ast.UsageTransition {
		t.Fatalf("kind = %v, want a transition usage", u.Kind)
	}
	_, p = parseSpecForm(t, "state def S { state a; state b; transition t : T a then b; }")
	if len(p.Diagnostics) == 0 {
		t.Fatal("no diagnostics for a typed transition lacking `first`")
	}
}

// SysML v2 8.2.2.16 PayloadFeatureSpecializationPart:
// `FeatureSpecialization+ MultiplicityPart? FeatureSpecialization*`.
func TestAcceptPayloadMultiplicity(t *testing.T) {
	file, p := parseSpecForm(t, "action a1 { accept msg : M[1] ordered :> base; }")
	if len(p.Diagnostics) != 0 {
		t.Fatalf("diagnostics = %v, want none", p.Diagnostics)
	}
	var payload *ast.Usage
	ast.Inspect(file, func(n ast.Node) bool {
		if u, ok := n.(*ast.Usage); ok && u.Ident.Name == "msg" {
			payload = u
		}
		return true
	})
	if payload == nil {
		t.Fatal("no payload parameter named msg")
	}
	if payload.Multiplicity == nil || !payload.IsOrdered {
		t.Fatalf("multiplicity = %v ordered = %t, want [1] ordered", payload.Multiplicity, payload.IsOrdered)
	}
	if len(payload.Relationships) != 2 {
		t.Fatalf("relationships = %d, want the typing and the subsetting after the multiplicity", len(payload.Relationships))
	}
}

// One multiplicity part only, and none without a specialization before it.
func TestAcceptPayloadMultiplicityIsWrittenOnce(t *testing.T) {
	for _, src := range []string{
		"action a1 { accept msg : M[1][2]; }",
		"action a1 { accept msg : M[1] :> b [2]; }",
	} {
		if _, p := parseSpecForm(t, src); len(p.Diagnostics) == 0 {
			t.Errorf("%s: no diagnostics, want the second multiplicity reported", src)
		}
	}
}

// SysML v2 8.2.2.17.6 TerminateNode: `'terminate' NodeParameterMember? ActionBody`.
func TestTerminateNodeBody(t *testing.T) {
	for src, wantTarget := range map[string]bool{
		"action def A { terminate { action process; } }":                             false,
		"action def A { action p; terminate p { action process; } }":                 true,
		"action def A { action p; first start; then terminate { action process; } }": false,
	} {
		file, p := parseSpecForm(t, src)
		if len(p.Diagnostics) != 0 {
			t.Errorf("%s: diagnostics = %v, want none", src, p.Diagnostics)
			continue
		}
		ts := findNode[*ast.TerminateStatement](t, file)
		if !ts.HasBody || len(ts.Members) != 1 {
			t.Errorf("%s: body = %t with %d members, want one member", src, ts.HasBody, len(ts.Members))
		}
		if (ts.Target != nil) != wantTarget {
			t.Errorf("%s: target = %v, want stated = %t", src, ts.Target, wantTarget)
		}
	}
}

func TestTerminateNodeStillNeedsATerminator(t *testing.T) {
	_, p := parseSpecForm(t, "action def A { terminate }")
	if len(p.Diagnostics) != 1 || !strings.Contains(p.Diagnostics[0].Message, "terminate statement") {
		t.Fatalf("diagnostics = %v, want one missing-terminator report", p.Diagnostics)
	}
}

// A payload identified by its short name alone keeps its trigger: the `when` after `<e>` is
// the TriggerValuePart, not the payload's name.
func TestTransitionAcceptsShortNamedPayloadWithTrigger(t *testing.T) {
	file, p := parseSpecForm(t, "state def S { state a; state b; transition first a accept <e> when key then b; }")
	if len(p.Diagnostics) != 0 {
		t.Fatalf("diagnostics = %v, want none", p.Diagnostics)
	}
	tm := findNode[*ast.TransitionMember](t, file)
	payload, ok := tm.Trigger.(*ast.Usage)
	if !ok {
		t.Fatalf("trigger = %T, want the payload parameter", tm.Trigger)
	}
	if payload.Ident.ShortName != "e" || payload.Ident.Name != "" || payload.Value == nil {
		t.Fatalf("payload = <%s> %q value %v, want <e> with its trigger", payload.Ident.ShortName, payload.Ident.Name, payload.Value)
	}
}

// A MultiplicityPart may be `ordered` or `nonunique` with no bounds (SysML v2 8.2.2.6).
func TestMultiplicityPartOfFlagsAlone(t *testing.T) {
	for _, flag := range []string{"ordered", "nonunique"} {
		file, p := parseSpecForm(t, "state def S { state a; state b; transition t "+flag+" first a then b; }")
		if len(p.Diagnostics) != 0 {
			t.Fatalf("transition %s: diagnostics = %v, want none", flag, p.Diagnostics)
		}
		tm := findNode[*ast.TransitionMember](t, file)
		if tm.IsOrdered != (flag == "ordered") || tm.IsNonunique != (flag == "nonunique") || tm.Multiplicity != nil {
			t.Errorf("transition %s: ordered = %t nonunique = %t multiplicity = %v, want the flag with no bounds", flag, tm.IsOrdered, tm.IsNonunique, tm.Multiplicity)
		}

		file, p = parseSpecForm(t, "action def A { accept msg : M "+flag+"; }")
		if len(p.Diagnostics) != 0 {
			t.Fatalf("accept %s: diagnostics = %v, want none", flag, p.Diagnostics)
		}
		var payload *ast.Usage
		ast.Inspect(file, func(n ast.Node) bool {
			if u, ok := n.(*ast.Usage); ok && u.Ident.Name == "msg" {
				payload = u
			}
			return true
		})
		if payload == nil || payload.IsOrdered != (flag == "ordered") || payload.IsNonunique != (flag == "nonunique") || payload.Multiplicity != nil {
			t.Errorf("accept %s: payload = %#v, want the flag with no bounds", flag, payload)
		}
	}
}

// A flag after a short name alone is the multiplicity part, not the transition's name.
func TestTransitionShortNameThenFlag(t *testing.T) {
	for _, flag := range []string{"ordered", "nonunique"} {
		file, p := parseSpecForm(t, "state def S { state a; state b; transition <t> "+flag+" first a then b; }")
		if len(p.Diagnostics) != 0 {
			t.Fatalf("%s: diagnostics = %v, want none", flag, p.Diagnostics)
		}
		tm := findNode[*ast.TransitionMember](t, file)
		if tm.ShortName != "t" || tm.Name != "" || tm.IsOrdered != (flag == "ordered") || tm.IsNonunique != (flag == "nonunique") {
			t.Errorf("%s: short name = %q name = %q ordered = %t nonunique = %t, want short name t, no name, the flag", flag, tm.ShortName, tm.Name, tm.IsOrdered, tm.IsNonunique)
		}
	}
}

// A payload's specializations may be spelled with their keywords, before and after the
// multiplicity part (SysML v2 8.2.2.16: `FeatureSpecialization+ MultiplicityPart? FeatureSpecialization*`).
func TestAcceptPayloadKeywordSpecializations(t *testing.T) {
	for _, first := range []string{": M", "defined by M", "subsets sig", "references sig", "redefines sig"} {
		for _, part := range []string{"", "ordered", "nonunique", "[1]", "[1] ordered nonunique"} {
			for _, second := range []string{"", "subsets original", "redefines original", "references original", "defined by N"} {
				if part == "" && second != "" {
					continue
				}
				src := "action def A { accept msg " + first + " " + part + " " + second + "; }"
				unnamed := strings.Replace(src, "accept msg", "accept", 1)
				if _, p := parseSpecForm(t, unnamed); len(p.Diagnostics) != 0 {
					t.Errorf("%s: diagnostics = %v, want none", unnamed, p.Diagnostics)
				}
				file, p := parseSpecForm(t, src)
				if len(p.Diagnostics) != 0 {
					t.Fatalf("%s: diagnostics = %v, want none", src, p.Diagnostics)
				}
				var payload *ast.Usage
				ast.Inspect(file, func(n ast.Node) bool {
					if u, ok := n.(*ast.Usage); ok && u.Ident.Name == "msg" {
						payload = u
					}
					return true
				})
				want := 1
				if second != "" {
					want = 2
				}
				if payload == nil || len(payload.Relationships) != want ||
					payload.IsOrdered != strings.Contains(part, "ordered") || payload.IsNonunique != strings.Contains(part, "nonunique") ||
					(payload.Multiplicity != nil) != strings.Contains(part, "[") {
					t.Errorf("%s: payload = %#v, want %d specializations and the part %q", src, payload, want, part)
				}
			}
		}
	}
}

// A transition's trigger reads the payload as an accept action does: short name, keyword specializations.
func TestTransitionTriggerPayloadForms(t *testing.T) {
	for _, payload := range []string{"<e> : M", "<e> msg : M ordered", "msg subsets sig", "subsets sig [1]", "msg defined by M [1] redefines original"} {
		src := "state def S { state a; state b; transition first a accept " + payload + " then b; }"
		file, p := parseSpecForm(t, src)
		if len(p.Diagnostics) != 0 {
			t.Fatalf("%s: diagnostics = %v, want none", src, p.Diagnostics)
		}
		tm := findNode[*ast.TransitionMember](t, file)
		if u, ok := tm.Trigger.(*ast.Usage); !ok || len(u.Relationships) == 0 || tm.Target == nil {
			t.Errorf("%s: trigger = %#v, want a payload parameter with its specializations", src, tm.Trigger)
		}
	}
}

// The KerML `typed by` spelling opens an unnamed payload's typing, as it does a named one's.
func TestAcceptPayloadUnnamedTypedBy(t *testing.T) {
	file, p := parseSpecForm(t, "action def A { accept typed by M [1] subsets original; }")
	if len(p.Diagnostics) != 0 {
		t.Fatalf("diagnostics = %v, want none", p.Diagnostics)
	}
	var payload *ast.Usage
	ast.Inspect(file, func(n ast.Node) bool {
		if u, ok := n.(*ast.Usage); ok && u.IsAccept {
			payload = u
		}
		return true
	})
	if payload == nil || len(payload.Relationships) != 2 || payload.Multiplicity == nil {
		t.Errorf("payload = %#v, want a typing, bounds and a subsetting", payload)
	}
}
