package tui

import "time"

// The raving mascot: a tiny creature in the status bar that lives its
// best life — sleeps when it's quiet, head-bobs to the beat, dances
// through agent turns, panics at errors, and absolutely loses its mind
// during drops. Mood priority: drop > panic > dance > bob > sleep.
func (m *model) mascot() string {
	switch {
	case m.dropping():
		frames := []string{"＼(≧▽≦)／", "／(≧▽≦)＼", "(≧▽≦)!!"}
		return accentStyle(m.liveAccent()).Bold(true).Render(frames[(m.beat.frame/2)%len(frames)])
	case time.Since(m.lastErrAt) < 4*time.Second:
		frames := []string{"Σ(°△°|||)", "(╥﹏╥)"}
		return stErr().Render(frames[(m.beat.frame/4)%len(frames)])
	case m.busy:
		frames := []string{"♪┌(・。・)┘", "♪└(・。・)┐", "♪ ┌(・。・)┘", "♪ └(・。・)┐"}
		return accentStyle(m.liveAccent()).Render(frames[(m.beat.frame/2)%len(frames)])
	case m.music.Playing:
		frames := []string{"( ‿ )〜♪", "(‿ )〜♪"}
		return accentStyle(m.liveAccent()).Render(frames[(m.beat.frame/4)%len(frames)])
	default:
		frames := []string{"ᓚᘏᗢ zzz", "ᓚᘏᗢ  zZ"}
		return stDim().Render(frames[(m.beat.frame/8)%len(frames)])
	}
}
