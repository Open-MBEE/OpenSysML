package editorconfig

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/format"
)

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// The nearest file wins property by property, a later section over an earlier
// one, and nothing above the root file is read.
func TestForCascades(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, FileName), "[*]\nindent_size = 8\nend_of_line = crlf\n")
	write(t, filepath.Join(dir, "proj", FileName),
		"root = true\n; a comment\n[*]\nIndent_Style = Space\nindent_size = 3\n[*.sysml]\nindent_size = 2\n[*.kerml]\nindent_style = tab\ntab_width = 8\n")
	write(t, filepath.Join(dir, "proj", "lib", FileName), "[*.sysml]\ninsert_final_newline = false\nsysml_keep_line_breaks = true\n")

	got, err := For(filepath.Join(dir, "proj", "lib", "m.sysml"))
	if err != nil {
		t.Fatal(err)
	}
	if got.IndentStyle != "space" || got.IndentSize != 2 || got.EndOfLine != "" ||
		got.InsertFinalNewline == nil || *got.InsertFinalNewline || got.KeepLineBreaks == nil || !*got.KeepLineBreaks {
		t.Fatalf("lib/m.sysml: %+v", got)
	}
	opts := got.Apply(format.ConvertOptions)
	if opts.IndentWidth != 2 || opts.UseTabs || !opts.NoFinalNewline || opts.BreakStatements || opts.LineEnding != "" {
		t.Fatalf("applied: %+v", opts)
	}

	got, err = For(filepath.Join(dir, "proj", "k.kerml"))
	if err != nil {
		t.Fatal(err)
	}
	if opts := got.Apply(format.ConvertOptions); !opts.UseTabs || opts.IndentWidth != 8 || !opts.BreakStatements {
		t.Fatalf("k.kerml applied: %+v", opts)
	}

	got, err = For(filepath.Join(dir, "other.sysml"))
	if err != nil {
		t.Fatal(err)
	}
	if got.IndentSize != 8 || got.EndOfLine != "\r\n" {
		t.Fatalf("other.sysml: %+v", got)
	}
}

// No .editorconfig, an unknown value and `unset` all leave the options alone.
func TestApplyLeavesUnsetOptions(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, FileName),
		"root = true\n[*]\nindent_size = huge\nindent_style = unset\nend_of_line = nel\ninsert_final_newline = maybe\nmax_line_length = 80\ntab_width = 0\n")
	for _, path := range []string{filepath.Join(dir, "m.sysml"), filepath.Join(t.TempDir(), "n.sysml")} {
		got, err := For(path)
		if err != nil {
			t.Fatal(err)
		}
		if opts := got.Apply(format.ConvertOptions); opts.IndentWidth != 4 || opts.UseTabs || !opts.BreakStatements || opts.LineEnding != "" || opts.NoFinalNewline {
			t.Fatalf("%s: %+v", path, opts)
		}
	}
}

func TestIndentSizeTab(t *testing.T) {
	s := settingsOf(map[string]string{"indent_size": "tab", "tab_width": "6"})
	if opts := s.Apply(format.DefaultOptions); opts.IndentWidth != 6 || opts.UseTabs {
		t.Fatalf("%+v", opts)
	}
}

func TestMatch(t *testing.T) {
	cases := []struct {
		glob, name string
		want       bool
	}{
		{"*.sysml", "a.sysml", true},
		{"*.sysml", "d/a.sysml", false},
		{"**.sysml", "d/e/a.sysml", true},
		{"**/*.sysml", "a.sysml", true},
		{"lib/**", "lib/x/y.kerml", true},
		{"lib/**", "libs/y.kerml", false},
		{"*.{sysml,kerml}", "a.kerml", true},
		{"*.{sysml,kerml}", "a.xmi", false},
		{"{a,b{c,d}}.sysml", "bd.sysml", true},
		{"file{1..3}.sysml", "file2.sysml", true},
		{"file{1..3}.sysml", "file4.sysml", false},
		{"[!a-c]?.sysml", "dx.sysml", true},
		{"[a-c]?.sysml", "dx.sysml", false},
		{"a?.sysml", "a/.sysml", false},
		{"\\*.sysml", "*.sysml", true},
		{"\\*.sysml", "a.sysml", false},
		{"{single}.sysml", "{single}.sysml", true},
		{"[unclosed.sysml", "[unclosed.sysml", true},
		{"?.sysml", "é.sysml", true},
		{"[à-ï].sysml", "é.sysml", true},
		{"[!é].sysml", "é.sysml", false},
	}
	for _, tc := range cases {
		if got := match(tc.glob, tc.name); got != tc.want {
			t.Errorf("match(%q, %q) = %v, want %v", tc.glob, tc.name, got, tc.want)
		}
	}
}

// A section without a slash matches at any depth; one with a slash is anchored.
func TestSectionAnchoring(t *testing.T) {
	if !(section{glob: "*.sysml"}).matches("a/b/c.sysml") {
		t.Error("*.sysml should match below the directory")
	}
	if (section{glob: "/*.sysml"}).matches("a/c.sysml") || !(section{glob: "/*.sysml"}).matches("c.sysml") {
		t.Error("/*.sysml is anchored at the directory")
	}
	if !(section{glob: "a/*.sysml"}).matches("a/c.sysml") || (section{glob: "a/*.sysml"}).matches("x/a/c.sysml") {
		t.Error("a/*.sysml is anchored at the directory")
	}
}

// A pattern built to backtrack gives up rather than spin.
func TestMatchIsBounded(t *testing.T) {
	glob, name := "", ""
	for i := 0; i < 40; i++ {
		glob += "*a"
		name += "aa"
	}
	match(glob+"b", name)
}

// A directory or a device named .editorconfig configures nothing and is not read.
func TestIgnoresANonRegularFile(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, FileName), 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dir, "sub", FileName), "root = true\n[*]\nindent_size = 2\n")
	if err := os.Symlink(os.DevNull, filepath.Join(dir, "dev", FileName)); err == nil {
		t.Fatal("expected the parent directory to be missing")
	}
	if err := os.MkdirAll(filepath.Join(dir, "sub", "dev"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/dev/zero", filepath.Join(dir, "sub", "dev", FileName)); err != nil {
		t.Skip("no symlinks here")
	}
	got, err := For(filepath.Join(dir, "sub", "dev", "m.sysml"))
	if err != nil || got.IndentSize != 2 {
		t.Fatalf("%+v, %v", got, err)
	}
}
