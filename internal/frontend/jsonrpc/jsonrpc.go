// Copyright 2025 Open‐MBEE Foundation. All rights reserved.
// Use of this source code is governed by the LICENSE file.

// Package jsonrpc speaks the JSON half of stdiorpc's protocol over a pipe:
// Content-Length-delimited frames carrying JSON-RPC 2.0 bodies, with the
// canonical gRPC status codes numbering a refused call. It is shared by the
// WebAssembly commands, whose frames are read without net/textproto so the
// networking packages stay out of a small binary.
package jsonrpc

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"sync/atomic"
)

// Content types a frame may carry. Serve answers only JSON and refuses a protobuf
// frame; stdiorpc answers both.
const (
	ContentTypeJSON     = "application/json"
	ContentTypeProtobuf = "application/proto"
)

// Version is the only JSON-RPC version a server of this protocol answers.
const Version = "2.0"

// MaxBodyBytes bounds one frame, so a client that miscounts a header cannot
// make the server allocate without limit.
const MaxBodyBytes = 128 << 20

// The canonical gRPC status codes an answer is reported under, numbered as
// every transport of the service numbers them.
const (
	CodeCanceled           = 1
	CodeUnknown            = 2
	CodeInvalidArgument    = 3
	CodeDeadlineExceeded   = 4
	CodeNotFound           = 5
	CodeResourceExhausted  = 8
	CodeFailedPrecondition = 9
	CodeUnimplemented      = 12
	CodeInternal           = 13
)

// Error is a refused call: the canonical status code and its message.
type Error struct {
	Code    uint32
	Message string
}

// Error returns the status message.
func (e *Error) Error() string { return e.Message }

// Errorf is a refused call with a formatted message.
func Errorf(code uint32, format string, args ...any) *Error {
	return &Error{Code: code, Message: fmt.Sprintf(format, args...)}
}

// ContextError reports a caller-gone context under the codes connect.CodeOf
// maps it to on the gRPC path: Canceled as 1, DeadlineExceeded as 4.
func ContextError(err error) *Error {
	if errors.Is(err, context.Canceled) {
		return &Error{Code: CodeCanceled, Message: err.Error()}
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return &Error{Code: CodeDeadlineExceeded, Message: err.Error()}
	}
	return &Error{Code: CodeUnknown, Message: err.Error()}
}

// Decode reads the request body as protojson does over the lowerCamel field
// names: unknown fields are ignored, absent params are the empty request.
func Decode(params []byte, into any) *Error {
	if len(params) == 0 {
		return nil
	}
	if err := json.Unmarshal(params, into); err != nil {
		return Errorf(CodeInvalidArgument, "%s", err.Error())
	}
	return nil
}

// ErrorParts reads the canonical status code and message a failed call is
// answered with; the codes number the same as gRPC's.
func ErrorParts(err error) (uint32, string) {
	var e *Error
	if errors.As(err, &e) {
		return e.Code, e.Message
	}
	return CodeUnknown, err.Error()
}

// Envelope is the JSON-RPC answer the JS host surface returns for one call:
// the result body, or the error's code and message, under a null id.
func Envelope(body []byte, err error) string {
	if err != nil {
		code, message := ErrorParts(err)
		quoted, jerr := json.Marshal(message)
		if jerr != nil {
			quoted = []byte(`"error"`)
		}
		return fmt.Sprintf(`{"jsonrpc":"2.0","id":null,"error":{"code":%d,"message":%s}}`,
			code, quoted)
	}
	return fmt.Sprintf(`{"jsonrpc":"2.0","id":null,"result":%s}`, body)
}

// Request is one call: the method names a served method, and params carries
// its request message.
type Request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

// Response is one answer, carrying either a result or an error, never both.
type Response struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *ResponseError  `json:"error,omitempty"`
}

// ResponseError reports a failed call. Code is the canonical status code the
// service returned, so a client reads the same code it reads over gRPC.
type ResponseError struct {
	Code    uint32 `json:"code"`
	Message string `json:"message"`
}

// Frame is one message read off the pipe: its headers under their canonical
// keys, its body, and the media type the body is encoded in.
type Frame struct {
	Header      map[string][]string
	Body        []byte
	ContentType string
}

// Handler answers one call's params body, as an engine does.
type Handler func(ctx context.Context, method string, params []byte) ([]byte, error)

// Serve answers the JSON half of stdiorpc's protocol from r to w, in order, until
// r or ctx ends; no write starts after ctx ends, which is then Serve's error.
func Serve(ctx context.Context, r io.Reader, w io.Writer, call Handler) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	gate := &gatedWriter{w: w}
	done := make(chan error, 1)
	go func() { done <- serve(ctx, bufio.NewReader(r), bufio.NewWriter(gate), call) }()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		gate.shut()
		return ctx.Err()
	}
}

// serve is the read loop of Serve.
func serve(ctx context.Context, reader *bufio.Reader, out *bufio.Writer, call Handler) error {
	for {
		f, err := ReadFrame(reader)
		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		handle(ctx, f, out, call)
	}
}

// errShut is what a write gets once Serve has returned.
var errShut = errors.New("jsonrpc: the session has ended")

// gatedWriter passes writes to w until it is shut, and starts none after.
type gatedWriter struct {
	w      io.Writer
	closed atomic.Bool
}

func (g *gatedWriter) Write(b []byte) (int, error) {
	if g.closed.Load() {
		return 0, errShut
	}
	return g.w.Write(b)
}

func (g *gatedWriter) shut() { g.closed.Store(true) }

// handle answers one frame; a frame that is not a call at all is still
// answered, under a null id, so a client sees the failure.
func handle(ctx context.Context, f Frame, out *bufio.Writer, call Handler) {
	if f.ContentType == ContentTypeProtobuf {
		writeJSON(out, Response{
			JSONRPC: Version,
			Error:   &ResponseError{Code: CodeInvalidArgument, Message: "only application/json bodies are served"},
		})
		return
	}

	var req Request
	if err := json.Unmarshal(f.Body, &req); err != nil {
		writeJSON(out, Response{
			JSONRPC: Version,
			Error:   &ResponseError{Code: CodeInvalidArgument, Message: err.Error()},
		})
		return
	}
	if req.JSONRPC != Version {
		writeJSON(out, Response{
			JSONRPC: Version,
			ID:      req.ID,
			Error: &ResponseError{
				Code:    CodeInvalidArgument,
				Message: fmt.Sprintf("jsonrpc %q is not %q", req.JSONRPC, Version),
			},
		})
		return
	}

	body, err := call(ctx, req.Method, req.Params)
	if err != nil {
		code, message := ErrorParts(err)
		writeJSON(out, Response{
			JSONRPC: Version,
			ID:      req.ID,
			Error:   &ResponseError{Code: code, Message: message},
		})
		return
	}
	writeJSON(out, Response{JSONRPC: Version, ID: req.ID, Result: body})
}

// writeJSON frames one JSON-RPC answer.
func writeJSON(out *bufio.Writer, res Response) {
	body := EncodeResponse(res)
	fmt.Fprintf(out, "Content-Length: %d\r\nContent-Type: %s\r\n\r\n", len(body), ContentTypeJSON)
	_, _ = out.Write(body)
	_ = out.Flush()
}

// EncodeResponse is the body of one JSON-RPC answer.
func EncodeResponse(res Response) []byte {
	body, err := json.Marshal(res)
	if err != nil {
		return []byte(`{"jsonrpc":"2.0","error":{"code":13,"message":"response could not be encoded"}}`)
	}
	return body
}

// ReadFrame reads one Content-Length-delimited frame, defaulting to a JSON body
// when the frame names no content type.
func ReadFrame(r *bufio.Reader) (Frame, error) {
	header, err := readMIMEHeader(r)
	if err != nil {
		return Frame{}, err
	}

	written := headerGet(header, "Content-Length")
	if written == "" {
		return Frame{}, errors.New("frame has no Content-Length")
	}
	length, err := strconv.Atoi(written)
	if err != nil || length < 0 {
		return Frame{}, fmt.Errorf("frame has an unreadable Content-Length %q", written)
	}
	if length > MaxBodyBytes {
		return Frame{}, fmt.Errorf("frame of %d bytes exceeds the %d-byte limit", length, MaxBodyBytes)
	}

	// A charset parameter is the LSP spelling; only the media type selects the
	// encoding here.
	contentType := ContentTypeJSON
	if written := headerGet(header, "Content-Type"); written != "" {
		media, _, _ := strings.Cut(written, ";")
		contentType = strings.TrimSpace(media)
	}

	body := make([]byte, length)
	if _, err := io.ReadFull(r, body); err != nil {
		return Frame{}, err
	}
	return Frame{Header: header, Body: body, ContentType: contentType}, nil
}
