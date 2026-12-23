package docpdf

import (
	"context"
	_ "embed" // for the //go:embed directives below
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/doc/docir"
	"github.com/Open-MBEE/OpenSysML/internal/doc/docrender"
	"github.com/Open-MBEE/OpenSysML/internal/ir/view"
)

// Options are the deliverable choices of the PDF backend: the document
// options every engine applies, and the stylesheet choices the HTML-input
// engines take, meaning what they mean for -doc-form html.
type Options struct {
	// TitlePage puts the document title in a page of its own.
	TitlePage bool

	// TOC writes a table of contents ahead of the content.
	TOC bool

	// NumberSections numbers the section headings hierarchically.
	NumberSections bool

	// NumberFigures numbers the figures and tables in their captions, as
	// docrender.HTMLOptions.NumberFigures.
	NumberFigures bool

	// Theme names the HTML backend's bundled theme laid under the print
	// stylesheet, with the theme's print companion, when it carries one, laid
	// over the print stylesheet; empty is the default sheet alone.
	Theme string

	// NoDefaultStylesheet leaves the HTML backend's default sheet out, and the
	// print stylesheet layered over it, so Stylesheets alone style the page.
	NoDefaultStylesheet bool

	// Stylesheets are the reader's, attached after the bundled sheets and
	// unlayered, so they override them as they override the HTML form.
	Stylesheets []docrender.Stylesheet

	// BaseDir is the directory a reader stylesheet's relative url() and
	// @import references resolve against, the current directory when empty:
	// the PDF's own, as an HTML page's sheets resolve against the page's; and
	// an image block's relative location when its source is no file on disk.
	BaseDir string

	// Lang is the document language, "en" when empty.
	Lang string

	// DiagramForm is the source graph-shaped diagrams are drawn from. Empty
	// picks per diagram: DOT drawn by Graphviz for a rendering a Layout or
	// Route positions when Graphviz is installed, Mermaid otherwise, the
	// document stating each fallback.
	DiagramForm view.Form

	// Unplaced is where a diagram some Layout positions puts the nodes none
	// does: left undrawn when empty, or drawn too (a strip below a DOT drawing).
	Unplaced view.Unplaced
	// Compartments is how a tree rendering folds a node's owned members into
	// compartment rows of its box; view.CompartmentsPositioned when empty.
	Compartments view.Compartments
	// Roles is how the actors and subjects of cases are drawn, each role a node of
	// its own or the roles cases share one node; view.RolesSeparate when empty.
	Roles view.Roles

	// Style is the drawing style every DOT diagram is drawn in, the Pilot look
	// when empty.
	Style view.DrawingStyle
	// Show is the optional notation elements every diagram draws besides the
	// ones its view's rendering shows.
	Show view.Shown

	// LinkTemplate fills source links for diagram elements.
	LinkTemplate string

	// TableColumns is the most columns one table is set with on a page: a
	// table projecting more is split into continuation tables, each repeating
	// the first column ahead of its share of the rest. 0 is DefaultTableColumns;
	// 1 is refused, as nothing would fit beside the repeated column.
	TableColumns int

	// TableMeasure is the characters of heading type one landscape table line
	// holds: a table whose headings need more is split into continuation
	// tables whose headings each set unbroken. 0 is DefaultTableMeasure.
	TableMeasure int
}

// DefaultTableColumns is the widest table one landscape page sets legibly at
// the print stylesheet's dense-table size before the column set is split.
const DefaultTableColumns = 12

// DefaultTableMeasure is the characters of bold dense-table type (8pt), the
// type every part of a split table is set in, across the text width of a
// landscape page at the print stylesheet's margins: 667pt on letter, 717pt
// on A4, at about 4.8pt a character of a camel-cased heading.
const DefaultTableMeasure = 140

// tableColumns is the split an Options states, or the default.
func tableColumns(opts Options) int {
	if opts.TableColumns > 0 {
		return opts.TableColumns
	}
	return DefaultTableColumns
}

// tableMeasure is the line an Options states, or the default.
func tableMeasure(opts Options) int {
	if opts.TableMeasure > 0 {
		return opts.TableMeasure
	}
	return DefaultTableMeasure
}

// PrintStylesheet is the PDF backend's print stylesheet: page geometry, the
// page counter, print fonts and breaks, over the HTML backend's default sheet
// in a later cascade layer so a reader's unlayered stylesheet still wins. It
// declares the layer a theme's print companion fills after its own.
//
//go:embed print.css
var PrintStylesheet string

// The document files Render lays out in the working directory.
const (
	markdownFileName = "document.md"
	htmlFileName     = "document.html"
)

// Render lays an evaluated document out as PDF with the named engine: its
// graph-shaped diagrams drawn and its formulas typeset ahead of conversion,
// then the HTML backend's markup with the print stylesheet for an engine
// reading HTML, or the Markdown backend's text for one reading Markdown.
func Render(document *docir.Document, engine string, opts Options) ([]byte, error) {
	return RenderContext(context.Background(), document, engine, opts)
}

// RenderContext renders a PDF and stops its tools when ctx ends.
func RenderContext(ctx context.Context, document *docir.Document, engine string, opts Options) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	converter, err := EngineNamed(engine)
	if err != nil {
		return nil, err
	}
	if err := checkOptions(converter, opts); err != nil {
		return nil, err
	}
	forms := docrender.DiagramOptions{Form: opts.DiagramForm, Unplaced: opts.Unplaced, Compartments: opts.Compartments, Roles: opts.Roles, Style: opts.Style, Show: opts.Show, LinkTemplate: opts.LinkTemplate}
	forms.WithoutGraphviz = opts.DiagramForm == "" && !Graphviz{}.Available()
	// A document the engine cannot draw and an engine that is not installed are
	// both reported, so neither cause hides the other.
	diagrams, err := docrender.DiagramsContext(ctx, document, forms)
	if err := errors.Join(err, converter.Available()); err != nil {
		return nil, err
	}
	formulas := docrender.Formulas(document)
	dir, err := os.MkdirTemp("", "opensysml-docpdf-")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	drawn, err := drawDiagrams(ctx, dir, diagrams)
	if err != nil {
		return nil, err
	}
	images := fileRefs(dir, drawn)
	math, err := renderFormulas(ctx, dir, formulas)
	if err != nil {
		return nil, err
	}
	base, err := filepath.Abs(opts.BaseDir)
	if err != nil {
		return nil, err
	}
	if err := checkImages(docrender.Images(document), base); err != nil {
		return nil, err
	}
	doc := &Prepared{Dir: dir, MathCSS: math.css, BaseDir: base, Options: opts}
	switch converter.Capabilities().Input {
	case InputMarkdown:
		markdown, err := docrender.MarkdownContext(ctx, document, docrender.MarkdownOptions{
			DiagramForm: opts.DiagramForm, WithoutGraphviz: forms.WithoutGraphviz, Unplaced: opts.Unplaced, Compartments: opts.Compartments, Roles: opts.Roles, Style: opts.Style, Show: opts.Show, LinkTemplate: opts.LinkTemplate,
			OutputDir: base, NumberFigures: opts.NumberFigures, TableColumns: tableColumns(opts), TableMeasure: tableMeasure(opts),
		})
		if err != nil {
			return nil, err
		}
		doc.MarkdownFile = markdownFileName
		if err := os.WriteFile(filepath.Join(dir, doc.MarkdownFile), []byte(markdown), 0o600); err != nil {
			return nil, err
		}
		if doc.Filter, err = writeArtworkFilter(dir, images, diagrams, math, docrender.Captions(document, opts.NumberFigures)); err != nil {
			return nil, err
		}
	case InputHTML:
		htmlOpts, err := htmlOptions(opts, forms.WithoutGraphviz, dir, base, images, math)
		if err != nil {
			return nil, err
		}
		htmlOpts.DiagramImageNotices = make([][]string, len(diagrams))
		for i, diagram := range diagrams {
			if images[i] != "" {
				htmlOpts.DiagramImageNotices[i] = diagram.Notices()
			}
		}
		page, err := docrender.HTMLContext(ctx, document, htmlOpts)
		if err != nil {
			return nil, err
		}
		doc.HTMLFile = htmlFileName
		if err := os.WriteFile(filepath.Join(dir, doc.HTMLFile), []byte(page), 0o600); err != nil {
			return nil, err
		}
	}
	return converter.Convert(ctx, doc)
}

// checkOptions rejects a malformed reader stylesheet for every converter, and
// the HTML backend's stylesheet choices for a converter reading Markdown,
// whose HTML is written by pandoc with table classes from its filter.
func checkOptions(converter Converter, opts Options) error {
	if opts.TableColumns < 0 || opts.TableColumns == 1 {
		return &Error{Kind: ErrorTableColumns, Columns: opts.TableColumns}
	}
	for _, sheet := range opts.Stylesheets {
		if err := sheet.Check(); err != nil {
			return err
		}
	}
	if converter.Capabilities().Input != InputMarkdown {
		return nil
	}
	switch {
	case opts.Theme != "":
		return &Error{Kind: ErrorUnsupportedOption, Engine: converter.Name(), Option: "-html-theme"}
	case opts.NoDefaultStylesheet:
		return &Error{Kind: ErrorUnsupportedOption, Engine: converter.Name(), Option: "-html-no-default-css"}
	}
	return nil
}

// htmlOptions shapes the HTML backend's page for a print engine: the default
// sheet and theme, the print stylesheet over them, the theme's print
// companion over that, the KaTeX stylesheet when formulas were typeset, then
// the reader's sheets; the diagram images and typeset formulas take the place
// of source. The page's base is the reader's directory, so the working
// directory's files are referenced by file URL and an image block's file
// relative to that base.
func htmlOptions(opts Options, withoutGraphviz bool, dir, base string, images []string, math formulas) (docrender.HTMLOptions, error) {
	var sheets []docrender.Stylesheet
	if !opts.NoDefaultStylesheet {
		sheets = append(sheets, docrender.InlineStylesheet(PrintStylesheet))
		companion, err := docrender.ThemePrintStylesheet(opts.Theme)
		if err != nil {
			return docrender.HTMLOptions{}, err
		}
		if companion != "" {
			sheets = append(sheets, docrender.InlineStylesheet(companion))
		}
	}
	if math.css != "" {
		sheets = append(sheets, docrender.LinkedStylesheet(fileURL(filepath.Join(dir, math.css))))
	}
	sheets = append(sheets, opts.Stylesheets...)
	return docrender.HTMLOptions{
		Show:                opts.Show,
		NoDefaultStylesheet: opts.NoDefaultStylesheet,
		Theme:               opts.Theme,
		Stylesheets:         sheets,
		TitlePage:           opts.TitlePage,
		TOC:                 opts.TOC,
		NumberSections:      opts.NumberSections,
		NumberFigures:       opts.NumberFigures,
		Lang:                opts.Lang,
		DiagramForm:         opts.DiagramForm,
		WithoutGraphviz:     withoutGraphviz,
		Unplaced:            opts.Unplaced,
		Compartments:        opts.Compartments,
		Roles:               opts.Roles,
		Style:               opts.Style,
		LinkTemplate:        opts.LinkTemplate,
		DiagramImages:       images,
		Math:                math.html,
		OutputDir:           base,
		TableColumns:        tableColumns(opts),
		TableMeasure:        tableMeasure(opts),
	}, nil
}

// fileRefs is the file URL of each named file within dir, in order; an empty
// name stays empty.
func fileRefs(dir string, names []string) []string {
	refs := make([]string, len(names))
	for i, name := range names {
		if name != "" {
			refs[i] = fileURL(filepath.Join(dir, name))
		}
	}
	return refs
}

// checkImages requires every local image a document shows to exist where its
// location resolves (docrender.Image.Path); remote locations are the engine's to fetch.
func checkImages(images []docrender.Image, base string) error {
	for _, image := range images {
		if image.Remote() {
			continue
		}
		path := image.Path(base)
		info, err := os.Stat(path)
		if err != nil || info.IsDir() {
			return &Error{Kind: ErrorImageMissing, Tool: image.Name, Detail: path}
		}
	}
	return nil
}

// dirURL is the file URL of an absolute directory with a trailing slash, so
// relative references resolve within it.
func dirURL(dir string) string {
	return strings.TrimSuffix(fileURL(dir), "/") + "/"
}

// fileURL is the file URL of an absolute path.
func fileURL(path string) string {
	p := filepath.ToSlash(path)
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	return (&url.URL{Scheme: "file", Path: p}).String()
}
