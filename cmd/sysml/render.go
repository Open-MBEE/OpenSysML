package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/frontend/repl"
	"github.com/Open-MBEE/OpenSysML/internal/ir/view"
	"github.com/Open-MBEE/OpenSysML/internal/translate/export"
	"github.com/Open-MBEE/OpenSysML/internal/translate/filename"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/envvar"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/model"
)

// runRender renders the view -render names of the model the files named on the
// command line make up, writing the artifact to -o or to stdout and every
// notice to stderr.
func runRender(files []string) error {
	form := view.Form(renderForm)
	if renderForm != "" && !slices.Contains(view.Forms(), form) {
		return fmt.Errorf("unknown rendering form %q; -render-form takes %s", renderForm, formList())
	}
	if len(files) == 0 {
		return errors.New("no model to render; name the files the view is declared in, as `sysml model.sysml -render MyView`")
	}

	overlay, err := overlayOption()
	if err != nil {
		return err
	}
	sess, err := loadRenderingModel(files)
	if err != nil {
		return err
	}

	rendering, err := sess.OverlaidViewRendering(renderView, overlay, renderDepth)
	if err != nil {
		return err
	}
	if form == "" {
		form = defaultRenderForm(rendering.Kind, outputPath, atStdoutTerminal())
	}
	options, err := renderOptions(artifactWidth(outputPath, terminalWidth()))
	if err != nil {
		return err
	}
	if options.Links.Template != "" || form == view.FormDrawio {
		options.Links.Sites, err = sess.ViewSites()
		if err != nil {
			return err
		}
	}
	ctx, done := stopping.toolContext()
	defer done()
	artifact, err := rendering.WriteWithContext(ctx, form, options)
	if err != nil {
		return err
	}
	reportRenderNotices(rendering, form, options)
	return writeArtifact(artifact, form)
}

// runRenderAll renders every declared view into the directory -render-all names.
func runRenderAll(files []string) error {
	form := view.Form(renderForm)
	if renderForm != "" && !slices.Contains(view.Forms(), form) {
		return fmt.Errorf("unknown rendering form %q; -render-form takes %s", renderForm, formList())
	}
	if len(files) == 0 {
		return errors.New("no model to render; name at least one file before -render-all")
	}
	options, err := renderOptions(view.WidthUnbounded)
	if err != nil {
		return err
	}
	overlay, err := overlayOption()
	if err != nil {
		return err
	}
	sess, err := loadRenderingModel(files)
	if err != nil {
		return err
	}
	views, err := sess.Views()
	if err != nil {
		return err
	}
	if len(views) == 0 {
		return errors.New("the model declares no views; nothing was rendered")
	}
	if options.Links.Template != "" || form == view.FormDrawio {
		options.Links.Sites, err = sess.ViewSites()
		if err != nil {
			return err
		}
	}
	if err := os.MkdirAll(renderAllDir, 0o750); err != nil {
		return fmt.Errorf("create rendering directory %s: %w", renderAllDir, err)
	}

	filenames, err := renderFilenames(views, form)
	if err != nil {
		return err
	}
	ctx, done := stopping.toolContext()
	defer done()
	for _, info := range views {
		if !info.Supported {
			reportRenderSkip(info.Name, info.Reason)
			continue
		}
		kind := info.Kind
		viewOverlay := overlay
		if !kind.SupportsOverlay(overlay) {
			viewOverlay = ""
		}
		rendering, err := sess.OverlaidViewRendering(info.Name, viewOverlay, renderDepth)
		if err != nil {
			return err
		}
		writtenForm := form
		if writtenForm == "" {
			writtenForm = rendering.Kind.MachineForm()
		}
		reportRenderNoticesFrom(rendering, info.Name)
		for _, notice := range slices.Concat(rendering.LaneNotices(options), omissionNotices(rendering, writtenForm, options)) {
			fmt.Fprintf(os.Stderr, "%s: note: %s\n", info.Name, notice)
		}
		artifact, err := rendering.WriteWithContext(ctx, writtenForm, options)
		if err != nil {
			if errors.Is(err, view.ErrWrongForm) {
				reportRenderSkip(info.Name, err.Error())
				continue
			}
			return err
		}
		path := filepath.Join(renderAllDir, filenames[info.Name])
		if err := writeArtifactFile(path, artifact, writtenForm); err != nil {
			return err
		}
	}
	return nil
}

// renderFilenames is the file -render-all writes each view it writes to, by view name;
// files meeting letter case aside are tagged until no two meet, or refused if two still do.
func renderFilenames(views []model.ViewInfo, form view.Form) (map[string]string, error) {
	forms := make(map[string]view.Form, len(views))
	var names []string
	for _, info := range views {
		written := form
		if written == "" {
			written = info.Kind.MachineForm()
		}
		if info.Supported && info.Kind.SupportsForm(written) {
			forms[info.Name] = written
			names = append(names, info.Name)
		}
	}
	filenames, err := filename.Plan(names, func(name string, tagged bool) string {
		return renderFilename(name, forms[name], tagged)
	})
	var collision *filename.CollisionError
	if errors.As(err, &collision) {
		return nil, fmt.Errorf("views %s and %s have the same rendering path %s", collision.Names[0], collision.Names[1], collision.File)
	}
	return filenames, err
}

// renderOptions is what -render and -render-all write with: the text width and what
// each -render-* option flag names, every one of which must be one there is.
func renderOptions(width int) (view.Options, error) {
	options := view.Options{Width: width}
	if renderLink != "" {
		if err := view.ParseLinkTemplate(renderLink); err != nil {
			return view.Options{}, fmt.Errorf("-render-link: %w", err)
		}
		options.Links.Template = renderLink
	}
	if name := renderPreference(renderPalette, "OPENSYSML_RENDER_PALETTE"); name != "" {
		palette, ok := view.ParsePalette(name)
		if !ok {
			return view.Options{}, fmt.Errorf("-render-palette: %w", &view.UnknownPaletteError{Name: name})
		}
		options.Palette = palette
	}
	ports, ok := view.ParsePorts(renderPorts)
	if !ok {
		return view.Options{}, fmt.Errorf("-render-ports: %w", &view.UnknownPortsError{Name: renderPorts})
	}
	options.Ports = ports
	lines, ok := view.ParseLines(renderLines)
	if !ok {
		return view.Options{}, fmt.Errorf("-render-lines: %w", &view.UnknownLinesError{Name: renderLines})
	}
	options.Lines = lines
	if renderDirection != "" {
		direction, ok := view.ParseDirection(strings.ToUpper(renderDirection))
		if !ok {
			return view.Options{}, fmt.Errorf("-render-direction: %w", &view.UnknownDirectionError{Name: renderDirection})
		}
		options.Direction = direction
	}
	shown, err := showOption()
	if err != nil {
		return view.Options{}, err
	}
	options.Show = shown
	unplaced, err := unplacedOption()
	if err != nil {
		return view.Options{}, err
	}
	options.Unplaced = unplaced
	compartments, err := compartmentsOption()
	if err != nil {
		return view.Options{}, err
	}
	options.Compartments = compartments
	roles, err := rolesOption()
	if err != nil {
		return view.Options{}, err
	}
	options.Roles = roles
	style, err := styleOption()
	if err != nil {
		return view.Options{}, err
	}
	options.Style = style
	return options, nil
}

// showOption is the optional notation elements -render-show names, each of
// which must be one there is; nil when none is named.
func showOption() (view.Shown, error) {
	shown, err := view.ParseShown(renderShow)
	if err != nil {
		return nil, fmt.Errorf("-render-show: %w", err)
	}
	return shown, nil
}

func renderPreference(flag, variable string) string {
	if flag != "" {
		return flag
	}
	return envvar.Lookup(variable)
}

func styleOption() (view.DrawingStyle, error) {
	name := renderPreference(renderStyle, "OPENSYSML_RENDER_STYLE")
	if name == "" {
		return "", nil
	}
	style, ok := view.ParseDrawingStyle(name)
	if !ok {
		return "", fmt.Errorf("-render-style: %w", &view.UnknownDrawingStyleError{Name: name})
	}
	return style, nil
}

// overlayOption is the overlay -render-overlay names, which must be one there
// is; none named draws the rendering's structure alone.
func overlayOption() (view.Overlay, error) {
	overlay, ok := view.ParseOverlay(renderOverlay)
	if !ok {
		return "", fmt.Errorf("-render-overlay: unknown overlay %q; -render-overlay takes %s", renderOverlay, view.OverlayNames())
	}
	return overlay, nil
}

// unplacedOption is the placement -render-unplaced names for the nodes a
// positioned drawing leaves unplaced, which must be one there is; none
// named is the default, leaving them undrawn.
func unplacedOption() (view.Unplaced, error) {
	if renderUnplaced == "" {
		return "", nil
	}
	unplaced, ok := view.ParseUnplaced(renderUnplaced)
	if !ok {
		return "", fmt.Errorf("-render-unplaced: %w", &view.UnknownUnplacedError{Name: renderUnplaced})
	}
	return unplaced, nil
}

// compartmentsOption is the folding -render-compartments names for a tree's
// owned members, which must be one there is; none named is the default,
// folding only the layout-less members of a positioned tree.
func compartmentsOption() (view.Compartments, error) {
	if renderCompartments == "" {
		return "", nil
	}
	compartments, ok := view.ParseCompartments(renderCompartments)
	if !ok {
		return "", fmt.Errorf("-render-compartments: %w", &view.UnknownCompartmentsError{Name: renderCompartments})
	}
	return compartments, nil
}

// rolesOption is the role drawing -render-roles names for the actors and subjects of cases, which must be
// one there is; none named is the default, a node for each role of each case.
func rolesOption() (view.Roles, error) {
	if renderRoles == "" {
		return "", nil
	}
	roles, ok := view.ParseRoles(renderRoles)
	if !ok {
		return "", fmt.Errorf("-render-roles: %w", &view.UnknownRolesError{Name: renderRoles})
	}
	return roles, nil
}

// loadRenderingModel loads and reports a model whose stdout is reserved for
// rendering artifacts.
func loadRenderingModel(files []string) (*repl.Session, error) {
	return loadArtifactModel(files, "nothing was rendered")
}

// loadArtifactModel loads and reports a model whose stdout is reserved for an
// artifact, `nothing` saying what a model that does not analyse cleanly
// leaves unwritten.
func loadArtifactModel(files []string, nothing string) (*repl.Session, error) {
	sess := newSession()
	report, err := sess.LoadPathsReport(files)
	if err != nil {
		return nil, err
	}
	writeLines(os.Stderr, report.Loaded)
	writeLines(os.Stderr, report.Found)
	writeLines(os.Stderr, report.Declared)
	if report.Errors {
		return nil, fmt.Errorf("%s did not analyse cleanly; %s", strings.Join(files, ", "), nothing)
	}
	// The objects -instantiate names are created first, so a document's queries
	// run over what the session holds under those names.
	for _, name := range modelChecks.instantiate {
		created, err := sess.InstantiateReport(name)
		if err != nil {
			return nil, err
		}
		writeLines(os.Stderr, created.Lines)
		if len(created.FeatureValueErrors) > 0 {
			writeLines(os.Stderr, created.FeatureValueErrors)
			return nil, fmt.Errorf("%s did not materialize cleanly; nothing was rendered", name)
		}
		if created.Bounded {
			fmt.Fprintf(os.Stderr, "%s: materialization is bounded; not every feature value was materialized\n", name)
		}
	}
	// The runs -record-run names are made and written into the model before a
	// document is rendered, so its queries see the records.
	for _, invocation := range modelChecks.records {
		verdict := modelChecks.record(sess, invocation)
		writeLines(os.Stderr, verdict.Lines)
		if verdict.Status != repl.VerdictHolds {
			return nil, fmt.Errorf("%s: the run was not recorded; %s", invocation, nothing)
		}
	}
	return sess, nil
}

// renderFilename is the file -render-all writes a view to: its qualified name with `::` as `.`, every
// unsafe byte as `%XX` (the first too under a Windows device-name stem), cut to fit, `~` and a hash when tagged, the extension.
func renderFilename(name string, form view.Form, tagged bool) string {
	var b strings.Builder
	for i := 0; i < len(name); i++ {
		switch c := name[i]; {
		case c == ':' && i+1 < len(name) && name[i+1] == ':':
			b.WriteByte('.')
			i++
		case c < 0x20 || c == 0x7f || strings.IndexByte(unsafeFilenameBytes, c) >= 0:
			fmt.Fprintf(&b, "%%%02X", c)
		default:
			b.WriteByte(c)
		}
	}
	encoded := b.String()
	if filename.DeviceStem(encoded) {
		encoded = fmt.Sprintf("%%%02X", encoded[0]) + encoded[1:]
	}
	return filename.Fit(encoded, renderExtension(form), '%', tagged)
}

// unsafeFilenameBytes are the printable bytes a rendering filename encodes: path separators,
// the drive colon, the encoding's own `%`, the `.` standing for `::`, and what Windows reserves.
const unsafeFilenameBytes = "/\\:%.<>\"|?*"

func renderExtension(form view.Form) string {
	switch form {
	case view.FormMermaid:
		return ".mmd"
	case view.FormMarkdown:
		return ".md"
	case view.FormDot:
		return ".dot"
	case view.FormPlantUML:
		return ".puml"
	case view.FormD2:
		return ".d2"
	case view.FormDrawio:
		return ".drawio"
	case view.FormCSV:
		return ".csv"
	case view.FormTSV:
		return ".tsv"
	default:
		return ".txt"
	}
}

// defaultRenderForm is the form -render writes where -render-form named none:
// the text form on a terminal, read by a person, and the machine-readable form
// of the kind rendered into a file or a pipe, read by a tool.
func defaultRenderForm(kind view.Kind, output string, terminal bool) view.Form {
	if output == "" && terminal {
		return view.FormText
	}
	return kind.MachineForm()
}

// artifactWidth is the width -render writes the text form to fit: view.WidthUnbounded
// into a file, so a saved artifact does not depend on the window it was written from.
func artifactWidth(output string, width int) int {
	if output != "" {
		return view.WidthUnbounded
	}
	return width
}

// terminalWidth is stdout's width, and view.WidthUnbounded where stdout is no
// terminal.
func terminalWidth() int {
	if width := terminalWidthOf(int(os.Stdout.Fd())); width > 0 {
		return width
	}
	return view.WidthUnbounded
}

// atStdoutTerminal reports whether the artifact is written to a terminal.
func atStdoutTerminal() bool { return isTerminal(int(os.Stdout.Fd())) }

// formList names the forms -render-form takes, as its help and errors spell them.
func formList() string { return view.FormNames(view.ViewForms()) }

// reportRenderNotices reports on stderr what the rendering says about itself: an empty
// artifact, every element it could not represent, and the nodes form leaves undrawn.
func reportRenderNotices(rendering *view.Rendering, form view.Form, options view.Options) {
	if rendering.Empty() {
		fmt.Fprintf(os.Stderr, "note: %s renders empty\n", rendering.View)
	}
	for _, notice := range slices.Concat(rendering.Notices, rendering.LaneNotices(options), omissionNotices(rendering, form, options)) {
		fmt.Fprintf(os.Stderr, "note: %s\n", notice)
	}
}

// omissionNotices are the notices of the nodes form leaves undrawn, each naming
// the flag that draws them; none when every node is drawn.
func omissionNotices(rendering *view.Rendering, form view.Form, options view.Options) []string {
	notices := rendering.OmissionNotices(form, options)
	for i, notice := range notices {
		notices[i] = notice + "; -render-unplaced strip draws them"
	}
	return notices
}

func reportRenderNoticesFrom(rendering *view.Rendering, name string) {
	if rendering.Empty() {
		fmt.Fprintf(os.Stderr, "%s: note: renders empty\n", name)
	}
	for _, notice := range rendering.Notices {
		fmt.Fprintf(os.Stderr, "%s: note: %s\n", name, notice)
	}
}

func reportRenderSkip(name, reason string) {
	reason = strings.TrimPrefix(reason, name+": ")
	fmt.Fprintf(os.Stderr, "%s: skipped: %s\n", name, reason)
}

// writeArtifact writes the rendering to -o, or to stdout when no file was named.
func writeArtifact(artifact string, form view.Form) error {
	out := []byte(view.Artifact(artifact))
	if outputPath == "" {
		_, err := os.Stdout.Write(out)
		return err
	}
	return writeArtifactFile(outputPath, artifact, form)
}

func writeArtifactFile(path, artifact string, form view.Form) error {
	return writeOutputFile(path, []byte(view.Artifact(artifact)), string(form))
}

// writeOutputFile writes an artifact to path and reports it on stderr, `what`
// naming its form.
func writeOutputFile(path string, out []byte, what string) error {
	replaced, err := export.WriteFile(path, out)
	if err != nil {
		return err
	}
	suffix := ""
	if replaced {
		suffix = ", replaced the existing file"
	}
	fmt.Fprintf(os.Stderr, "wrote %s (%s, %d bytes%s)\n", path, what, len(out), suffix)
	return nil
}
