package view

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// Form is a written form of a rendering: the human-readable text every kind has,
// the machine-readable form of the kind — a Mermaid diagram for graph-shaped
// kinds, a Markdown table for tabular kinds — the Graphviz DOT, PlantUML and D2
// forms a graph-shaped kind can be asked for instead, and the CSV and TSV forms
// a tabular kind can.
type Form string

const (
	// FormText is the human-readable form, which the REPL prints.
	FormText Form = "text"
	// FormMermaid is a Mermaid diagram of a graph-shaped rendering.
	FormMermaid Form = "mermaid"
	// FormMarkdown is a Markdown table of a tabular rendering.
	FormMarkdown Form = "markdown"
	// FormDot is a Graphviz DOT digraph of a graph-shaped rendering.
	FormDot Form = "dot"
	// FormPlantUML is a PlantUML diagram of a graph-shaped or sequence rendering.
	FormPlantUML Form = "plantuml"
	// FormD2 is a D2 diagram of a graph-shaped or sequence rendering.
	FormD2 Form = "d2"
	// FormDrawio is an uncompressed diagrams.net (draw.io) file.
	FormDrawio Form = "drawio"
	// FormCSV is comma-separated values of a tabular rendering.
	FormCSV Form = "csv"
	// FormTSV is tab-separated values of a tabular rendering.
	FormTSV Form = "tsv"
	// FormSVG is a self-contained SVG drawing of a run: a timeline's lanes and
	// state spans on a time axis, or a sequence's lifelines and messages.
	FormSVG Form = "svg"
	// FormSVGAnimated is the SVG form replaying the run with SMIL animation.
	FormSVGAnimated Form = "svg-animated"
)

// Forms are the forms a rendering can be asked for, in the order they are
// offered.
func Forms() []Form {
	return []Form{FormText, FormMermaid, FormMarkdown, FormDot, FormPlantUML, FormD2, FormDrawio, FormCSV, FormTSV, FormSVG, FormSVGAnimated}
}

// ViewForms are the forms a model view is written in: every form but the
// run-only SVG forms, which draw a recorded run and no model view.
func ViewForms() []Form {
	return []Form{FormText, FormMermaid, FormMarkdown, FormDot, FormPlantUML, FormD2, FormDrawio, FormCSV, FormTSV}
}

// DiagramForms are the forms a document render writes its graph-shaped
// diagrams as; a tabular view is written as a table whichever is chosen.
func DiagramForms() []Form { return []Form{FormMermaid, FormDot, FormPlantUML, FormD2} }

// FormNames spells the forms as a list, for help and error text.
func FormNames(forms []Form) string {
	names := make([]string, len(forms))
	for i, form := range forms {
		names[i] = string(form)
	}
	return strings.Join(names, ", ")
}

// The widths the text form is written to.
const (
	// WidthUnbounded writes every column as wide as its widest cell, which is
	// what a form written to a file or a pipe rather than a terminal is.
	WidthUnbounded = 0
	// minColumnWidth is how narrow a column is made to fit a terminal before the
	// row is left to overflow it.
	minColumnWidth = 8
	// columnGap separates the columns of the text form.
	columnGap = 2
)

// MachineForm is the machine-readable form of renderings of this kind.
func (k Kind) MachineForm() Form {
	if k == KindTimeline {
		return FormMermaid
	}
	if k.Tabular() {
		return FormMarkdown
	}
	return FormMermaid
}

// SupportsForm reports whether renderings of the kind are written in form:
// every kind has the text form and its machine form; tree, interconnection,
// state, action, case, mixed, requirement, definition and package have DOT,
// draw.io and PlantUML, tree, interconnection, state, action, requirement,
// definition and package also have D2, sequence has PlantUML and D2, and
// tabular kinds (table and matrix) have CSV and TSV.
func (k Kind) SupportsForm(form Form) bool {
	switch form {
	case FormText:
		return true
	case FormMermaid, FormMarkdown:
		return k.MachineForm() == form
	case FormCSV, FormTSV:
		return k.Tabular()
	case FormDot, FormDrawio:
		switch k {
		case KindTree, KindInterconnection, KindState, KindAction, KindCase, KindMixed, KindRequirement, KindDefinition, KindPackage:
			return true
		}
	case FormPlantUML:
		switch k {
		case KindTree, KindInterconnection, KindState, KindAction, KindCase, KindMixed, KindSequence, KindRequirement, KindDefinition, KindPackage, KindTimeline:
			return true
		}
	case FormD2:
		switch k {
		case KindTree, KindInterconnection, KindState, KindAction, KindSequence, KindRequirement, KindDefinition, KindPackage:
			return true
		}
	}
	return false
}

// SupportedForms are the forms renderings of the kind are written in, in the
// order Forms offers them.
func (k Kind) SupportedForms() []Form {
	var forms []Form
	for _, form := range Forms() {
		if k.SupportsForm(form) {
			forms = append(forms, form)
		}
	}
	return forms
}

// ErrWrongForm is a form asked for that renderings of the kind are not written
// in. WrongFormError wraps it.
var ErrWrongForm = errors.New("rendering is not written in that form")

// WrongFormError is a form asked for that does not fit the rendering's kind: a
// Mermaid diagram of a table, a Markdown table of a diagram, or DOT of a
// sequence. It names the forms the kind is written in instead, and never
// writes another form silently.
type WrongFormError struct {
	// Form is the form asked for, Kind the rendering's kind, and View the view
	// rendered, by qualified name.
	Form Form
	Kind Kind
	View string
	run  bool
}

func (e *WrongFormError) Error() string {
	forms := e.Kind.SupportedForms()
	if e.run {
		runForms := make([]Form, 0, len(forms))
		for _, form := range forms {
			if form != FormD2 {
				runForms = append(runForms, form)
			}
		}
		forms = append(runForms, FormSVG, FormSVGAnimated)
	}
	msg := fmt.Sprintf("%s %s rendering is not written as %s; ask for %s",
		e.Kind.article(), e.Kind, e.Form, joinForms(forms, "or"))
	if e.View == "" {
		return msg
	}
	return e.View + ": " + msg
}

// joinForms spells forms as prose, the last joined by the conjunction: "text,
// mermaid or dot".
func joinForms(forms []Form, conjunction string) string {
	if len(forms) < 2 {
		return FormNames(forms)
	}
	return FormNames(forms[:len(forms)-1]) + " " + conjunction + " " + string(forms[len(forms)-1])
}

func (e *WrongFormError) Unwrap() error { return ErrWrongForm }

func (r *Rendering) supportsForm(form Form) bool {
	if r.Run && form == FormD2 {
		return false
	}
	if form == FormSVG || form == FormSVGAnimated {
		return r.Run && (r.Kind == KindTimeline || r.Kind == KindSequence)
	}
	return r.Kind.SupportsForm(form)
}

func (r *Rendering) wrongFormError(form Form) *WrongFormError {
	return &WrongFormError{Form: form, Kind: r.Kind, View: r.View, run: r.Run}
}

// Options are what a rendering is written with beside its form. Each form
// takes the ones that apply to it: the text form its Width, Mermaid, DOT,
// PlantUML and D2 their Direction, Palette, Style and Unplaced, DOT and
// PlantUML their Lines routing, and the interconnection and mixed forms their
// Ports display. A form ignores the rest.
type Options struct {
	// Links is the source link each node and edge is written with; zero writes none.
	Links Links
	// Direction is the flow direction a graph-shaped form is drawn in; empty
	// leaves each kind's default.
	Direction Direction
	// Palette colours diagrams; empty uses the form and style's default.
	Palette Palette
	// Ports is how much of a part's ports an interconnection or mixed rendering
	// draws; empty draws the connected ones, as PortsMinimal does.
	Ports Ports
	// Style defaults to Blueprint for DOT and Pilot for Mermaid.
	Style DrawingStyle
	// Unplaced is what a graph-shaped form does with the nodes a positioned
	// drawing leaves unplaced; empty leaves them undrawn, as UnplacedOmit does.
	Unplaced Unplaced
	// Compartments is which members of a tree fold into compartment rows of
	// their owner; empty folds the unplaced members of a positioned tree alone,
	// as CompartmentsPositioned does.
	Compartments Compartments
	// Roles is how the actors and subjects of cases are drawn; empty draws each
	// role of each case as a node of its own, as RolesSeparate does.
	Roles Roles
	// Width is the width the text form is written to fit; WidthUnbounded
	// writes every column as wide as its widest cell.
	Width int
	// Lines is how the DOT and PlantUML forms route their edges; empty leaves
	// each engine's curved default, as LinesSplines does.
	Lines Lines
	// Show is the optional notation elements drawn besides those the rendering
	// shows of itself (its Shown, the model's choice or DefaultShown); nil adds none.
	Show Shown
	// AnimationStep is how long the animated SVG form spends on each step of a
	// run; zero is DefaultAnimationStep.
	AnimationStep time.Duration
	// placing is the layout the draw.io form places unplaced nodes with; an import sets it to the file's.
	placing placing
}

// Write is the rendering in form, with the default options: no particular
// width, each kind's direction, black and white.
func (r *Rendering) Write(form Form) (string, error) {
	return r.WriteWith(form, Options{})
}

// WriteWith is the rendering in form, written with options. A form the kind
// is not written in is a *WrongFormError, an unknown form names the ones
// there are, a palette outside the registry is an *UnknownPaletteError
// on every form that fills nodes, and a port display outside it an
// *UnknownPortsError on every form.
func (r *Rendering) WriteWith(form Form, options Options) (string, error) {
	return r.WriteWithContext(context.Background(), form, options)
}

// WriteWithContext is WriteWith with cancellation for Graphviz layout.
func (r *Rendering) WriteWithContext(ctx context.Context, form Form, options Options) (string, error) {
	if form != FormSVG && form != FormSVGAnimated {
		return r.writeView(ctx, form, options, Forms())
	}
	if err := options.check(); err != nil {
		return "", err
	}
	if !r.supportsForm(form) {
		return "", r.wrongFormError(form)
	}
	return r.SVGWith(options, form == FormSVGAnimated), nil
}

// WriteViewWith is WriteWithContext over ViewForms alone: a run-only SVG form is an
// *UnknownFormError, so a caller that draws no run links no SVG writer.
func (r *Rendering) WriteViewWith(ctx context.Context, form Form, options Options) (string, error) {
	return r.writeView(ctx, form, options, ViewForms())
}

func (o Options) check() error {
	if o.Links.Template != "" {
		if err := ParseLinkTemplate(o.Links.Template); err != nil {
			return err
		}
	}
	if err := o.Ports.check(); err != nil {
		return err
	}
	if err := o.Lines.check(); err != nil {
		return err
	}
	if err := o.Compartments.check(); err != nil {
		return err
	}
	return o.Roles.check()
}

func (r *Rendering) writeView(ctx context.Context, form Form, options Options, known []Form) (string, error) {
	if err := options.check(); err != nil {
		return "", err
	}
	switch form {
	case FormText:
		return r.textWith(options), nil
	case FormMermaid, FormMarkdown, FormDot, FormPlantUML, FormD2, FormDrawio, FormCSV, FormTSV:
		if !r.supportsForm(form) {
			return "", r.wrongFormError(form)
		}
		switch form {
		case FormMarkdown:
			return r.Markdown(), nil
		case FormCSV:
			return r.CSV()
		case FormTSV:
			return r.TSV()
		case FormDot:
			return r.dotContext(ctx, options)
		case FormPlantUML:
			return r.PlantUMLWith(options)
		case FormDrawio:
			return r.drawioContext(ctx, options)
		case FormD2:
			return r.D2With(options)
		case FormMermaid:
			if err := options.Palette.check(); err != nil {
				return "", err
			}
			if err := options.Unplaced.check(); err != nil {
				return "", err
			}
			if err := options.Style.check(); err != nil {
				return "", err
			}
			return r.MermaidWith(options), nil
		}
		if err := options.Palette.check(); err != nil {
			return "", err
		}
		return r.MermaidWith(options), nil
	}
	return "", &UnknownFormError{Name: string(form), Forms: known}
}

// Artifact is a written form as a file or a stream holds it: ending in one newline.
func Artifact(written string) string { return strings.TrimRight(written, "\n") + "\n" }

// ErrUnknownForm is a form name that names none. UnknownFormError wraps it.
var ErrUnknownForm = errors.New("unknown rendering form")

// UnknownFormError is a rendering asked for in a form none of Forms is; it
// names the forms there are.
type UnknownFormError struct {
	Name  string
	Forms []Form
}

func (e *UnknownFormError) Error() string {
	return fmt.Sprintf("unknown rendering form %q; the forms are %s", e.Name, joinForms(e.Forms, "and"))
}

func (e *UnknownFormError) Unwrap() error { return ErrUnknownForm }

// ParseViewForm is the model-view form name names: one of ViewForms, or an
// *UnknownFormError naming them, which the run-only SVG forms are too.
func ParseViewForm(name string) (Form, error) {
	if form := Form(name); slices.Contains(ViewForms(), form) {
		return form, nil
	}
	return "", &UnknownFormError{Name: name, Forms: ViewForms()}
}
