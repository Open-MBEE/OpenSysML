package lexer

import "github.com/Open-MBEE/OpenSysML/internal/syntax/source"

// TokensIn lexes the text of span, trivia dropped, with spans in content offsets.
func TokensIn(content []byte, span source.Span) []Token {
	end := span.End()
	if span.Offset < 0 || end > len(content) || span.Offset >= end {
		return nil
	}
	lx := New(source.New("", content[span.Offset:end]))
	var out []Token
	for {
		tok := lx.Next()
		if tok.Kind == EOF {
			return out
		}
		if tok.IsTrivia() {
			continue
		}
		tok.Span.Offset += span.Offset
		out = append(out, tok)
	}
}
