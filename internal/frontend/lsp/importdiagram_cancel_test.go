//go:build unix && !sysml_lsp_core

package lsp

import (
	"bufio"
	"context"
	"net"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/Open-MBEE/OpenSysML/internal/workspace/model"
)

// A cancelled opensysml/importDiagram reading a pipe nothing writes to is
// answered RequestCancelled and frees the requests queued behind it.
func TestCancelRequestStopsImportDiagramFileRead(t *testing.T) {
	fifo := filepath.Join(t.TempDir(), "block.drawio")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Skipf("mkfifo: %v", err)
	}
	// A writer held open and silent: the server's read of the pipe never ends.
	fd, err := syscall.Open(fifo, syscall.O_RDWR|syscall.O_NONBLOCK, 0)
	if err != nil {
		t.Fatal(err)
	}
	client, server := net.Pipe()
	done := make(chan error, 1)
	go func() { done <- NewServer(model.NewWorkspace()).Run(context.Background(), server) }()
	t.Cleanup(func() {
		_ = syscall.Close(fd)
		_ = client.Close()
		<-done
	})
	_ = client.SetDeadline(time.Now().Add(time.Minute))

	replies := make(chan map[string]any, 16)
	go func() {
		defer close(replies)
		r := bufio.NewReader(client)
		for {
			msg, err := readFramedMessage(r)
			if err != nil {
				return
			}
			if _, isReply := msg["id"]; isReply && msg["method"] == nil {
				replies <- msg
			}
		}
	}()
	send := func(msg map[string]any) {
		t.Helper()
		msg["jsonrpc"] = "2.0"
		if err := writeMessage(client, msg); err != nil {
			t.Fatal(err)
		}
	}
	answered := map[float64]map[string]any{}
	reply := func(id float64) map[string]any {
		t.Helper()
		for answered[id] == nil {
			msg, open := <-replies
			if !open {
				t.Fatalf("the session ended before request %v was answered", id)
			}
			if n, isNumber := msg["id"].(float64); isNumber {
				answered[n] = msg
			}
		}
		return answered[id]
	}

	uri := string(tempDocURI(t, "import.sysml"))
	send(map[string]any{"id": 1, "method": "initialize", "params": map[string]any{"capabilities": map[string]any{}}})
	reply(1)
	send(map[string]any{"method": "initialized", "params": map[string]any{}})
	send(map[string]any{"method": "textDocument/didOpen", "params": map[string]any{
		"textDocument": map[string]any{"uri": uri, "languageId": "sysml", "version": 1, "text": "package P;\n"},
	}})
	send(map[string]any{"id": 2, "method": MethodImportDiagram, "params": map[string]any{
		"textDocument": map[string]any{"uri": uri}, "path": fifo,
	}})
	send(map[string]any{"id": 3, "method": MethodDocuments, "params": map[string]any{}})
	send(map[string]any{"method": "$/cancelRequest", "params": map[string]any{"id": 2}})

	cancelled := reply(2)
	failure, _ := cancelled["error"].(map[string]any)
	if failure == nil || failure["code"] != float64(-32800) {
		t.Errorf("cancelled importDiagram answered %v, want error -32800 RequestCancelled", cancelled)
	}
	if later := reply(3); later["error"] != nil {
		t.Errorf("the request behind the cancelled import answered %v", later)
	}
}
