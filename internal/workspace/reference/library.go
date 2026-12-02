package reference

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/libs"
)

// maxDeclarationText bounds the declaration line an answer quotes, in bytes.
const maxDeclarationText = 240

// Declaration is one named declaration of a release's standard library.
type Declaration struct {
	// QualifiedName is the declaration's name as the notation spells it.
	QualifiedName string `json:"qualifiedName"`
	ShortName     string `json:"shortName,omitempty"`
	// Kind is the declaration's kind ("attributeDef", "package", "partUsage").
	Kind string `json:"kind"`
	// Library is the library the file belongs to ("Kernel Data Type Library").
	Library string `json:"library"`
	// File is the library file, relative to the library's root.
	File string `json:"file"`
	// Line and Column are the 1-based position the declaration starts at.
	Line   int `json:"line"`
	Column int `json:"column"`
	// Text is the first line of the declaration as the file states it.
	Text string `json:"text"`
	// Normative reports a declaration of the OMG release; false for one of the
	// OpenSysML extension libraries.
	Normative bool   `json:"normative"`
	Source    Source `json:"source"`
}

// declarations indexes a library's named declarations.
type declarations struct {
	// all is every declaration, by qualified name then file and line.
	all []Declaration
	// byName maps a qualified name, and the same name ending in the
	// declaration's short name, to the indexes in all of what it names.
	byName map[string][]int
	// unread names the library files that could not be read, with the reason.
	unread []string
}

// load reads and indexes the library once; a set whose library cannot be
// listed answers every library lookup with the same error.
func (s *Set) load() (*declarations, error) {
	s.once.Do(func() {
		if s.library == nil {
			s.err = fmt.Errorf("release %s has no standard library to read", s.release.ID)
			return
		}
		s.decls = s.index()
	})
	return s.decls, s.err
}

func (s *Set) index() *declarations {
	d := &declarations{byName: map[string][]int{}}
	type keyed struct {
		decl  Declaration
		alias string
	}
	var found []keyed
	for _, name := range s.library.List() {
		if !isModelFile(name) {
			continue
		}
		content, err := s.library.Read(name)
		if err != nil {
			d.unread = append(d.unread, fmt.Sprintf("%s: %v", name, err))
			continue
		}
		sf := source.New(name, content)
		root := symbols.Build(parser.New(sf).ParseFile())
		tier := libs.TierOf(name)
		walk(root, nil, func(path []string, sym *symbols.Symbol) {
			pos := sf.Lines().PosAt(sym.DeclSpan.Offset)
			decl := Declaration{
				QualifiedName: source.QualifiedNameOf(path),
				ShortName:     sym.ShortName,
				Kind:          sym.Kind.String(),
				Library:       tier.String(),
				File:          name,
				Line:          pos.Line,
				Column:        pos.Col,
				Text:          firstLine(sf.Text(sym.DeclSpan)),
				Normative:     tier != symbols.TierOpenSysML,
				Source:        s.librarySource(name, pos.Line),
			}
			alias := ""
			if sym.ShortName != "" && sym.ShortName != sym.Name {
				short := append(append([]string{}, path[:len(path)-1]...), sym.ShortName)
				alias = source.QualifiedNameOf(short)
			}
			found = append(found, keyed{decl, alias})
		})
	}
	sort.SliceStable(found, func(i, j int) bool {
		a, b := found[i].decl, found[j].decl
		if a.QualifiedName != b.QualifiedName {
			return a.QualifiedName < b.QualifiedName
		}
		if a.File != b.File {
			return a.File < b.File
		}
		return a.Line < b.Line
	})
	for i, f := range found {
		d.all = append(d.all, f.decl)
		d.byName[f.decl.QualifiedName] = append(d.byName[f.decl.QualifiedName], i)
		if f.alias != "" {
			d.byName[f.alias] = append(d.byName[f.alias], i)
		}
	}
	return d
}

// walk visits every named declaration under scope with its path of names,
// outermost first, descending through the unnamed scopes that hold members.
func walk(scope *symbols.Scope, container []string, visit func(path []string, sym *symbols.Symbol)) {
	for _, sym := range scope.Members() {
		if sym.Name == "" {
			continue
		}
		path := append(append([]string{}, container...), sym.Name)
		visit(path, sym)
		if sym.Scope != nil {
			walk(sym.Scope, path, visit)
		}
	}
	for _, child := range scope.Children() {
		if owner := child.Owner(); owner == nil || !owner.Named() {
			walk(child, container, visit)
		}
	}
}

// isModelFile reports a library file that holds declarations.
func isModelFile(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".sysml", ".kerml":
		return true
	}
	return false
}

// firstLine is the first line of text, cut at a rune boundary when long.
func firstLine(text string) string {
	if cut := strings.IndexAny(text, "\r\n"); cut >= 0 {
		text = text[:cut]
	}
	text = strings.TrimSpace(text)
	if len(text) <= maxDeclarationText {
		return text
	}
	cut := maxDeclarationText
	for cut > 0 && !utf8.RuneStart(text[cut]) {
		cut--
	}
	return text[:cut] + "…"
}

// Declarations are the library declarations the qualified name names, by the
// declared or the short name of its last segment; several when a name is
// declared more than once.
func (s *Set) Declarations(segments []string) ([]Declaration, error) {
	d, err := s.load()
	if err != nil {
		return nil, err
	}
	var out []Declaration
	for _, i := range d.byName[source.QualifiedNameOf(segments)] {
		out = append(out, d.all[i])
	}
	return out, nil
}

// Unread names the library files of the release that could not be read, each
// with the reason: declarations in them are missing from every answer.
func (s *Set) Unread() ([]string, error) {
	d, err := s.load()
	if err != nil {
		return nil, err
	}
	return d.unread, nil
}
