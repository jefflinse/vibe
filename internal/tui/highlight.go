package tui

import (
	"bytes"
	"strings"

	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/formatters"
	"github.com/alecthomas/chroma/v2/lexers"
)

// vibeCodeStyle maps chroma tokens onto the vibe palette (which is
// Dracula anyway) with NO background entry — highlighted code sits on
// the terminal's own canvas instead of a tinted box.
var vibeCodeStyle = chroma.MustNewStyle("vibe-code", chroma.StyleEntries{
	chroma.Comment:             "#6272a4 italic",
	chroma.CommentPreproc:      "#bd93f9",
	chroma.Keyword:             "#ff79c6",
	chroma.Operator:            "#ff79c6",
	chroma.OperatorWord:        "#ff79c6",
	chroma.NameFunction:        "#50fa7b",
	chroma.NameClass:           "#8be9fd",
	chroma.NameBuiltin:         "#8be9fd",
	chroma.NameTag:             "#ff79c6",
	chroma.NameAttribute:       "#50fa7b",
	chroma.NameDecorator:       "#50fa7b",
	chroma.NameConstant:        "#bd93f9",
	chroma.LiteralString:       "#f1fa8c",
	chroma.LiteralStringEscape: "#ffb86c",
	chroma.LiteralNumber:       "#bd93f9",
	chroma.GenericDeleted:      "#ff5555",
	chroma.GenericInserted:     "#50fa7b",
	chroma.GenericHeading:      "#bd93f9 bold",
	chroma.GenericSubheading:   "#8be9fd",
})

// Truecolor output; bubbletea's renderer downsamples to the terminal's
// actual profile on the way out.
var codeFormatter = formatters.Get("terminal16m")

// highlightCode renders source with vibe colors, one styled string per
// line. Unknown languages fall back to content analysis, then to
// plaintext — it never fails, worst case it's unstyled.
func highlightCode(source, language string) []string {
	lexer := lexers.Get(language)
	if lexer == nil {
		lexer = lexers.Analyse(source)
	}
	if lexer == nil {
		lexer = lexers.Fallback
	}
	fallback := func() []string {
		return strings.Split(strings.TrimRight(source, "\n"), "\n")
	}
	it, err := chroma.Coalesce(lexer).Tokenise(nil, source)
	if err != nil {
		return fallback()
	}
	var buf bytes.Buffer
	if err := codeFormatter.Format(&buf, vibeCodeStyle, it); err != nil {
		return fallback()
	}
	out := strings.Split(strings.TrimRight(buf.String(), "\n"), "\n")
	if len(out) == 1 && strings.TrimSpace(out[0]) == "" {
		return nil
	}
	return out
}
