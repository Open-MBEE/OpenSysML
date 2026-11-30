package lsp

import "testing"

// Completion after `v.` offers the members of the type name lookup reads v's type as: a
// namespace's own member before one its import brings, wherever it is declared, and also
// when its declaration is what follows the unfinished `v.` being completed.
func TestCompletionOnDotReadsTheTypeNameLookupReads(t *testing.T) {
	const own = `part def T { attribute fromMem = 1; }`
	for _, tc := range []struct{ name, body string }{
		{"declared after its use", `private import Q::*; part v : T; ` + own + ` attribute zz = v.`},
		{"declared before its use", `private import Q::*; ` + own + ` part v : T; attribute zz = v.`},
		{"declared after the name being completed", `private import Q::*; part v : T; attribute zz = v. ` + own},
		{"declared on the line after the name being completed", "private import Q::*; part v : T; attribute zz = v.\n\t" + own},
		{"a usage after the name being completed", `private import Q::*; ` + own + ` part v : T; attribute zz = v. part w : T;`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			items := completionAt(t, `package Q { part def T { attribute fromQ = 1; } }
package P {
	part def T { attribute fromP = 1; }
	package Mem { `+tc.body+`
	}
}
`, "zz = v.")
			if _, ok := items["fromMem"]; !ok {
				t.Errorf("completion after 'v.' misses 'fromMem'; got %v", labelsOf(items))
			}
			for _, other := range []string{"fromQ", "fromP"} {
				if _, ok := items[other]; ok {
					t.Errorf("completion after 'v.' offers %q, a member of another T", other)
				}
			}
		})
	}
}
