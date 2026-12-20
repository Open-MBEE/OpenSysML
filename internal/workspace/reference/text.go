package reference

import (
	"fmt"
	"strings"
)

// Releases names the releases a catalog answers about.
type Releases struct {
	Bundled Release `json:"bundled" jsonschema:"the release this build carries: the one models are analyzed against and the one a lookup uses when it names none"`
	Remote  bool    `json:"remote" jsonschema:"whether a lookup may name another release, which is then fetched from the repository by its tag and cached; off unless the operator set OPENSYSML_REFERENCE_REMOTE"`
}

// Releases names the bundled release and whether another can be fetched.
func (c *Catalog) Releases() Releases {
	return Releases{Bundled: c.Bundled(), Remote: c.Remote()}
}

// Text is the releases as lines: the bundled one, then whether another is fetched.
func (r Releases) Text() string {
	other := "other releases: off; set " + RemoteEnvVar + "=1 in the environment to fetch one by its tag\n"
	if r.Remote {
		other = "other releases: fetched by tag (2025-12, 2025-09.1, ...) from the repository on first use, then cached\n"
	}
	return releaseText(r.Bundled) + other
}

func releaseText(r Release) string {
	var b strings.Builder
	fmt.Fprintf(&b, "release %s (metamodel %s", r.ID, r.Metamodel)
	if r.Commit != "" {
		fmt.Fprintf(&b, ", commit %s", r.Commit)
	}
	if r.Bundled {
		b.WriteString(", bundled")
	}
	fmt.Fprintf(&b, ") of %s\n", r.Repository)
	return b.String()
}

// Text is the answer as lines: its release, then each thing the name names with its source.
func (a Answer) Text() string {
	var b strings.Builder
	b.WriteString(releaseText(a.Release))
	if m := a.Metaclass; m != nil {
		kind := "metaclass"
		if m.Abstract {
			kind = "abstract metaclass"
		}
		fmt.Fprintf(&b, "%s %s", kind, m.Name)
		if len(m.Parents) > 0 {
			fmt.Fprintf(&b, " specializes %s", strings.Join(m.Parents, ", "))
		}
		fmt.Fprintf(&b, " — %s\n", m.Source.URL)
		for _, p := range m.Properties {
			fmt.Fprintf(&b, "  %s\n", propertyText(p))
		}
	}
	if e := a.Enumeration; e != nil {
		fmt.Fprintf(&b, "enumeration %s: %s — %s\n", e.Name, strings.Join(e.Literals, ", "), e.Source.URL)
	}
	if p := a.Property; p != nil {
		fmt.Fprintf(&b, "property %s — %s\n", propertyText(*p), p.Source.URL)
		if len(p.Subsets) > 0 {
			fmt.Fprintf(&b, "  subsets %s\n", strings.Join(p.Subsets, ", "))
		}
		if len(p.Redefines) > 0 {
			fmt.Fprintf(&b, "  redefines %s\n", strings.Join(p.Redefines, ", "))
		}
		if p.Opposite != "" {
			fmt.Fprintf(&b, "  opposite %s\n", p.Opposite)
		}
	}
	for _, d := range a.Declarations {
		origin := "normative"
		if !d.Normative {
			origin = "OpenSysML extension"
		}
		fmt.Fprintf(&b, "%s %s at %s:%d:%d (%s, %s) — %s\n  %s\n", d.Kind, d.QualifiedName, d.File, d.Line, d.Column, d.Library, origin, d.Source.URL, d.Text)
	}
	b.WriteString(unreadText(a.Unread))
	return b.String()
}

func propertyText(p Property) string {
	text := fmt.Sprintf("%s::%s : %s [%s]", p.DefiningClass, p.Name, p.Type, p.Multiplicity)
	if p.Derived {
		text += " derived"
	}
	return text
}

// Text is the results as lines: their release, then one line per hit with its source.
func (res Results) Text() string {
	var b strings.Builder
	b.WriteString(releaseText(res.Release))
	for _, h := range res.Hits {
		kind := h.Kind
		if h.DeclarationKind != "" {
			kind = h.DeclarationKind
		}
		fmt.Fprintf(&b, "%s %s — %s\n", kind, h.QualifiedName, h.Source.URL)
	}
	if res.Total > len(res.Hits) {
		fmt.Fprintf(&b, "%d of %d matches shown\n", len(res.Hits), res.Total)
	}
	if res.Total == 0 {
		b.WriteString("no matches\n")
	}
	b.WriteString(unreadText(res.Unread))
	return b.String()
}

func unreadText(unread []string) string {
	var b strings.Builder
	for _, u := range unread {
		fmt.Fprintf(&b, "not read: %s\n", u)
	}
	return b.String()
}
