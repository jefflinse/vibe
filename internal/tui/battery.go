package tui

import "time"

// The Vibe Battery: a context-window meter as a hostile narrator of
// your session's decline. Context isn't just "used" — past ~50% the
// model starts degrading, and the battery makes that decline LOUD.
type battery struct {
	used   int // tokens in the last request's context (in+out)
	window int
	stage  int // highest warning stage announced
}

const (
	battStageDegrading = iota + 1 // 50%
	battStageShit                 // 65%
	battStageCritical             // 80%
	battStageDead                 // 90%
)

func (b *battery) frac() float64 {
	if b.window <= 0 {
		return 0
	}
	return float64(b.used) / float64(b.window)
}

func (b *battery) reset() {
	b.used, b.stage = 0, 0
}

// update records the latest context consumption and announces every
// warning stage crossed on the way down.
func (b *battery) update(tokens int, toasts *[]toast) {
	b.used = tokens
	newStage := 0
	switch f := b.frac(); {
	case f >= 0.90:
		newStage = battStageDead
	case f >= 0.80:
		newStage = battStageCritical
	case f >= 0.65:
		newStage = battStageShit
	case f >= 0.50:
		newStage = battStageDegrading
	}
	for s := b.stage + 1; s <= newStage; s++ {
		m := batteryStageMessage(s)
		c := batteryStageColor(s)
		*toasts = append(*toasts, toast{text: m, style: accentStyle(c), at: time.Now()})
	}
	b.stage = newStage
}

func batteryStageMessage(stage int) string {
	switch stage {
	case battStageDegrading:
		return "🔋 50% context — vibes degrading…"
	case battStageShit:
		return "🔋 65% context — your vibes are going to SHIT, brah"
	case battStageCritical:
		return "🔋 80% context — vibes CRITICAL: the model is forgetting your name"
	default:
		return "🔋 90% context — DEAD SESSION WALKING · /clear to be reborn"
	}
}

func batteryStageColor(stage int) string {
	switch stage {
	case battStageDegrading:
		return th.yellow
	case battStageShit:
		return th.orange
	default:
		return th.err
	}
}

// tagline overrides the rotating title tagline once decline sets in.
func (b *battery) tagline() string {
	if b.stage == 0 {
		return ""
	}
	switch b.frac() >= 0.90 {
	case true:
		return "DEAD SESSION WALKING — /clear to be reborn"
	default:
		return batteryStageShort(b.stage)
	}
}

func batteryStageShort(stage int) string {
	switch stage {
	case battStageDegrading:
		return "vibes degrading…"
	case battStageShit:
		return "your vibes are going to SHIT, brah"
	default:
		return "vibes CRITICAL — the model is forgetting your name"
	}
}
