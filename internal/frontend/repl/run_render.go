package repl

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/exec/runtrace"
	"github.com/Open-MBEE/OpenSysML/internal/ir/view"
)

const (
	errorPrefix = "error: "
)

func runViewKind(kind runtrace.Kind) view.Kind {
	if kind == runtrace.KindTimeline {
		return view.KindTimeline
	}
	return view.KindSequence
}

type renderRunArgs struct {
	kind  runtrace.Kind
	form  view.Form
	links view.Links
	limit int
}

func (s *Session) parseRenderRunArgs(args []string) (renderRunArgs, []string) {
	if len(args) < 1 || len(args) > 4 {
		return renderRunArgs{}, s.usage(renderRunUsage)
	}
	kind, ok := runtrace.ParseKind(args[0])
	if !ok {
		return renderRunArgs{}, s.usage(fmt.Sprintf("unknown run rendering %q; want timeline or sequence; %s", args[0], renderRunUsage))
	}
	parsed := renderRunArgs{kind: kind, form: view.FormText}
	formSet := false
	linkSet := false
	for _, arg := range args[1:] {
		if value, ok := strings.CutPrefix(arg, "limit="); ok {
			if parsed.limit != 0 {
				return renderRunArgs{}, s.usage(renderRunUsage)
			}
			n, err := strconv.Atoi(value)
			if err != nil || n < 1 {
				return renderRunArgs{}, s.usage(fmt.Sprintf("limit must be a positive count, not %q; %s", value, renderRunUsage))
			}
			parsed.limit = n
			continue
		}
		if strings.HasPrefix(arg, "link=") {
			if linkSet {
				return renderRunArgs{}, s.usage(renderRunUsage)
			}
			parsed.links.Template = strings.TrimPrefix(arg, "link=")
			if err := view.ParseLinkTemplate(parsed.links.Template); err != nil {
				return renderRunArgs{}, s.usage(err.Error() + "; " + renderRunUsage)
			}
			linkSet = true
			continue
		}
		if formSet {
			return renderRunArgs{}, s.usage(renderRunUsage)
		}
		parsed.form = view.Form(arg)
		if !slices.Contains(view.Forms(), parsed.form) {
			return renderRunArgs{}, s.usage(fmt.Sprintf("unknown form %q; %s", arg, renderRunUsage))
		}
		formSet = true
	}
	return parsed, nil
}

func (s *Session) renderRun(parsed renderRunArgs) (Rendered, error) {
	if _, err := (&view.Rendering{Kind: runViewKind(parsed.kind), Run: true}).WriteWith(parsed.form, view.Options{Links: parsed.links}); err != nil {
		return Rendered{}, err
	}
	rendering, err := s.runTraceRendering(parsed.kind, parsed.limit)
	if errors.Is(err, runtrace.ErrNoTrace) {
		return Rendered{}, errors.New("the session records no trace; %trace on or %trace record before the run")
	}
	if err != nil {
		return Rendered{}, err
	}
	options := view.Options{Width: s.renderWidth, Links: parsed.links}
	if parsed.links.Template != "" {
		renderer, err := s.viewRenderer()
		if err != nil {
			return Rendered{}, err
		}
		options.Links.Sites = renderer.Sites(s.sessionLocator(false))
	}
	lines, err := artifactLines(rendering, parsed.form, options)
	if err != nil {
		return Rendered{}, err
	}
	return Rendered{Form: parsed.form, Lines: lines}, nil
}

func (s *Session) metaRenderRun(args []string) ([]string, bool, error) {
	parsed, usage := s.parseRenderRunArgs(args)
	if usage != nil {
		return usage, false, nil
	}
	rendered, err := s.renderRun(parsed)
	if err != nil {
		return []string{errorPrefix + err.Error()}, false, nil
	}
	return rendered.Lines, false, nil
}

// RenderRun runs %render-run with its arguments for a front end showing rich
// output: the form that was written and its lines. A usage problem is a
// *UsageError holding what the prompt prints; a run that could not be rendered
// is an error.
func (s *Session) RenderRun(args []string) (Rendered, error) {
	defer s.enter()()
	parsed, usage := s.parseRenderRunArgs(args)
	if usage != nil {
		return Rendered{}, &UsageError{Lines: usage}
	}
	return s.renderRun(parsed)
}

// RunTraceRendering renders the trace the session recorded so far, drawing at
// most limit spans or messages; 0 draws runtrace.DefaultLimit.
func (s *Session) RunTraceRendering(kind runtrace.Kind, limit int) (*view.Rendering, error) {
	defer s.enter()()
	return s.runTraceRendering(kind, limit)
}

func (s *Session) runTraceRendering(kind runtrace.Kind, limit int) (*view.Rendering, error) {
	trace := s.trace
	var until float64
	if s.rtCtx != nil {
		if trace == nil {
			trace = s.rtCtx.Trace()
		}
		until = s.rtCtx.Clock().Now()
	}
	return runtrace.Render(kind, trace, runtrace.Options{Label: s.runTraceLabel, Until: until, Limit: limit})
}
