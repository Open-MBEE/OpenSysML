package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/exec/runtrace"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/repl"
	"github.com/Open-MBEE/OpenSysML/internal/ir/view"
)

type runRenderTarget struct {
	kind runtrace.Kind
	path string
	form view.Form
}

func runRenderModeMisuse() string {
	switch {
	case len(renderRuns) == 0:
		return "-render-run needs a value of the form <timeline|sequence>=<path>"
	case modelChecks.machine() && renderRunWritesStdout():
		return "-render-run cannot write to stdout with -json or a -format document; name a file for the rendering"
	case flagGiven("compare-results"):
		return "-render-run cannot be combined with -compare-results"
	case len(modelChecks.actions) == 0 && len(modelChecks.states) == 0 && !modelChecks.advance.given:
		return "-render-run needs -action, -state or -advance to record a behavior run"
	case schedule.text == "explore":
		return "-render-run cannot render -schedule explore; render one declared or replayed run"
	case engine.text == "check" || engine.text == "smt" || engine.text == "all":
		return "-render-run cannot render -engine check, smt or all; run one behavior schedule"
	case modelChecks.runs.given || flagGiven("runs"):
		return "-render-run cannot be combined with -runs"
	case len(modelChecks.sweeps) > 0 || modelChecks.samples.given || flagGiven("sweep") || flagGiven("samples"):
		return "-render-run cannot be combined with -sweep or -samples"
	case len(modelChecks.records) > 0 || flagGiven("record-run"):
		return "-render-run cannot be combined with -record-run"
	case flagGiven("render") || renderView != "" || flagGiven("render-all") || renderAllDir != "":
		return "-render-run cannot be combined with -render or -render-all"
	case flagGiven(renderDocumentFlag) || renderDoc != "" || flagGiven("render-documents") || renderDocsDir != "":
		return "-render-run cannot be combined with -render-document or -render-documents"
	case flagGiven("convert") || convertFormat != "" || flagGiven("migrate") || migrateFormat != "":
		return "-render-run cannot be combined with -convert or -migrate"
	case flagGiven("query") || queryText != "":
		return "-render-run cannot be combined with -query"
	case outputPath != "":
		return "-render-run names each output path; do not combine it with -output"
	case renderPalette != "" || renderStyle != "" || renderPorts != "" || renderLines != "" || renderDirection != "" || renderUnplaced != "" || renderCompartments != "" || renderRoles != "":
		return "-render-palette, -render-style, -render-ports, -render-lines, -render-direction, -render-unplaced, -render-compartments and -render-roles apply to model renderings, not -render-run"
	}
	return ""
}

func renderRunWritesStdout() bool {
	for _, value := range renderRuns {
		_, path, ok := strings.Cut(value, "=")
		if ok && path == "-" {
			return true
		}
	}
	return false
}

func runRenderTargetsFromFlags() ([]runRenderTarget, error) {
	targets := make([]runRenderTarget, 0, len(renderRuns))
	for _, value := range renderRuns {
		kindText, path, ok := strings.Cut(value, "=")
		if !ok || kindText == "" || path == "" {
			return nil, fmt.Errorf("-render-run takes <timeline|sequence>=<path>, not %q", value)
		}
		kind, ok := runtrace.ParseKind(kindText)
		if !ok {
			return nil, fmt.Errorf("unknown -render-run kind %q; want %s", kindText, strings.Join(runRenderKindNames(), ", "))
		}
		form := view.Form(renderForm)
		if renderForm == "" {
			if path == "-" {
				form = view.FormText
			} else {
				var found bool
				form, found = runRenderFormFromPath(path)
				if !found {
					return nil, fmt.Errorf("-render-run path %q has no recognized form extension; use -render-form text, mermaid, plantuml, svg or svg-animated", path)
				}
			}
		} else if !slices.Contains(view.Forms(), form) {
			return nil, fmt.Errorf("unknown rendering form %q; -render-form takes %s", renderForm, view.FormNames(view.Forms()))
		}
		probe := &view.Rendering{Kind: runRenderViewKind(kind), Run: true}
		if _, err := probe.WriteWith(form, view.Options{Links: view.Links{Template: renderLink}}); err != nil {
			return nil, fmt.Errorf("-render-run %s: %w", kind, err)
		}
		targets = append(targets, runRenderTarget{kind: kind, path: path, form: form})
	}
	return targets, nil
}

func runRenderKindNames() []string {
	kinds := runtrace.Kinds()
	names := make([]string, len(kinds))
	for i, kind := range kinds {
		names[i] = string(kind)
	}
	return names
}

func runRenderViewKind(kind runtrace.Kind) view.Kind {
	if kind == runtrace.KindTimeline {
		return view.KindTimeline
	}
	return view.KindSequence
}

func runRenderFormFromPath(path string) (view.Form, bool) {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".mmd", ".mermaid":
		return view.FormMermaid, true
	case ".puml", ".plantuml":
		return view.FormPlantUML, true
	case ".txt":
		return view.FormText, true
	case ".dot", ".gv":
		return view.FormDot, true
	case ".svg":
		return view.FormSVG, true
	default:
		return "", false
	}
}

func finishRunCheck(rep *reporter, sess *repl.Session) int {
	status := rep.finish()
	if len(renderRuns) == 0 {
		return status
	}
	targets, err := runRenderTargetsFromFlags()
	if err != nil {
		fmt.Fprintln(os.Stderr, errPrefix, err)
		return 2
	}
	var sites view.Sites
	if renderLink != "" || slices.ContainsFunc(targets, func(t runRenderTarget) bool { return t.form == view.FormDrawio }) {
		sites, err = sess.ViewSites()
		if err != nil {
			fmt.Fprintln(os.Stderr, errPrefix, err)
			return 2
		}
	}
	ctx, done := stopping.toolContext()
	defer done()
	for _, target := range targets {
		rendering, err := sess.RunTraceRendering(target.kind, renderLimit)
		if err != nil {
			fmt.Fprintln(os.Stderr, errPrefix, err)
			return 2
		}
		artifact, err := rendering.WriteWithContext(ctx, target.form, view.Options{
			Width: artifactWidth(target.path, terminalWidth()),
			Links: view.Links{Template: renderLink, Sites: sites},
		})
		if err != nil {
			fmt.Fprintln(os.Stderr, errPrefix, err)
			return 2
		}
		name := "run " + string(target.kind)
		reportRenderNoticesFrom(rendering, name)
		if target.path == "-" {
			if err := writeArtifact(artifact, target.form); err != nil {
				fmt.Fprintln(os.Stderr, errPrefix, err)
				return 2
			}
		} else if err := writeArtifactFile(target.path, artifact, target.form); err != nil {
			fmt.Fprintln(os.Stderr, errPrefix, err)
			return 2
		}
	}
	return status
}
