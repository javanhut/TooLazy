# TooLazy

Lets any AI see and control your Mac, in the spirit of OpenAI's Skydive. One native binary written in Go, with next to no third-party dependencies.

## Set up

You need macOS 14 or later, Go 1.23 or later, and Apple's Command Line Tools (`xcode-select --install`).

```sh
sh scripts/dev-key.sh    # once per Mac; see "Keep the permissions" below
imlazy install           # or: sh scripts/install.sh
toolazy doctor --request
```

`imlazy install`, `build` and `run` also install [Tailscale](https://tailscale.com) with Homebrew if your Mac doesn't have it, for [using TooLazy from your phone](#from-your-phone). Its installer asks for your password. TooLazy never opens it or signs in: do that yourself if you want to use it. Without Homebrew, a terminal or your password, it says so and goes on, as TooLazy works without Tailscale. The `sh` and `go` commands leave it out.

This puts `TooLazy.app` in `/Applications` (or `~/Applications` if you can't write there), and a `toolazy` command for it in `GOBIN`, or in `$(go env GOPATH)/bin` if that's unset. Add that to your PATH.

Open it from Finder or Spotlight like any other app: it asks which of your Ollama models to use, and starts listening. Cloud models are in the list too; with one of them, what TooLazy sees and hears goes to Ollama's servers, and the screen says so. Models on your Mac answer without thinking first, to keep them quick. It has no Dock icon. The sloth and the menu bar item are where you find it, and the menu has **Switch Model…** and **Quit TooLazy**.

Installed like this, TooLazy has macOS permissions of its own.

### Keep the permissions between builds

macOS ties Accessibility and Screen Recording to the key an app is signed with. Signed with the same key, a new build is the same app to macOS and keeps what you allowed. You set this up once:

1. Run `sh scripts/dev-key.sh`. It makes a signing key, valid for ten years, in your login keychain. It can't be exported from there, and nothing else on your Mac starts to trust it. If you have one already, it says so and does nothing.
2. Run `imlazy install`. If macOS asks whether `codesign` may use the key, enter your password and choose **Always Allow**.
3. Allow Accessibility and Screen Recording when TooLazy asks. If the list already has a TooLazy from before you had the key, remove that first with the minus button.

After that, build as often as you like. A few things do make macOS ask again:

- Another key: a new Mac, a deleted key, or another choice in `TOOLAZY_SIGN_IDENTITY`. The scripts use the local key first, then an Apple certificate, and stop if there's neither. `TOOLAZY_SIGN_IDENTITY=-` builds without a key, and doesn't keep permissions.
- Another app: **TooLazy** (installed) and **TooLazy Dev** (`imlazy run`) each need their permissions once. The menu bar app needs none.
- macOS itself, which may now and then ask you to confirm Screen Recording for any app. Signing doesn't change that.

To see what an app is signed with, run `codesign -d -r- /Applications/TooLazy.app`. The `certificate leaf` should stay the same from build to build.

`imlazy build` (or `go build -o toolazy ./src/cmd/toolazy`) only makes a plain `./toolazy`. macOS gives its permissions to the app that _starts_ it, such as your terminal, and so to everything else you start from there.

To give Accessibility or Screen Recording, drag TooLazy's icon into the list: TooLazy opens System Settings at the right page and shows the icon next to it. macOS may ask for your password.

| Permission | When it's asked for |
| --- | --- |
| Accessibility | At the start. Nothing works without it. |
| Screen Recording | Once the AI asks for a picture, or wants to click at a position instead of on something in the list. It works from the list until then, and goes on without waiting. It takes effect the next time you run toolazy. |
| Microphone | The first time you turn the microphone on. |

### Updates

Once an hour, TooLazy looks at the version number in [`version.toml`](version.toml) on GitHub, which goes up after each push to `main` that passes its checks. If there's a newer one, the app you opened updates itself:

1. It downloads `main` from GitHub and builds it here, signed with your own key. That takes Go and Rust, as installing did. Your checkout isn't used or changed.
2. It waits until it has had nothing to do for a minute, with the camera off. Its menu says so meanwhile.
3. It restarts with the same model and settings. The menu bar then says **Updated**, and the menu **Updated to 0.2.0: See What's New…**, which opens the list of changes. The menu bar app is updated too, if you installed it. A conversation starts afresh.

If that fails, the TooLazy you have stays, the menu bar says **Update failed**, and the menu opens the log. It doesn't try that version again until you reopen TooLazy.

**This runs whatever is on `main`, with the permissions you gave TooLazy.** To turn off both checking and updating, choose **Update Automatically** in the same menu. It sends nothing about you or your Mac. A TooLazy in a terminal, or one that works for an AI app, never updates itself: it only says that there's a newer version, and is the new one the next time it starts.

To update by hand, look at the changes, get them, and install again:

```sh
ivaldi sync          # or: git pull
imlazy install       # and imlazy menubar-install, if you use the menu bar app
```

`toolazy version` prints the version you have.

## Use it

There are two ways: give TooLazy to an AI app you already use, or have TooLazy run a model you choose. The tools and the approvals are the same.

### From Claude, Cursor or another AI app

The app's own model does the thinking, over MCP. Register this command, using the full path:

```json
{
  "mcpServers": {
    "toolazy": { "command": "/path/to/toolazy", "args": ["mcp"] }
  }
}
```

- **Cursor:** put it in `~/.cursor/mcp.json`, with `"type": "stdio"` beside `command`.
- **Claude Desktop:** put it in `claude_desktop_config.json` (Settings > Developer > Edit Config).
- **Claude Code:** `claude mcp add --transport stdio toolazy -- /path/to/toolazy mcp`

What TooLazy reads off the screen goes to that app's model. On the first call, macOS asks for permission for TooLazy, or for that app if you use a plain build. The app can cancel a call while it runs.

### With a model you choose

```sh
# Ollama, the default. --local refuses any model that doesn't provably run on this Mac.
toolazy run --local --model ornith-1.5:9b "Make a new note in TextEdit that says hello"

# llama.cpp. Its server needs --jinja for tool calls, and --mmproj for pictures.
toolazy run --local --base-url http://localhost:8080/v1 --model any "..."

# Claude. Save an API key in the menu bar app, or sign in here first: ant auth login
export ANTHROPIC_AUTH_TOKEN=$(ant auth print-credentials --access-token)   # or set ANTHROPIC_API_KEY
toolazy run --provider claude "..."

# Any other server with OpenAI's chat format. Use the model's name as the server knows it.
TOOLAZY_API_KEY=... toolazy run --base-url https://example.com/v1 --model some-model "..."
```

There's no list of supported models. A model needs **tool calling**, or it can't do anything. Without **vision** it works from the list of what's on the screen. Ollama and llama.cpp say what a model can do, and TooLazy adjusts or refuses; with other servers, use `--no-images` for a model without vision. Models that give positions from 0 to 1000 need `--grid`, or their clicks land in the wrong place. For Qwen 3 models in Ollama, under any name, it turns itself on. Gemini models need the option.

To change models while it runs, choose **Switch Model…** in the menu bar, or use the [menu bar app](#the-menu-bar-app). The new one starts a fresh conversation with the next task; a task that's running is finished by the old one. In the terminal, `--local` still holds. The list leaves out models that Ollama says can't call tools or are for speech.

TooLazy says where the model runs before it starts, and never switches to another server by itself. Ollama models ending in `cloud` don't run on your Mac.

Leave out the task to chat. You can keep typing while it works: tasks wait their turn, and `/now TEXT` tells it something about the current one. `/pause`, `/resume`, `/stop`, `/queue` and `/clear` do what they say.

| Option           | What it does                                                                                |
| ---------------- | ------------------------------------------------------------------------------------------- |
| `--model NAME`   | The model to use. Without it, TooLazy shows the server's models to pick from.               |
| `--provider NAME` | `openai` for any server with OpenAI's chat format (default), or `claude`.                   |
| `--base-url URL` | The model server. Default: Ollama on this Mac, or Anthropic's for `claude`.                 |
| `--max-turns N`  | Give up on a task after N model calls. Default: 50.                                         |
| `--direct`       | Only run plain desktop commands, without a model.                                           |
| `--app TextEdit` | Only see and use that app. Repeat for several.                                              |
| `--display 2`    | Use another display. `toolazy displays` lists them, and the AI can switch by itself.        |
| `--voice`        | Listen for tasks and show replies on screen.                                        |
| `--speak`        | Read replies aloud using local Phonon.                                         |
| `--local`        | Refuse a model that doesn't provably run on this Mac.                                       |
| `--effort LEVEL` | How hard the model thinks, if it knows this setting.                                        |
| `--no-widget`    | Don't show the sloth.                                                                       |
| `--no-images`    | For models without vision.                                                                  |
| `--grid`         | For models that give positions from 0 to 1000. On by itself for Qwen 3 models in Ollama.    |
| `--metrics FILE` | Add a line of JSON per task: time, calls, failures, outcome. Nothing about the task itself. |

### The menu bar app

`imlazy menubar-install` (or `sh menubar/build.sh install`) adds a second app, with the sloth as its icon. It shows the settings of the TooLazy that's running and changes them live: model, server, thinking, allowed apps, display, microphone, camera, spoken replies and more. Use **API Tokens** for OpenAI and compatible servers or **Claude API Key** for Anthropic. Both mask input and save credentials in macOS Keychain. What a task depends on changes once that task is done. [More about it](menubar/README.md).

### From your phone

With the [TooLazy app for Android](docs/REMOTE.md), you can talk or type to TooLazy from anywhere, see the screen, and answer its questions. It's off until you turn it on, and works over your own [Tailscale](https://tailscale.com) network, so nothing on your Mac is open to the internet.

Under **Remote Access** in the [menu bar app](menubar/README.md), you turn it on or off, pair a phone, see and remove the paired ones, and stop everything. Turning it on and pairing also ask you to click **Allow**. In a terminal, it's:

```sh
toolazy remote on             # then click Allow on the screen
toolazy remote pair           # and again; shows a code for the phone to scan
toolazy remote                # shows whether it's on, and the paired phones
toolazy remote remove NAME
toolazy remote off
```

Tasks from a phone always run in **Strict** mode, and allowing a risky step there takes your fingerprint, face or PIN. [How it works, and what it protects against](docs/REMOTE.md).

### Voice

From the checkout, `imlazy run` builds and starts `.build/TooLazy Dev.app` with the microphone on. Give **TooLazy Dev** Accessibility, Microphone and Screen Recording access. The development app has separate permissions from the installed app. The script reuses the signed app when the Go build ID, metadata and signer match. To start with the microphone off and choose a model, use `sh scripts/run.sh run`.

The development launcher uses local `ornith-1.5:9b` through Ollama. Create its smaller context profile once with `ollama create toolazy-ornith:16k -f scripts/Modelfile`. This reserves less memory for the planner while the microphone and transcription model are running. Describe the outcome you want in your own words. Simple shortcuts run immediately. For other requests the model can inspect the screen, choose actions and check their results. Use `imlazy run -- --model NAME` for another local model or `sh scripts/run.sh run --direct` for keyboard-only commands with no planner.

It's signed like the installed app, so its permissions [last between builds](#keep-the-permissions-between-builds) too.

Voice uses Ollama at `127.0.0.1:11434` independently of the chat provider. Run `ollama pull phonon` for speech output and `ollama pull lfm3-audio` for transcription. Apple Dictation, Siri and Speech Recognition permission are unnecessary.

For dictation, click in a text field, say “start dictation”, pause, then speak. Say “stop dictation” to return to voice commands. Successful typing stays silent so you can keep speaking.

Press the sloth's microphone, or start with `--voice`. It keeps listening while it works, until you press the button again or say "stop listening". The button is red while it listens. The first time, macOS asks for Microphone permission.

- **Speech is recognized on your Mac only.** The chat model receives transcribed tasks. Dictated typing uses the local quick command path.
- **Say what to do, and it does it.** Answers appear in the middle of the screen, near the top. What you said, and what the model remarks between steps, stay out of it; the terminal shows what was heard and done. Use `imlazy run -- --speak` for spoken replies.
- **Talk over it** to silence it. What you say reaches the model at once, and steps that haven't run yet don't.
- **"Stop", "pause", "resume"** and "be quiet" work at any time.
- **"Start dictation"** types what you say, until "stop dictation".
- **Approvals always take a click**, because any video could say "allow".

Say “read my screen” outside dictation to display the front app and up to 500 characters of focused text, or a short list of controls. This uses Accessibility and stays local. With Screen Recording enabled, TooLazy also reads visible text from the front window when the app exposes few controls. It skips focused fields marked private.

### Quick commands

Plain commands run at once, without a model, spoken or typed: "open Safari", "switch to Notes", "scroll down", "click Save", "press escape", "new tab", "go back", "undo", "clear the drawings". They go through the same checks and approvals.

### Routines

Once a task is done, say or type “remember that as morning setup”. From then on, “morning setup” or “run my morning setup” does the same steps again **without a model**, so there's no waiting for one. “List my routines” and “forget the routine morning setup” do what they say.

- **It goes by names, not positions.** A routine keeps “the button New in Notes”, so it still works when that has moved. Each step waits up to five seconds until the app, window, dialog, focus and control are as they were.
- **If something is different, the model takes over.** It's told what's done, what's left and why it stopped. Say “remember that as morning setup” again afterwards to keep the corrected steps. With `--direct` there's no model, so it stops and says why.
- **It's no way around the checks.** Risky steps still ask, every time. If you decline, take over, pause or stop, the routine ends and no model carries on.
- **It does exactly what was done**, detours and typed text included. When you save one, TooLazy lists the steps.

A task can't be saved if it used a position or something without a unique name, dragged, typed in a password field, or needed you to do a part. TooLazy says which.

Routines are in `~/Library/Application Support/TooLazy/routines.json`, as plain text that only your account can read. That includes what they type. If a model has to finish one, it gets the steps, so with a cloud model they leave your Mac. A paired phone can run routines, in Strict mode, but not change them. They work with `toolazy run` and the app, not over MCP.

### The sloth

It shows what TooLazy is up to: asleep, listening, thinking, working, speaking, asking you something or paused. It starts at the top of the screen, in the middle, with answers below it. Drag it anywhere, or right-click to hide it; the menu bar item brings it back. It moves aside when the AI needs the spot it's on, and an answer moves to the bottom. An orange pointer with a paw marks the focused area during screen reads, follows the caret in supported text fields and shows a ring on clicks. It fades after three seconds. Reading and typing leave your mouse in place.

Say “make your text bigger”, or ask for another font or color, to change its captions. It remembers that until you ask for the usual look.

### Control by hand

Say “turn on the camera”, choose **Camera On** in the menu bar, or start with `toolazy run --camera`. Point with your index finger to move the pointer, and touch thumb and finger to click. Hold up two fingers for the pen, three for the eraser, and the same again to go back, or just say “pen”; icons show which one you have. Point at something and say “click this”, point at two things and say “put this there”, or draw a loop around something and say “summarize this”. The camera stays off until you ask, pictures never leave your computer, and the model can turn it off but not on. `toolazy gestures` does the same without a model, also on Linux. [More about it](docs/GESTURES.md).

### CAPTCHAs

TooLazy never solves or clicks a CAPTCHA. It shows you where it is, and goes on by itself once you've done it. If you can't use a mouse, say “open Voice Control”: with that on, “show grid” and a number click for you.

### Drawing

Ask TooLazy to sketch over the current display. You can click through the drawing to keep working in the app underneath. Try these requests in order.

1. “Sketch a three-step checkout flow with navy boxes, white 24-point labels and teal arrows. Keep it up for ten minutes.”
2. “Add a curved line from payment back to the cart and label it Edit order in orange.”
3. “Clear the drawings.”

Drawings last 10 seconds by default and up to 10 minutes. A movable note stays until you close or replace it. These styles apply to drawings and notes. The sloth’s reply banner keeps its usual appearance.

For a drawing that stays until you clear it, ask for ink: thin pen strokes, shapes and text that add up, and can be erased or replaced one at a time. That's the `ink` tool. For guides, diagrams and mockups there is `show`: give parts a `name` to change, move or remove them later, `link` boxes by name with arrows, and use `place` to sketch beside a control or over it.

The `show` tool draws shapes in order. Set `append` to true to add to the current sketch. An empty `shapes` array clears everything. Adding new notes replaces existing notes.

| Shape property | Effect |
| --- | --- |
| `at`, `to` | Use [x,y] from the top left. For text, `at` positions the top left. For boxes these are opposite corners, and for arrows they are the tail and tip. |
| `points` | Join 2–500 coordinate pairs into a line or freehand stroke. |
| `size` | Diameter of a circle centered at `at`. |
| `font`, `font_size` | Use `system`, `serif`, `mono` or an installed font name at 6–200 macOS points. Unavailable fonts fall back to the system font. |
| `color`, `fill`, `background` | Use #RRGGBB for text and strokes, shape interiors and text backgrounds respectively. Text backgrounds also accept `transparent`. |
| `stroke_width` | Set the thickness of lines, arrows and outlines from 0.5 to 64 macOS points. |

## How it stays quick

Most models can't take live video, so the engine does the watching:

- It captures the screen continuously, so it knows the moment an app has finished reacting instead of sleeping for a fixed time. Without Screen Recording it does have to wait for a fixed time.
- One model call can run many steps, and the reply already contains the updated screen. With Screen Recording enabled, `see` and `act` include screenshots by default for models with vision. Set `image: false` for a text-only response or use `--no-images` for the session.
- The interface is sent as a numbered list from the accessibility system. Models click `[12]` instead of guessing pixels, and models without vision work too.

## How it stays right

- **It only acts on what the AI saw.** If another app, window or dialog came up since, nothing runs and the AI gets the new screen. A number must still be the same control; a position must still look the same.
- **Surprises end a batch.** When an app or dialog comes up halfway, the remaining steps don't run.
- **Typing is checked** against what the field then says, where the app allows it.

## Staying in charge

- **Esc twice** stops the AI. It needs your approval to resume.
- **Your mouse and keyboard win.** Using them ends whatever it was doing, and lets go of anything it was holding down.
- **The menu bar item** shows what it's doing, and lets you pause, resume, stop and queue tasks, turn the camera on and off, switch models and quit.
- **Risky steps ask first**, with a ring around the target and what would happen: buttons such as Send, Delete or Buy in a dozen languages, OK in a dialog about deleting, Return in chat apps, password fields, switches in System Settings. No answer means no. If anything changed while you decided, it isn't done.
- **Permission Mode** in the sloth menu controls when TooLazy asks. A change applies to the next task or MCP call and clears temporary app approvals.
- **macOS permission prompts are off limits.** Only you can answer those.

| Permission Mode | What runs without an extra click |
| --- | --- |
| Strict | Routine actions with a known target. Terminal commands and unclear actions ask first. |
| Balanced (default) | Also allows unlabeled controls, Return in a known web field and terminal commands. |
| Autonomous | Also allows Enter with unknown focus, Shift-Enter in chat, and clicks in apps with limited accessibility information. Routine typing, terminal commands, Enter and button presses continue through ordinary dialogs. |

**Balanced and Autonomous can run destructive terminal commands and submit web forms without asking.** This includes commands submitted by typing a newline or using a terminal shortcut. Choose Strict to review commands first. All modes still check recognized risky buttons, password entry, and macOS permission prompts. Balanced pauses for ambiguous steps and terminal commands in any dialog. Autonomous pauses for these steps when the dialog mentions a risky action. Suspicious on-screen instructions suspend automatic approval of these steps in both modes. You can allow unclear steps for one app until you switch modes or quit.

These are rules of thumb, not a sandbox. They can't know that a harmless-looking button does harm. Use `--app` for anything you don't fully trust, and keep secrets off the screen. Text on the screen is marked as untrusted for the AI, and it's warned about text that poses as instructions, but a model can still be fooled.

## Limits

- One display at a time.
- With apps that draw their own interface (games, some creative tools), the model needs vision. Strict and Balanced ask before clicking an unidentified spot in these apps.
- The model gets pictures and text, not live video or sound. Voice is turned into text on your Mac, and speech output is optional.
- Much of this has only been tested on a simulated Mac. [Feature gaps](docs/FEATURE_GAPS.md) says exactly what has and hasn't.

## Develop

```sh
go test ./...                                                  # on a simulated Mac; needs no permission
TOOLAZY_LIVE=1 go test -run Live -v ./src/internal/desktop     # on your real one
```

The live tests open a small app of their own and need both permissions and a minute without touching the mouse. They cover typing, approvals, dialogs, takeover, custom interfaces and a second display, and report success rate and latency.

The source is in `src/`:

- `src/cmd/toolazy` is the command.
- `src/internal/desktop` is the engine. Its approval rules are in `risk.go`.
- `src/internal/mac` is everything that talks to macOS.
- `host` has the native parts, in Rust: calls to macOS, transparent windows and the camera.
- The other packages in `src/internal` do one thing each, such as `agent`, `provider`, `session`, `voice` and `mcp`.

The [development guide](docs/DEVELOPMENT.md) describes every package, and where tests go.

## Documentation

- [Development](docs/DEVELOPMENT.md): layout, building and testing
- [Architecture](docs/ARCHITECTURE.md): how it's meant to behave, and why
- [Remote access](docs/REMOTE.md): using TooLazy from a phone, its protocol and threat model
- [Roadmap](docs/ROADMAP.md): what's done, and what's left
- [Feature gaps](docs/FEATURE_GAPS.md): what isn't built, what isn't tested, and what was measured
- [Portability gaps](docs/PORTABILITY_GAPS.md): what Windows and Linux need
