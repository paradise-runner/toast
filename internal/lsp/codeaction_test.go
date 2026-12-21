package lsp

import (
	"encoding/json"
	"testing"
)

func TestParseCodeActionsChangesAndDocumentChanges(t *testing.T) {
	raw := json.RawMessage(`[
		{
			"title": "Replace with 'the'",
			"kind": "quickfix",
			"edit": {
				"changes": {
					"file:///tmp/notes.md": [{
						"range": {"start": {"line": 0, "character": 0}, "end": {"line": 0, "character": 3}},
						"newText": "the"
					}]
				}
			}
		},
		{
			"title": "Replace with 'other'",
			"kind": "quickfix",
			"edit": {
				"documentChanges": [{
					"textDocument": {"uri": "file:///tmp/notes.md", "version": 1},
					"edits": [
						{"range": {"start": {"line": 0, "character": 0}, "end": {"line": 0, "character": 3}}, "newText": "other"},
						{"range": {"start": {"line": 0, "character": 4}, "end": {"line": 0, "character": 9}}, "newText": "quick"}
					]
				}]
			}
		},
		{
			"title": "Refactor something",
			"kind": "refactor",
			"edit": {
				"changes": {"file:///tmp/notes.md": [{"range": {"start": {"line": 0, "character": 0}, "end": {"line": 0, "character": 3}}, "newText": "x"}]}
			}
		},
		{
			"title": "Edit another file",
			"kind": "quickfix",
			"edit": {
				"changes": {"file:///tmp/other.md": [{"range": {"start": {"line": 0, "character": 0}, "end": {"line": 0, "character": 3}}, "newText": "x"}]}
			}
		}
	]`)

	actions := parseCodeActions(raw, "/tmp/notes.md")
	if len(actions) != 2 {
		t.Fatalf("actions = %#v, want 2", actions)
	}
	if actions[0].Title != "Replace with 'the'" || len(actions[0].Edits) != 1 || actions[0].Edits[0].NewText != "the" {
		t.Fatalf("action 0 = %#v", actions[0])
	}
	if actions[1].Title != "Replace with 'other'" || len(actions[1].Edits) != 2 || actions[1].Edits[1].EndCol != 9 {
		t.Fatalf("action 1 = %#v", actions[1])
	}
}
