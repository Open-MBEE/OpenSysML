package passes

import (
	"fmt"
	"strings"
	"testing"
)

// metadataCheckBodies are the bodies a member may be written in: an action definition's and
// an action's, then each loop and branch body, bare and named, and four deep.
var metadataCheckBodies = []struct{ name, open, close string }{
	{"action def", "", ""},
	{"action", "action host {", "}"},
	{"if", "if n > 0 {", "}"},
	{"else", "if n > 0 { } else {", "}"},
	{"for", "for i in (1, 2) {", "}"},
	{"while", "while n < 3 {", "}"},
	{"loop", "loop {", "} until n > 5;"},
	{"named if", "action ni if n > 0 {", "}"},
	{"named else", "action ne if n > 0 { } else {", "}"},
	{"named for", "action nf for i in (1, 2) {", "}"},
	{"named while", "action nw while n < 3 {", "}"},
	{"named loop", "action nl loop {", "} until n > 5;"},
	{"four deep", "if n > 0 { for i in (1, 2) { while n < 3 { loop {", "} until n > 5; } } }"},
}

// A `#M` prefix or `@M` annotation written on a declaration in a loop or branch
// body is checked as it is in a plain action body: every metadata rule, in every
// body kind.
func TestMetadataChecksReachLoopAndBranchBodies(t *testing.T) {
	members := []struct{ name, member, code, text string }{
		{"prefix typed by no metadata definition", "#Helper action a;", "metadata-metaclass", "#Helper"},
		{"second prefix typed by no metadata definition", "#Tag #Helper action a;", "metadata-metaclass", "#Helper"},
		{"prefix typed by a feature", "#n action a;", "metadata-metaclass", "#n"},
		{"prefix typed by an abstract definition", "#Abs action a;", "metadata-concrete-type", "#Abs"},
		{"prefix that may not annotate an action", "#OnlyParts action a;", "metadata-annotated-element", "#OnlyParts"},
		{"annotation typed by no metadata definition", "action a { @Helper; }", "metadata-metaclass", "@Helper;"},
		{"annotation that may not annotate an action", "action a { @OnlyParts; }", "metadata-annotated-element", "@OnlyParts;"},
		{"annotation body restating no feature", "action a { @WithAttr { y = 1; } }", "metadata-owning-type-feature", "y = 1;"},
		{"metadata usage typed by an abstract definition", "action a { metadata m : Abs; }", "metadata-concrete-type", "metadata m : Abs;"},
	}
	for _, body := range metadataCheckBodies {
		for _, m := range members {
			t.Run(body.name+"/"+m.name, func(t *testing.T) {
				src := fmt.Sprintf(`package P {
	private import ScalarValues::*;
	action def Helper;
	metadata def Tag;
	abstract metadata def Abs;
	metadata def OnlyParts { :>> annotatedElement : SysML::PartUsage; }
	metadata def WithAttr { attribute x : Integer; }
	action def C {
		attribute n : Integer = 0;
		%s %s %s
	}
}`, body.open, m.member, body.close)
				all := metadataDiagsNamed(t, "control-body-metadata.sysml", src)
				found := findingsWithCode(all, m.code)
				if len(found) != 1 || !strings.HasPrefix(found[0].Text, strings.TrimSuffix(m.text, ";")) {
					t.Errorf("want one %s on %q, got %v (all findings: %v)", m.code, m.text, found, all)
				}
			})
		}
	}
}

// A `#M` prefix on a bare `if` or loop annotates that node: its type is checked, and what
// it may annotate is judged against the node's own metaclass, never the loop variable's.
func TestMetadataChecksReachBareControlNodes(t *testing.T) {
	nodes := []struct{ name, metaclass, node string }{
		{"if", "IfActionUsage", "if n > 1 { action a; }"},
		{"if else", "IfActionUsage", "if n > 1 { action a; } else { action b; }"},
		{"for", "ForLoopActionUsage", "for v in (1, 2) { action a; }"},
		{"while", "WhileLoopActionUsage", "while n < 2 { action a; }"},
		{"loop", "WhileLoopActionUsage", "loop { action a; } until n > 4;"},
	}
	for _, body := range metadataCheckBodies {
		for _, n := range nodes {
			check := func(name, prefix, code string) {
				t.Run(body.name+"/"+n.name+"/"+name, func(t *testing.T) {
					src := fmt.Sprintf(`package P {
	private import ScalarValues::*;
	action def Helper;
	metadata def Own { :>> annotatedElement : SysML::%s; }
	metadata def OnlyParts { :>> annotatedElement : SysML::PartUsage; }
	action def C {
		attribute n : Integer = 0;
		%s %s %s %s
	}
}`, n.metaclass, body.open, prefix, n.node, body.close)
					all := metadataDiagsNamed(t, "bare-control-metadata.sysml", src)
					if code == "" {
						if len(all) != 0 {
							t.Errorf("want no findings on %s, got %v", prefix, all)
						}
						return
					}
					if found := findingsWithCode(all, code); len(all) != 1 || len(found) != 1 || !strings.HasPrefix(found[0].Text, prefix) {
						t.Errorf("want one %s on %s alone, got %v", code, prefix, all)
					}
				})
			}
			check("prefix restricted to the node's metaclass", "#Own", "")
			check("prefix that may not annotate the node", "#OnlyParts", "metadata-annotated-element")
			check("prefix typed by no metadata definition", "#Helper", "metadata-metaclass")
		}
	}
}

// The body of an action usage written as a statement (`exit action leave assign x := 1 { @M; }`)
// is that usage's, so its annotations are judged on the usage and never on the statement it owns.
func TestMetadataChecksJudgeStatementBodyOnItsUsage(t *testing.T) {
	statements := []struct{ name, statement string }{
		{"assign", "assign x := 1"},
		{"assign of a feature chain", "assign x := x + 1"},
	}
	usages := []struct{ name, metaclass, open string }{
		{"perform", "PerformActionUsage", "action def C { attribute x : Integer; perform action w"},
		{"entry", "PerformActionUsage", "state s { attribute x : Integer; entry action w"},
		{"do", "PerformActionUsage", "state s { attribute x : Integer; do action w"},
		{"exit", "PerformActionUsage", "state s { attribute x : Integer; exit action w"},
	}
	for _, u := range usages {
		for _, s := range statements {
			check := func(name, annotation string, want int) {
				t.Run(u.name+"/"+s.name+"/"+name, func(t *testing.T) {
					src := fmt.Sprintf(`package P {
	private import ScalarValues::*;
	metadata def Own { :>> annotatedElement : SysML::%s; }
	metadata def OnlyParts { :>> annotatedElement : SysML::PartUsage; }
	%s %s { %s; } }
}`, u.metaclass, u.open, s.statement, annotation)
					all := metadataDiagsNamed(t, "statement-body-metadata.sysml", src)
					if found := findingsWithCode(all, "metadata-annotated-element"); len(all) != want || len(found) != want {
						t.Errorf("want %d metadata-annotated-element on %s, got %v", want, annotation, all)
					}
				})
			}
			check("annotation restricted to the usage's metaclass", "@Own", 0)
			check("annotation that may not annotate the usage", "@OnlyParts", 1)
		}
	}
}
