# Developing TooLazy

## Layout

`go.mod`, `lazy.toml`, `README.md` and `docs/` are at the root. All Go source
is under `src/`, and the native host, in Rust, in `host/`. There is no Objective-C. Run Go commands from the root.

| Package | What it does |
|---|---|
| `src/cmd/toolazy` | The command: options, `doctor`, `mcp`, `run`, and typed chat commands. It puts the packages below together. |
| `src/internal/desktop` | The computer-use engine: reading the screen, approval rules (`risk.go`), input, marks, checks, quick commands, routines (`routine.go`), and running tools (`tools.go`). It reaches the Mac through the `host` interface in `host.go`. |
| `src/internal/agent` | Works on tasks with a model, runs the task queue and writes metrics. |
| `src/internal/provider` | Conversations with model servers: OpenAI's format and Anthropic's, and where a model runs. |
| `src/internal/session` | How the person steers: tasks, notes, pause and stop. |
| `src/internal/voice` | Listening, and speaking replies. |
| `src/internal/control` | The socket on which the menu bar app sees and changes settings. `live.go` in `src/cmd/toolazy` carries them out. |
| `src/internal/remote` | Access from paired phones: the server, pairing, limits and approvals. It knows nothing about the Mac, which is `phones.go` in `src/cmd/toolazy`. `remotetest` in it is a stand-in for the Android app's tests. See [Remote access](REMOTE.md). |
| `src/internal/avatar` | The sloth on the screen. |
| `src/internal/mcp` | The MCP server. |
| `src/internal/version` | Which version this is, and checking for a newer one. |
| `src/internal/permission` | Asking for macOS permissions. |
| `src/internal/keyboard` | Names of keys and shortcuts, and the keyboard layout. |
| `src/internal/tool` | Definitions of the tools, and their results. |
| `src/internal/notice` | Messages on stderr, and errors written for the model or the person. |
| `src/internal/wire` | Reading and writing JSON. |
| `src/internal/phrase` | Small helpers for text. |
| `src/internal/mac` | Calls to macOS, through the library in `host/ui`, and `Info.plist`. |
| `src/internal/ink` | The lasting drawing: its parts, and painting them into a bitmap. |
| `src/internal/surface` | Sends the changed tiles of a drawing to the host's window. |
| `src/internal/gesture` | Finding a hand in camera pictures, and what it does. See [Control by hand](GESTURES.md). |
| `src/internal/nativehost` | Finding and loading the native parts. |
| `src/internal/geometry` | Points and rectangles. |
| `src/internal/fixture` | The small app that the live tests control. |

`menubar/` is the menu bar app, a module of its own: `go build ./...` and `go test ./...`
at the root leave it out. See [its README](../menubar/README.md).

Two rules keep this free of import cycles:

- Only `src/cmd/toolazy` imports `desktop`. The full-stack tests depend on it.
- Nothing under `src/internal` knows about command line options. Pass values in.

## Build

The native parts are in Rust, in `host/`, so building TooLazy takes Rust too:

- `TooLazyUI.dylib`, from `host/ui`: everything TooLazy does through macOS. Go loads it
  when it starts. `src/internal/mac/bindings_darwin.go` declares the same functions.
- `toolazy-overlay`, from `host/src`: the window for drawings, the camera, and the
  pointer on Linux. It's a program of its own.

The scripts that build apps put both inside the app. For plain builds and tests, run
`imlazy host` once, and again after changing `host/`. It puts them in
`~/Library/Application Support/TooLazy/Host`, or in `~/.local/bin` on Linux.

```sh
imlazy build      # or: go build -o toolazy ./src/cmd/toolazy
imlazy install    # or: sh scripts/install.sh
imlazy menubar    # or: sh menubar/build.sh open
```

`imlazy build`, `install` and `run` first run `scripts/tailscale.sh`, which installs
Tailscale from Homebrew if it's missing. It always succeeds, so it can't stop a build.
`imlazy tailscale` does only that, and `imlazy tailscale-test` tests it without
installing anything. Automatic updates don't run it.

`scripts/identity.sh` picks the signing key for every script that builds an app, so
macOS permissions survive rebuilds. Without a key they stop; `sh scripts/dev-key.sh`
makes one.

Run from a terminal or an AI app, the installed app starts itself over first thing
(`mac.BecomeItself`), as the same process, so that macOS gives permissions to it and
not to your terminal. Opened from Finder or Spotlight it doesn't, because macOS would
then refuse its menu bar item. A plain build never does. Use that one to test what
happens with a terminal's permissions.

## Versions

`version.toml` is the only place with TooLazy's version. It's built into the program
(`version.go`), and the scripts that build apps put it in their `Info.plist`.

- **Patch:** GitHub Actions raises it after each push to `main` that passes the checks.
- **Minor or major:** push a tag on `main` that's higher than the version now.

```sh
ivaldi sync                       # first: Actions has committed to main since
ivaldi tag create v0.2.0
ivaldi upload --tags
```

Either way Actions commits the new `version.toml` to `main`, so sync before you upload
again, and don't use `--force`, which would undo it. The commit comes after the tag, so
build a new version from `main`, not from its tag.

Installed copies read that file from `main`. Moving it or changing its form would stop
them from hearing about updates.

## Test

```sh
go vet ./...
go test ./...          # on a simulated Mac; needs no permission
go test -race ./...
go test -run '^$' -bench . ./src/internal/desktop
```

GitHub runs the formatting check, build, `go vet` and the race tests on macOS for
every pull request and push to `main` (`.github/workflows/ci.yml`).

Two kinds of tests only run when asked for:

```sh
# On your real Mac. Needs both permissions, and a minute of hands off.
TOOLAZY_LIVE=1 go test -run Live -v ./src/internal/desktop

# With a model that's installed in Ollama, on the simulated Mac.
TOOLAZY_LOCAL_MODEL=gemma4:latest go test -run LocalModel -v ./src/internal/desktop
```

The parser of what phones send also has a fuzz test:

```sh
go test -fuzz FuzzRequest -fuzztime 1m ./src/internal/remote
```

Tests are next to what they test. Those that go all the way from a model, an MCP
client or a voice to a click are in `desktop`, beside the simulated Mac in
`fake_test.go`: `models_test.go`, `mcp_test.go` and `conversation_test.go`.

Fakes that several packages need have their own package: `voice/voicetest` has a
microphone and a loudspeaker, and `provider/providertest` has model servers.

Reading the keyboard layout and AppKit only work on the process's main thread. A
package whose tests need them locks that thread and has a `TestMain`, like
`desktop` and `keyboard`.
