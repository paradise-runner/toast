package lsp

import (
	"encoding/json"
	"net/url"
)

// RequestMessage is a JSON-RPC 2.0 request.
type RequestMessage struct {
	JSONRPC string      `json:"jsonrpc"`
	ID      int         `json:"id"`
	Method  string      `json:"method"`
	Params  interface{} `json:"params,omitempty"`
}

// ResponseMessage is a JSON-RPC 2.0 response.
type ResponseMessage struct {
	JSONRPC string         `json:"jsonrpc"`
	ID      *int           `json:"id"`
	Result  interface{}    `json:"result,omitempty"`
	Error   *ResponseError `json:"error,omitempty"`
}

// NotificationMessage is a JSON-RPC 2.0 notification (no ID).
type NotificationMessage struct {
	JSONRPC string      `json:"jsonrpc"`
	Method  string      `json:"method"`
	Params  interface{} `json:"params,omitempty"`
}

// ResponseError is a JSON-RPC 2.0 error object.
type ResponseError struct {
	Code    int         `json:"code"`
	Message string      `json:"message"`
	Data    interface{} `json:"data,omitempty"`
}

// Position is a zero-based line/character offset in a text document.
type Position struct {
	Line      int `json:"line"`
	Character int `json:"character"`
}

// Range is a span within a text document.
type Range struct {
	Start Position `json:"start"`
	End   Position `json:"end"`
}

// TextDocumentIdentifier identifies a text document by URI.
type TextDocumentIdentifier struct {
	URI string `json:"uri"`
}

// TextDocumentItem is a text document sent to the server on open.
type TextDocumentItem struct {
	URI        string `json:"uri"`
	LanguageID string `json:"languageId"`
	Version    int    `json:"version"`
	Text       string `json:"text"`
}

// VersionedTextDocumentIdentifier identifies a versioned text document.
type VersionedTextDocumentIdentifier struct {
	URI     string `json:"uri"`
	Version int    `json:"version"`
}

// TextDocumentContentChangeEvent describes a change to a text document.
type TextDocumentContentChangeEvent struct {
	Range *Range `json:"range,omitempty"`
	Text  string `json:"text"`
}

// DiagnosticSeverity constants as defined by the LSP specification.
const (
	SeverityError       = 1
	SeverityWarning     = 2
	SeverityInformation = 3
	SeverityHint        = 4
)

// LSPDiagnostic is a diagnostic reported by the language server.
type LSPDiagnostic struct {
	Range    Range  `json:"range"`
	Severity int    `json:"severity"`
	Message  string `json:"message"`
	Source   string `json:"source,omitempty"`
}

// PublishDiagnosticsParams are the params for textDocument/publishDiagnostics.
type PublishDiagnosticsParams struct {
	URI         string          `json:"uri"`
	Diagnostics []LSPDiagnostic `json:"diagnostics"`
}

// CompletionParams are the params for textDocument/completion.
type CompletionParams struct {
	TextDocument TextDocumentIdentifier `json:"textDocument"`
	Position     Position               `json:"position"`
}

// LSPCompletionTextEdit is either a standard TextEdit (Range) or an
// InsertReplaceEdit (Insert and Replace). Toast uses the insert range when the
// server supplies both.
type LSPCompletionTextEdit struct {
	Range   *Range `json:"range,omitempty"`
	Insert  *Range `json:"insert,omitempty"`
	Replace *Range `json:"replace,omitempty"`
	NewText string `json:"newText"`
}

// LSPCompletionItem is a single completion item returned by the server.
type LSPCompletionItem struct {
	Label            string                 `json:"label"`
	Kind             int                    `json:"kind,omitempty"`
	Detail           string                 `json:"detail,omitempty"`
	Documentation    interface{}            `json:"documentation,omitempty"`
	InsertText       string                 `json:"insertText,omitempty"`
	TextEditText     string                 `json:"textEditText,omitempty"`
	InsertTextFormat int                    `json:"insertTextFormat,omitempty"`
	TextEdit         *LSPCompletionTextEdit `json:"textEdit,omitempty"`
}

// CodeActionParams are the params for textDocument/codeAction.
type CodeActionParams struct {
	TextDocument TextDocumentIdentifier `json:"textDocument"`
	Range        Range                  `json:"range"`
	Context      CodeActionContext      `json:"context"`
}

// CodeActionContext carries the diagnostics a codeAction request applies to.
type CodeActionContext struct {
	Diagnostics []LSPDiagnostic `json:"diagnostics"`
	Only        []string        `json:"only,omitempty"`
	TriggerKind int             `json:"triggerKind,omitempty"`
}

// LSPCodeAction is a code action returned by textDocument/codeAction.
type LSPCodeAction struct {
	Title string         `json:"title"`
	Kind  string         `json:"kind,omitempty"`
	Edit  *WorkspaceEdit `json:"edit,omitempty"`
}

// WorkspaceEdit carries edits either keyed by URI (Changes) or as
// documentChanges. Toast flattens both for the requested file.
type WorkspaceEdit struct {
	Changes         map[string][]LSPTextEdit `json:"changes,omitempty"`
	DocumentChanges []json.RawMessage        `json:"documentChanges,omitempty"`
}

// LSPTextEdit is a ranged replacement in LSP UTF-16 coordinates.
type LSPTextEdit struct {
	Range   Range  `json:"range"`
	NewText string `json:"newText"`
}

// HoverParams are the params for textDocument/hover.
type HoverParams struct {
	TextDocument TextDocumentIdentifier `json:"textDocument"`
	Position     Position               `json:"position"`
}

// HoverResult is the result of a textDocument/hover request.
type HoverResult struct {
	Contents interface{} `json:"contents"`
	Range    *Range      `json:"range,omitempty"`
}

// DefinitionParams are the params for textDocument/definition.
type DefinitionParams struct {
	TextDocument TextDocumentIdentifier `json:"textDocument"`
	Position     Position               `json:"position"`
}

// Location is a location inside a resource, such as a line inside a text file.
type Location struct {
	URI   string `json:"uri"`
	Range Range  `json:"range"`
}

// LocationLink is a definition link returned by servers that distinguish the
// target selection from the broader target range.
type LocationLink struct {
	TargetURI            string `json:"targetUri"`
	TargetRange          Range  `json:"targetRange"`
	TargetSelectionRange Range  `json:"targetSelectionRange"`
}

// URIFromPath converts a filesystem path to a file:// URI.
func URIFromPath(path string) string {
	return (&url.URL{Scheme: "file", Path: path}).String()
}

// PathFromURI converts a file:// URI back to a filesystem path.
func PathFromURI(uri string) string {
	parsed, err := url.Parse(uri)
	if err != nil || parsed.Scheme != "file" {
		return ""
	}
	return parsed.Path
}
