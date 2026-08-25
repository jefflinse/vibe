package tui

import (
	"fmt"
	"time"

	"github.com/jefflinse/vibe/internal/music"
)

// The Drop Detector: a BPM spike between tracks (or a banger arriving
// from silence) triggers a few seconds of full-TUI flourish — strobing
// accents, overflowing EQ, double-bordered composer, fire everywhere.
const (
	dropDuration = 3 * time.Second
	dropSpike    = 20 // bpm jump that counts as a drop
	dropFloor    = 100
	partyStart   = 128
)

var dropTaglines = []string{
	"OH IT'S ON",
	"BANGER DETECTED",
	"MAXIMUM VIBE OVERDRIVE",
	"TURN IT UP",
	"HERE WE GO",
}

// detectDrop reports whether the track change is a drop, plus the toast
// text to celebrate it with.
func detectDrop(prev, next music.State) (bool, string) {
	if !next.Playing || next.Track == "" {
		return false, ""
	}
	if next.Track == prev.Track && next.App == prev.App {
		return false, ""
	}
	if prev.Playing && prev.BPM > 0 && next.BPM-prev.BPM >= dropSpike && next.BPM >= dropFloor {
		return true, fmt.Sprintf("🔥 THE DROP — %s", next.Track)
	}
	if !prev.Playing && next.BPM >= partyStart {
		return true, fmt.Sprintf("🔥 PARTY STARTED — %s", next.Track)
	}
	return false, ""
}
