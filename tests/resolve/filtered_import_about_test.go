package resolve_test

import (
	"strings"
	"testing"
)

// A filter reads the metadata a candidate owns (KerML 8.3.4.13.4 includeAsMember): one
// stated `about` it does not bring its name through a filtered import.
func TestFilteredImportDoesNotResolveThroughAboutMetadata(t *testing.T) {
	const model = `package F {
	package Meta { metadata def Safety; }
	package Model {
		part a { @Meta::Safety; }
		part d;
		part e;
		#Meta::Safety dependency Tagged from a to e;
	}
	metadata Meta::Safety about Model::d;
`
	cases := map[string]string{
		"bracket": `	package User { private import Model::*[@Meta::Safety];
		part xa :> a; part xd :> d; part xe :> e; dependency from xa to Tagged; }
}`,
		"package-filter": `	package Lib { private import Meta::*; public import Model::*; filter @Safety; }
	package User { private import Lib::*;
		part xa :> a; part xd :> d; part xe :> e; dependency from xa to Tagged; }
}`,
		"view-body": `	view User { private import Model::*[@Meta::Safety];
		part xa :> a; part xd :> d; part xe :> e; dependency from xa to Tagged; }
}`,
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			r, _, _ := resolvedDoc(t, model+body)
			var unresolved []string
			for _, d := range r.Diagnostics {
				if rest, ok := strings.CutPrefix(d.Message, "unresolved reference: "); ok {
					unresolved = append(unresolved, strings.Fields(rest)[0])
				}
			}
			if got := strings.Join(unresolved, " "); got != "d e" {
				t.Errorf("unresolved references = %q, want %q", got, "d e")
			}
		})
	}
}

// A metadata usage an element owns annotates it also when it names it with `about`
// (KerML 8.3.4.8.15 ownedElement), so its name comes through; the other element the
// same usage names does not own it and stays out.
func TestFilteredImportResolvesThroughOwnedAboutMetadata(t *testing.T) {
	const model = `package G {
	metadata def Safety;
	package Model {
		part selfAbout { @Safety about selfAbout; }
		part other;
		part both { @Safety about both, other; }
		#Safety part pre;
	}
`
	const uses = `part u1 :> selfAbout; part u2 :> other; part u3 :> both; part u4 :> pre;`
	cases := map[string]string{
		"bracket": `	package User { private import Model::*[@Safety]; ` + uses + ` }
}`,
		"package-filter": `	package Lib { public import Model::*; filter @Safety; }
	package User { private import Lib::*; ` + uses + ` }
}`,
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			r, _, _ := resolvedDoc(t, model+body)
			var unresolved []string
			for _, d := range r.Diagnostics {
				if rest, ok := strings.CutPrefix(d.Message, "unresolved reference: "); ok {
					unresolved = append(unresolved, strings.Fields(rest)[0])
				}
			}
			if got := strings.Join(unresolved, " "); got != "other" {
				t.Errorf("unresolved references = %q, want %q", got, "other")
			}
		})
	}
}
