package tui

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/jefflinse/vibe/internal/agent"
)

// The command palette: type "/" in the composer and the menu stacks
// inside the input box — same home as the attention dock. The palette
// IS the help: every command, theme and model shows itself with a live
// hint (theme rows render their own swatches, model rows their load
// state). Fun rows sort before destructive ones.

type slashItem struct {
	title string
	desc  string
	hint  string // pre-styled, right-aligned
	exec  func(m *model, args string) tea.Cmd
	score int
}

const maxPaletteRows = 6

type modelChoice struct {
	ID     string
	Loaded bool
}

func (m *model) allSlashItems() []slashItem {
	items := []slashItem{
		{title: "/help", desc: "the palette IS the help", hint: stDim().Render("you found it"), exec: func(m *model, _ string) tea.Cmd {
			m.toast("this IS the help, brah ✦ arrows to cruise, tab to complete", th.cyan)
			return nil
		}},
		{title: "/party", desc: "manual drop", hint: stDim().Render("no banger required"), exec: func(m *model, _ string) tea.Cmd {
			m.dropUntil = time.Now().Add(dropDuration)
			m.toast("🔥 MANUAL DROP — no music needed", th.orange)
			return nil
		}},
		{title: "/theme auto", desc: "dress like the album", hint: m.autoThemeHint(), exec: func(m *model, _ string) tea.Cmd {
			m.themeCommand("/theme auto")
			return nil
		}},
	}
	for _, name := range themeOrder {
		items = append(items, slashItem{
			title: "/theme " + name,
			desc:  "re-skin the TUI",
			hint:  themeSwatch(name),
			exec: func(m *model, _ string) tea.Cmd {
				m.themeCommand("/theme " + name)
				return nil
			},
		})
	}
	items = append(items,
		slashItem{title: "/bpm", desc: "ride a different tempo", hint: m.bpmHint(), exec: cmdBPM},
		slashItem{title: "/model", desc: "show the models", hint: stDim().Render(m.modelName), exec: cmdModel},
	)
	for _, mc := range m.modelChoices {
		items = append(items, slashItem{
			title: "/model " + mc.ID,
			desc:  "switch model",
			hint:  m.modelRowHint(mc),
			exec: func(m *model, _ string) tea.Cmd {
				m.switchModel(mc.ID)
				return nil
			},
		})
	}
	items = append(items,
		slashItem{title: "/clear", desc: "fresh session, fresh vibes", hint: stDim().Render("wipes the plan too"), exec: cmdClear},
		slashItem{title: "/quit", desc: "catch you later", hint: stDim().Render("ctrl+c also works"), exec: func(m *model, _ string) tea.Cmd {
			return tea.Quit
		}},
		slashItem{title: "/exit", desc: "same as /quit but dramatic", hint: stDim().Render("tea.Quit ✦"), exec: func(m *model, _ string) tea.Cmd {
			m.toast("bye brah ✦ catch you on the flip side", th.pink)
			return tea.Quit
		}},
	)
	return items
}

func cmdClear(m *model, _ string) tea.Cmd {
	m.blocks = nil
	m.blocks = append(m.blocks,
		&block{kind: blkWelcome, accent: m.beat.beat},
		&block{kind: blkInfo, text: "fresh session, fresh vibes ✦"},
	)
	m.scroll = 0
	m.follow = true
	m.batt.reset()
	m.todos = nil
	m.focusComposer()
	if m.busy {
		m.toast("clearing lands after this vibe finishes", th.mint)
	}
	return func() tea.Msg {
		m.agent.Controls <- agent.CtrlClear
		return nil
	}
}

func cmdBPM(m *model, args string) tea.Cmd {
	fields := strings.Fields(args)
	if len(fields) == 0 {
		m.bpmOverride = 0
		m.applyMusic(m.music)
		m.toast("riding the metadata again ✦", th.cyan)
		return nil
	}
	n, err := strconv.Atoi(fields[0])
	if err != nil || n < 20 || n > 300 {
		m.toast("give me a real tempo — /bpm 20..300", th.err)
		return nil
	}
	m.bpmOverride = n
	m.applyMusic(m.music)
	m.toast(fmt.Sprintf("manual groove locked: %d bpm ✦", n), th.pink)
	return nil
}

func cmdModel(m *model, args string) tea.Cmd {
	if strings.TrimSpace(args) == "" {
		m.toast("model: "+m.modelName+" — /model <id> to switch", th.cyan)
		return nil
	}
	m.switchModel(strings.Fields(args)[0])
	return nil
}

func (m *model) switchModel(id string) {
	if m.onModelChange != nil {
		m.onModelChange(id)
	}
	m.modelName = id
	m.toast("model: "+id+" ✦ next turn rides it", th.pink)
}

func (m *model) autoThemeHint() string {
	if m.autoTheme {
		return lipgloss.NewStyle().Foreground(lipgloss.Color(th.mint)).Render("on")
	}
	return stDim().Render("off")
}

func (m *model) bpmHint() string {
	if m.bpmOverride > 0 {
		return accentStyle(th.orange).Render(fmt.Sprintf("%d · manual", m.bpmOverride))
	}
	return stDim().Render(fmt.Sprintf("%d · auto", m.effectiveBPM()))
}

func (m *model) modelRowHint(mc modelChoice) string {
	if mc.ID == m.modelName {
		return lipgloss.NewStyle().Foreground(lipgloss.Color(th.mint)).Render("● current")
	}
	if mc.Loaded {
		return stDim().Render("loaded")
	}
	return ""
}

// themeSwatch previews a theme's accents as colored dots.
func themeSwatch(name string) string {
	t, ok := themes[name]
	if !ok {
		return ""
	}
	var sb strings.Builder
	for i, hex := range t.accents {
		if i >= 4 {
			break
		}
		sb.WriteString(lipgloss.NewStyle().Foreground(lipgloss.Color(hex)).Render("●"))
	}
	return sb.String()
}

// ---- fuzzy matching ----

// fuzzyMatch scores pattern as a case-insensitive subsequence of s;
// -1 means no match. Word-starts and prefixes score higher so the
// obvious hit floats to the top.
func fuzzyMatch(pattern, s string) (int, []bool) {
	if pattern == "" {
		return 1000, nil
	}
	p := strings.ToLower(pattern)
	l := strings.ToLower(s)
	lr := []rune(l)
	matched := make([]bool, len(lr))
	pi := 0
	score := 0
	for i, r := range lr {
		if pi >= len(p) {
			break
		}
		if byte(r) == p[pi] {
			matched[i] = true
			pi++
			switch {
			case i == 0:
				score += 3
			case lr[i-1] == ' ':
				score += 2
			default:
				score++
			}
		}
	}
	if pi < len(p) {
		return -1, nil
	}
	return score, matched
}

// ---- palette state ----

// paletteOpen: the composer holds a slash command and the dock doesn't
// have focus — the palette temporarily replaces the dock inside the
// input box (you're typing a command, not reading todos).
func (m *model) paletteOpen() bool {
	return m.dockFocus < 0 && strings.HasPrefix(strings.TrimLeft(m.composer.Value(), " "), "/")
}

func (m *model) palettePattern() string {
	v := strings.TrimLeft(m.composer.Value(), " ")
	v = strings.TrimPrefix(v, "/")
	f := strings.Fields(v)
	if len(f) == 0 {
		return ""
	}
	return f[0]
}

// syncPalette resets selection whenever the filter changes.
func (m *model) syncPalette() {
	if p := m.palettePattern(); p != m.lastFilter {
		m.lastFilter = p
		m.cmdSel = 0
	}
}

func (m *model) paletteItems() []slashItem {
	pattern := m.palettePattern()
	all := m.allSlashItems()
	out := make([]slashItem, 0, len(all))
	for _, it := range all {
		if score, _ := fuzzyMatch(pattern, strings.TrimPrefix(it.title, "/")); score >= 0 {
			it.score = score
			out = append(out, it)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].score > out[j].score })
	// selection navigates only the visible window
	visible := min(len(out), maxPaletteRows)
	m.cmdSel = min(max(m.cmdSel, 0), max(visible-1, 0))
	return out
}

// runSlash executes a submitted slash line: exact title match wins,
// else the highlighted row, else a chill error toast.
func (m *model) runSlash(text string) tea.Cmd {
	fields := strings.Fields(text)
	if len(fields) == 0 {
		return nil
	}
	cmdToken := strings.TrimPrefix(fields[0], "/")
	args := strings.Join(fields[1:], " ")
	items := m.paletteItems()
	for _, it := range items {
		if strings.TrimPrefix(it.title, "/") == cmdToken {
			return it.exec(m, args)
		}
	}
	if len(items) > 0 {
		return items[m.cmdSel].exec(m, args)
	}
	m.toast("no command like "+fields[0]+" — type / to see the menu, brah", th.err)
	return nil
}

// ---- palette rendering ----

func (m *model) paletteHeight() int {
	n := min(len(m.paletteItems()), maxPaletteRows)
	if n == 0 {
		return 1 // the "nothing matches" line
	}
	return n
}

func (m *model) paletteLines(inner int) []string {
	items := m.paletteItems()
	if len(items) == 0 {
		return []string{stDim().Render("  nothing matches — backspace or /help")}
	}
	if len(items) > maxPaletteRows {
		items = items[:maxPaletteRows]
	}
	pattern := m.palettePattern()
	var out []string
	for i, it := range items {
		prefix := "  "
		title := renderPaletteTitle(it.title, pattern, false, m.liveAccent())
		if i == m.cmdSel {
			accent := m.liveAccent()
			prefix = accentStyle(accent).Bold(true).Render("▸ ")
			title = renderPaletteTitle(it.title, pattern, true, accent)
		}
		left := prefix + title + "  " + stDim().Render(it.desc)
		line := joinSpaced(inner, []string{left}, it.hint)
		if line == "" {
			line = truncateText(prefix+title+"  "+stDim().Render(it.desc), inner)
		}
		out = append(out, line)
	}
	return out
}

// renderPaletteTitle styles the title; on the selected row everything
// goes accent-bold, otherwise matched runes glow and the rest stays
// text-colored.
func renderPaletteTitle(title, pattern string, selected bool, accent string) string {
	if selected {
		return accentStyle(accent).Bold(true).Render(title)
	}
	_, matched := fuzzyMatch(pattern, strings.TrimPrefix(title, "/"))
	if matched == nil {
		return stText().Render(title)
	}
	var sb strings.Builder
	mi := 0
	for i, r := range title {
		seg := string(r)
		if i == 0 {
			sb.WriteString(stDim().Render(seg))
			continue
		}
		if mi < len(matched) && matched[mi] {
			sb.WriteString(accentStyle(accent).Bold(true).Render(seg))
		} else {
			sb.WriteString(stText().Render(seg))
		}
		mi++
	}
	return sb.String()
}
