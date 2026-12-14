package lsp

import (
	"cmp"
	"context"
	"slices"

	"go.lsp.dev/protocol"
	"go.lsp.dev/uri"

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
	return s.foldingRangesIn(params.TextDocument.URI, allLines), nil
}

// foldingRangesIn answers the document's folding ranges lying wholly within w.
func (s *Server) foldingRangesIn(docURI uri.URI, w lineWindow) []protocol.FoldingRange {
	doc := s.document(uriToName(docURI))
	if doc == nil {
		return nil
	}
	return foldingRanges(positionsOf(doc), s.foldingClient(), w)
}

// fold is one foldable region: the offsets it hides between, and how deeply it nests.
type fold struct {
	start, end int
	kind       protocol.FoldingRangeKind
	depth      int
}

// foldingRanges lexes the content and returns its folds within w in document order,
// at most one a line, the outermost kept when they exceed the client's limit.
func foldingRanges(pos positions, client foldingClient, w lineWindow) []protocol.FoldingRange {
	out := []protocol.FoldingRange{}
	var depths []int
	startLines := map[uint32]bool{}
	for _, f := range collectFolds(pos.content) {
		start, end := pos.position(f.start), pos.position(f.end)
		if !w.has(int(start.Line)) || !w.has(int(end.Line)) {
			continue
		}
		if client.lineOnly && f.kind == "" && end.Line > 0 {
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
		depths = append(depths, f.depth)
	}
	return limitFolds(out, depths, client.limit)
}

// limitFolds keeps at most limit ranges in their order, dropping the most deeply
// nested first; depths[i] is how deeply ranges[i] nests.
func limitFolds(ranges []protocol.FoldingRange, depths []int, limit int) []protocol.FoldingRange {
	if limit <= 0 || len(ranges) <= limit {
		return ranges
	}
	order := make([]int, len(ranges))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int { return cmp.Compare(depths[a], depths[b]) })
	order = order[:limit]
	slices.Sort(order)
	kept := make([]protocol.FoldingRange, 0, limit)
	for _, i := range order {
		kept = append(kept, ranges[i])
	}
	return kept
}

// collectFolds scans the tokens for bodies, comments, note runs and import runs,
// ordered by where each starts with an enclosing fold before the ones inside it.
func collectFolds(content []byte) []fold {
	var folds []fold
	var open []int // offsets just after each unclosed `{`
	notes := run{kind: protocol.FoldingRangeKindComment}
	imports := importScan{run: run{kind: protocol.FoldingRangeKindImports}, body: -1}
	statementStart := true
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
		folds = imports.token(folds, tok, depth, statementStart)
		switch tok.Kind {
		case lexer.LBrace:
			open = append(open, tok.Span.End())
		case lexer.RBrace:
			folds, open = closeBody(folds, open, tok.Span.Offset)
		}
		if endsStatement(tok.Kind) {
			statementStart, imports.inside = true, false
		} else {
			statementStart = statementStart && isVisibility(tok) && !imports.inside
		}
	}
	folds = imports.run.flush(notes.flush(folds))
	slices.SortStableFunc(folds, func(a, b fold) int {
		return cmp.Or(cmp.Compare(a.start, b.start), cmp.Compare(b.end, a.end))
	})
	return folds
}

// closeBody folds the innermost open body, which ends at the `}` at offset end.
func closeBody(folds []fold, open []int, end int) ([]fold, []int) {
	n := len(open)
	if n == 0 {
		return folds, open
	}
	return append(folds, fold{open[n-1], end, "", n - 1}), open[:n-1]
}

// endsStatement reports whether the next token starts a statement: a comment
// body ends the comment or documentation it belongs to, as a brace or `;` does.
func endsStatement(kind lexer.Kind) bool {
	switch kind {
	case lexer.LBrace, lexer.RBrace, lexer.Semicolon, lexer.RegularComment:
		return true
	}
	return false
}

// importScan follows the run of adjacent imports the scan is in.
type importScan struct {
	run    run
	inside bool // within an import statement
	body   int  // depth of the `{` of the import's body, when inside one, else -1
}

// token takes the next token, at depth open bodies, into the run or ends the run.
func (i *importScan) token(folds []fold, tok lexer.Token, depth int, statementStart bool) []fold {
	switch {
	case i.body >= 0:
		// An import's body belongs to the import, so the run goes on past it.
		if tok.Kind == lexer.RBrace && i.body == depth-1 {
			i.run.extend(tok.Span.Offset, tok.Span.End(), i.run.depth)
			i.body = -1
		}
	case tok.Kind == lexer.RBrace:
		// The enclosing body ends here, and with it any import still open.
		return i.run.flush(folds)
	case statementStart && tok.Kind == lexer.Keyword && tok.KeywordID == "import":
		i.inside = true
		i.run.extend(tok.Span.Offset, tok.Span.End(), depth)
		i.run.members++
	case i.inside:
		i.run.extend(tok.Span.Offset, tok.Span.End(), depth)
		if tok.Kind == lexer.LBrace {
			i.body = depth
			i.run.bodied = true
		}
	case !(statementStart && isVisibility(tok)):
		return i.run.flush(folds)
	}
	return folds
}

// run accumulates adjacent tokens of one kind into a single fold.
type run struct {
	kind       protocol.FoldingRangeKind
	start, end int
	depth      int
	active     bool
	members    int  // the imports in a run of imports
	bodied     bool // whether one of them has a `{ }` body
}

// extend adds [start, end) to the run, opening it at start when it is empty.
func (r *run) extend(start, end, depth int) {
	if !r.active {
		r.start, r.depth, r.active = start, depth, true
	}
	r.end = end
}

// flush appends the run's fold, if it has one, and empties the run. A lone import
// with a body has none: it folds as its body, which leaves the closing brace in view.
func (r *run) flush(folds []fold) []fold {
	if r.active && !(r.members == 1 && r.bodied) {
		folds = append(folds, fold{r.start, r.end, r.kind, r.depth})
	}
	r.active, r.members, r.bodied = false, 0, false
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
