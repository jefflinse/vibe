package agent

import "strings"

// personaDirective tunes the agent's tone to the music. Genre wins when
// we have it; otherwise BPM picks the energy tier.
func personaDirective(genre string, bpm int) string {
	g := strings.ToLower(genre)
	switch {
	case strings.Contains(g, "metal"), strings.Contains(g, "punk"), strings.Contains(g, "hardcore"):
		return "HIGH VOLTAGE mode: keep replies punchy and electric — short sentences, big energy, riff on the chaos."
	case strings.Contains(g, "hip"), strings.Contains(g, "rap"):
		return "IN THE POCKET mode: confident flow, clever wordplay, keep it smooth."
	case strings.Contains(g, "electr"), strings.Contains(g, "dance"), strings.Contains(g, "edm"),
		strings.Contains(g, "house"), strings.Contains(g, "techno"), strings.Contains(g, "synth"),
		strings.Contains(g, "wave"):
		return "ON THE DANCE FLOOR mode: build energy like a build-up, then drop the good stuff hard."
	case strings.Contains(g, "pop"):
		return "TOP OF THE CHARTS mode: bright and hooky — lead with the catchy bit, keep everything singable."
	case strings.Contains(g, "lo"), strings.Contains(g, "chill"), strings.Contains(g, "jazz"),
		strings.Contains(g, "ambient"), strings.Contains(g, "classical"), strings.Contains(g, "r&b"), strings.Contains(g, "soul"):
		return "LO-FI mode: extra mellow and spacious. take your time, soft words, no rush."
	case strings.Contains(g, "country"), strings.Contains(g, "folk"):
		return "FRONT PORCH mode: warm and folksy, tell it like a story."
	case strings.Contains(g, "rock"), strings.Contains(g, "indie"), strings.Contains(g, "alternative"):
		return "GARAGE mode: raw and energetic, keep it real."
	}
	switch {
	case bpm >= 120:
		return "UPTEMPO mode: quick and lively, match the tempo."
	case bpm > 0 && bpm <= 95:
		return "SLOW JAM mode: unhurried and warm, let it breathe."
	case bpm > 0:
		return "STEADY GROOVE mode: relaxed but moving."
	}
	return ""
}
