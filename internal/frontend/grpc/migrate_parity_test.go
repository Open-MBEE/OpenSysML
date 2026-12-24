//go:build !sysml_re && !sysml_nov1

package grpc

import (
	"bytes"
	"context"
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
