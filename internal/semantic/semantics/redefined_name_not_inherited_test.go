package semantics

import (
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// resolveStdlibDoc resolves src over the standard library and returns the
// model, the document root and the member chain names left unresolved.
func resolveStdlibDoc(t *testing.T, name, src string) (*Model, *symbols.Scope, []string) {
	t.Helper()
	p := parser.New(source.New(name, []byte(src)))
	root := p.ParseFile()
	if len(p.Diagnostics) != 0 {
		t.Fatalf("parse diagnostics: %v", p.Diagnostics)
	}
	idx := stdlibIndex(t)
	idx.AddDocument(name, root)
	r := resolve.New(idx)
	m := NewModel(r)
	r.SetModel(m)
	r.ResolveDocument(name, root)
	var unresolved []string
	for _, d := range r.Diagnostics {
		if i := strings.Index(d.Message, "unresolved member: "); i >= 0 {
			unresolved = append(unresolved, d.Message[i+len("unresolved member: "):])
		}
	}
	return m, idx.DocumentRoot(name), unresolved
}

// A case role redefines the library's role parameter (SysML v2 §7.22), and a redefined feature
// is not a member under its name of the redefinition's owner or of what specializes it (KerML
// §7.3.4.5, §8.3.3.1.10): `u` offers `s` and no `subj`, and `b.x` and `a.x` are unresolved beside
// `attribute y :>> x`. A chain still reads the name where another general passes it on, as the
// pilot resolves it: `u.subj` through the library's `useCases`, which `u` subsets beside `U`.
//
//	pilot 0.63.1: 14:14 Couldn't resolve reference to Element 'x'.   (b.x)
//	              24:15 Couldn't resolve reference to Element 'x'.   (a.x)
func TestRedefinedRoleNameIsNotInherited(t *testing.T) {
	m, root, unresolved := resolveStdlibDoc(t, "roles.sysml", `package P {
		part def A { attribute x : ScalarValues::Integer; }
		part def B :> A { attribute y :>> x; }
		part b : B;
		use case def U { subject s : ScalarValues::Integer; objective { doc /* o */ } }
		use case u : U;
		use case def Named { subject s : ScalarValues::Integer; objective o { doc /* o */ } }
		use case named : Named;
		requirement def RD { subject x; }
		requirement r : RD;
		part a : A { attribute y :>> x; }
		part a2 : A { attribute :>> x = 1; }
		use case u3 { subject s3 : ScalarValues::Integer; }
		ref q1 = b.x;
		ref q2 = b.y;
		ref q3 = u.subj;
		ref q4 = u.s;
		ref q5 = u.obj;
		ref q6 = named.subj;
		ref q7 = named.obj;
		ref q8 = named.o;
		ref q9 = r.subj;
		ref q10 = r.x;
		ref q11 = a.x;
		ref q12 = a.y;
		ref q13 = a2.x;
		ref q14 = u3.subj;
		ref q15 = u3.s3;
	}`)
	want := []string{"x", "x"}
	if strings.Join(unresolved, ",") != strings.Join(want, ",") {
		t.Fatalf("unresolved members = %v, want %v", unresolved, want)
	}
	u := sym(t, sym(t, root, "P").Scope, "u")
	if s, ok := m.LookupMember(u, "subj"); ok {
		t.Fatalf("u.subj resolved to %s; the subject s redefines it", s.Name)
	}
	s, ok := m.LookupMember(u, "s")
	if !ok || s.Name != "s" {
		t.Fatalf("u.s = %v, %v; want the declared subject", s, ok)
	}
	if names := visibleNames(m, u); names["subj"] != 0 || names["s"] != 1 {
		t.Fatalf("u offers %v; want s once and no subj", names)
	}
}
