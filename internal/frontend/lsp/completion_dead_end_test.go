package lsp

import (
	"strings"
	"testing"
)

// After a qualifier, the next is offered at a usage's target only for a name it leads to:
// `Base::DataValue::` names nothing a usage may subset, so `Base::` does not offer it.
func TestCompletionAtAUsagesTargetOffersNoDeadEndQualifier(t *testing.T) {
	t.Parallel()
	const tmpl = "package M {\n package Empty { package Inner { doc /* nothing */ } }\n package Full { package Inner { item x; } }\n part def P { item sib; item z %s; }\n}\n"
	for _, c := range []struct {
		target string
		want   map[string]bool
	}{
		{":> Base::|", map[string]bool{"Anything": true, "DataValue": false, "things": true}},
		{":> Base::Anything::|", map[string]bool{"self": true}},
		{":> M::|", map[string]bool{"Empty": false, "Full": true, "P": true}},
		{":> M::Full::|", map[string]bool{"Inner": true}},
		{":> M::Full::Inner::|", map[string]bool{"x": true}},
		{":> M::Empty::|", map[string]bool{"Inner": false}},
	} {
		t.Run(c.target, func(t *testing.T) {
			before, after, _ := strings.Cut(strings.Replace(tmpl, "%s", c.target, 1), "|")
			labels := completionAt(t, before+after, before)
			for name, want := range c.want {
				if _, offered := labels[name]; offered != want {
					t.Errorf("%s offered = %t, want %t", name, offered, want)
				}
			}
		})
	}
	for _, name := range []string{"Base::Anything::self", "M::Full::Inner::x", "M::P::sib", "Base::things"} {
		before, after, _ := strings.Cut(strings.Replace(tmpl, "%s", ":> "+name+"|", 1), "|")
		if errs := strictErrors(before + after); len(errs) != 0 {
			t.Errorf("%s: strict conformance reports %q", name, errs)
		}
	}
}
