package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestHighlightGo(t *testing.T) {
	src := "package main\n\nfunc main() {\n\ts := \"hi\" // chill\n}\n"
	lines := highlightCode(src, "go")
	if len(lines) < 3 {
		t.Fatalf("got %d lines, want the full block", len(lines))
	}
	joined := strings.Join(lines, "\n")
	if !strings.Contains(joined, "38;2;255;121;198") {
		t.Fatalf("expected pink keywords, got: %q", ansi.Strip(joined))
	}
	if !strings.Contains(joined, "38;2;241;250;140") {
		t.Fatalf("expected yellow string literal, got: %q", ansi.Strip(joined))
	}
	if strings.Contains(joined, "48;2;") {
		t.Fatal("highlighter emitted background colors — style should be bg-free")
	}
	if plain := ansi.Strip(joined); !strings.Contains(plain, "func main()") {
		t.Fatalf("content mangled: %q", plain)
	}
}

func TestHighlightUnknownLanguage(t *testing.T) {
	lines := highlightCode("just some plain words", "definitelynotalanguage")
	if len(lines) != 1 {
		t.Fatalf("got %d lines, want 1", len(lines))
	}
	if plain := ansi.Strip(lines[0]); plain != "just some plain words" {
		t.Fatalf("content mangled: %q", plain)
	}
}

func TestMarkdownCodeBlockHighlighted(t *testing.T) {
	doc := "check this out:\n\n```go\nfunc hi() { x := \"yo\" }\n```\n\ndone"
	lines := renderMarkdownLines(doc, 60)
	joined := strings.Join(lines, "\n")
	if !strings.Contains(joined, "38;2;255;121;198") {
		t.Fatalf("fenced go block not highlighted: %q", ansi.Strip(joined))
	}
	if !strings.Contains(joined, "│") {
		t.Fatal("code rail missing")
	}
}

func TestMarkdownCodeBlockTruncatesWithoutPanic(t *testing.T) {
	doc := "```go\nfunc loooooooooooooooooong() {}\n```"
	lines := renderMarkdownLines(doc, 20)
	if len(lines) == 0 {
		t.Fatal("no lines rendered")
	}
}
