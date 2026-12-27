package lsp

import "go.lsp.dev/jsonrpc2"

// invalidParams answers a request the client got wrong: the reply carries an
// InvalidParams code while the error still unwraps to its typed cause.
func invalidParams(err error) error {
	return &requestError{cause: err, wire: jsonrpc2.Errorf(jsonrpc2.InvalidParams, "%s", err)}
}

type requestError struct {
	cause error
	wire  *jsonrpc2.Error
}

func (e *requestError) Error() string   { return e.cause.Error() }
func (e *requestError) Unwrap() []error { return []error{e.cause, e.wire} }
