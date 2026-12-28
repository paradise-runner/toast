package editor

import (
	"reflect"
	"testing"

	"github.com/paradise-runner/toast/internal/messages"
)

func TestHeadings(t *testing.T) {
	content := "# Title\n\nintro\n\n## Setup ##\n```sh\n# not a heading\n```\n#hashtag\n### C#\n##\n"
	m := newTestModelWithPath(content, "post.md", 1)
	want := []messages.Heading{
		{Line: 0, Level: 1, Text: "Title"},
		{Line: 4, Level: 2, Text: "Setup"},
		{Line: 9, Level: 3, Text: "C#"},
		{Line: 10, Level: 2, Text: ""},
	}
	if got := m.Headings(); !reflect.DeepEqual(got, want) {
		t.Fatalf("headings = %+v, want %+v", got, want)
	}
	if got := newTestModelWithPath("# comment\n", "main.py", 1).Headings(); got != nil {
		t.Fatalf("headings of a Python file = %+v, want none", got)
	}
}
