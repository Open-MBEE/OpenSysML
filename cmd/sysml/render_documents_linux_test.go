package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Open-MBEE/OpenSysML/tests/testutil/processtest"
)

func TestRenderDocumentsEndedContextStatus(t *testing.T) {
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	expired, cancel := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
	defer cancel()
	for _, ctx := range []context.Context{canceled, expired} {
		status, err := runRenderDocumentsContext(ctx, nil)
		if status != exitUnevaluable || !errors.Is(err, ctx.Err()) {
			t.Errorf("document-set status = %d, error = %v; want %d and %v", status, err, exitUnevaluable, ctx.Err())
		}
	}
}

func TestCancelledDocumentSetKeepsPublishedFiles(t *testing.T) {
	needs(t, docpdfFeature)
	model, err := os.ReadFile(filepath.Join("..", "..", "internal", "doc", "docrender", "testdata", "telescope_report.sysml"))
	if err != nil {
		t.Fatal(err)
	}
	positioned := strings.NewReplacer(
		"private import Views::*;", "private import Views::*;\n private import DiagramLayout::*;",
		"expose imagingChain;", "expose imagingChain;\n metadata Layout about imagingChain { x = 10; y = 10; width = 100; height = 50; }",
	).Replace(string(model))
	fixture := filepath.Join(t.TempDir(), "report.sysml")
	if err := os.WriteFile(fixture, []byte(positioned), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ form, extension string }{
		{docFormHTML, ".html"},
		{docFormMarkdown, ".md"},
	} {
		t.Run(tc.form, func(t *testing.T) {
			previousDir, previousForm := renderDocsDir, docForm
			t.Cleanup(func() { renderDocsDir, docForm = previousDir, previousForm })
			renderDocsDir, docForm = t.TempDir(), tc.form

			name := "Observatory-MassReport" + tc.extension
			path := filepath.Join(renderDocsDir, name)
			const old = "published report\n"
			if err := os.WriteFile(path, []byte(old), 0o600); err != nil {
				t.Fatal(err)
			}
			dot := processtest.Script(t, processtest.Hanging)
			t.Setenv("OPENSYSML_DOT", dot)
			processtest.CheckCancellation(t, dot, func(ctx context.Context) error {
				_, err := runRenderDocumentsContext(ctx, []string{fixture})
				return err
			})
			got, err := os.ReadFile(filepath.Clean(path))
			if err != nil || string(got) != old {
				t.Fatalf("published report after cancellation = %q, %v; want %q", got, err, old)
			}
			entries, err := os.ReadDir(renderDocsDir)
			if err != nil {
				t.Fatal(err)
			}
			if len(entries) != 1 || entries[0].Name() != name {
				t.Fatalf("cancellation left extra output: %v", entries)
			}
		})
	}
}
