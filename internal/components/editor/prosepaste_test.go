package editor

import "testing"

func TestCleanProsePaste(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{"empty", "", ""},
		{"single line unchanged", "hello world", "hello world"},
		{
			"hard-wrapped paragraph is rejoined",
			"The quick brown fox\njumps over the\nlazy dog.",
			"The quick brown fox jumps over the lazy dog.",
		},
		{
			"blank line keeps paragraphs apart",
			"first para\nwraps here\n\nsecond para\nwraps too",
			"first para wraps here\n\nsecond para wraps too",
		},
		{
			"three or more blank lines collapse to one",
			"a\n\n\n\nb\n\n\nc",
			"a\n\nb\n\nc",
		},
		{
			"trailing whitespace trimmed",
			"one  \ntwo\t\n\nthree ",
			"one two\n\nthree",
		},
		{
			"whitespace-only lines count as blank",
			"a\n   \n\t\nb",
			"a\n\nb",
		},
		{"nbsp becomes space", "a\u00a0b", "a b"},
		{"zero-width space dropped", "a\u200bb", "ab"},
		{"word joiner dropped", "a\u2060b", "ab"},
		{"bom dropped", "\ufeffhello", "hello"},
		{"soft hyphen dropped", "inter\u00adnational", "international"},
		{
			"zwj kept so emoji sequences survive",
			"family \U0001F468\u200d\U0001F469\u200d\U0001F467",
			"family \U0001F468\u200d\U0001F469\u200d\U0001F467",
		},
		{"smart quotes kept", "\u201cquoted\u201d and \u2018single\u2019", "\u201cquoted\u201d and \u2018single\u2019"},
		{
			"crlf input normalized before joining",
			"one\r\ntwo\r\n\r\nthree",
			"one two\n\nthree",
		},
		{
			"bullet list items stay on their own lines",
			"Intro text\n- first\n- second\n* third\n+ fourth",
			"Intro text\n- first\n- second\n* third\n+ fourth",
		},
		{
			"ordered list items stay on their own lines",
			"1. one\n2. two\n3) three",
			"1. one\n2. two\n3) three",
		},
		{
			"line after a list item is not joined into it",
			"- item\nnext line",
			"- item\nnext line",
		},
		{
			"heading is a boundary",
			"# Title\nbody line\nwraps",
			"# Title\nbody line wraps",
		},
		{
			"paragraph before heading not joined",
			"text\n## Heading",
			"text\n## Heading",
		},
		{"hashtag word is prose", "see\n#tag here", "see #tag here"},
		{
			"blockquote lines kept",
			"> quoted line\n> another\nafter",
			"> quoted line\n> another\nafter",
		},
		{
			"indented code kept",
			"para\n    code line\n    more code\nend",
			"para\n    code line\n    more code\nend",
		},
		{
			"fenced code kept verbatim",
			"before\n```go\nfunc a() {\n\n\n\n}\n```\nafter\nwrap",
			"before\n```go\nfunc a() {\n\n\n\n}\n```\nafter wrap",
		},
		{
			"tilde fence kept",
			"~~~\nx\ny\n~~~",
			"~~~\nx\ny\n~~~",
		},
		{
			"table rows kept",
			"| a | b |\n| - | - |\n| 1 | 2 |",
			"| a | b |\n| - | - |\n| 1 | 2 |",
		},
		{
			"thematic break kept",
			"above\n---\nbelow",
			"above\n---\nbelow",
		},
		{
			"setext underline kept",
			"Title\n=====\ntext",
			"Title\n=====\ntext",
		},
		{
			"backslash hard break kept",
			"line one\\\nline two",
			"line one\\\nline two",
		},
		{
			"leading and trailing newlines kept",
			"\nhello\nworld\n",
			"\nhello world\n",
		},
		{
			"multibyte text joins cleanly",
			"Merhaba dünya,\nnasılsın?",
			"Merhaba dünya, nasılsın?",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := cleanProsePaste(tt.input); got != tt.want {
				t.Fatalf("cleanProsePaste(%q)\n got %q\nwant %q", tt.input, got, tt.want)
			}
		})
	}
}

func TestIsProsePath(t *testing.T) {
	tests := []struct {
		path string
		want bool
	}{
		{"notes.md", true},
		{"README.MD", true},
		{"post.markdown", true},
		{"doc.mdx", true},
		{"a.txt", true},
		{"a.text", true},
		{"main.go", false},
		{"app.log", false},
		{"Makefile", false},
		{"", false},
	}
	for _, tt := range tests {
		if got := isProsePath(tt.path); got != tt.want {
			t.Errorf("isProsePath(%q) = %v, want %v", tt.path, got, tt.want)
		}
	}
}
