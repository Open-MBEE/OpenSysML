package export_test

import (
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
	"github.com/Open-MBEE/OpenSysML/internal/translate/export"
)

// A behavior statement reads back from the element form under either id form. The -interchange
// form records no spelling, so each is rebuilt from the elements and links the form states.
func TestBehaviorStatementsReadBackFromInterchange(t *testing.T) {
	t.Parallel()
	for _, row := range []struct {
		name, model, want string
		// laid is what the notation written from the elements alone states, whole lines.
		laid string
		// validates has the notation read back analysed, which must report nothing.
		validates bool
	}{
		{
			name:  "entry action beside a state",
			model: "package P {\n    state def S { entry action e; state s1; }\n}\n",
			want:  "entry action e;",
		},
		{
			name:  "bare entry action",
			model: "package P {\n    state def S { entry; state s1; }\n}\n",
			want:  "entry;",
		},
		{
			name:  "message between parts",
			model: "package P {\n    part def C { part a; part b; message from a to b; }\n}\n",
			want:  "message from a to b;",
		},
		{
			name:  "if action",
			model: "package P {\n    action def D { attribute x : ScalarValues::Integer; action q; if x > 1 { perform q; } }\n}\n",
			want:  "if x > 1 {",
		},
		{
			name:  "while loop",
			model: "package P {\n    action def D { attribute x : ScalarValues::Integer; action q; while x > 1 { perform q; } }\n}\n",
			want:  "while x > 1 {",
		},
		{
			name:  "for loop",
			model: "package P {\n    action def D { action q; for i in (1, 2) { perform q; } }\n}\n",
			want:  "for i in (1, 2) {",
		},
		{
			name:  "if action with named branches",
			model: "package P {\n    action def D { attribute x : ScalarValues::Integer; attribute xs : ScalarValues::Integer[*]; action q; if x > 1 action inc { perform q; } else action dec { } }\n}\n",
			want:  "else action dec {",
		},
		{
			name:  "else if",
			model: "package P {\n    action def D { attribute x : ScalarValues::Integer; attribute xs : ScalarValues::Integer[*]; action q; if x > 1 { perform q; } else if x > 0 action low { perform q; } else { perform q; } }\n}\n",
			want:  "} else if x > 0 action low {",
		},
		{
			name:  "named if action",
			model: "package P {\n    action def D { attribute x : ScalarValues::Integer; attribute xs : ScalarValues::Integer[*]; action q; action test if x > 1 { perform q; } }\n}\n",
			want:  "action test if x > 1 {",
		},
		{
			name:  "named while loop with a named body",
			model: "package P {\n    action def D { attribute x : ScalarValues::Integer; attribute xs : ScalarValues::Integer[*]; action q; action adv while x > 1 action advance { perform q; } until x > 5; }\n}\n",
			want:  "action adv while x > 1 action advance {",
		},
		{
			name:  "named for loop",
			model: "package P {\n    action def D { attribute x : ScalarValues::Integer; attribute xs : ScalarValues::Integer[*]; action q; action each for i in xs { perform q; } }\n}\n",
			want:  "action each for i in xs {",
		},
		{
			name:  "for loop over a typed variable",
			model: "package P {\n    action def D { attribute x : ScalarValues::Integer; attribute xs : ScalarValues::Integer[*]; action q; for p : ScalarValues::Integer in xs { perform q; } }\n}\n",
			want:  "in xs {",
		},
		{
			name:  "for loop with a named body",
			model: "package P {\n    action def D { attribute x : ScalarValues::Integer; attribute xs : ScalarValues::Integer[*]; action q; for i in 1..3 action st { perform q; } }\n}\n",
			want:  "action st {",
		},
		{
			name:  "transition with an effect",
			model: "package P {\n    state def S { state s1; state s2; transition first s1 then s2 do action q; }\n}\n",
			want:  "do action q",
		},
		{
			name:  "transition without an effect",
			model: "package P {\n    state def S { state s1; state s2; transition first s1 then s2; }\n}\n",
			want:  "transition first s1 then s2;",
		},
		{
			name:  "succession from start",
			model: "package P {\n    action def D { first start; then action b; }\n}\n",
			want:  "first start;",
		},
		{
			name:  "succession from start to a member declared later",
			model: "package P {\n    action def D { first start; then b; action b; }\n}\n",
			want:  "then b;",
		},
		{
			name:  "succession from a member to a member declared later",
			model: "package P {\n    action def D { action a; first a; then b; action b; }\n}\n",
			want:  "then b;",
		},
		{
			name:  "succession into the member it introduces",
			model: "package P {\n    action def D { action a; then action b; }\n}\n",
			want:  "then action b;",
		},
		{
			name:  "successions written between members",
			model: "package P {\n    action def D { action a; then b; action b; then a; }\n}\n",
			want:  "then a;",
		},
		{
			name:  "if action with a typed unnamed branch",
			model: "package P {\n    action def A;\n    action def D { attribute x : ScalarValues::Integer; action q; if x > 1 action : A { perform q; } }\n}\n",
			want:  "if x > 1 action : A {",
		},
		{
			name:  "if action with a short-named branch",
			model: "package P {\n    action def A;\n    action def D { attribute x : ScalarValues::Integer; action q; if x > 1 action <t> { action w; } }\n}\n",
			want:  "if x > 1 action <t> {",
		},
		{
			name:  "if action with a subsetting unnamed branch",
			model: "package P {\n    action def A;\n    action def D { attribute x : ScalarValues::Integer; action q; if x > 1 { perform q; } else action subsets q { } }\n}\n",
			want:  "else action subsets q {",
		},
		{
			name:  "else block holding only an if action",
			model: "package P {\n    action def A;\n    action def D { attribute x : ScalarValues::Integer; action q; if x > 1 { perform q; } else { if x > 0 { perform q; } } }\n}\n",
			want:  "} else {",
		},
		{
			name:  "succession from start after two members",
			model: "package P {\n    action def D { action a; action c; first start; then action b; }\n}\n",
			want:  "then action b;",
		},
		{
			name:  "succession from start between members",
			model: "package P {\n    action def D { attribute x = 1; action a; first start; then a; then c; action c; }\n}\n",
			want:  "then c;",
		},
		{
			name:  "loop with a named body and an until clause",
			model: "package P {\n    action def D { attribute x : ScalarValues::Integer; action q; loop action l { perform q; } until x > 1; }\n}\n",
			want:  "loop action l {",
		},
		{
			name:  "loop with a typed unnamed body and an until clause",
			model: "package P {\n    action def A;\n    action def D { attribute x : ScalarValues::Integer; action q; loop action : A { perform q; } until x > 1; }\n}\n",
			want:  "loop action : A {",
		},
		{
			name:  "succession from start after two members into a declared action",
			model: "package P {\n    action def D { action p; action q; first start; then action a; }\n}\n",
			want:  "then action a;",
			laid:  "        action p;\n        action q;\n        first start;\n        then action a;\n",
		},
		{
			name:  "loop whose named body performs an outer member, with an until clause",
			model: "package P {\n    action def D { attribute x : ScalarValues::Integer; action q; loop action body { perform q; } until x > 5; }\n}\n",
			want:  "loop action body {",
			laid:  "        loop action body {\n            perform q;\n        } until x > 5;\n",
		},
		{
			name:  "named if action whose named branch performs an outer member",
			model: "package P {\n    action def D { attribute x : ScalarValues::Integer; action q; action top if x > 3 action a1 { perform q; } }\n}\n",
			want:  "action top if x > 3 action a1 {",
			laid:  "        action top if x > 3 action a1 {\n            perform q;\n        }\n",
		},
		{
			name:  "if action whose short-named branch performs an outer member",
			model: "package P {\n    action def D { attribute x : ScalarValues::Integer; action q; if x > 1 action <t1> { perform q; } }\n}\n",
			want:  "if x > 1 action <t1> {",
		},
		{
			name:  "if action whose short-named else branch performs an outer member",
			model: "package P {\n    action def D { attribute x : ScalarValues::Integer; action q; if x > 1 { perform q; } else action <t1> { perform q; } }\n}\n",
			want:  "else action <t1> {",
		},
		{
			name:  "while loop whose short-named body performs an outer member",
			model: "package P {\n    action def D { attribute x : ScalarValues::Integer; action q; while x > 1 action <t1> { perform q; } }\n}\n",
			want:  "while x > 1 action <t1> {",
		},
		{
			name:  "for loop whose short-named body performs an outer member",
			model: "package P {\n    action def D { attribute x : ScalarValues::Integer; action q; for i in (1, 2) action <t1> { perform q; } }\n}\n",
			want:  "action <t1> {",
		},
		{
			name:  "loop whose short-named body performs an outer member",
			model: "package P {\n    action def D { attribute x : ScalarValues::Integer; action q; loop action <t1> { perform q; } until x > 5; }\n}\n",
			want:  "loop action <t1> {",
		},
		{
			name:      "if action whose short-named branch performs itself",
			model:     "package P {\n    action def D { attribute x : ScalarValues::Integer; action q; if x > 1 action <t1> { perform t1; } }\n}\n",
			want:      "if x > 1 action <t1> {",
			laid:      "            perform t1;\n",
			validates: true,
		},
		{
			name:      "if action whose short-named else branch performs itself",
			model:     "package P {\n    action def D { attribute x : ScalarValues::Integer; action q; if x > 1 { perform q; } else action <t1> { perform t1; } }\n}\n",
			want:      "else action <t1> {",
			laid:      "            perform t1;\n",
			validates: true,
		},
		{
			name:      "while loop whose short-named body performs itself",
			model:     "package P {\n    action def D { attribute x : ScalarValues::Integer; action q; while x > 1 action <t1> { perform t1; } }\n}\n",
			want:      "while x > 1 action <t1> {",
			laid:      "            perform t1;\n",
			validates: true,
		},
		{
			name:      "for loop whose short-named body performs itself",
			model:     "package P {\n    action def D { attribute x : ScalarValues::Integer; action q; for i in (1, 2) action <t1> { perform t1; } }\n}\n",
			want:      "action <t1> {",
			laid:      "            perform t1;\n",
			validates: true,
		},
		{
			name:      "loop whose short-named body performs itself",
			model:     "package P {\n    action def D { attribute x : ScalarValues::Integer; action q; loop action <t1> { perform t1; } until x > 5; }\n}\n",
			want:      "loop action <t1> {",
			laid:      "            perform t1;\n",
			validates: true,
		},
		{
			name:      "if action whose short-named branch performs itself by the name an outer member has",
			model:     "package P {\n    action def D { attribute x : ScalarValues::Integer; action q; if x > 1 action <q> { perform q; } }\n}\n",
			want:      "if x > 1 action <q> {",
			laid:      "            perform q;\n",
			validates: true,
		},
		{
			name:      "if action whose short-named else branch performs itself by the name an outer member has",
			model:     "package P {\n    action def D { attribute x : ScalarValues::Integer; action q; if x > 1 { perform q; } else action <q> { perform q; } }\n}\n",
			want:      "else action <q> {",
			laid:      "            perform q;\n",
			validates: true,
		},
		{
			name:      "while loop whose short-named body performs itself by the name an outer member has",
			model:     "package P {\n    action def D { attribute x : ScalarValues::Integer; action q; while x > 1 action <q> { perform q; } }\n}\n",
			want:      "while x > 1 action <q> {",
			laid:      "            perform q;\n",
			validates: true,
		},
		{
			name:      "for loop whose short-named body performs itself by the name an outer member has",
			model:     "package P {\n    action def D { attribute x : ScalarValues::Integer; action q; for i in (1, 2) action <q> { perform q; } }\n}\n",
			want:      "action <q> {",
			laid:      "            perform q;\n",
			validates: true,
		},
		{
			name:      "loop whose short-named body performs itself by the name an outer member has",
			model:     "package P {\n    action def D { attribute x : ScalarValues::Integer; action q; loop action <q> { perform q; } until x > 5; }\n}\n",
			want:      "loop action <q> {",
			laid:      "            perform q;\n",
			validates: true,
		},
		{
			name:  "named if action whose named branches and else if perform an outer member",
			model: "package P {\n    action def D { attribute x : ScalarValues::Integer; action q; action top if x > 3 action a1 { perform q; } else if x > 1 action a2 { perform q; } else action a3 { perform q; } }\n}\n",
			want:  "else if x > 1 action a2 {",
			laid:  "        } else if x > 1 action a2 {\n            perform q;\n        } else action a3 {\n            perform q;\n        }\n",
		},
		{
			name:  "succession to a perform inside a named branch",
			model: "package P {\n    action def D { attribute x : ScalarValues::Integer; action q; if x > 3 action a1 { perform q; action r; first r then q; } }\n}\n",
			want:  "first r then q;",
			laid:  "        if x > 3 action a1 {\n            perform q;\n            action r;\n            succession first r then q;\n        }\n",
		},
		{
			name:  "succession to a perform inside a braced branch and a loop body",
			model: "package P {\n    action def D { attribute x : ScalarValues::Integer; action q; if x > 3 { perform q; action r; first r then q; } while x > 3 action w { perform q; action r; first r then q; } }\n}\n",
			want:  "first r then q;",
			laid:  "        while x > 3 action w {\n            perform q;\n            action r;\n            succession first r then q;\n        }\n",
		},
		{
			name:  "while loop with a typed unnamed body",
			model: "package P {\n    action def A;\n    action def D { attribute x : ScalarValues::Integer; action q; while x > 1 action : A { perform q; } }\n}\n",
			want:  "while x > 1 action : A {",
		},
		{
			name:  "for loop with a short-named body",
			model: "package P {\n    action def A;\n    action def D { attribute x : ScalarValues::Integer; action q; for i in (1, 2) action <s> { action w; } }\n}\n",
			want:  "action <s> {",
		},
		{
			name:  "for loop with a typed unnamed body",
			model: "package P {\n    action def A;\n    action def D { attribute x : ScalarValues::Integer; action q; for i in (1, 2) action : A { perform q; } }\n}\n",
			want:  "action : A {",
		},
	} {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()
			for name, options := range map[string]convert.Options{
				"default":                {},
				"default with uuids":     {ID: export.IDUUID},
				"interchange":            {Interchange: true},
				"interchange with uuids": {Interchange: true, ID: export.IDUUID},
			} {
				document, err := convert.ConvertWith("m.sysml", []byte(row.model), convert.FormatSysML, convert.FormatAPIJSON, options)
				if err != nil {
					t.Fatalf("%s: to api-json: %v", name, err)
				}
				back, err := convert.Convert("m.json", document, convert.FormatAPIJSON, convert.FormatSysML)
				if err != nil {
					t.Errorf("%s: read back: %v", name, err)
					continue
				}
				if !strings.Contains(string(back), row.want) {
					t.Errorf("%s: the notation read back should state %q\n%s", name, row.want, back)
				}
				if options.Interchange && !strings.Contains(string(back), row.laid) {
					t.Errorf("%s: the notation written from the elements should be %q\n%s", name, row.laid, back)
				}
				if diagnostics := diagnosticMessages("m.sysml", back); row.validates && len(diagnostics) > 0 {
					t.Errorf("%s: the notation read back should analyse clean:\n%s\n%s", name, strings.Join(diagnostics, "\n"), back)
				}
				again, err := convert.ConvertWith("m.sysml", back, convert.FormatSysML, convert.FormatAPIJSON, options)
				if err != nil {
					t.Errorf("%s: the notation read back does not convert again: %v\n%s", name, err, back)
					continue
				}
				second, err := convert.Convert("m.json", again, convert.FormatAPIJSON, convert.FormatSysML)
				if err != nil || string(second) != string(back) {
					t.Errorf("%s: the notation read back is not a fixed point (%v)\n%s\n%s", name, err, back, second)
				}
			}
		})
	}
}
