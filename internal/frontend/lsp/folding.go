package lsp

import (
	"cmp"
	"context"
	"slices"

	"go.lsp.dev/protocol"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/lexer"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// foldingClient is what the client said of the folding ranges it accepts.
type foldingClient struct {
	// lineOnly: the client folds whole lines and ignores the characters.
	lineOnly bool
	// limit is the most ranges the client keeps; zero is no limit.
	limit int
}

// clientFolding reads the folding-range capabilities the client advertised.
func clientFolding(caps protocol.ClientCapabilities) foldingClient {
	if caps.TextDocument == nil || caps.TextDocument.FoldingRange == nil {
		return foldingClient{}
	}
	var out foldingClient
	if only := caps.TextDocument.FoldingRange.LineFoldingOnly; only != nil {
		out.lineOnly = *only
	}
	if limit := caps.TextDocument.FoldingRange.RangeLimit; limit != nil {
		out.limit = int(*limit)
	}
	return out
}

// setFolding records the client's folding-range capabilities.
func (s *Server) setFolding(client foldingClient) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.folding = client
}

// foldingClient returns the client's folding-range capabilities.
func (s *Server) foldingClient() foldingClient {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.folding
}

// FoldingRanges answers a document's folding ranges: every `{ }` body, comment and
// run of line notes or imports that spans more than one line.
func (s *Server) FoldingRanges(ctx context.Context, params *protocol.FoldingRangeParams) ([]protocol.FoldingRange, error) {
	doc := s.document(uriToName(params.TextDocument.URI))
	if doc == nil {
		return nil, nil
	}
	return foldingRanges(positionsOf(doc), s.foldingClient()), nil
}

// fold is one foldable region: the offsets it hides between, and how deeply it nests.
type fold struct {
	start, end int
	kind       protocol.FoldingRangeKind
	depth      int
}

// foldingRanges lexes the content and returns its folds in document order, at most
// one a line, the outermost kept when the client's limit is exceeded.
func foldingRanges(pos positions, client foldingClient) []protocol.FoldingRange {
	out := []protocol.FoldingRange{}
	startLines := map[uint32]bool{}
	for _, f := range limitFolds(collectFolds(pos.content), client.limit) {
		start, end := pos.position(f.start), pos.position(f.end)
		if client.lineOnly && f.kind == "" {
			// The line of the closing brace stays visible under the folded body.
			end = protocol.Position{Line: end.Line - 1}
		}
		if end.Line <= start.Line || startLines[start.Line] {
			continue
		}
		startLines[start.Line] = true
		r := protocol.FoldingRange{StartLine: start.Line, EndLine: end.Line, Kind: f.kind}
		if !client.lineOnly {
			r.StartCharacter, r.EndCharacter = &start.Character, &end.Character
		}
		out = append(out, r)
	}
	return out
}

// limitFolds keeps at most limit folds, dropping the most deeply nested first.
func limitFolds(folds []fold, limit int) []fold {
	if limit <= 0 || len(folds) <= limit {
		return folds
	}
	byDepth := slices.Clone(folds)
	slices.SortStableFunc(byDepth, func(a, b fold) int { return cmp.Compare(a.depth, b.depth) })
	kept := byDepth[:limit]
	slices.SortStableFunc(kept, func(a, b fold) int { return cmp.Compare(a.start, b.start) })
	return kept
}

// collectFolds scans the tokens for bodies, comments, note runs and import runs,
// ordered by where each starts with an enclosing fold before the ones inside it.
func collectFolds(content []byte) []fold {
	var folds []fold
	var open []int // offsets just after each unclosed `{`
	notes := run{kind: protocol.FoldingRangeKindComment}
	imports := run{kind: protocol.FoldingRangeKindImports}
	statementStart, inImport := true, false
	lx := lexer.New(source.New("", content))
	prevEnd := 0
	for {
		tok := lx.Next()
		if tok.Kind == lexer.EOF {
			break
		}
		gap := content[prevEnd:tok.Span.Offset]
		prevEnd = tok.Span.End()
		depth := len(open)
		switch tok.Kind {
		case lexer.Whitespace:
			prevEnd = tok.Span.Offset
			continue
		case lexer.SLNote:
			if lineBreaks(gap) > 0 || !ownLine(content, tok.Span.Offset) {
				folds = notes.flush(folds)
			}
			if ownLine(content, tok.Span.Offset) {
				notes.extend(tok.Span.Offset, trimLineEnd(content, tok.Span), depth)
			}
			continue
		case lexer.MLNote, lexer.RegularComment:
			folds = notes.flush(folds)
			folds = append(folds, fold{tok.Span.Offset, tok.Span.End(), protocol.FoldingRangeKindComment, depth})
			if tok.Kind == lexer.MLNote {
				continue
			}
		}
		folds = notes.flush(folds)
		startsImport := statementStart && tok.Kind == lexer.Keyword && tok.KeywordID == "import"
		if startsImport {
			inImport = true
			imports.extend(tok.Span.Offset, tok.Span.End(), depth)
		} else if inImport {
			imports.extend(tok.Span.Offset, tok.Span.End(), depth)
		} else if !(statementStart && isVisibility(tok)) {
			folds = imports.flush(folds)
		}
		switch tok.Kind {
		case lexer.LBrace:
			open = append(open, tok.Span.End())
			statementStart, inImport = true, false
		case lexer.RBrace:
			folds = imports.flush(folds)
			if n := len(open); n > 0 {
				folds = append(folds, fold{open[n-1], tok.Span.Offset, "", n - 1})
				open = open[:n-1]
			}
			statementStart, inImport = true, false
		case lexer.Semicolon:
			statementStart, inImport = true, false
		case lexer.RegularComment:
			// A comment body ends the comment or documentation it belongs to.
			statementStart, inImport = true, false
		default:
			statementStart = statementStart && isVisibility(tok) && !inImport
		}
	}
	folds = imports.flush(notes.flush(folds))
	slices.SortStableFunc(folds, func(a, b fold) int {
		return cmp.Or(cmp.Compare(a.start, b.start), cmp.Compare(b.end, a.end))
	})
	return folds
}

// run accumulates adjacent tokens of one kind into a single fold.
type run struct {
	kind       protocol.FoldingRangeKind
	start, end int
	depth      int
	active     bool
}

// extend adds [start, end) to the run, opening it at start when it is empty.
func (r *run) extend(start, end, depth int) {
	if !r.active {
		r.start, r.depth, r.active = start, depth, true
	}
	r.end = end
}

// flush appends the run's fold, if it has one, and empties the run.
func (r *run) flush(folds []fold) []fold {
	if r.active {
		folds = append(folds, fold{r.start, r.end, r.kind, r.depth})
		r.active = false
	}
	return folds
}

// isVisibility reports a visibility keyword, which may precede `import`.
func isVisibility(tok lexer.Token) bool {
	if tok.Kind != lexer.Keyword {
		return false
	}
	switch tok.KeywordID {
	case "public", "private", "protected":
		return true
	}
	return false
}

// lineBreaks counts the newlines in b.
func lineBreaks(b []byte) int {
	n := 0
	for _, c := range b {
		if c == '\n' {
			n++
		}
	}
	return n
}

// ownLine reports whether only blanks precede offset on its line.
func ownLine(content []byte, offset int) bool {
	for i := offset - 1; i >= 0 && content[i] != '\n'; i-- {
		if content[i] != ' ' && content[i] != '\t' && content[i] != '\r' {
			return false
		}
	}
	return true
}

// trimLineEnd is the end of a line note's span without its line terminator.
func trimLineEnd(content []byte, sp source.Span) int {
	end := sp.End()
	for end > sp.Offset && (content[end-1] == '\n' || content[end-1] == '\r') {
		end--
	}
	return end
}
