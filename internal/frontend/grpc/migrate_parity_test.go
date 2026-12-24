//go:build !sysml_re && !sysml_nov1

package grpc

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
)

// The RPC returns what convert.Migrate, which the command line writes from, gives for
// the same document: the same notation and the same report entries, in order, and text.
func TestMigrateReturnsWhatTheCommandLineWrites(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	for _, fixture := range []string{"vehicle", "loops", "org_profile"} {
		t.Run(fixture, func(t *testing.T) {
			path := filepath.Join("..", "..", "..", "tests", "migrate", "testdata", "xmi", fixture+".xmi")
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			for _, strict := range []bool{false, true} {
				want, err := convert.Migrate(context.Background(), path, data, convert.FormatSysML, convert.MigrateOptions{Strict: strict})
				if err != nil {
					t.Fatalf("strict %v: convert.Migrate: %v", strict, err)
				}
				resp, err := srv.Migrate(context.Background(), &pb.MigrateRequest{
					Source: &pb.MigrateRequest_FilePath{FilePath: path}, ToFormat: "sysml", Report: true, Strict: strict,
				})
				if err != nil || resp.Error != "" {
					t.Fatalf("strict %v: Migrate: %v %s", strict, err, resp.GetError())
				}
				if resp.Content != string(want.Output) {
					t.Errorf("strict %v: the RPC's notation differs from the migration's", strict)
				}
				var text bytes.Buffer
				if err := want.Report.WriteText(&text); err != nil {
					t.Fatal(err)
				}
				if resp.Report.Text != text.String() {
					t.Errorf("strict %v: the RPC's report text differs from the migration's", strict)
				}
				if len(resp.Report.Entries) != len(want.Report.Entries) {
					t.Fatalf("strict %v: the RPC reports %d entries, the migration %d", strict, len(resp.Report.Entries), len(want.Report.Entries))
				}
				for i, entry := range want.Report.Entries {
					got := resp.Report.Entries[i]
					if got.Id != entry.ID || got.Kind != entry.Kind || got.Name != entry.Name ||
						got.Target != entry.Target || got.Verdict != entry.Verdict.String() || got.Note != entry.Note {
						t.Errorf("strict %v: entry %d is %v over the RPC, %+v from the migration", strict, i, got, entry)
					}
				}
			}
		})
	}
}

// The RPC returns the result index byte for byte as -migration-results writes it, the
// image files -migrate writes beside the model, and the same model for a document
// sent inline as for one named by path.
func TestMigrateReturnsTheSidecarsTheCommandLineWrites(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	xmiDir := filepath.Join("..", "..", "..", "tests", "migrate", "testdata", "xmi")
	read := func(name string) []byte {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(xmiDir, name))
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	var archive bytes.Buffer
	zw := zip.NewWriter(&archive)
	for _, entry := range []struct {
		name    string
		content []byte
	}{
		{"com.nomagic.magicdraw.uml_model.model", read("documents.xmi")},
		{"attachments/fleet.png", []byte("\x89PNG\r\n\x1a\n fleet bytes")},
		{"attachments/depot.png", []byte("\x89PNG\r\n\x1a\n depot bytes")},
	} {
		w, err := zw.Create(entry.name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(entry.content); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name, from     string
		data           []byte
		results, files int
	}{
		{"montecarlo.xmi", "xmi", read("montecarlo.xmi"), 1, 0},
		{"documents.mdzip", "mdzip", archive.Bytes(), 0, 2},
	} {
		t.Run(c.name, func(t *testing.T) {
			want, err := convert.Migrate(context.Background(), c.name, c.data, convert.FormatSysML, convert.MigrateOptions{})
			if err != nil {
				t.Fatal(err)
			}
			if len(want.Results.Configurations) < c.results || len(want.Files) != c.files {
				t.Fatalf("the migration holds %d run configuration(s) and %d file(s), so nothing is compared", len(want.Results.Configurations), len(want.Files))
			}
			path := filepath.Join(t.TempDir(), c.name)
			if err := os.WriteFile(path, c.data, 0o600); err != nil {
				t.Fatal(err)
			}
			for _, req := range []*pb.MigrateRequest{
				{Source: &pb.MigrateRequest_Content{Content: c.data}, FromFormat: c.from},
				{Source: &pb.MigrateRequest_FilePath{FilePath: path}},
			} {
				req.ToFormat, req.Results = "sysml", true
				resp, err := srv.Migrate(context.Background(), req)
				if err != nil || resp.Error != "" {
					t.Fatalf("Migrate: %v %s", err, resp.GetError())
				}
				inline := req.GetFilePath() == ""
				// The index names the document as the caller did.
				named := *want.Results
				if named.Source = path; inline {
					named.Source = "<content>"
				}
				wantResults, err := json.MarshalIndent(&named, "", "  ")
				if err != nil {
					t.Fatal(err)
				}
				if resp.Content != string(want.Output) {
					t.Errorf("inline %v: the RPC's notation differs from the migration's", inline)
				}
				if resp.Results != string(wantResults)+"\n" {
					t.Errorf("inline %v: the RPC's results differ from the file the command line writes", inline)
				}
				if len(resp.Files) != len(want.Files) {
					t.Fatalf("inline %v: the RPC returns %d file(s), the migration %d", inline, len(resp.Files), len(want.Files))
				}
				for i, file := range resp.Files {
					if content, ok := want.Files[file.Path]; !ok || !bytes.Equal(file.Content, content) {
						t.Errorf("inline %v: file %s differs from the one the migration writes", inline, file.Path)
					}
					if i > 0 && resp.Files[i-1].Path >= file.Path {
						t.Errorf("inline %v: files are not in path order: %s before %s", inline, resp.Files[i-1].Path, file.Path)
					}
				}
			}
		})
	}
}
