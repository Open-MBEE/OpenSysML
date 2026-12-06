package runtimetools

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"connectrpc.com/connect"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Open-MBEE/OpenSysML/internal/frontend/mcp/toolkit"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/reference"
)

// ReferenceReleasesInput takes no arguments.
type ReferenceReleasesInput struct{}

// ReferenceReleases names the releases the reference tools answer about.
type ReferenceReleases struct {
	Bundled reference.Release `json:"bundled" jsonschema:"the release this build carries: the one models are analyzed against and the one a lookup uses when it names none"`
	Remote  bool              `json:"remote" jsonschema:"whether a lookup may name another release, which is then fetched from the repository by its tag and cached; off unless the operator set OPENSYSML_REFERENCE_REMOTE"`
}

// ReferenceLookupInput names what to look up and in which release.
type ReferenceLookupInput struct {
	Name    string `json:"name" jsonschema:"a metaclass or enumeration of the metamodel (PartUsage, SysML::PartUsage), a metamodel property as Class::property (PartUsage::partDefinition, inherited ones included), or the qualified name of a standard library declaration (ScalarValues::Real, SI::kg)"`
	Release string `json:"release,omitempty" jsonschema:"the release to look in, by its tag (2025-12); empty is the bundled release, and another is fetched only where reference_releases reports remote"`
}

// ReferenceSearchInput names what to search for and in which release.
type ReferenceSearchInput struct {
	Query   string `json:"query" jsonschema:"text a name must contain, ignoring case; a library declaration also matches by its short name, and by its qualified name when the query holds :: (ScalarValues::Real)"`
	Release string `json:"release,omitempty" jsonschema:"the release to search, by its tag (2025-12); empty is the bundled release, and another is fetched only where reference_releases reports remote"`
	Limit   int    `json:"limit,omitempty" jsonschema:"the most hits to return; 0 is 50, and no more than 500 are returned"`
}

// referenceAnnotations annotates a lookup tool: read-only, and open-world
// where a call may fetch a release from the repository.
func (g *group) referenceAnnotations(title string) *mcp.ToolAnnotations {
	a := toolkit.ReadOnly(title)
	if g.refs.Remote() {
		open := true
		a.OpenWorldHint = &open
	}
	return a
}

func (g *group) registerReference(s *mcp.Server) {
	mcp.AddTool(s, &mcp.Tool{
		Name: "reference_releases",
		Description: "Name the SysML v2 / KerML release the reference tools answer about: its tag in the OMG submission team's " +
			"repository, the commit, and the metamodel version. It is the release this build was generated from and analyzes models against. " +
			"Also says whether a lookup may name another release, fetched from that repository by its tag.",
		Annotations: toolkit.ReadOnly("Reference releases"),
	}, func(_ context.Context, _ *mcp.CallToolRequest, _ ReferenceReleasesInput) (*mcp.CallToolResult, ReferenceReleases, error) {
		out := ReferenceReleases{Bundled: g.refs.Bundled(), Remote: g.refs.Remote()}
		other := "other releases: off; set " + reference.RemoteEnvVar + "=1 where the server starts to fetch one by its tag\n"
		if out.Remote {
			other = "other releases: fetched by tag (2025-12, 2025-09.1, ...) from the repository on first use, then cached\n"
		}
		return referenceText(releaseText(out.Bundled) + other), out, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name: "reference_lookup",
		Description: "Look a name up in a SysML v2 / KerML release, with no model: a metaclass with its own and inherited properties, " +
			"an enumeration with its literals, one metamodel property (type, multiplicity, derivation, what it subsets and redefines), " +
			"and the standard library declarations of that qualified name with file, line and declaration text. Every answer names " +
			"the release and links its source in that release. A library name is the one it is declared under, not one an import " +
			"makes visible; reference_search finds where a name is declared.",
		Annotations: g.referenceAnnotations("Reference lookup"),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in ReferenceLookupInput) (*mcp.CallToolResult, reference.Answer, error) {
		set, err := g.refs.Set(ctx, strings.TrimSpace(in.Release))
		if err != nil {
			return nil, reference.Answer{}, releaseError(err)
		}
		a, err := set.Lookup(in.Name)
		if err != nil {
			return nil, reference.Answer{}, argumentError("%v", err)
		}
		return referenceText(answerText(a)), a, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name: "reference_search",
		Description: "Search a SysML v2 / KerML release by name, with no model: the metamodel's classes and enumerations and every named " +
			"declaration of the standard library, the bundled OpenSysML extension libraries included. Exact names come first, then " +
			"names that start with the query. Each hit names its source in the release; reference_lookup describes one.",
		Annotations: g.referenceAnnotations("Reference search"),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in ReferenceSearchInput) (*mcp.CallToolResult, reference.Results, error) {
		set, err := g.refs.Set(ctx, strings.TrimSpace(in.Release))
		if err != nil {
			return nil, reference.Results{}, releaseError(err)
		}
		res, err := set.Search(in.Query, in.Limit)
		if err != nil {
			return nil, reference.Results{}, argumentError("%v", err)
		}
		return referenceText(resultsText(res)), res, nil
	})
}

func referenceText(text string) *mcp.CallToolResult {
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: strings.TrimRight(text, "\n")}}}
}

// releaseError is UNAVAILABLE for a release that could not be reached and
// INVALID_ARGUMENT for one that cannot be named.
func releaseError(err error) error {
	var fetch *reference.FetchError
	if errors.As(err, &fetch) {
		return toolError(connect.NewError(connect.CodeUnavailable, err))
	}
	return argumentError("%v", err)
}

func releaseText(r reference.Release) string {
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

func answerText(a reference.Answer) string {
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

func propertyText(p reference.Property) string {
	text := fmt.Sprintf("%s::%s : %s [%s]", p.DefiningClass, p.Name, p.Type, p.Multiplicity)
	if p.Derived {
		text += " derived"
	}
	return text
}

func resultsText(res reference.Results) string {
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
