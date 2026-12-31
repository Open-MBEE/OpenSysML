//go:build review_repro

package repro

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Open-MBEE/OpenSysML/internal/frontend/lsp"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/model"
)

type lspConn struct {
	t    *testing.T
	conn net.Conn
	r    *bufio.Reader
	done chan error
}

func startLSP(t *testing.T) *lspConn {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	s := lsp.NewServer(model.NewWorkspace())
	done := make(chan error, 1)
	go func() {
		server, err := ln.Accept()
		if err != nil {
			done <- err
			return
		}
		done <- s.Run(t.Context(), server)
	}()
	client, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = client.Close()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Error("server did not stop")
		}
	})
	_ = client.SetDeadline(time.Now().Add(20 * time.Second))
	return &lspConn{t: t, conn: client, r: bufio.NewReader(client), done: done}
}

func (c *lspConn) send(msg map[string]any) {
	c.t.Helper()
	body, err := json.Marshal(msg)
	if err != nil {
		c.t.Fatal(err)
	}
	if _, err := fmt.Fprintf(c.conn, "Content-Length: %d\r\n\r\n%s", len(body), body); err != nil {
		c.t.Fatal(err)
	}
}

func (c *lspConn) read() map[string]any {
	c.t.Helper()
	length := -1
	for {
		line, err := c.r.ReadString('\n')
		if err != nil {
			c.t.Fatalf("read header: %v", err)
		}
		if line == "\r\n" || line == "\n" {
			break
		}
		var n int
		if _, err := fmt.Sscanf(line, "Content-Length: %d\r\n", &n); err == nil {
			length = n
		}
	}
	if length < 0 {
		c.t.Fatal("no Content-Length")
	}
	body := make([]byte, length)
	if _, err := io.ReadFull(c.r, body); err != nil {
		c.t.Fatal(err)
	}
	var msg map[string]any
	if err := json.Unmarshal(body, &msg); err != nil {
		c.t.Fatal(err)
	}
	return msg
}

func (c *lspConn) waitID(id int) map[string]any {
	c.t.Helper()
	for {
		msg := c.read()
		if got, ok := msg["id"].(float64); ok && int(got) == id {
			return msg
		}
	}
}

func TestLSPInvalidRequestErrorCode(t *testing.T) {
	c := startLSP(t)
	c.send(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": map[string]any{"capabilities": map[string]any{}}})
	c.waitID(1)
	const docURI = "file:///tmp/repro.sysml"
	c.send(map[string]any{"jsonrpc": "2.0", "method": "initialized", "params": map[string]any{}})
	c.send(map[string]any{"jsonrpc": "2.0", "method": "textDocument/didOpen", "params": map[string]any{
		"textDocument": map[string]any{"uri": docURI, "languageId": "sysml", "version": 1, "text": "package P { part def A; part a : A; }\n"},
	}})
	c.send(map[string]any{"jsonrpc": "2.0", "id": 2, "method": "textDocument/rename", "params": map[string]any{
		"textDocument": map[string]any{"uri": docURI},
		"position":     map[string]any{"line": 0, "character": 21},
		"newName":      "bad name",
	}})
	reply := c.waitID(2)
	t.Logf("rename invalid newName reply: %v", reply)
	e, _ := reply["error"].(map[string]any)
	if e == nil {
		t.Fatalf("rename invalid new name answered success: %v", reply)
	}
	if code, _ := e["code"].(float64); int(code) != -32602 {
		t.Errorf("rename error code = %v, want -32602 InvalidParams (reply %v)", e["code"], reply)
	}
	c.send(map[string]any{"jsonrpc": "2.0", "id": 4, "method": "opensysml/importDiagram", "params": map[string]any{
		"textDocument": map[string]any{"uri": docURI},
		"path":         "a.drawio",
		"content":      "b",
	}})
	importReply := c.waitID(4)
	t.Logf("importDiagram invalid params reply: %v", importReply)
	ie, _ := importReply["error"].(map[string]any)
	if ie == nil {
		t.Fatalf("importDiagram invalid params answered success: %v", importReply)
	}
	if code, _ := ie["code"].(float64); int(code) != -32602 {
		t.Errorf("importDiagram error code = %v, want -32602 InvalidParams (reply %v)", ie["code"], importReply)
	}
	if msg, _ := ie["message"].(string); strings.Contains(msg, "JSON-RPC invalid params") {
		t.Errorf("importDiagram error message leaks sentinel text: %q", msg)
	}
}

func TestLSPNotebookCellUnsupportedRequestAnswersNull(t *testing.T) {
	c := startLSP(t)
	c.send(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": map[string]any{"capabilities": map[string]any{}}})
	c.waitID(1)
	c.send(map[string]any{"jsonrpc": "2.0", "method": "initialized", "params": map[string]any{}})
	const nbURI = "file:///tmp/model.ipynb"
	const cellURI = "vscode-notebook-cell:/model.ipynb#cell0"
	c.send(map[string]any{"jsonrpc": "2.0", "method": "notebookDocument/didOpen", "params": map[string]any{
		"notebookDocument": map[string]any{"uri": nbURI, "notebookType": "jupyter-notebook", "version": 1, "cells": []any{
			map[string]any{"kind": 2, "document": cellURI},
		}},
		"cellTextDocuments": []any{
			map[string]any{"uri": cellURI, "languageId": "sysml", "version": 1, "text": "package P;\n"},
		},
	}})
	c.send(map[string]any{"jsonrpc": "2.0", "id": 2, "method": "textDocument/foldingRange", "params": map[string]any{
		"textDocument": map[string]any{"uri": cellURI},
	}})
	reply := c.waitID(2)
	t.Logf("foldingRange on cell reply: %v", reply)
	if _, ok := reply["error"]; ok {
		return
	}
	if reply["result"] == nil {
		t.Errorf("unsupported request on a notebook cell answered null success instead of an error: %v", reply)
	}
}

func TestInitializeNilDoesNotPanic(t *testing.T) {
	s := lsp.NewServer(model.NewWorkspace())
	defer func() {
		if r := recover(); r != nil {
			t.Errorf("Initialize(ctx, nil) panicked: %v", r)
		}
	}()
	_, _ = s.Initialize(t.Context(), nil)
}

func TestCancelRequestDoesNotStopCustomHandler(t *testing.T) {
	dir := t.TempDir()
	fifo := filepath.Join(dir, "block.drawio")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Skipf("mkfifo: %v", err)
	}
	// O_RDWR keeps a writer open so the server's os.ReadFile opens the FIFO and blocks.
	fd, err := syscall.Open(fifo, syscall.O_RDWR|syscall.O_NONBLOCK, 0)
	if err != nil {
		t.Fatalf("open fifo: %v", err)
	}
	closed := false
	unblock := func() {
		if !closed {
			closed = true
			_ = syscall.Close(fd)
		}
	}
	defer unblock()

	c := startLSP(t)
	c.send(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": map[string]any{"capabilities": map[string]any{}}})
	c.waitID(1)
	const docURI = "file:///tmp/repro.sysml"
	c.send(map[string]any{"jsonrpc": "2.0", "method": "initialized", "params": map[string]any{}})
	c.send(map[string]any{"jsonrpc": "2.0", "method": "textDocument/didOpen", "params": map[string]any{
		"textDocument": map[string]any{"uri": docURI, "languageId": "sysml", "version": 1, "text": "package P;\n"},
	}})
	c.send(map[string]any{"jsonrpc": "2.0", "id": 2, "method": "opensysml/importDiagram", "params": map[string]any{
		"textDocument": map[string]any{"uri": docURI},
		"path":         fifo,
	}})
	time.Sleep(200 * time.Millisecond)
	c.send(map[string]any{"jsonrpc": "2.0", "id": 99, "method": "$/cancelRequest", "params": map[string]any{"id": 2}})
	c.send(map[string]any{"jsonrpc": "2.0", "id": 3, "method": "opensysml/documents", "params": map[string]any{}})
	// While the cancelled import blocks reading the FIFO, a later request gets no reply.
	deadline := time.Now().Add(350 * time.Millisecond)
	gotLater := false
	for {
		msg, ok := c.tryReadBy(deadline)
		if !ok {
			break
		}
		if got, _ := msg["id"].(float64); int(got) == 3 {
			gotLater = true
			break
		}
	}
	unblock()
	if gotLater {
		t.Logf("later request answered while the cancelled import was still blocked (unexpected)")
		return
	}
	t.Errorf("a cancelled opensysml/importDiagram kept running and blocked the next request")
	// After unblocking, the cancelled request's reply carries the handler error
	// instead of RequestCancelled (-32800).
	_ = c.conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	var cancelledReply map[string]any
	for cancelledReply == nil {
		msg := c.read()
		if got, _ := msg["id"].(float64); int(got) == 2 {
			cancelledReply = msg
		}
	}
	t.Logf("cancelled importDiagram reply after unblock: %v", cancelledReply)
	if e, _ := cancelledReply["error"].(map[string]any); e == nil {
		t.Errorf("cancelled request answered success: %v", cancelledReply)
	} else if code, _ := e["code"].(float64); int(code) != -32800 {
		t.Errorf("cancelled request error code = %v, want -32800 RequestCancelled (reply %v)", e["code"], cancelledReply)
	}
	_ = c.conn.SetReadDeadline(time.Now().Add(20 * time.Second))
}

func (c *lspConn) tryReadBy(deadline time.Time) (map[string]any, bool) {
	if err := c.conn.SetReadDeadline(deadline); err != nil {
		return nil, false
	}
	defer func() { _ = c.conn.SetReadDeadline(time.Now().Add(20 * time.Second)) }()
	length := -1
	for {
		line, err := c.r.ReadString('\n')
		if err != nil {
			return nil, false
		}
		if line == "\r\n" || line == "\n" {
			break
		}
		var n int
		if _, err := fmt.Sscanf(line, "Content-Length: %d\r\n", &n); err == nil {
			length = n
		}
	}
	if length < 0 {
		return nil, false
	}
	body := make([]byte, length)
	if _, err := io.ReadFull(c.r, body); err != nil {
		return nil, false
	}
	var msg map[string]any
	if err := json.Unmarshal(body, &msg); err != nil {
		return nil, false
	}
	return msg, true
}
