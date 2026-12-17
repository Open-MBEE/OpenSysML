package lsp

import (
	"context"
	"encoding/json"

	"go.lsp.dev/jsonrpc2"
	"go.lsp.dev/protocol"

	"github.com/Open-MBEE/OpenSysML/internal/workspace/project"
)

// Initialize advertises the server capabilities this plan implements and records
// the session's folders, scanned later so the handshake is not delayed.
func (s *Server) Initialize(ctx context.Context, params *protocol.InitializeParams) (*protocol.InitializeResult, error) {
	s.setFolders(initializeFolders(params))
	if params != nil {
		options := decodeSettings(params.InitializationOptions)
		s.applyConformanceSettings(options)
		s.applyLintSettings(ctx, options)
		s.applyLibraryRootsSetting(options)
		s.applyFormatSettings(options)
		s.applyHoverSettings(options)
		s.setHoverMarkdown(clientRendersMarkdownHover(params.Capabilities))
		s.setFolding(clientFolding(params.Capabilities))
		s.setCompletionMarkdown(clientRendersMarkdownCompletion(params.Capabilities))
		s.setCrossDocument(clientAdvertises(params.Capabilities, CrossDocumentCapability))
		s.mu.Lock()
		s.watchedFilesRegistration = clientRegistersWatchedFiles(params.Capabilities) &&
			!clientAdvertises(params.Capabilities, WatchesFilesCapability)
		s.mu.Unlock()
	}
	// The custom methods this build serves, which the protocol does not know.
	experimental, err := lspMarshal(customCapabilities())
	if err != nil {
		return nil, err
	}
	return &protocol.InitializeResult{
		Capabilities: protocol.ServerCapabilities{
			TextDocumentSync: &protocol.TextDocumentSyncOptions{
				OpenClose: new(true),
				Change:    new(protocol.TextDocumentSyncKindIncremental),
				// Without this a client sends no didSave, so the save-time
				// cross-document refresh would never run.
				Save: &protocol.SaveOptions{IncludeText: new(false)},
			},
			NotebookDocumentSync:    notebookSyncOptions(),
			HoverProvider:           protocol.Boolean(true),
			DefinitionProvider:      protocol.Boolean(true),
			ReferencesProvider:      protocol.Boolean(true),
			DocumentSymbolProvider:  protocol.Boolean(true),
			WorkspaceSymbolProvider: protocol.Boolean(true),
			CompletionProvider: &protocol.CompletionOptions{
				TriggerCharacters: []string{":", "."},
			},
			SignatureHelpProvider: &protocol.SignatureHelpOptions{
				TriggerCharacters:   []string{"(", ","},
				RetriggerCharacters: []string{","},
			},
			CodeLensProvider:                &protocol.CodeLensOptions{ResolveProvider: new(true)},
			DocumentFormattingProvider:      protocol.Boolean(true),
			DocumentRangeFormattingProvider: protocol.Boolean(true),
			RenameProvider:                  &protocol.RenameOptions{PrepareProvider: new(true)},
			SemanticTokensProvider: &protocol.SemanticTokensOptions{
				Legend: semanticTokensLegend(),
				Full:   protocol.Boolean(true),
				Range:  protocol.Boolean(true),
			},
			InlayHintProvider:    &protocol.InlayHintOptions{ResolveProvider: new(false)},
			FoldingRangeProvider: protocol.Boolean(true),
			CodeActionProvider: &protocol.CodeActionOptions{
				CodeActionKinds: []protocol.CodeActionKind{
					protocol.CodeActionKindQuickFix, identityActionKind,
					protocol.CodeActionKindRefactorExtract, protocol.CodeActionKindRefactorInline, protocol.CodeActionKindSourceFixAll,
				},
			},
			Experimental: experimental,
			// Folders added mid-session are only indexed if the client reports them.
			Workspace: &protocol.WorkspaceOptions{
				WorkspaceFolders: &protocol.WorkspaceFoldersServerCapabilities{
					Supported:           new(true),
					ChangeNotifications: protocol.Boolean(true),
				},
			},
		},
		ServerInfo: protocol.ServerInfo{
			Name:    "sysml-lsp",
			Version: protocol.NewOptional(s.version),
		},
	}, nil
}

// clientRendersMarkdownHover reports whether the client advertised Markdown
// among the content formats it accepts for hover.
func clientRendersMarkdownHover(caps protocol.ClientCapabilities) bool {
	if caps.TextDocument == nil || caps.TextDocument.Hover == nil {
		return false
	}
	for _, format := range caps.TextDocument.Hover.ContentFormat {
		if format == protocol.MarkupKindMarkdown {
			return true
		}
	}
	return false
}

// clientRendersMarkdownCompletion reports whether the client advertised Markdown
// among the formats it accepts for completion item documentation.
func clientRendersMarkdownCompletion(caps protocol.ClientCapabilities) bool {
	if caps.TextDocument == nil || caps.TextDocument.Completion == nil || caps.TextDocument.Completion.CompletionItem == nil {
		return false
	}
	for _, format := range caps.TextDocument.Completion.CompletionItem.DocumentationFormat {
		if format == protocol.MarkupKindMarkdown {
			return true
		}
	}
	return false
}

// clientAdvertises reports whether the client listed capability among its
// experimental capabilities.
func clientAdvertises(caps protocol.ClientCapabilities, capability string) bool {
	var experimental map[string]any
	if json.Unmarshal(caps.Experimental, &experimental) != nil {
		return false
	}
	return experimental[capability] == true
}

// clientRegistersWatchedFiles reports whether the client accepts a dynamic
// registration for workspace/didChangeWatchedFiles.
func clientRegistersWatchedFiles(caps protocol.ClientCapabilities) bool {
	if caps.Workspace == nil || caps.Workspace.DidChangeWatchedFiles == nil {
		return false
	}
	dynamic := caps.Workspace.DidChangeWatchedFiles.DynamicRegistration
	return dynamic != nil && *dynamic
}

// watchedFileGlobs are the files whose changes on disk DidChangeWatchedFiles
// reindexes: model sources, project interchange files and archives.
var watchedFileGlobs = []protocol.Pattern{"**/*.sysml", "**/*.kerml", "**/*.kpar", "**/" + project.ProjectFile}

// Initialized asks a client that can to watch the files DidChangeWatchedFiles
// serves, then indexes the session's folders so cross-file names resolve.
func (s *Server) Initialized(ctx context.Context, params *protocol.InitializedParams) error {
	s.mu.Lock()
	register := s.watchedFilesRegistration && s.client != nil
	s.mu.Unlock()
	if register {
		if err := s.registerWatchedFiles(ctx); err != nil {
			_ = s.client.LogMessage(ctx, &protocol.LogMessageParams{Type: protocol.MessageTypeWarning, Message: "file watching unavailable: " + err.Error()})
		}
	}
	s.loadFolders(ctx)
	return nil
}

// registerWatchedFiles registers workspace/didChangeWatchedFiles for
// watchedFileGlobs, so changes made outside the editor reach the server.
func (s *Server) registerWatchedFiles(ctx context.Context) error {
	watchers := make([]protocol.FileSystemWatcher, len(watchedFileGlobs))
	for i, glob := range watchedFileGlobs {
		watchers[i] = protocol.FileSystemWatcher{GlobPattern: glob}
	}
	options, err := lspMarshal(protocol.DidChangeWatchedFilesRegistrationOptions{Watchers: watchers})
	if err != nil {
		return err
	}
	return s.client.RegisterCapability(ctx, &protocol.RegistrationParams{Registrations: []protocol.Registration{{
		ID:              protocol.MethodWorkspaceDidChangeWatchedFiles,
		Method:          protocol.MethodWorkspaceDidChangeWatchedFiles,
		RegisterOptions: options,
	}}})
}

// Shutdown prepares the server for exit: the session stays readable, but only
// the exit notification is still answered (LSP 3.17 §Shutdown Request). Live
// debug sessions end with it, releasing what they hold.
func (s *Server) Shutdown(ctx context.Context) error {
	s.markShutdown()
	s.debugSessionsEnded(ctx, "the server is shutting down")
	return nil
}

// markShutdown records that the client asked for a shutdown.
func (s *Server) markShutdown() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.shutdownReceived = true
}

// Exit ends the session. It records the status the process owes its client and
// releases Run, which owns the stream, rather than closing it from under the
// read loop that dispatched this notification.
func (s *Server) Exit(ctx context.Context) error {
	s.mu.Lock()
	s.exitReceived = true
	s.mu.Unlock()
	s.exitOnce.Do(func() { close(s.exited) })
	return nil
}

// ExitCode is the process status LSP 3.17 asks of a served session: 0 when exit
// followed a shutdown request, 1 when exit arrived without one. A session the
// client ended by closing the stream instead served to its end, so it is 0.
func (s *Server) ExitCode() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.exitReceived && !s.shutdownReceived {
		return 1
	}
	return 0
}

// endedByExit keeps a message read before exit, and still waiting its turn, from
// being served after it: the session is over once exit is read.
func (s *Server) endedByExit(inner jsonrpc2.Handler) jsonrpc2.Handler {
	return func(ctx context.Context, req *jsonrpc2.Request) (any, error) {
		select {
		case <-s.exited:
			if req.IsCall() {
				return nil, jsonrpc2.ErrInvalidRequest
			}
			return nil, nil
		default:
			return inner(ctx, req)
		}
	}
}

// shutdownRequested reports whether a shutdown request has been served.
func (s *Server) shutdownRequested() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.shutdownReceived
}

// lifecycleHandler enforces the shutdown/exit half of the lifecycle. It runs on
// the read loop, ahead of the asynchronous dispatch, so that what arrives after
// a shutdown is judged against the state the client saw when it sent it: a
// request is answered InvalidRequest, a notification other than exit is dropped,
// and exit ends the session.
func (s *Server) lifecycleHandler(inner jsonrpc2.Handler) jsonrpc2.Handler {
	return func(ctx context.Context, req *jsonrpc2.Request) (any, error) {
		switch req.Method() {
		case protocol.MethodExit:
			return nil, s.Exit(ctx)
		case protocol.MethodShutdown:
			// Recorded here, not in the handler: the asynchronous dispatch could
			// otherwise run after the next message has been judged.
			s.markShutdown()
			return inner(ctx, req)
		}
		if !s.shutdownRequested() {
			return inner(ctx, req)
		}
		if req.IsCall() {
			return nil, jsonrpc2.ErrInvalidRequest
		}
		return nil, nil
	}
}
