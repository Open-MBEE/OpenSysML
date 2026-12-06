// Copyright 2025 Open‐MBEE Foundation. All rights reserved.
// Use of this source code is governed by the LICENSE file.

package stdiorpc

import (
	"testing"

	"connectrpc.com/connect"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/jsonrpc"
)

// The codes jsonrpc numbers by hand are the codes this transport answers from connect.
func TestStatusCodesNumberAsConnectDoes(t *testing.T) {
	for _, tc := range []struct {
		name    string
		got     uint32
		connect connect.Code
	}{
		{"Canceled", jsonrpc.CodeCanceled, connect.CodeCanceled},
		{"Unknown", jsonrpc.CodeUnknown, connect.CodeUnknown},
		{"InvalidArgument", jsonrpc.CodeInvalidArgument, connect.CodeInvalidArgument},
		{"DeadlineExceeded", jsonrpc.CodeDeadlineExceeded, connect.CodeDeadlineExceeded},
		{"NotFound", jsonrpc.CodeNotFound, connect.CodeNotFound},
		{"ResourceExhausted", jsonrpc.CodeResourceExhausted, connect.CodeResourceExhausted},
		{"FailedPrecondition", jsonrpc.CodeFailedPrecondition, connect.CodeFailedPrecondition},
		{"Unimplemented", jsonrpc.CodeUnimplemented, connect.CodeUnimplemented},
		{"Internal", jsonrpc.CodeInternal, connect.CodeInternal},
	} {
		if tc.got != uint32(tc.connect) {
			t.Errorf("jsonrpc.Code%s = %d, connect numbers it %d", tc.name, tc.got, tc.connect)
		}
	}
}
