// Package editorconfig reads the formatting a project asks for in its
// .editorconfig files (https://spec.editorconfig.org) and applies it to the
// notation formatter's options.
//
// Only layout is configurable: indentation, the line ending, the final newline
// and whether the author's line breaks are kept. The spacing between tokens is
// one canonical style with no setting, trailing white space is always trimmed,
// and max_line_length is read by nothing, since the formatter wraps no line.
//
// The package reads the file system, so only a surface that has one imports
// it: the command line and the language server. A surface without one — the
// syntax service, the gRPC and MCP conversions, a WebAssembly build — takes
// the resolved options from its caller.
package editorconfig

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/format"
)

// FileName is the name of the file read in each directory.
const FileName = ".editorconfig"

// KeepLineBreaksKey is the one key of OpenSysML's own: true keeps the author's
// line breaks, false lays statements out one per line.
const KeepLineBreaksKey = "sysml_keep_line_breaks"

// maxFileSize bounds one .editorconfig; a larger file is not a configuration.
const maxFileSize = 1 << 20

// Settings are the properties in effect for one file. A zero field is unset
// and leaves the option it would set alone.
type Settings struct {
	// IndentStyle is "tab" or "space".
	IndentStyle string
	// IndentSize is the columns per level; IndentSizeTab says the file wrote
	// `indent_size = tab`, which defers to TabWidth.
	IndentSize    int
	IndentSizeTab bool
	// TabWidth is the columns a tab stands for.
	TabWidth int
	// EndOfLine is "\n", "\r\n" or "\r".
	EndOfLine string
	// InsertFinalNewline and KeepLineBreaks are nil when unset.
	InsertFinalNewline *bool
	KeepLineBreaks     *bool
}

// Apply returns base with every option the settings state replaced.
func (s Settings) Apply(base format.Options) format.Options {
	switch s.IndentStyle {
	case "tab":
		base.UseTabs = true
	case "space":
		base.UseTabs = false
	}
	// A tab's width is tab_width, which defaults to indent_size; spaces indent
	// by indent_size, which `tab` defers to tab_width.
	size, tab := s.IndentSize, s.TabWidth
	if s.IndentSizeTab || size == 0 {
		size = tab
	}
	if tab == 0 {
		tab = size
	}
	if base.UseTabs && tab > 0 {
		base.IndentWidth = tab
	} else if !base.UseTabs && size > 0 {
		base.IndentWidth = size
	}
	if s.EndOfLine != "" {
		base.LineEnding = s.EndOfLine
	}
	if s.InsertFinalNewline != nil {
		base.NoFinalNewline = !*s.InsertFinalNewline
	}
	if s.KeepLineBreaks != nil {
		base.BreakStatements = !*s.KeepLineBreaks
	}
	return base
}

// For returns the settings for the file at path, which need not exist: the
// .editorconfig files of its directory and of each one above it, up to the one
// that states `root = true`. A nearer file's property wins over a farther
// one's, and within a file a later section's over an earlier one's.
func For(path string) (Settings, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return Settings{}, err
	}
	var files []*file // nearest first
	for dir := filepath.Dir(abs); ; {
		f, err := readFile(filepath.Join(dir, FileName))
		if err != nil {
			return Settings{}, err
		}
		if f != nil {
			f.dir = dir
			files = append(files, f)
			if f.root {
				break
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	props := map[string]string{}
	for i := len(files) - 1; i >= 0; i-- {
		f := files[i]
		rel, err := filepath.Rel(f.dir, abs)
		if err != nil {
			return Settings{}, err
		}
		rel = filepath.ToSlash(rel)
		for _, sec := range f.sections {
			if sec.matches(rel) {
				for _, kv := range sec.props {
					props[kv[0]] = kv[1]
				}
			}
		}
	}
	return settingsOf(props), nil
}

func settingsOf(props map[string]string) Settings {
	var s Settings
	for key, value := range props {
		switch key {
		case "indent_style":
			if value == "tab" || value == "space" {
				s.IndentStyle = value
			}
		case "indent_size":
			if value == "tab" {
				s.IndentSizeTab = true
			} else if n, ok := positive(value); ok {
				s.IndentSize = n
			}
		case "tab_width":
			if n, ok := positive(value); ok {
				s.TabWidth = n
			}
		case "end_of_line":
			switch value {
			case "lf":
				s.EndOfLine = "\n"
			case "crlf":
				s.EndOfLine = "\r\n"
			case "cr":
				s.EndOfLine = "\r"
			}
		case "insert_final_newline":
			s.InsertFinalNewline = boolean(value)
		case KeepLineBreaksKey:
			s.KeepLineBreaks = boolean(value)
		}
	}
	return s
}

// maxIndent bounds indent_size and tab_width; a wider indent is a typo.
const maxIndent = 64

func positive(value string) (int, bool) {
	n, err := strconv.Atoi(value)
	return n, err == nil && n > 0 && n <= maxIndent
}

func boolean(value string) *bool {
	switch value {
	case "true":
		v := true
		return &v
	case "false":
		v := false
		return &v
	}
	return nil // `unset` or anything unknown leaves the option alone
}

// file is one parsed .editorconfig.
type file struct {
	dir      string
	root     bool
	sections []section
}

type section struct {
	glob  string
	props [][2]string
}

// matches reports whether the section applies to rel, the file's slash-separated
// path below the .editorconfig's directory. A glob without a slash matches the
// file name in any directory; one with a slash is anchored at that directory.
func (s section) matches(rel string) bool {
	glob := s.glob
	switch {
	case !strings.Contains(glob, "/"):
		glob = "**/" + glob
	case strings.HasPrefix(glob, "/"):
		glob = glob[1:]
	}
	return match(glob, rel)
}

// readFile parses the .editorconfig at path; a missing one, or one that is
// not a regular file, is (nil, nil).
func readFile(path string) (*file, error) {
	info, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) || (err == nil && !info.Mode().IsRegular()) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	// #nosec G304 -- the .editorconfig of a directory above a file the user named.
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	// Bounded by the read, not by the size stat reported: the file may grow.
	data, err := io.ReadAll(io.LimitReader(f, maxFileSize+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxFileSize {
		return nil, nil
	}
	return parse(data), nil
}

// parse reads the INI form of an .editorconfig. Keys and values are
// case-insensitive; a line that is neither a section, a pair nor a comment is
// skipped, as the specification asks.
func parse(data []byte) *file {
	f := &file{}
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(nil, maxFileSize)
	var cur *section
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || line[0] == '#' || line[0] == ';' {
			continue
		}
		if line[0] == '[' && line[len(line)-1] == ']' {
			f.sections = append(f.sections, section{glob: line[1 : len(line)-1]})
			cur = &f.sections[len(f.sections)-1]
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key, value = strings.ToLower(strings.TrimSpace(key)), strings.ToLower(strings.TrimSpace(value))
		if cur == nil {
			if key == "root" {
				f.root = value == "true"
			}
			continue
		}
		cur.props = append(cur.props, [2]string{key, value})
	}
	return f
}
