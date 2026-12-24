package migrate_test

import (
	"archive/zip"
	"bytes"
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
	"github.com/Open-MBEE/OpenSysML/internal/translate/migrate"
)

// archiveOf zips one model document under the entry name given.
func archiveOf(t *testing.T, entry string, data []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create(entry)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// A model is migrated the same whichever container it arrives in: the document
// itself under each extension, or an archive holding it under each entry name read.
func TestMigrationReadsTheSameModelFromEveryContainer(t *testing.T) {
	t.Parallel()
	for _, name := range raceFixtures {
		t.Run(strings.TrimSuffix(name, ".xmi"), func(t *testing.T) {
			t.Parallel()
			data, err := os.ReadFile(filepath.Join("testdata", "xmi", name))
			if err != nil {
				t.Fatal(err)
			}
			stem := strings.TrimSuffix(name, ".xmi")
			want, err := convert.Migrate(context.Background(), name, data, convert.FormatSysML, migrate.Options{})
			if err != nil {
				t.Fatal(err)
			}
			containers := []struct {
				name string
				data []byte
			}{
				{stem + ".uml", data},
				{stem + ".xml", data},
				{stem + ".mdzip", archiveOf(t, "com.nomagic.magicdraw.uml_model.model", data)},
				{stem + ".mdzip", archiveOf(t, stem+".xmi", data)},
				{stem + ".zip", archiveOf(t, "model/"+stem+".uml", data)},
			}
			for i, c := range containers {
				got, err := convert.Migrate(context.Background(), c.name, c.data, convert.FormatSysML, migrate.Options{})
				if err != nil {
					t.Errorf("container %d (%s): %v", i, c.name, err)
					continue
				}
				if !bytes.Equal(got.Output, want.Output) {
					t.Errorf("container %d (%s): the notation differs from the document's", i, c.name)
				}
				if !reflect.DeepEqual(got.Report.Entries, want.Report.Entries) {
					t.Errorf("container %d (%s): the report entries differ from the document's", i, c.name)
				}
			}
		})
	}
}
