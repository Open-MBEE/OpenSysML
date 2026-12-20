package grpc

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
	"github.com/Open-MBEE/OpenSysML/internal/ir/docplan/markup"
)

const markupBodyModel = `package Demo {
	private import DocumentQueries::*;
	part def Telescope { part mount; }
	part telescope : Telescope;
	part def MassReport :> Document {
		:>> title = "Telescope Mass Report";
		rep language "markdown" /* The mount is at [](sysml:telescope.%s). */
	}
}`

// TestParseFile_PlansMarkupBodies pins that loading a model plans its
// documents' prose bodies from the documents' text, as the CLI does: a sound
// body loads clean, and a body naming an element the model lacks is reported
// as that, not as a planner without its inputs.
func TestParseFile_PlansMarkupBodies(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	load := func(member string) []*pb.Diagnostic {
		t.Helper()
		parsed, err := srv.ParseFile(context.Background(), &pb.ParseFileRequest{
			Source: &pb.ParseFileRequest_Content{Content: strings.Replace(markupBodyModel, "%s", member, 1)},
		})
		if err != nil {
			t.Fatalf("ParseFile: %v", err)
		}
		return parsed.Diagnostics
	}
	if diagnostics := load("mount"); len(diagnostics) != 0 {
		t.Errorf("a sound body loaded with %v, want no diagnostics", diagnostics)
	}
	diagnostics := load("mirror")
	if len(diagnostics) != 1 || !strings.Contains(diagnostics[0].Message, "mirror") {
		t.Errorf("a body naming a missing element loaded with %v, want the one diagnostic naming it", diagnostics)
	}
}

// TestAnAnalysisMissingItsConverterIsNotRecorded pins that a load whose
// AsciiDoc body went unchecked for want of the converter writes no record, so
// the body is checked once the converter is there rather than answered stale.
func TestAnAnalysisMissingItsConverterIsNotRecorded(t *testing.T) {
	t.Setenv(markup.AsciiDocEnv, filepath.Join(t.TempDir(), "no-such-converter"))
	model := strings.Replace(strings.Replace(markupBodyModel, "markdown", "asciidoc", 1), "%s", "mount", 1)
	request := &pb.ParseSourcesRequest{Documents: inlineDocuments("report.sysml", model)}
	cache, dir := recordCacheIn(t)
	for range 2 {
		parsed, err := recordingService(t, cache).ParseSources(context.Background(), request)
		if err != nil {
			t.Fatalf("ParseSources: %v", err)
		}
		if len(parsed.Diagnostics) != 1 || parsed.Diagnostics[0].Code != "document-plan-markup-tool-missing" {
			t.Fatalf("loaded with %v, want the one warning of the missing converter", parsed.Diagnostics)
		}
		if files := recordFiles(t, dir); len(files) != 0 {
			t.Fatalf("%d records written, want none", len(files))
		}
	}
}

// TestACancelledLoadStopsItsConverter pins that a load cancelled while an
// AsciiDoc body's converter runs stops the converter and fails as cancelled,
// answering no diagnostic of it and writing no record.
func TestACancelledLoadStopsItsConverter(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the converter double is a shell script")
	}
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("no sh to run the converter double")
	}
	scratch := t.TempDir()
	started, converter := filepath.Join(scratch, "started"), filepath.Join(scratch, "asciidoctor-json")
	script := "#!/bin/sh\n: >'" + started + "'\nexec sleep 20\n"
	if err := os.WriteFile(converter, []byte(script), 0o700); err != nil { // #nosec G306 -- an executable test double
		t.Fatal(err)
	}
	t.Setenv(markup.AsciiDocEnv, converter)
	model := strings.Replace(strings.Replace(markupBodyModel, "markdown", "asciidoc", 1), "%s", "mount", 1)
	cache, dir := recordCacheIn(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		for ctx.Err() == nil {
			if _, err := os.Stat(started); err == nil {
				cancel()
			}
			time.Sleep(5 * time.Millisecond)
		}
	}()
	begun := time.Now()
	parsed, err := recordingService(t, cache).ParseSources(ctx, &pb.ParseSourcesRequest{Documents: inlineDocuments("report.sysml", model)})
	if took := time.Since(begun); took > 10*time.Second {
		t.Errorf("the load returned after %s, want its converter stopped with it", took)
	}
	if _, statErr := os.Stat(started); statErr != nil {
		t.Fatalf("the converter never ran: %v", statErr)
	}
	if !errors.Is(err, context.Canceled) {
		t.Errorf("ParseSources = %v, %v, want the load cancelled", parsed, err)
	}
	if files := recordFiles(t, dir); len(files) != 0 {
		t.Errorf("%d records written, want none", len(files))
	}
}

// TestConcurrentLoadsShareTheConverterLimit pins that loads of distinct models
// run no more AsciiDoc converters at once than the process allows.
func TestConcurrentLoadsShareTheConverterLimit(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the converter double is a shell script")
	}
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("no sh to run the converter double")
	}
	scratch := t.TempDir()
	running, seen, converter := filepath.Join(scratch, "running"), filepath.Join(scratch, "seen"), filepath.Join(scratch, "asciidoctor-json")
	if err := os.Mkdir(running, 0o700); err != nil {
		t.Fatal(err)
	}
	// Each converter marks itself running, records how many are, and holds its turn.
	script := "#!/bin/sh\ncat >/dev/null\n: >'" + running + "'/$$\nls '" + running + "' | wc -l >>'" + seen + "'\nsleep 0.3\nrm '" + running + "'/$$\nprintf '{}'\n"
	if err := os.WriteFile(converter, []byte(script), 0o700); err != nil { // #nosec G306 -- an executable test double
		t.Fatal(err)
	}
	t.Setenv(markup.AsciiDocEnv, converter)
	limit := runtime.GOMAXPROCS(0)
	srv := mustNewService(t, 4*limit)
	var loads sync.WaitGroup
	for i := range 3 * limit {
		model := strings.Replace(strings.Replace(markupBodyModel, "markdown", "asciidoc", 1), "%s", "mount", 1) + "\n// " + strconv.Itoa(i)
		name := "report" + strconv.Itoa(i) + ".sysml"
		loads.Go(func() {
			if _, err := srv.ParseSources(context.Background(), &pb.ParseSourcesRequest{Documents: inlineDocuments(name, model)}); err != nil {
				t.Errorf("ParseSources: %v", err)
			}
		})
	}
	loads.Wait()
	counts, err := os.ReadFile(seen) // #nosec G304 -- a file of this test's own
	if err != nil {
		t.Fatalf("no converter ran: %v", err)
	}
	for _, line := range strings.Fields(string(counts)) {
		if n, err := strconv.Atoi(line); err != nil || n > limit {
			t.Fatalf("%s converters ran at once, want at most %d", line, limit)
		}
	}
}

// TestAConverterInstalledAfterALoadChecksTheBody pins that a service started once the
// converter is there checks the unchanged body rather than answering the earlier warning.
func TestAConverterInstalledAfterALoadChecksTheBody(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the converter double is a shell script")
	}
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("no sh to run the converter double")
	}
	scratch := t.TempDir()
	ran, converter := filepath.Join(scratch, "ran"), filepath.Join(scratch, "asciidoctor-json")
	t.Setenv(markup.AsciiDocEnv, converter)
	model := strings.Replace(strings.Replace(markupBodyModel, "markdown", "asciidoc", 1), "%s", "mount", 1)
	request := &pb.ParseSourcesRequest{Documents: inlineDocuments("report.sysml", model)}
	cache, _ := recordCacheIn(t)
	parsed, err := recordingService(t, cache).ParseSources(context.Background(), request)
	if err != nil || len(parsed.Diagnostics) != 1 || parsed.Diagnostics[0].Code != "document-plan-markup-tool-missing" {
		t.Fatalf("loaded with %v, %v, want the one warning of the missing converter", parsed.GetDiagnostics(), err)
	}
	script := "#!/bin/sh\n: >'" + ran + "'\ncat >/dev/null\necho '{\"blocks\":[]}'\n"
	if err := os.WriteFile(converter, []byte(script), 0o700); err != nil { // #nosec G306 -- an executable test double
		t.Fatal(err)
	}
	parsed, err = recordingService(t, cache).ParseSources(context.Background(), request)
	if err != nil {
		t.Fatalf("ParseSources: %v", err)
	}
	for _, d := range parsed.Diagnostics {
		if d.Code == "document-plan-markup-tool-missing" {
			t.Errorf("the restarted service answers the earlier warning: %v", d)
		}
	}
	if _, err := os.Stat(ran); err != nil {
		t.Errorf("the converter was not run on the unchanged body: %v", err)
	}
}
