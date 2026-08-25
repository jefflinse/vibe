package tui

import (
	"math"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

// The beat engine: a free-running oscillator at the current BPM. True
// beat alignment with the audio is impossible from metadata alone, so
// "synced" means the exact tempo with a stable phase — pulses land at
// the right rate, which is what eyes notice anyway.
const animInterval = 80 * time.Millisecond

type animMsg time.Time

func animTick() tea.Cmd {
	return tea.Tick(animInterval, func(t time.Time) tea.Msg { return animMsg(t) })
}

type beatState struct {
	bpm       float64
	epoch     time.Time
	beat      int
	lastPhase float64
	frame     int
}

func newBeatState() beatState {
	return beatState{bpm: 60, epoch: time.Now()}
}

// advance folds one animation tick and reports whether a new beat
// landed (phase wrapped).
func (b *beatState) advance(now time.Time) bool {
	p := b.phase(now)
	newBeat := p < b.lastPhase
	if newBeat {
		b.beat++
	}
	b.lastPhase = p
	b.frame++
	return newBeat
}

func (b *beatState) setBPM(bpm float64) {
	if bpm < 20 || bpm > 300 {
		bpm = 60
	}
	b.bpm = bpm
}

func (b *beatState) period() time.Duration {
	return time.Duration(60 / b.bpm * float64(time.Second))
}

func (b *beatState) phase(now time.Time) float64 {
	elapsed := now.Sub(b.epoch).Seconds()
	if elapsed < 0 {
		return 0
	}
	period := b.period().Seconds()
	_, f := math.Modf(elapsed / period)
	if f < 0 {
		f++
	}
	return f
}

// pulse is the eased beat envelope: 1 exactly on the beat, decaying to
// 0 at mid-beat.
func (b *beatState) pulse(now time.Time) float64 {
	return 0.5 + 0.5*math.Cos(2*math.Pi*b.phase(now))
}

var eqGlyphs = []rune("▁▂▃▄▅▆▇█")
var spinnerFrames = []string{"◐", "◓", "◑", "◒"}

func (b *beatState) spinner() string {
	return spinnerFrames[(b.frame/2)%len(spinnerFrames)]
}

// eq renders 8 bars whose bumps roll through the beat phase; bar colors
// walk the accent cycle, so the whole strip rainbow-shifts per beat.
func (b *beatState) eq(now time.Time, amp float64) string {
	return b.eqN(now, 8, amp, 0.13)
}

// eqDrop is the drop-flourish overload: more bars, hotter amplitude,
// faster roll.
func (b *beatState) eqDrop(now time.Time) string {
	return b.eqN(now, 12, 1.25, 0.19)
}

func (b *beatState) eqN(now time.Time, bars int, amp, step float64) string {
	var sb strings.Builder
	ph0 := b.phase(now)
	for i := range bars {
		ph := math.Mod(ph0-float64(i)*step+1, 1)
		bump := math.Pow(0.5+0.5*math.Cos(2*math.Pi*ph), 1.8)
		idx := int(clamp(bump*amp*7.99, 0, 7))
		col := accentHex(b.beat - i)
		sb.WriteString(lipgloss.NewStyle().Foreground(lipgloss.Color(col)).Render(string(eqGlyphs[idx])))
	}
	return sb.String()
}

// ambientEQ is the muted slow-breathing strip for when nothing plays.
func (b *beatState) ambientEQ(now time.Time) string {
	var sb strings.Builder
	ph := b.phase(now)
	for i := range 8 {
		p := math.Mod(ph-float64(i)*0.13+1, 1)
		bump := 0.35 + 0.3*math.Cos(2*math.Pi*p)
		idx := int(clamp(bump*7.99, 0, 7))
		sb.WriteString(stDim().Render(string(eqGlyphs[idx])))
	}
	return sb.String()
}

func clamp(f, lo, hi float64) float64 {
	return math.Max(lo, math.Min(hi, f))
}
