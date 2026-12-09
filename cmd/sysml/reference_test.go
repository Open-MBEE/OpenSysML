package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/workspace/reference"
)

// referenceRunOf runs the binary on arguments alone, with remote fetching as set:
// a reference question reads no model, and the cache is kept out of the user's.
func referenceRunOf(t *testing.T, binary, remote string, args ...string) runOutcome {
	t.Helper()
	cmd := exec.Command(binary, args...)
	cmd.Env = append(os.Environ(), reference.RemoteEnvVar+"="+remote, "XDG_CACHE_HOME="+t.TempDir())
	var stdout, stderr strings.Builder
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	status := 0
	if exit, ok := err.(*exec.ExitError); ok {
		status = exit.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	return runOutcome{stdout: stdout.String(), stderr: stderr.String(), status: status}
}

// TestReferenceReleasesNamesTheBundledRelease checks that -reference-releases names
// the release the build carries and whether another may be fetched, in both forms.
func TestReferenceReleasesNamesTheBundledRelease(t *testing.T) {
	needs(t, referenceFeature)
	binary := buildCLI(t)
	bundled := reference.BundledRelease()

	got := referenceRunOf(t, binary, "", "-reference-releases")
	wantReport(t, got, 0, "release "+bundled.ID+" (metamodel "+bundled.Metamodel, ", bundled) of "+bundled.Repository,
		"other releases: off; set OPENSYSML_REFERENCE_REMOTE=1")
	if got.stderr != "" {
		t.Errorf("stderr = %q, want none", got.stderr)
	}

	got = referenceRunOf(t, binary, "1", "-reference-releases")
	wantReport(t, got, 0, "other releases: fetched by tag")

	got = referenceRunOf(t, binary, "", "-reference-releases", "-reference-form", "json")
	var releases reference.Releases
	if err := json.Unmarshal([]byte(got.stdout), &releases); err != nil {
		t.Fatalf("-reference-form json wrote no JSON document: %v\n%s", err, got.output())
	}
	if releases.Bundled != bundled || releases.Remote {
		t.Errorf("releases = %+v, want the bundled release %+v with fetching off", releases, bundled)
	}
}

// TestReferenceAnswersBesideRunMeasurement checks that the flags that measure a run
// may accompany a reference question: the answer is written, and so is the measurement.
func TestReferenceAnswersBesideRunMeasurement(t *testing.T) {
	needs(t, referenceFeature)
	binary := buildCLI(t)
	got := referenceRunOf(t, binary, "", "-reference-lookup", "PartUsage", "-memstats")
	wantReport(t, got, 0, "PartUsage")
	if !strings.Contains(got.stderr, " wall, ") {
		t.Errorf("stderr = %q, want the run's cost", got.stderr)
	}
	heap := filepath.Join(t.TempDir(), "heap.out")
	got = referenceRunOf(t, binary, "", "-reference-releases", "-memprofile", heap)
	// A build without profiling refuses the flag itself, which is not this refusal.
	if strings.Contains(got.stderr, "asked alone") {
		t.Errorf("-memprofile beside a reference question was refused:\n%s", got.output())
	}
}

// TestReferenceLookupReadsTheBundledRelease checks that -reference-lookup answers a
// metaclass, a property, an enumeration and a library declaration with their sources.
func TestReferenceLookupReadsTheBundledRelease(t *testing.T) {
	needs(t, referenceFeature)
	binary := buildCLI(t)
	bundled := reference.BundledRelease()
	for _, tc := range []struct {
		name string
		want []string
	}{
		{"PartUsage", []string{"metaclass PartUsage specializes ", "partDefinition"}},
		{"SysML::PartUsage", []string{"metaclass PartUsage specializes "}},
		{"Feature::direction", []string{"property Feature::direction : FeatureDirectionKind"}},
		{"FeatureDirectionKind", []string{"enumeration FeatureDirectionKind: ", "inout"}},
		{"ScalarValues::Real", []string{"ScalarValues::Real at ", "normative"}},
	} {
		got := referenceRunOf(t, binary, "", "-reference-lookup", tc.name)
		wantReport(t, got, 0, append(tc.want, "release "+bundled.ID, bundled.Repository+"/blob/"+bundled.ID)...)
	}

	// The bundled release answers by its tag too, and a model is never read.
	got := referenceRunOf(t, binary, "", "-reference-lookup=PartUsage", "-reference-release", bundled.ID, "-reference-form=json")
	var answer reference.Answer
	if err := json.Unmarshal([]byte(got.stdout), &answer); err != nil {
		t.Fatalf("-reference-form json wrote no JSON document: %v\n%s", err, got.output())
	}
	if answer.Release != bundled || answer.Metaclass == nil || answer.Metaclass.Name != "PartUsage" || len(answer.Metaclass.Properties) == 0 {
		t.Errorf("answer = %+v, want metaclass PartUsage of the bundled release with its properties", answer)
	}
}

// TestReferenceSearchFindsNames checks that -reference-search finds metamodel and
// library names and that -reference-limit bounds the hits while the total stands.
func TestReferenceSearchFindsNames(t *testing.T) {
	needs(t, referenceFeature)
	binary := buildCLI(t)

	got := referenceRunOf(t, binary, "", "-reference-search", "PartUsage")
	wantReport(t, got, 0, "release "+reference.BundledRelease().ID, "PartUsage")

	var all, two reference.Results
	for limit, into := range map[string]*reference.Results{"0": &all, "2": &two} {
		got = referenceRunOf(t, binary, "", "-reference-search", "Usage", "-reference-limit", limit, "-reference-form", "json")
		if err := json.Unmarshal([]byte(got.stdout), into); err != nil {
			t.Fatalf("-reference-limit %s wrote no JSON document: %v\n%s", limit, err, got.output())
		}
	}
	if len(two.Hits) != 2 || two.Total != all.Total || all.Total <= 2 || len(all.Hits) > reference.DefaultSearchLimit {
		t.Errorf("limit 2 wrote %d of %d hits and the default %d of %d", len(two.Hits), two.Total, len(all.Hits), all.Total)
	}
}

// TestReferenceRefusesWhatItCannotAnswer checks that an unknown name, a release
// that would need the network and a malformed question are usage errors.
func TestReferenceRefusesWhatItCannotAnswer(t *testing.T) {
	needs(t, referenceFeature)
	binary := buildCLI(t)
	model := filepath.Join(t.TempDir(), "model.sysml")
	if err := os.WriteFile(model, []byte("package P;"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		remote string
		args   []string
		want   string
	}{
		{"", []string{"-reference-lookup", "NoSuchMetaclass"}, "NoSuchMetaclass"},
		{"", []string{"-reference-lookup", ""}, "sysml: "},
		{"", []string{"-reference-search", ""}, "sysml: "},
		{"", []string{"-reference-lookup", "PartUsage", "-reference-release", "2025-02"}, reference.RemoteEnvVar},
		{"1", []string{"-reference-lookup", "PartUsage", "-reference-release", "not a tag"}, "not a tag"},
		{"", []string{"-reference-search", "Part", "-reference-limit", "-1"}, "negative"},
		{"", []string{"-reference-lookup", "PartUsage", "-reference-limit", "3"}, "-reference-limit bounds"},
		{"", []string{"-reference-lookup", "PartUsage", "-reference-search", "Part"}, "mutually exclusive"},
		{"", []string{"-reference-releases", "-reference-release", "2025-02"}, "not of -reference-releases"},
		{"", []string{"-reference-release", "2025-02"}, "give -reference-releases"},
		{"", []string{"-reference-lookup", "PartUsage", "-reference-form", "tsv"}, `unknown -reference-form "tsv"`},
		{"", []string{"-reference-lookup", "PartUsage", model}, "reads no model"},
		{"", []string{"-reference-releases", "-metamodel-table", "-o", filepath.Join(t.TempDir(), "table.md")}, "asked alone: -metamodel-table"},
		{"", []string{"-reference-lookup", "PartUsage", "-version"}, "asked alone: -version"},
		{"", []string{"-reference-lookup", "PartUsage", "-explain", "E0001"}, "asked alone: -explain"},
		{"", []string{"-reference-form", "json", "-engines"}, "asked alone: -engines"},
		{"", []string{"-reference-lookup", "PartUsage", "-man"}, "asked alone: -man"},
		{"", []string{"-reference-lookup", "PartUsage", "-help"}, "asked alone: -help"},
		{"", []string{"-reference-lookup", "PartUsage", "-check-trace", filepath.Join(t.TempDir(), "trace.jsonl")}, "asked alone: -check-trace"},
		{"", []string{"-reference-releases", "-debug", "-quiet"}, "asked alone: -debug"},
	} {
		got := referenceRunOf(t, binary, tc.remote, tc.args...)
		if got.status != 2 || got.stdout != "" || !strings.Contains(got.stderr, tc.want) || !strings.HasPrefix(got.stderr, "sysml: ") {
			t.Errorf("%v: status %d, stdout %q, stderr %q; want status 2 and a sysml: error naming %q", tc.args, got.status, got.stdout, got.stderr, tc.want)
		}
	}
}

// TestReferenceAnswerThatCannotBeWrittenFails checks that an answer stdout refused
// ends the run as a failure in both forms, rather than as an answered question.
func TestReferenceAnswerThatCannotBeWrittenFails(t *testing.T) {
	needs(t, referenceFeature)
	if _, err := os.Stat("/dev/full"); err != nil {
		t.Skip("no /dev/full to fail the answer's write on")
	}
	binary := buildCLI(t)
	for _, args := range [][]string{
		{"-reference-releases"},
		{"-reference-lookup", "PartUsage", "-reference-form", "json"},
	} {
		full, err := os.OpenFile("/dev/full", os.O_WRONLY, 0)
		if err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(binary, args...)
		cmd.Env = append(os.Environ(), reference.RemoteEnvVar+"=", "XDG_CACHE_HOME="+t.TempDir())
		var stderr strings.Builder
		cmd.Stdout, cmd.Stderr = full, &stderr
		err = cmd.Run()
		full.Close()
		exit, ok := err.(*exec.ExitError)
		if !ok || exit.ExitCode() != 2 || !strings.Contains(stderr.String(), "sysml: write reference answer") {
			t.Errorf("%v: err %v, stderr %q; want exit 2 and a write error", args, err, stderr.String())
		}
	}
}
