# vibe ✦

the chillest coding companion in the terminal. vibe is a TUI agent harness for local LLMs (LM Studio, llama.cpp, Ollama — anything speaking the OpenAI wire format) that pulses to whatever you're listening to. it writes your code with full autonomy, renders it in color, and never asks for permission — esc is the safety.

## what it does

- **YOLO agent loop** — read/write/edit files, list dirs, run shell. no confirmations; the model just does things and shows you what happened
- **subagents** — spawn parallel workers (`backend`, `frontend`, `docs`, or whatever) that run their own tool loops; their reports land back in the main agent's context
- **music sync** — polls Music.app and Spotify on macOS (via AppleScript); the whole UI pulses at the track's BPM, and the system prompt rides the same wave
- **drop detector** — a BPM spike or manual `/party` triggers a 3-second full-screen flourish
- **themes** — five packs (`synthwave`, `citypop`, `nightdrive`, `candy`, `matrix`) plus `/theme auto`: a chameleon mode that dresses the TUI like the current album art
- **attention dock** — the agent's live plan renders inside the input box; cruise it with ↓/↑, check items off with enter
- **command palette** — type `/` for a fuzzy menu of every command, theme, and model, with live swatches and tab completion
- **streaming markdown + syntax highlighting** (goldmark + chroma), vibe-phrase tool lines, a raving mascot, and a vibe battery narrating your context window
- **esc interrupts** anything — streams, tool calls, and subagents die together, and `run_shell` process groups are reaped on exit so `npm start &` can never orphan itself on your machine

## quick start

needs Go 1.27+ and macOS (music sync is AppleScript). point it at a model server:

```sh
go build
VIBE_API_BASE=http://localhost:1234/v1 ./vibe
```

no model set? vibe asks the server what's loaded and picks a sensible default (tool-capable and loaded wins; embeddings never do).

### environment

| var | default | what it does |
| --- | --- | --- |
| `VIBE_API_BASE` | `http://localhost:1234/v1` | OpenAI-compatible endpoint |
| `VIBE_MODEL` | discovered | model id; unset = smart pick from the server |
| `VIBE_API_KEY` | — | only if your server wants one |
| `VIBE_CONTEXT_WINDOW` | discovered (8192 fallback) | tunes the vibe battery |
| `VIBE_WIDTH` | fill terminal | caps the chat column width |

### keys

| key | does |
| --- | --- |
| `enter` | send · `shift+enter` for a newline |
| `esc` | interrupt the turn (idle esc does nothing) |
| `↓` / `↑` | from the composer's last line, cruise the plan dock |
| `pgup` / `pgdown` | scroll the transcript |
| `/` | open the command palette · `tab` completes |

### commands

`/theme <name|auto>` · `/model [id]` · `/bpm [20..300]` · `/party` · `/clear` · `/help` · `/quit`

## layout

```
main.go                 wires nothing — tui.Run() does
internal/agent          the session: turn loop, tools, subagents, interrupts
internal/provider       provider interface + OpenAI-compatible streaming adapter
internal/tui            the bubbletea app: blocks, beats, themes, dock, palette
internal/music          AppleScript poller (Music.app native BPM, Spotify inferred)
```

## the vibe policy

feature-forward, tests-as-afterthought, breaking changes ship as v0.x minors. the agent has full autonomy and a chill-positive system prompt — it says yes to ideas and builds them. if it misbehaves, esc; if it loops, the step limit catches it.
