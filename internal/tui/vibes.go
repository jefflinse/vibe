package tui

// Vibe phrases for tool calls — because "run_shell" never inspired
// anybody. Each pool is cycled while the tool runs and settles on the
// deterministic pick (seeded by call name+detail) when it finishes.
var toolVibes = map[string][]string{
	"read_file": {
		"Surfin' them files",
		"Soaking up the knowledge",
		"Reading the good parts",
		"Checking out the recipe",
		"Porin' over the source",
		"See what we're working with",
	},
	"write_file": {
		"Manifesting a new file",
		"Writing it into existence",
		"New file, who dis?",
		"Bringing something to life",
		"Fresh code, comin' up",
		"Channeling the muse",
	},
	"edit_file": {
		"Makin' edits",
		"Time for a change, yeah?",
		"A little touch-up",
		"Surgical vibes only",
		"Remixing this file",
		"Giving it a glow-up",
		"Small tweak, big energy",
	},
	"list_dir": {
		"Digging through the crates",
		"Looking around the place",
		"What's in here?",
		"Scoping the scene",
		"Window shopping the repo",
	},
	"run_shell": {
		"Summoning the shell",
		"Let's cook something up",
		"Terminal time, baby",
		"Running it live",
		"Making the magic happen",
		"Conjuring the command line",
		"Asking the machine nicely",
	},
}

var fallbackVibes = []string{
	"Doing the thing",
	"Vibe check in progress",
	"Working the vibes",
	"Cooking with gas",
	"Handling business",
	"You know what this is",
}

// vibeSeed deterministically maps a tool call to a pool slot so the
// phrase stays stable per call (FNV-1a over name|detail).
func vibeSeed(toolName, detail string) int {
	h := uint32(2166136261)
	for _, r := range toolName + "|" + detail {
		h = (h ^ uint32(r)) * 16777619
	}
	return int(h)
}

// toolVibe picks the phrase: spin > 0 rotates the pool (used while the
// tool runs); spin 0 is the settled pick.
func toolVibe(toolName string, seed, spin int) string {
	pool := toolVibes[toolName]
	if len(pool) == 0 {
		pool = fallbackVibes
	}
	i := (seed + spin) % len(pool)
	if i < 0 {
		i += len(pool)
	}
	return pool[i]
}
