# TooLazy

Lets any AI see and control your Mac, in the spirit of OpenAI's Skydive. One native binary written in Go, with no third-party dependencies.

## Set up

You need macOS 14 or later, Go 1.23 or later, and Apple's Command Line Tools (`xcode-select --install`).

```sh
go build -o toolazy .
./toolazy doctor --request
```

Alternatively, with I'm Lazy installed and `imlazy` on your PATH, run these from the repository root:

```sh
imlazy build
./toolazy doctor --request
```

`imlazy build` selects the host-specific command in `lazy.toml` and writes `toolazy` in the project directory on macOS. To install the command into Go's bin directory instead:

```sh
imlazy install
```

`imlazy install` runs `go install .`. Add `GOBIN` to your PATH, or `$(go env GOPATH)/bin` if `GOBIN` is unset. Then use `toolazy` in place of `./toolazy` in the examples below.

macOS gives Accessibility and Screen Recording permission to the app that _starts_ toolazy (your terminal, or your AI app). Turn both on in System Settings > Privacy & Security, then restart that app.

## Use it

**From an AI app that supports MCP**, register this command, using the full path:

```json
{
  "mcpServers": {
    "toolazy": { "command": "/path/to/toolazy", "args": ["mcp"] }
  }
}
```

**With any model behind an OpenAI-compatible API that supports tool calling:**

```sh
# Local, through Ollama. Nothing leaves your Mac.
./toolazy run --model gemma4 "Make a new note in TextEdit that says hello"

# Hosted. Your screen contents are sent to this server.
TOOLAZY_API_KEY=... ./toolazy run --base-url https://example.com/v1 --model some-model "..."
```

Leave out the task to chat. You can keep typing while it works: tasks wait their turn, and `/now TEXT` tells it something about the current one. `/pause`, `/resume`, `/stop`, `/queue` and `/clear` do what they say.

| Option           | What it does                                                                                |
| ---------------- | ------------------------------------------------------------------------------------------- |
| `--app TextEdit` | Only see and use that app. Repeat for several.                                              |
| `--display 2`    | Use another display. `toolazy displays` lists them, and the AI can switch by itself.        |
| `--voice`        | Say tasks aloud and hear the answers.                                                       |
| `--no-images`    | For models without vision.                                                                  |
| `--grid`         | For models that give positions from 0 to 1000.                                              |
| `--metrics FILE` | Add a line of JSON per task: time, calls, failures, outcome. Nothing about the task itself. |

### Voice

`--voice` also needs Microphone and Speech Recognition permission. Speech is recognized on your Mac only; if it can't be for your language, voice doesn't start. Talk over the AI to silence it. "Stop", "pause" and "resume" work at any time, and anything else you say during a task is passed on to it. Approvals always take a click, because any video could say "allow".

## How it stays quick

Most models can't take live video, so the engine does the watching:

- It captures the screen continuously, so it knows the moment an app has finished reacting instead of sleeping for a fixed time.
- One model call can run many steps, and the reply already contains the updated screen.
- The interface is sent as a numbered list from the accessibility system. Models click `[12]` instead of guessing pixels, and models without vision work too.

## How it stays right

- **It only acts on what the AI saw.** If another app, window or dialog came up since, nothing runs and the AI gets the new screen. A number must still be the same control; a position must still look the same.
- **Surprises end a batch.** When an app or dialog comes up halfway, the remaining steps don't run.
- **Typing is checked** against what the field then says, where the app allows it.

## Staying in charge

- **Esc twice** stops the AI. It needs your approval to resume.
- **Your mouse and keyboard win.** Using them ends whatever it was doing, and lets go of anything it was holding down.
- **The menu bar item** shows what it's doing, and lets you pause, resume, stop and queue tasks.
- **Risky steps ask first**, with a ring around the target and what would happen: buttons such as Send, Delete or Buy in a dozen languages, OK in a dialog about deleting, Return in terminals and chat apps, password fields, switches in System Settings. No answer means no. If anything changed while you decided, it isn't done.
- **Unclear steps ask too**: icons without any name, Return on a web page, apps that don't describe their interface. You can allow these for one app until TooLazy quits.
- **macOS permission prompts are off limits.** Only you can answer those.

These are rules of thumb, not a sandbox. They can't know that a harmless-looking button does harm. Use `--app` for anything you don't fully trust, and keep secrets off the screen. Text on the screen is marked as untrusted for the AI, and it's warned about text that poses as instructions, but a model can still be fooled.

## Limits

- One display at a time.
- With apps that draw their own interface (games, some creative tools), the model needs vision, and each kind of step needs your approval once.
- Dialogs inside web pages aren't recognized as dialogs.
- The model gets pictures, not live video or sound, and its answer is spoken once it's complete.

## Develop

```sh
go test ./...                              # on a simulated Mac; needs no permission
TOOLAZY_LIVE=1 go test -run Live -v .      # on your real one
```

The live tests open a small app of their own and need both permissions and a minute without touching the mouse. They cover typing, approvals, dialogs, takeover, custom interfaces and a second display, and report success rate and latency.

Everything that talks to macOS is in `internal/mac`. The engine (`desktop.go`) reaches it through the `host` interface, and `risk.go` has the approval rules.

## Documentation

See the [roadmap](docs/ROADMAP.md).
