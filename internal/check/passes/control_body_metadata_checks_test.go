package passes

import (
	"fmt"
	"strings"
	"testing"
)

// A `#M` prefix or `@M` annotation written on a declaration in a loop or branch
// body is checked as it is in a plain action body: every metadata rule, in every
// body kind.
func TestMetadataChecksReachLoopAndBranchBodies(t *testing.T) {
	bodies := []struct{ name, open, close string }{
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
	for _, body := range bodies {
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
