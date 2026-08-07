package main

import (
	"regexp"
	"strings"
	"testing"
)

func TestHighlightLinesGo(t *testing.T) {
	src := "func add(a int) int {\n\treturn a + 1 // note\n}"
	lines := highlightLines(src, lexerFor("x.go"), 3)
	if len(lines) != 3 {
		t.Fatalf("got %d lines, want 3", len(lines))
	}
	if !strings.Contains(lines[0], `<span class=hl-k>func</span>`) {
		t.Errorf("line 0 should color the keyword: %q", lines[0])
	}
	if !strings.Contains(lines[1], `hl-c`) || !strings.Contains(lines[1], "// note") {
		t.Errorf("line 1 should color the comment: %q", lines[1])
	}
	// The visible text must survive untouched once tags are stripped.
	strip := regexp.MustCompile(`<[^>]*>`)
	got := strip.ReplaceAllString(strings.Join(lines, "\n"), "")
	if got != esc(src) {
		t.Errorf("stripped text = %q, want %q", got, esc(src))
	}
}

func TestHighlightUnknownFallsBackToPlain(t *testing.T) {
	src := "a < b && c\nx"
	lines := highlightLines(src, lexerFor("data.unknownext"), 2)
	if len(lines) != 2 {
		t.Fatalf("got %d lines, want 2", len(lines))
	}
	// No lexer: lines are plain escaped text, no spans, but still escaped.
	if strings.Contains(lines[0], "<span") {
		t.Errorf("unknown type must not be highlighted: %q", lines[0])
	}
	if lines[0] != "a &lt; b &amp;&amp; c" {
		t.Errorf("line 0 = %q, want escaped plain text", lines[0])
	}
}

func TestHighlightAlignsToWant(t *testing.T) {
	// want larger than the source line count must not panic or misalign.
	lines := highlightLines("only one line", lexerFor("x.go"), 3)
	if len(lines) != 3 {
		t.Fatalf("got %d lines, want 3", len(lines))
	}
}
