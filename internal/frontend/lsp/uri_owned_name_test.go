package lsp

import (
	"strings"
	"testing"
	"unsafe"

	"go.lsp.dev/uri"
)

// A URI decoded from a request aliases the request's bytes; the document name
// made from it is kept by the workspace and must not hold them.
func TestURIToNameDoesNotAliasTheURI(t *testing.T) {
	t.Parallel()
	message := "file:///work/model.sysml" + strings.Repeat("x", 1<<12)
	u := uri.URI(message[:len("file:///work/model.sysml")])
	name := uriToName(u)
	if name != "/work/model.sysml" {
		t.Fatalf("uriToName = %q, want /work/model.sysml", name)
	}
	start := uintptr(unsafe.Pointer(unsafe.StringData(message)))
	at := uintptr(unsafe.Pointer(unsafe.StringData(name)))
	if at >= start && at < start+uintptr(len(message)) {
		t.Fatal("the name points into the message the URI was decoded from")
	}
}
