package identity

import (
	"bytes"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/diag"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/lexer"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// InsertInBody places texts at the head of a body: on their own lines when the
// members have theirs, before the first member otherwise, alone if none.
func InsertInBody(content []byte, body source.Span, texts []string) []diag.Edit {
	open, closeAt := body.Offset, body.End()-1
	anchor, ownLine, hasMember := bodyAnchor(content, open, closeAt)
	if !hasMember {
		interior := source.Span{Offset: open + 1, Len: closeAt - open - 1}
		joined := " " + strings.Join(texts, " ") + " "
		if strings.TrimSpace(string(content[open+1:closeAt])) == "" {
			return []diag.Edit{diag.Replace(interior, joined)}
		}
		return []diag.Edit{diag.Insert(open+1, strings.TrimRight(joined, " "))}
	}
	edits := make([]diag.Edit, 0, len(texts))
	for _, text := range texts {
		if ownLine {
			edits = append(edits, diag.InsertLine(anchor, text))
		} else {
			edits = append(edits, diag.Insert(anchor, text+" "))
		}
	}
	return edits
}

// bodyAnchor is where a member-bearing body starts: the first token (notes
// included) opening its own line, else the first member on the brace's line.
func bodyAnchor(content []byte, open, closeAt int) (anchor int, ownLine, hasMember bool) {
	first := firstTokenOffset(content, open+1, closeAt)
	if first < 0 {
		return 0, false, false
	}
	lx := lexer.New(source.New("", content[open+1:first]))
	for tok := lx.Next(); tok.Kind != lexer.EOF; tok = lx.Next() {
		if tok.Kind == lexer.Whitespace {
			continue
		}
		if off := open + 1 + tok.Span.Offset; bytes.Contains(content[open+1:off], []byte{'\n'}) {
			return off, true, true
		}
	}
	return first, bytes.Contains(content[open+1:first], []byte{'\n'}), true
}

// BodyOf spans the braces of the body a declaration ends in; hasBody is false
// for one ending in a semicolon or whose body is not closed.
func BodyOf(content []byte, decl source.Span) (body source.Span, hasBody bool) {
	tokens := lexer.TokensIn(content, decl)
	if len(tokens) == 0 {
		return source.Span{}, false
	}
	last := tokens[len(tokens)-1]
	if last.Kind != lexer.RBrace {
		return source.Span{Offset: decl.Offset, Len: last.Span.End() - decl.Offset}, false
	}
	depth := 0
	for i := len(tokens) - 1; i >= 0; i-- {
		switch tokens[i].Kind {
		case lexer.RBrace:
			depth++
		case lexer.LBrace:
			depth--
			if depth == 0 {
				open := tokens[i].Span.Offset
				return source.Span{Offset: open, Len: last.Span.End() - open}, true
			}
		}
	}
	return source.Span{}, false
}

// firstTokenOffset is the offset of the first token in [from, to), or -1 when
// only trivia lies there.
func firstTokenOffset(content []byte, from, to int) int {
	tokens := lexer.TokensIn(content, source.Span{Offset: from, Len: to - from})
	if len(tokens) == 0 {
		return -1
	}
	return tokens[0].Span.Offset
}
