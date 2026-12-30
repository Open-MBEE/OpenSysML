// Copyright 2025 Open‐MBEE Foundation. All rights reserved.
// Use of this source code is governed by the LICENSE file.

// Package syntax serves the purely syntactic RPCs a WebAssembly build can
// answer without a symbol table or a standard library: parsing content for its
// syntax diagnostics, reformatting it, and classifying its lexical tokens. It
// is stateless — a call carries everything it needs — and its diagnostic shape
// is the protojson Diagnostic the gRPC service answers with.
package syntax

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"

	"github.com/Open-MBEE/OpenSysML/internal/frontend/jsonrpc"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/diag"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/format"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/semtok"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// Diagnostic is the Diagnostic message under the protojson field names.
type Diagnostic struct {
	Severity string          `json:"severity,omitempty"`
	Message  string          `json:"message,omitempty"`
	Span     *Span           `json:"span,omitempty"`
	Code     string          `json:"code,omitempty"`
	Fixes    []DiagnosticFix `json:"fixes,omitempty"`
}

// DiagnosticFix is a suggested set of source edits.
type DiagnosticFix struct {
	Title     string           `json:"title,omitempty"`
	Preferred bool             `json:"preferred,omitempty"`
	Edits     []DiagnosticEdit `json:"edits,omitempty"`
}

// DiagnosticEdit replaces a source span with new text.
type DiagnosticEdit struct {
	Span    *Span  `json:"span,omitempty"`
	NewText string `json:"newText,omitempty"`
}

// Span is the Span message: the file and its start and end line/column.
type Span struct {
	File      string `json:"file,omitempty"`
	StartLine int32  `json:"startLine,omitempty"`
	StartCol  int32  `json:"startCol,omitempty"`
	EndLine   int32  `json:"endLine,omitempty"`
	EndCol    int32  `json:"endCol,omitempty"`
}

// int32Clamp narrows a line or column number to the proto's int32, saturating
// rather than wrapping: a position past 2^31 would otherwise be reported as a
// negative one.
func int32Clamp(n int) int32 {
	if n > math.MaxInt32 {
		return math.MaxInt32
	}
	if n < math.MinInt32 {
		return math.MinInt32
	}
	return int32(n)
}

// SpanOf converts a byte span of sf to the Span message, in lines and columns.
func SpanOf(sf *source.SourceFile, span source.Span) *Span {
	if sf == nil {
		return nil
	}
	li := sf.Lines()
	start := li.PosAt(span.Offset)
	end := li.PosAt(span.End())
	return &Span{
		File:      sf.Name(),
		StartLine: int32Clamp(start.Line),
		StartCol:  int32Clamp(start.Col),
		EndLine:   int32Clamp(end.Line),
		EndCol:    int32Clamp(end.Col),
	}
}

// FromDiag converts a diag.Diagnostic to the Diagnostic message.
func FromDiag(d diag.Diagnostic, sf *source.SourceFile) *Diagnostic {
	return &Diagnostic{
		Severity: d.Severity.String(),
		Message:  d.Message,
		Code:     d.Code,
		Span:     SpanOf(sf, d.Span),
		Fixes:    diagnosticFixes(d.Fixes, sf),
	}
}

// ParserDiagnostic converts a parser error to the Diagnostic message.
func ParserDiagnostic(d parser.Diagnostic, sf *source.SourceFile) *Diagnostic {
	return &Diagnostic{
		Severity: "error", // Parser diagnostics are always errors
		Message:  d.Message,
		Code:     d.ErrorCode(),
		Span:     SpanOf(sf, d.Span),
		Fixes:    diagnosticFixes(d.Fixes, sf),
	}
}

func diagnosticFixes(fixes []diag.Fix, sf *source.SourceFile) []DiagnosticFix {
	if sf == nil || len(fixes) == 0 {
		return nil
	}
	out := make([]DiagnosticFix, 0, len(fixes))
	for _, fix := range fixes {
		item := DiagnosticFix{Title: fix.Title, Preferred: fix.Preferred}
		for _, edit := range fix.Edits {
			span, text := edit.RenderIn(sf)
			item.Edits = append(item.Edits, DiagnosticEdit{Span: SpanOf(sf, span), NewText: text})
		}
		out = append(out, item)
	}
	return out
}

// The request and response messages of the methods sysml-syntax serves, shaped
// as the protojson of the gRPC calls they mirror: Parse is ParseFile on inline
// content, Format is a sysml→sysml Convert, and Tokens is the LSP
// SemanticTokens answer with its legend.

type parseRequest struct {
	Content  string `json:"content,omitempty"`
	Language string `json:"language,omitempty"`
}

type parseResponse struct {
	Diagnostics []*Diagnostic `json:"diagnostics,omitempty"`
}

type formatRequest struct {
	Content              string `json:"content,omitempty"`
	Language             string `json:"language,omitempty"`
	TolerateSyntaxErrors bool   `json:"tolerateSyntaxErrors,omitempty"`
	KeepLineBreaks       bool   `json:"keepLineBreaks,omitempty"`
	// The layout the caller resolved, from an .editorconfig or its own
	// settings: this service has no file system to look one up in. Zero values
	// are the formatter's defaults; lineEnding is "lf", "crlf" or "cr".
	IndentWidth    int    `json:"indentWidth,omitempty"`
	UseTabs        bool   `json:"useTabs,omitempty"`
	LineEnding     string `json:"lineEnding,omitempty"`
	NoFinalNewline bool   `json:"noFinalNewline,omitempty"`
}

// layout is the formatter options the request asks for.
func (req formatRequest) layout() (format.Options, error) {
	out := format.Options{
		IndentWidth:     req.IndentWidth,
		UseTabs:         req.UseTabs,
		BreakStatements: !req.KeepLineBreaks,
		NoFinalNewline:  req.NoFinalNewline,
	}
	switch req.LineEnding {
	case "":
	case "lf":
		out.LineEnding = "\n"
	case "crlf":
		out.LineEnding = "\r\n"
	case "cr":
		out.LineEnding = "\r"
	default:
		return out, fmt.Errorf("lineEnding is lf, crlf or cr, not %q", req.LineEnding)
	}
	if req.IndentWidth < 0 || req.IndentWidth > maxIndentWidth {
		return out, fmt.Errorf("indentWidth is between 1 and %d, not %d", maxIndentWidth, req.IndentWidth)
	}
	return out, nil
}

// maxIndentWidth bounds a request's indentWidth, which sizes every line's indent.
const maxIndentWidth = 64

type formatResponse struct {
	Content     string        `json:"content,omitempty"`
	Diagnostics []*Diagnostic `json:"diagnostics,omitempty"`
	Error       string        `json:"error,omitempty"`
}

type tokensRequest struct {
	Content  string `json:"content,omitempty"`
	Language string `json:"language,omitempty"`
}

type tokensResponse struct {
	Legend legend   `json:"legend"`
	Data   []uint32 `json:"data"`
}

// legend is the SemanticTokensLegend: the token types and modifiers in the
// order an encoded token indexes them by.
type legend struct {
	TokenTypes     []string `json:"tokenTypes"`
	TokenModifiers []string `json:"tokenModifiers"`
}

// contentName names a document a request sent inline, as the gRPC calls name
// one: its diagnostics are reported against it.
const contentName = "<content>"

// Call runs the method named on params, the protojson request body, and returns
// the response body. A name the package does not serve is refused
// Unimplemented, and a request that does not decode InvalidArgument.
func Call(ctx context.Context, method string, params []byte) (result []byte, err error) {
	defer func() {
		if r := recover(); r != nil {
			result = nil
			err = jsonrpc.Errorf(jsonrpc.CodeInternal, "internal error in %s: %v", method, r)
		}
	}()
	switch method {
	case "Parse":
		var req parseRequest
		if err := jsonrpc.Decode(params, &req); err != nil {
			return nil, err
		}
		return parse(&req)
	case "Format":
		var req formatRequest
		if err := jsonrpc.Decode(params, &req); err != nil {
			return nil, err
		}
		return formatDocument(&req)
	case "Tokens":
		var req tokensRequest
		if err := jsonrpc.Decode(params, &req); err != nil {
			return nil, err
		}
		return tokens(&req)
	}
	return nil, jsonrpc.Errorf(jsonrpc.CodeUnimplemented, "%s is not served by sysml-syntax", method)
}

// Serve answers Content-Length-delimited JSON-RPC frames over r and w until r
// ends, the same transport the engine serves.
func Serve(ctx context.Context, r io.Reader, w io.Writer) error {
	return jsonrpc.Serve(ctx, r, w, Call)
}

// kindOf reads the request's language: SysML when none is named, as inline
// content is read everywhere.
func kindOf(language string) (source.Kind, error) {
	switch language {
	case "", "sysml":
		return source.KindSysML, nil
	case "kerml":
		return source.KindKerML, nil
	default:
		return 0, jsonrpc.Errorf(jsonrpc.CodeInvalidArgument,
			"language must be sysml or kerml, got %q", language)
	}
}

// parseContent parses the request's content as a document of its language.
func parseContent(language, content string) (*source.SourceFile, *parser.Parser, error) {
	kind, err := kindOf(language)
	if err != nil {
		return nil, nil, err
	}
	file := source.NewWithKind(contentName, []byte(content), kind)
	p := parser.New(file)
	p.ParseFile()
	return file, p, nil
}

// parseDiagnostics is a parsed document's diagnostics: its syntax errors, then
// its warnings as warnings rather than as errors.
func parseDiagnostics(file *source.SourceFile, p *parser.Parser) []*Diagnostic {
	var diags []*Diagnostic
	for _, d := range p.Diagnostics {
		diags = append(diags, ParserDiagnostic(d, file))
	}
	for _, d := range parser.AsDiagnostics(nil, p.Warnings) {
		diags = append(diags, FromDiag(d, file))
	}
	return diags
}

// syntaxDiagnostics is the parsed document's syntax errors alone.
func syntaxDiagnostics(file *source.SourceFile, p *parser.Parser) []*Diagnostic {
	var diags []*Diagnostic
	for _, d := range p.Diagnostics {
		diags = append(diags, ParserDiagnostic(d, file))
	}
	return diags
}

// marshal writes the response body; a refusal to encode it is internal.
func marshal(resp any) ([]byte, error) {
	body, err := json.Marshal(resp)
	if err != nil {
		return nil, jsonrpc.Errorf(jsonrpc.CodeInternal, "%s", err.Error())
	}
	return body, nil
}

// parse answers the syntax diagnostics of the request's content.
func parse(req *parseRequest) ([]byte, error) {
	file, p, err := parseContent(req.Language, req.Content)
	if err != nil {
		return nil, err
	}
	return marshal(&parseResponse{Diagnostics: parseDiagnostics(file, p)})
}

// formatDocument answers the request's content laid out one statement per line
// and re-indented as a sysml→sysml Convert does, or re-indented only with keepLineBreaks.
func formatDocument(req *formatRequest) ([]byte, error) {
	file, p, err := parseContent(req.Language, req.Content)
	if err != nil {
		return nil, err
	}
	syntax := parser.SyntaxErrorOf(contentName, file, p.Diagnostics)
	if syntax != nil && !req.TolerateSyntaxErrors {
		return marshal(&formatResponse{
			Error:       syntax.Error(),
			Diagnostics: syntaxDiagnostics(file, p),
		})
	}
	layout, err := req.layout()
	if err != nil {
		return nil, err
	}
	out, ferr := format.SourceOfKind(contentName, []byte(req.Content), file.Kind(), layout)
	if ferr != nil {
		return marshal(&formatResponse{Error: ferr.Error()})
	}
	return marshal(&formatResponse{
		Content:     string(out),
		Diagnostics: syntaxDiagnostics(file, p),
	})
}

// tokens answers the lexical semantic tokens of the request's content: the
// full legend and the LSP delta-encoded data over the lexer's keywords,
// comments and literals.
func tokens(req *tokensRequest) ([]byte, error) {
	kind, err := kindOf(req.Language)
	if err != nil {
		return nil, err
	}
	content := []byte(req.Content)
	classes := semtok.Classes()
	types := make([]string, len(classes))
	for i, c := range classes {
		types[i] = c.String()
	}
	mods := semtok.Modifiers()
	modifiers := make([]string, len(mods))
	for i, m := range mods {
		modifiers[i] = m.String()
	}
	return marshal(&tokensResponse{
		Legend: legend{TokenTypes: types, TokenModifiers: modifiers},
		Data:   semtok.Encode(content, semtok.Lexical(content, kind)),
	})
}
