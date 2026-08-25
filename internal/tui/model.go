package tui

import (
	"strings"
	"time"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/textarea"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/jefflinse/vibe/internal/agent"
	"github.com/jefflinse/vibe/internal/music"
)

type agentEventMsg agent.Event
type musicMsg music.State

// The event-bus cmds: each blocks on its channel inside a tea.Cmd
// goroutine and is re-issued by Update after every delivery. Channels
// are never closed; context cancellation is the sole shutdown signal.
func waitAgentEvent(ch <-chan agent.Event) tea.Cmd {
	return func() tea.Msg {
		e, ok := <-ch
		if !ok {
			return nil
		}
		return agentEventMsg(e)
	}
}

func waitMusicEvent(ch <-chan music.State) tea.Cmd {
	return func() tea.Msg {
		s, ok := <-ch
		if !ok {
			return nil
		}
		return musicMsg(s)
	}
}

const maxComposerLines = 10000

// widthCap <= 0 means no cap: the layout fills the terminal width.
// VIBE_WIDTH sets a cap for those who want one.

type toast struct {
	text  string
	style lipgloss.Style
	at    time.Time
}

type model struct {
	agent     *agent.Agent
	musicCh   <-chan music.State
	modelName string

	width, height int
	widthCap      int // max chat column width; VIBE_WIDTH overrides the 100 default
	composer      textarea.Model

	blocks   []*block
	scroll   int
	follow   bool
	linesLen int // updated during View; scroll clamp math reads it

	busy      bool
	beat      beatState
	music     music.State
	now       time.Time
	dropUntil time.Time
	batt      battery
	lastErrAt time.Time

	autoTheme      bool   // chameleon: theme follows album art
	chameleonTrack string // track the current auto theme came from
	todos          []agent.TodoItem
	dockFocus      int // -1 = composer; >= 0 = index into todos (the attention dock)

	cmdSel        int    // palette selection index
	lastFilter    string // last palette pattern (resets selection on change)
	modelChoices  []modelChoice
	bpmOverride   int // >0: manual tempo beats metadata
	onModelChange func(string)

	toasts []toast
}

func newModel(a *agent.Agent, musicCh <-chan music.State, modelName string, ctxWindow int) *model {
	ti := textarea.New()
	ti.Placeholder = "drop those vibes... ✦"
	ti.ShowLineNumbers = false
	ti.CharLimit = 0
	ti.DynamicHeight = true
	ti.MinHeight = 1
	ti.MaxHeight = 5
	ti.MaxContentHeight = int(^uint(0) >> 1)
	ti.SetHeight(1)
	ti.SetPromptFunc(2, func(info textarea.PromptInfo) string {
		if info.LineNumber == 0 {
			return "✎ "
		}
		return "  "
	})
	// Enter sends (intercepted in onKey before the composer sees it);
	// Shift+Enter is the only way to insert a newline.
	ti.KeyMap.InsertNewline = key.NewBinding(key.WithKeys("shift+enter"))
	ti.KeyMap.Paste = key.NewBinding()
	plain := lipgloss.NewStyle()
	styles := ti.Styles()
	styles.Focused.Base = plain
	styles.Focused.CursorLine = plain
	styles.Focused.Text = plain
	styles.Focused.Placeholder = plain.Foreground(lipgloss.Color(th.muted))
	styles.Focused.EndOfBuffer = plain
	styles.Blurred = styles.Focused
	ti.SetStyles(styles)
	ti.Focus()

	m := &model{
		agent:     a,
		musicCh:   musicCh,
		modelName: modelName,
		composer:  ti,
		width:     80,
		widthCap:  0, // fill the terminal; VIBE_WIDTH can set a cap
		height:    24,
		follow:    true,
		beat:      newBeatState(),
		batt:      battery{window: ctxWindow},
		dockFocus: -1,
	}
	m.blocks = append(m.blocks, &block{kind: blkWelcome, accent: 0})
	return m
}

func (m *model) Init() tea.Cmd {
	return tea.Batch(waitAgentEvent(m.agent.Events), waitMusicEvent(m.musicCh), animTick())
}

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.resizeComposer()
		m.clampScroll()

	case tea.KeyPressMsg:
		return m.onKey(msg)

	case tea.MouseWheelMsg:
		delta := 3
		if msg.Button == tea.MouseWheelUp {
			delta = -3
		}
		m.scrollBy(delta)

	case tea.PasteMsg:
		if m.dockFocus >= 0 {
			m.focusComposer()
		}
		msg.Content = strings.ReplaceAll(msg.Content, "\r\n", "\n")
		msg.Content = strings.ReplaceAll(msg.Content, "\r", "\n")
		if strings.Count(m.composer.Value(), "\n")+strings.Count(msg.Content, "\n")+1 > maxComposerLines {
			m.toast("that paste is a LOT — even for me", th.err)
			return m, nil
		}
		var cmd tea.Cmd
		m.composer, cmd = m.composer.Update(msg)
		m.syncPalette()
		return m, cmd

	case agentEventMsg:
		m.applyAgentEvent(agent.Event(msg))
		return m, waitAgentEvent(m.agent.Events)

	case musicMsg:
		m.applyMusic(music.State(msg))
		return m, waitMusicEvent(m.musicCh)

	case animMsg:
		m.now = time.Time(msg)
		m.beat.advance(m.now)
		m.expireToasts()
		return m, animTick()
	}
	return m, nil
}

func (m *model) onKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	// The attention dock: when an item is focused, keys act on it until
	// the user returns to the composer (up/esc/typing).
	if m.dockFocus >= 0 {
		switch msg.String() {
		case "ctrl+c":
			return m, tea.Quit
		case "down":
			if m.dockFocus >= len(m.todos)-1 {
				m.focusComposer()
			} else {
				m.dockFocus++
			}
			return m, nil
		case "up":
			m.focusComposer()
			return m, nil
		case "enter":
			m.toggleDockItem()
			return m, nil
		case "esc":
			m.focusComposer()
			return m, nil
		case "pgup":
			m.scrollBy(-m.viewportHeight())
			return m, nil
		case "pgdown":
			m.scrollBy(m.viewportHeight())
			return m, nil
		default:
			// typing anywhere snaps back to the composer with the keystroke
			m.focusComposer()
			var cmd tea.Cmd
			m.composer, cmd = m.composer.Update(msg)
			return m, cmd
		}
	}
	switch msg.String() {
	case "ctrl+c":
		return m, tea.Quit
	case "enter":
		return m, m.submit()
	case "down":
		// palette first: arrows choose commands before anything else
		if m.paletteOpen() {
			if visible := min(len(m.paletteItems()), maxPaletteRows); m.cmdSel < visible-1 {
				m.cmdSel++
			}
			return m, nil
		}
		// down at the composer's last line drops into the dock — the
		// plan lives below the cursor, where the user already is
		if len(m.todos) > 0 && m.composer.Line() >= m.composer.LineCount()-1 {
			m.dockFocus = 0
			m.composer.Blur()
			return m, nil
		}
	case "up":
		if m.paletteOpen() && m.cmdSel > 0 {
			m.cmdSel--
			return m, nil
		}
	case "tab":
		if m.paletteOpen() {
			if items := m.paletteItems(); len(items) > 0 {
				m.composer.SetValue(items[m.cmdSel].title + " ")
				m.composer.CursorEnd()
				m.syncPalette()
			}
			return m, nil
		}
	case "esc":
		// esc while busy stops the turn (non-blocking; safe from Update).
		// idle esc falls through to the composer so it never wipes text.
		if m.busy {
			m.agent.RequestInterrupt()
			return m, nil
		}
	case "pgup":
		m.scrollBy(-m.viewportHeight())
		return m, nil
	case "pgdown":
		m.scrollBy(m.viewportHeight())
		return m, nil
	}
	var cmd tea.Cmd
	m.composer, cmd = m.composer.Update(msg)
	m.syncPalette()
	return m, cmd
}

func (m *model) focusComposer() {
	m.dockFocus = -1
	m.composer.Focus()
}

// toggleDockItem lets the user check items off: done↔pending,
// blocked→pending, active→done. The agent's next update_todos wins.
func (m *model) toggleDockItem() {
	if m.dockFocus < 0 || m.dockFocus >= len(m.todos) {
		return
	}
	item := &m.todos[m.dockFocus]
	if item.Status == agent.TodoDone {
		item.Status = agent.TodoPending
	} else {
		item.Status = agent.TodoDone
	}
}

// submitCommand routes a command string through the composer path
// (tests and programmatic use).
func (m *model) submitCommand(text string) {
	m.composer.SetValue(text)
	m.submit()
}

// submit routes the composer's contents: slash lines run through the
// command palette, anything else becomes a user block and a prompt to
// the agent (sent from inside the returned tea.Cmd, never from Update).
func (m *model) submit() tea.Cmd {
	text := strings.TrimSpace(m.composer.Value())
	m.composer.Reset()
	m.syncPalette()
	if text == "" {
		return nil
	}
	if strings.EqualFold(text, "exit") {
		return tea.Quit
	}
	if strings.HasPrefix(text, "/") {
		return m.runSlash(text)
	}
	m.blocks = append(m.blocks, &block{kind: blkUser, text: text, accent: m.beat.beat})
	if m.busy {
		m.toast("queued ✦ it'll catch the next wave", th.mint)
	}
	return func() tea.Msg {
		m.agent.Prompts <- text
		return nil
	}
}

// themeCommand handles "/theme", "/theme <name>", and "/theme auto"
// (the chameleon — theme follows the album art).
func (m *model) themeCommand(text string) (tea.Cmd, bool) {
	fields := strings.Fields(text)
	if len(fields) == 0 || fields[0] != "/theme" {
		return nil, false
	}
	if len(fields) == 1 {
		m.toast("themes: "+strings.Join(themeOrder, " · ")+" · auto", th.cyan)
		return nil, true
	}
	name := strings.ToLower(fields[1])
	if name == "auto" {
		m.autoTheme = !m.autoTheme
		if m.autoTheme {
			if t, ok := themeFromArtwork(m.music.Artwork); ok {
				setThemeDirect(t)
				m.chameleonTrack = m.music.Track
				m.clearBlockCaches()
			}
			m.toast("chameleon ON ✦ the TUI becomes the album", th.pink)
		} else {
			m.toast("chameleon off — back to manual themes", th.muted)
		}
		return nil, true
	}
	if !setTheme(name) {
		m.toast("no theme called "+name+" (themes: "+strings.Join(themeOrder, " · ")+" · auto)", th.err)
		return nil, true
	}
	m.autoTheme = false // a manual pick takes the wheel
	m.clearBlockCaches()
	m.toast("theme: "+name+" ✦", th.pink)
	return nil, true
}

func (m *model) clearBlockCaches() {
	for _, b := range m.blocks {
		b.cached, b.cachedW = nil, 0
	}
}

func (m *model) applyAgentEvent(e agent.Event) {
	switch e.Kind {
	case agent.EvBusy:
		m.busy = true
	case agent.EvAgentText:
		var b *block
		if n := len(m.blocks); n > 0 && m.blocks[n-1].kind == blkAgent && !m.blocks[n-1].done {
			b = m.blocks[n-1]
		} else {
			b = &block{kind: blkAgent, accent: m.beat.beat}
			m.blocks = append(m.blocks, b)
		}
		b.text += e.Text
	case agent.EvToolStart:
		m.finalizeAgentBlock()
		m.blocks = append(m.blocks, &block{
			kind: blkTool, toolName: e.ToolName, detail: e.Detail,
			running: true, accent: m.beat.beat, vibeSeed: vibeSeed(e.ToolName, e.Detail),
		})
	case agent.EvToolEnd:
		for i := len(m.blocks) - 1; i >= 0; i-- {
			if b := m.blocks[i]; b.kind == blkTool && b.running {
				b.running = false
				b.failed = e.Failed
				b.result = e.Detail
				b.diff = e.Diff
				break
			}
		}
	case agent.EvUsage:
		m.batt.update(e.In+e.Out, &m.toasts)
	case agent.EvTodos:
		m.todos = e.Todos
		if m.dockFocus >= len(m.todos) {
			m.focusComposer()
		}
	case agent.EvIdle:
		m.finalizeAgentBlock()
		m.busy = false
	case agent.EvInterrupted:
		m.finalizeAgentBlock()
		for _, b := range m.blocks {
			if b.kind == blkTool && b.running {
				b.running = false
				b.result = "interrupted — never finished"
			}
			if b.kind == blkSubagent && b.running {
				b.running, b.toolLine = false, ""
				b.result = "interrupted — never finished"
			}
		}
		m.blocks = append(m.blocks, &block{kind: blkInfo, text: "vibes stopped ✦ session's still good — the queue keeps rolling", accent: m.beat.beat})
		m.busy = false
	case agent.EvError:
		m.finalizeAgentBlock()
		m.blocks = append(m.blocks, &block{kind: blkError, text: e.Message, accent: m.beat.beat})
		m.busy = false
		m.lastErrAt = time.Now()
		m.toast(e.Message, th.err)
	case agent.EvSubagentSpawn:
		m.finalizeAgentBlock()
		m.blocks = append(m.blocks, &block{
			kind: blkSubagent, subID: e.SubID, role: e.Role,
			running: true, accent: m.beat.beat,
		})
	case agent.EvSubagentText:
		m.subBlock(e).text += e.Text
	case agent.EvSubagentTool:
		b := m.subBlock(e)
		if e.Running {
			b.toolLine = "· " + e.ToolName
			if e.Detail != "" {
				b.toolLine += " " + e.Detail
			}
		} else {
			b.toolLine = ""
		}
	case agent.EvSubagentDone:
		if b := m.findSub(e.SubID); b != nil {
			b.running, b.toolLine = false, ""
		}
	case agent.EvSubagentError:
		if b := m.findSub(e.SubID); b != nil {
			b.running, b.toolLine, b.failed = false, "", true
			b.errorText = e.Message
		}
	}
	m.clampScroll()
}

// subBlock finds the running block for a subagent event, creating one
// defensively if the spawn event was missed.
func (m *model) subBlock(e agent.Event) *block {
	if b := m.findSub(e.SubID); b != nil && b.running {
		return b
	}
	b := &block{
		kind: blkSubagent, subID: e.SubID, role: e.Role,
		running: true, accent: m.beat.beat,
	}
	m.blocks = append(m.blocks, b)
	return b
}

func (m *model) findSub(subID string) *block {
	for i := len(m.blocks) - 1; i >= 0; i-- {
		if b := m.blocks[i]; b.kind == blkSubagent && b.subID == subID {
			return b
		}
	}
	return nil
}

func (m *model) finalizeAgentBlock() {
	if n := len(m.blocks); n > 0 && m.blocks[n-1].kind == blkAgent {
		m.blocks[n-1].done = true
	}
}

// effectiveBPM: manual override wins, then the track, then ambient 60.
func (m *model) effectiveBPM() int {
	if m.bpmOverride > 0 {
		return m.bpmOverride
	}
	if m.music.Playing && m.music.BPM > 0 {
		return m.music.BPM
	}
	return 60
}

func (m *model) applyMusic(s music.State) {
	prev := m.music
	m.music = s
	m.beat.setBPM(float64(m.effectiveBPM()))
	vctx := s
	vctx.BPM = m.effectiveBPM()
	m.agent.SetVibeContext(agent.VibeContext{
		Track:   vctx.Track,
		Artist:  vctx.Artist,
		Genre:   vctx.Genre,
		App:     vctx.App,
		BPM:     vctx.BPM,
		Playing: vctx.Playing,
	})
	if drop, msg := detectDrop(prev, s); drop {
		m.dropUntil = time.Now().Add(dropDuration)
		m.toast(msg, th.orange)
	} else if s.Playing && s.Track != "" && (s.Track != prev.Track || s.App != prev.App) {
		m.toast("now playing — "+s.Track, th.pink)
	}
	// chameleon: re-theme from the album art once per track
	if m.autoTheme && len(s.Artwork) > 0 && s.Track != m.chameleonTrack {
		if t, ok := themeFromArtwork(s.Artwork); ok {
			setThemeDirect(t)
			m.chameleonTrack = s.Track
			m.clearBlockCaches()
			m.toast("🎨 chameleon — dressed like the album", t.pink)
		}
	}
}

// dropping reports whether the drop flourish window is active.
func (m *model) dropping() bool {
	return m.dropUntil.After(m.now)
}

// liveAccent is the current accent color: beat-cycled normally,
// frame-strobed during a drop.
func (m *model) liveAccent() string {
	if m.dropping() {
		return accentHex(m.beat.frame)
	}
	return accentHex(m.beat.beat)
}

func (m *model) toast(text string, color string) {
	m.toasts = append(m.toasts, toast{text: text, style: lipgloss.NewStyle().Foreground(lipgloss.Color(color)), at: time.Now()})
	if len(m.toasts) > 3 {
		m.toasts = m.toasts[1:]
	}
}

func (m *model) expireToasts() {
	kept := m.toasts[:0]
	for _, t := range m.toasts {
		if time.Since(t.at) < 3500*time.Millisecond {
			kept = append(kept, t)
		}
	}
	m.toasts = kept
}

func (m *model) chatWidth() int {
	if m.widthCap > 0 {
		return max(20, min(m.width, m.widthCap))
	}
	return max(20, m.width)
}

func (m *model) viewportHeight() int {
	fixed := 2 /*title+nowplaying*/ + m.inputBoxHeight() + 1 /*status*/
	if len(m.toasts) > 0 {
		fixed++
	}
	return max(1, m.height-fixed)
}

// inputBoxHeight is the bordered input box total: palette or dock
// lines + composer rows + 2 border rows.
func (m *model) inputBoxHeight() int {
	extra := m.dockHeight()
	if m.paletteOpen() {
		extra = m.paletteHeight()
	}
	return extra + m.composerHeight()
}

func (m *model) composerHeight() int {
	rows := m.composer.Height()
	if rows < 1 {
		rows = 1
	}
	if rows > 5 {
		rows = 5
	}
	return rows + 2 // rounded border
}

func (m *model) maxScroll() int {
	return max(0, m.linesLen-m.viewportHeight())
}

func (m *model) clampScroll() {
	if m.follow {
		m.scroll = m.maxScroll()
		return
	}
	m.scroll = min(max(0, m.scroll), m.maxScroll())
}

func (m *model) scrollBy(delta int) {
	if delta < 0 {
		m.follow = false
	}
	m.scroll = max(0, m.scroll+delta)
	if m.scroll >= m.maxScroll() {
		m.scroll = m.maxScroll()
		m.follow = true
	}
}

func (m *model) resizeComposer() {
	m.composer.SetWidth(max(10, m.chatWidth()-4))
}
