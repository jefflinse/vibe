package tui

import (
	"fmt"
	"strings"

	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	extast "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/text"
)

var markdownParser = goldmark.New(goldmark.WithExtensions(extension.Table)).Parser()

func renderMarkdownLines(content string, width int) []string {
	width = max(1, width)
	source := []byte(sanitize(content))
	doc := markdownParser.Parse(text.NewReader(source))
	out := renderMarkdownBlocks(doc, source, width)
	for len(out) > 0 && out[0] == "" {
		out = out[1:]
	}
	for len(out) > 0 && out[len(out)-1] == "" {
		out = out[:len(out)-1]
	}
	if len(out) == 0 {
		return []string{""}
	}
	return out
}

func renderMarkdownBlocks(parent ast.Node, source []byte, width int) []string {
	return renderMarkdownBlocksWithSpacing(parent, source, width, true)
}

func renderMarkdownBlocksWithSpacing(parent ast.Node, source []byte, width int, separate bool) []string {
	var out []string
	appendBlock := func(lines []string) {
		if len(lines) == 0 {
			return
		}
		if separate && len(out) > 0 && out[len(out)-1] != "" {
			out = append(out, "")
		}
		out = append(out, lines...)
	}

	for node := parent.FirstChild(); node != nil; node = node.NextSibling() {
		switch n := node.(type) {
		case *ast.Paragraph:
			appendBlock(wrapMarkdownText(renderMarkdownInline(n, source), width))
		case *ast.Heading:
			lines := wrapMarkdownText(renderMarkdownInline(n, source), width)
			style := stText().Bold(true)
			if n.Level <= 2 {
				style = stHeading().Bold(true)
			}
			for i := range lines {
				lines[i] = style.Render(lines[i])
			}
			appendBlock(lines)
		case *ast.List:
			appendBlock(renderMarkdownList(n, source, width))
		case *extast.Table:
			appendBlock(renderMarkdownTable(n, source, width))
		case *ast.Blockquote:
			lines := renderMarkdownBlocks(n, source, width-2)
			for i := range lines {
				lines[i] = stDim().Render("│ ") + lines[i]
			}
			appendBlock(lines)
		case *ast.FencedCodeBlock:
			appendBlock(renderMarkdownCode(n.Lines(), string(n.Language(source)), source, width))
		case *ast.CodeBlock:
			appendBlock(renderMarkdownCode(n.Lines(), "", source, width))
		case *ast.ThematicBreak:
			appendBlock([]string{stDim().Render(strings.Repeat("─", min(width, 24)))})
		case *ast.TextBlock:
			if n.HasChildren() {
				appendBlock(wrapMarkdownText(renderMarkdownInline(n, source), width))
			} else {
				appendBlock(wrapText(strings.TrimSpace(string(n.Lines().Value(source))), width))
			}
		default:
			appendBlock(renderMarkdownBlocks(n, source, width))
		}
	}
	return out
}

func renderMarkdownList(list *ast.List, source []byte, width int) []string {
	var out []string
	index := list.Start
	for item := list.FirstChild(); item != nil; item = item.NextSibling() {
		marker := "•"
		if list.IsOrdered() {
			marker = fmt.Sprintf("%d.", index)
			index++
		}
		prefix := marker + " "
		prefixWidth := lipgloss.Width(prefix)
		lines := renderMarkdownBlocksWithSpacing(item, source, max(1, width-prefixWidth), !list.IsTight)
		for len(lines) > 0 && lines[0] == "" {
			lines = lines[1:]
		}
		for len(lines) > 0 && lines[len(lines)-1] == "" {
			lines = lines[:len(lines)-1]
		}
		for i, line := range lines {
			if i == 0 {
				out = append(out, stText().Render(marker)+" "+line)
			} else {
				out = append(out, strings.Repeat(" ", prefixWidth)+line)
			}
		}
	}
	return out
}

type markdownTableRow struct {
	cells  []string
	header bool
}

func renderMarkdownTable(table *extast.Table, source []byte, width int) []string {
	rows := markdownTableRows(table, source)
	if len(rows) == 0 {
		return nil
	}
	columns := 0
	for _, row := range rows {
		columns = max(columns, len(row.cells))
	}
	if columns == 0 {
		return nil
	}

	const separatorWidth = 3 // " │ "
	available := width - separatorWidth*(columns-1)
	if available < columns*6 {
		return renderStackedMarkdownTable(rows, width)
	}

	widths := make([]int, columns)
	for _, row := range rows {
		for column, cell := range row.cells {
			widths[column] = max(widths[column], lipgloss.Width(cell))
		}
	}
	for i := range widths {
		widths[i] = max(widths[i], 1)
	}
	for excess := tableWidth(widths) - available; excess > 0; excess = tableWidth(widths) - available {
		shrinkable := 0
		for _, columnWidth := range widths {
			if columnWidth > 4 {
				shrinkable++
			}
		}
		if shrinkable == 0 {
			return renderStackedMarkdownTable(rows, width)
		}
		share := max(1, (excess+shrinkable-1)/shrinkable)
		remaining := excess
		for i, columnWidth := range widths {
			delta := min(max(0, columnWidth-4), share, remaining)
			widths[i] -= delta
			remaining -= delta
			if remaining == 0 {
				break
			}
		}
	}

	var out []string
	for _, row := range rows {
		cells := make([][]string, columns)
		rowHeight := 1
		for column := range columns {
			cell := ""
			if column < len(row.cells) {
				cell = row.cells[column]
			}
			cells[column] = wrapTableCell(cell, widths[column])
			rowHeight = max(rowHeight, len(cells[column]))
		}
		for line := range rowHeight {
			parts := make([]string, columns)
			for column := range columns {
				cell := ""
				if line < len(cells[column]) {
					cell = cells[column][line]
				}
				cell = alignMarkdownTableCell(cell, widths[column], tableAlignment(table, column))
				if row.header {
					cell = stText().Bold(true).Render(ansi.Strip(cell))
				}
				parts[column] = cell
			}
			out = append(out, strings.Join(parts, stDim().Render(" │ ")))
		}
		if row.header {
			parts := make([]string, columns)
			for column := range columns {
				parts[column] = strings.Repeat("─", widths[column])
			}
			out = append(out, stDim().Render(strings.Join(parts, "─┼─")))
		}
	}
	return out
}

func markdownTableRows(table *extast.Table, source []byte) []markdownTableRow {
	var rows []markdownTableRow
	for node := table.FirstChild(); node != nil; node = node.NextSibling() {
		row := markdownTableRow{}
		switch node.(type) {
		case *extast.TableHeader:
			row.header = true
		case *extast.TableRow:
		default:
			continue
		}
		for cell := node.FirstChild(); cell != nil; cell = cell.NextSibling() {
			row.cells = append(row.cells, strings.TrimSpace(strings.ReplaceAll(renderMarkdownInline(cell, source), "\n", " ")))
		}
		rows = append(rows, row)
	}
	return rows
}

func renderStackedMarkdownTable(rows []markdownTableRow, width int) []string {
	var headers []string
	if rows[0].header {
		headers = rows[0].cells
		rows = rows[1:]
	}
	if len(rows) == 0 {
		var out []string
		for _, header := range headers {
			out = append(out, wrapTableCell(styleMarkdownText(ansi.Strip(header), stText().Bold(true).Render), width)...)
		}
		return out
	}
	var out []string
	for rowIndex, row := range rows {
		if rowIndex > 0 {
			out = append(out, "")
		}
		for column, value := range row.cells {
			label := fmt.Sprintf("Column %d", column+1)
			if column < len(headers) && ansi.Strip(headers[column]) != "" {
				label = ansi.Strip(headers[column])
			}
			label = ansi.Truncate(label, max(0, width-1), "…")
			prefix := stText().Bold(true).Render(label+":") + " "
			available := width - lipgloss.Width(prefix)
			if available < 8 {
				out = append(out, strings.TrimSuffix(prefix, " "))
				indent := "  "
				if width-lipgloss.Width(indent) < 8 {
					indent = ""
				}
				for _, text := range wrapTableCell(value, width-lipgloss.Width(indent)) {
					out = append(out, indent+text)
				}
				continue
			}
			lines := wrapTableCell(value, available)
			for line, text := range lines {
				if line == 0 {
					out = append(out, prefix+text)
				} else {
					out = append(out, strings.Repeat(" ", lipgloss.Width(prefix))+text)
				}
			}
		}
	}
	return out
}

func wrapTableCell(s string, width int) []string {
	width = max(1, width)
	if lipgloss.Width(s) <= width {
		return []string{s}
	}
	return strings.Split(ansi.Hardwrap(s, width, true), "\n")
}

func tableWidth(widths []int) int {
	total := 0
	for _, width := range widths {
		total += width
	}
	return total
}

func tableAlignment(table *extast.Table, column int) extast.Alignment {
	if column < len(table.Alignments) {
		return table.Alignments[column]
	}
	return extast.AlignNone
}

func alignMarkdownTableCell(cell string, width int, alignment extast.Alignment) string {
	padding := max(0, width-lipgloss.Width(cell))
	switch alignment {
	case extast.AlignRight:
		return strings.Repeat(" ", padding) + cell
	case extast.AlignCenter:
		left := padding / 2
		return strings.Repeat(" ", left) + cell + strings.Repeat(" ", padding-left)
	default:
		return cell + strings.Repeat(" ", padding)
	}
}

func renderMarkdownCode(lines *text.Segments, language string, source []byte, width int) []string {
	var raw strings.Builder
	for i := 0; i < lines.Len(); i++ {
		segment := lines.At(i)
		raw.WriteString(string(segment.Value(source)))
	}
	hl := highlightCode(raw.String(), language)
	var out []string
	if language != "" {
		out = append(out, stDim().Render(language))
	}
	if len(hl) == 0 {
		out = append(out, stDim().Render("│"))
		return out
	}
	for _, line := range hl {
		line = ansi.Truncate(line, max(1, width-2), "…")
		out = append(out, stDim().Render("│ ")+line)
	}
	return out
}

func wrapMarkdownText(s string, width int) []string {
	parts := strings.Split(s, "\n")
	var out []string
	for _, part := range parts {
		out = append(out, wrapText(part, width)...)
	}
	return out
}

func renderMarkdownInline(parent ast.Node, source []byte) string {
	var out strings.Builder
	for node := parent.FirstChild(); node != nil; node = node.NextSibling() {
		switch n := node.(type) {
		case *ast.Text:
			out.Write(n.Value(source))
			if n.HardLineBreak() {
				out.WriteByte('\n')
			} else if n.SoftLineBreak() {
				out.WriteByte(' ')
			}
		case *ast.String:
			out.Write(n.Value)
		case *ast.CodeSpan:
			out.WriteString(styleMarkdownText(renderMarkdownInline(n, source), stCode().Render))
		case *ast.Emphasis:
			style := stText().Italic(true)
			if n.Level == 2 {
				style = stText().Bold(true)
			}
			out.WriteString(styleMarkdownText(renderMarkdownInline(n, source), style.Render))
		case *ast.Link:
			label := renderMarkdownInline(n, source)
			destination := string(n.Destination)
			out.WriteString(styleMarkdownText(label, stText().Underline(true).Render))
			if destination != "" && destination != label {
				out.WriteString(styleMarkdownText(" ("+destination+")", stDim().Render))
			}
		case *ast.Image:
			out.WriteString(styleMarkdownText("[image: "+renderMarkdownInline(n, source)+"]", stDim().Render))
		case *ast.AutoLink:
			out.WriteString(styleMarkdownText(string(n.Label(source)), stText().Underline(true).Render))
		case *ast.RawHTML:
			// Ignore tags in model output rather than sending terminal-like bytes.
		default:
			out.WriteString(renderMarkdownInline(n, source))
		}
	}
	return out.String()
}

// styleMarkdownText styles each grapheme independently so SGR sequences
// stay balanced when the width wrapper breaks a styled span across lines.
func styleMarkdownText(s string, render func(...string) string) string {
	var out strings.Builder
	for len(s) > 0 {
		cluster, _ := ansi.FirstGraphemeCluster(s, ansi.GraphemeWidth)
		if cluster == "" {
			break
		}
		out.WriteString(render(cluster))
		s = s[len(cluster):]
	}
	return out.String()
}
