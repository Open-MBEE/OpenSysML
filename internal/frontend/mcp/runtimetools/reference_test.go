package runtimetools

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/workspace/reference"
)

func TestReferenceToolsNameTheReleaseAndTheSource(t *testing.T) {
	t.Setenv(reference.RemoteEnvVar, "")
	h := attach(t, newService(t))
	bundled := reference.BundledRelease()

	res := h.call("reference_releases", map[string]any{})
	var releases reference.Releases
	decode(t, res.StructuredContent, &releases)
	if res.IsError || releases.Bundled != bundled || releases.Remote || !strings.Contains(text(res), "release "+bundled.ID) ||
		!strings.Contains(text(res), "other releases: off; set "+reference.RemoteEnvVar+"=1") {
		t.Fatalf("reference_releases = %+v: %s", releases, text(res))
	}

	res = h.call("reference_lookup", map[string]any{"name": "ScalarValues::Real", "release": bundled.ID})
	var answer reference.Answer
	decode(t, res.StructuredContent, &answer)
	if res.IsError || answer.Release != bundled || len(answer.Declarations) != 1 {
		t.Fatalf("reference_lookup = %+v: %s", answer, text(res))
	}
	d := answer.Declarations[0]
	if !strings.Contains(d.Source.URL, "/blob/"+bundled.ID+"/sysml.library/") || !strings.Contains(text(res), d.Source.URL) {
		t.Errorf("declaration source %+v is not linked in %q", d.Source, text(res))
	}

	res = h.call("reference_lookup", map[string]any{"name": "PartUsage"})
	answer = reference.Answer{}
	decode(t, res.StructuredContent, &answer)
	if res.IsError || answer.Metaclass == nil || !strings.Contains(text(res), "PartUsage::partDefinition : PartDefinition [0..*] derived") {
		t.Errorf("reference_lookup PartUsage: %s", text(res))
	}

	res = h.call("reference_search", map[string]any{"query": "real", "limit": 1})
	var results reference.Results
	decode(t, res.StructuredContent, &results)
	if res.IsError || len(results.Hits) != 1 || results.Hits[0].QualifiedName != "ScalarValues::Real" || results.Total < 2 ||
		!strings.Contains(text(res), "1 of ") {
		t.Errorf("reference_search = %+v: %s", results, text(res))
	}
}

func TestReferenceToolsRefuseWhatTheyCannotAnswer(t *testing.T) {
	t.Setenv(reference.RemoteEnvVar, "")
	h := attach(t, newService(t))
	if open := openWorld(t, h); open["reference_lookup"] || open["reference_search"] {
		t.Errorf("open-world hints with fetching off = %v", open)
	}
	for _, tc := range []struct {
		tool string
		args map[string]any
		want string
	}{
		{"reference_lookup", map[string]any{"name": "No::Such"}, "names no metamodel element and no standard library declaration in release"},
		{"reference_lookup", map[string]any{"name": "PartUsage", "release": "1999-01"}, "release 1999-01 is not available: this build carries release " + reference.BundledRelease().ID + ", and fetching another is off"},
		{"reference_search", map[string]any{"query": "x", "release": "1999-01"}, "release 1999-01 is not available"},
		{"reference_search", map[string]any{"query": " "}, "query is empty"},
	} {
		res := h.call(tc.tool, tc.args)
		if !res.IsError || !strings.HasPrefix(text(res), "INVALID_ARGUMENT: ") || !strings.Contains(text(res), tc.want) {
			t.Errorf("%s %v = %q, want an INVALID_ARGUMENT naming %q", tc.tool, tc.args, text(res), tc.want)
		}
	}
}

func decode(t *testing.T, structured, into any) {
	t.Helper()
	raw, err := json.Marshal(structured)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, into); err != nil {
		t.Fatalf("%s: %v", raw, err)
	}
}

func TestReferenceToolsSayAReleaseCouldNotBeReached(t *testing.T) {
	// The proxy is a closed port, so the fetch fails without leaving the machine.
	t.Setenv(reference.RemoteEnvVar, "1")
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:1")
	t.Setenv("NO_PROXY", "")
	h := attach(t, newService(t))
	if open := openWorld(t, h); !reflect.DeepEqual(open, map[string]bool{"reference_releases": false, "reference_lookup": true, "reference_search": true}) {
		t.Errorf("open-world hints with fetching on = %v", open)
	}
	res := h.call("reference_lookup", map[string]any{"name": "PartUsage", "release": "2025-12"})
	if !res.IsError || !strings.HasPrefix(text(res), "UNAVAILABLE: fetch release 2025-12 from "+reference.PilotRepository) {
		t.Errorf("reference_lookup with no network = %q", text(res))
	}
	res = h.call("reference_lookup", map[string]any{"name": "PartUsage", "release": "main"})
	if !res.IsError || !strings.HasPrefix(text(res), `INVALID_ARGUMENT: release "main" is not a release tag`) {
		t.Errorf("reference_lookup of no tag = %q", text(res))
	}
	// A tag is taken whole: it names a URL and a cache directory.
	for tool, arg := range map[string]string{"reference_lookup": "name", "reference_search": "query"} {
		for _, release := range []string{"2025-12\n", " 2025-12", "2025-12\n2025-11"} {
			res = h.call(tool, map[string]any{arg: "PartUsage", "release": release})
			if !res.IsError || !strings.HasPrefix(text(res), "INVALID_ARGUMENT: release ") || !strings.Contains(text(res), "is not a release tag") {
				t.Errorf("%s of release %q = %q", tool, release, text(res))
			}
		}
	}
	if res = h.call("reference_lookup", map[string]any{"name": "PartUsage"}); res.IsError {
		t.Errorf("the bundled release needs no network: %q", text(res))
	}
}

// openWorld is the open-world hint each reference tool declares.
func openWorld(t *testing.T, h *harness) map[string]bool {
	t.Helper()
	res, err := h.client.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]bool{}
	for _, tool := range res.Tools {
		if strings.HasPrefix(tool.Name, "reference_") {
			out[tool.Name] = *tool.Annotations.OpenWorldHint
		}
	}
	return out
}
