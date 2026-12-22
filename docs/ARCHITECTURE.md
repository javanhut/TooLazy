# TooLazy architecture

TooLazy should let a person speak or type a task, see what the assistant is doing, and take control immediately. It can also point out what to do without taking an action.

## Starting point

This is a design for the next implementation passes. The Go command is in `src/cmd/toolazy`, and the packages it puts together are in `src/internal` (see [Development](DEVELOPMENT.md#layout)). `src/internal/desktop` implements desktop operations against a macOS host and a simulated test host. `src/internal/mac` contains the native implementation. The provider adapters, quick commands, voice and widget are wired into the command and tested on the simulated host. Build success, live behavior and cross-platform support are separate claims.

The contracts below are design targets. Report first-use prompts, cursor feedback and each client or model integration as unverified until tested in the named environment.

See [Portability and desktop verification gaps](PORTABILITY_GAPS.md) for source evidence, earlier simulated results and the checks needed before claiming platform support.

## Who drives the task?

| Mode | Who chooses the model? | Interface |
|---|---|---|
| `toolazy mcp` | The external client, such as Claude Code or a compatible Cursor agent | The client launches TooLazy locally and calls `see`, `act` and `show` over MCP stdio. This path needs no TooLazy model credentials. |
| `toolazy run` | The person running TooLazy | TooLazy's agent calls a tool-capable provider. The adapters target OpenAI-compatible Chat Completions (`provider/openai.go`) and Anthropic Messages (`provider/claude.go`). `--provider` selects one. |

Keep both paths on `desktop.CallTool` and the same approval policy. An MCP client can forward received text and images to its own model, even when the server runs locally. Honor app and image restrictions before returning results. Never transfer client credentials to a provider. OpenAI compatibility describes outbound model requests. TooLazy exposes no OpenAI-compatible HTTP server.

**Evidence and limits.** `src/internal/mcp` handles initialization, ping, tool discovery, calls and cancellation over newline-delimited JSON-RPC. `TestMCP` uses in-memory messages and a fake caller. The `TestMCPC*` tests in `src/internal/desktop` run a client against the simulated Mac, including cancelling a call and closing a pending approval. [Claude Code](https://code.claude.com/docs/en/mcp) and the [Cursor SDK](https://cursor.com/blog/typescript-sdk) document local stdio support. Neither client has been verified end to end here. Check the specific client version and launch environment before claiming compatibility. Tool calls run one at a time, beside the reading, so `notifications/cancelled` can end the one in progress.

**Acceptance check.** For each client, use a local fixture to verify discovery, text-only observation, optional image handling, an annotation, a denied action and a permitted action. Verify local stop independently of client cancellation. Test each provider separately with ordered tool results and interrupted streams.

## Execution contracts

Keep one active desktop operation per session. The CLI, widget and voice feed `Session`. An idle instruction becomes a task. While busy, queue a new task with `Add` or steer the current task with `Say`. MCP calls enter the same serialized desktop path through `desktop.CallTool`. Keep MCP stdout reserved for protocol messages.

| Owner | Contract |
|---|---|
| Session and agent | Own the queue, task context, pause and cancellation. Try `Desktop.Quick` for unambiguous local commands. Only an unhandled command goes to the selected model. Never retry a failed action through another route. |
| Provider | Keep `Say`, `Reply(ctx, heard)`, `Answer` and `Cut` from `provider.Provider`. Translate the selected API into ordered turns. Stream text immediately. Pass only complete tool calls to the agent for validation and execution. Return results in order. |
| Desktop core | Own screen generations, element numbers, coordinates, app restrictions, risk decisions and verification. Only this layer may authorize desktop input. |
| OS adapter | Implement the existing `host` responsibilities. Report available capabilities and errors, own native handles, translate roles and keys, and release resources on cancellation. Surface failed input delivery so the core can stop. |
| Voice and UI | Publish recognition, playback and user events. Render session state. Send commands through the core. Keep native event loops free of network, recognition and model work. |

For `run`, let the user select the API format, endpoint (`--base-url`) and model ID (`--model`). Accept custom endpoints and model IDs without a whitelist. Examples include Ollama, llama.cpp, Claude via Anthropic Messages and other compatible services. Check tool calling, streaming and image support per endpoint and model. Fall back to complete replies or text-only observations where appropriate. If tool calling is unavailable, explain the limit and retain local commands.

Show which endpoint receives transcripts, desktop text and requested images. Keep raw audio local by default. Never silently switch from local to hosted processing. Treat screen and model text as untrusted data. Keep secrets and task contents out of metrics.

## Desktop actions and annotations

- **See** returns a display-scoped snapshot with numbered elements and an optional image. Bind targets to that observation. Respect app restrictions before collecting or returning content. If filtering is unreliable, refuse restricted capture.
- **Act** resolves the current target, focus and actual hit. Reject stale IDs, changed rows, covered controls and changed coordinate targets. Stop the batch on an unexpected app, window or dialog. Verify effects where observable and report uncertainty otherwise.
- **Cursor feedback** follows the actual pointer during TooLazy moves and drags. Show a brief click ring at the observed location only when the backend reports a click. Suppress it for planned, denied, cancelled or failed input. Verify the application's response separately. Keep feedback click-through, hide it on takeover and omit it if reliable events are unavailable.
- **Show** draws circles, arrows, labels and movable notes without injecting input. Follow valid targets and hide stale marks. Keep guidance out of hit testing and captures. If drawing is unavailable, provide textual directions.

Apply the same checks to quick commands, dictation, model tools and MCP. Ask the person about risky or unclear effects in a trusted prompt showing the app, target and consequence. Only explicit user approval counts. Denial, timeout or cancellation stops the action. Recheck the target and effect after approval. Never automate OS consent or protected prompts.

Pause blocks further input. Stop cancels current work and clears queued work. On takeover, cancellation or shutdown, release held inputs, dismiss pending approvals and discard late callbacks. Require reliable interruption before enabling control. Resume from a fresh observation.

## Listening and speaking

Use the existing `ear`, `mouth` and `speaker` interfaces. The widget shows actual microphone state independently of listening, thinking, acting, asking, speaking and paused states. Provide listening toggle, pause/resume and stop. Move away from action targets. Keep typed input and a visible stop control available if voice fails.

Show partial transcripts as feedback. Dispatch each settled utterance once, suppress playback echo and handle stop or mute locally. Stream complete sentences to speech output. When interrupted, silence playback, cancel the obsolete reply and preserve only what was heard through `Reached` and `Cut`. Drop stale audio and replies by task or turn ID. If playback fails, continue in text. Measure time to first text, first speech, first action and stop response separately.

## From a phone

A paired phone is one more way to give tasks to the same session, and one more place to answer the same questions. It adds no other path to the desktop: `src/internal/remote` can only give a task, stop, pause, resume, look at the captured picture, answer an open question and turn itself off. Tasks from a phone run in Strict mode whatever is set at the Mac, and a phone can't steer a task that was given at the Mac. Turning remote access on, pairing, and going on after Escape twice stay with the person at the Mac. [Remote access](REMOTE.md) has the protocol and the threat model.

## Platform boundaries

### macOS first use

Keep AppKit on the main thread and call macOS through the library in `host/ui`, without cgo. Use one permission flow for the CLI, widget and MCP host.

1. At first use of a protected feature, check the required access without prompting. Skip granted permissions. Explain why access is needed and identify the app macOS lists, which may be the terminal, MCP client or packaged app. If attribution is uncertain, ask the user to confirm the name shown by macOS.
2. When the user enables desktop control or capture, invoke the supported [Accessibility](https://support.apple.com/guide/mac-help/allow-accessibility-apps-to-access-your-mac-mh43185/mac) prompt or [screen capture request](https://developer.apple.com/documentation/coregraphics/cgrequestscreencaptureaccess()) as needed. When they enable listening, check and request [microphone](https://developer.apple.com/documentation/avfoundation/requesting-authorization-to-capture-and-save-media) access. The local Ollama models handle speech recognition and synthesis. For Accessibility and Screen Recording, the installed app opens the right page of System Settings instead and shows its icon, which the user drags into the list. Only the user grants access. Never automate consent, bypass TCC or change settings.
3. Recheck status after the prompt or any required relaunch. If access remains unavailable, disable the affected feature, keep independent features usable and offer the relevant Privacy & Security instructions without repeated prompts. Keep `doctor` for diagnostics and `doctor --request` as a manual desktop fallback. Normal onboarding should require neither command.

### Other desktop backends

- **Windows, proposed** uses UI Automation, native capture and SendInput. Respect integrity boundaries and secure desktops.
- **Linux, proposed** uses AT-SPI with X11 capture and XTest first. Treat Wayland as a separate target using consent-based desktop portals and PipeWire. Check actual compositor support for capture, input and takeover.

Expose unsupported capabilities in diagnostics and tool results. A build-only adapter may provide help and diagnostics. It must refuse unavailable operations. Voice, annotations and desktop control each need independent verification.

## Delivery order

1. Done on 2026-12-19: startup and session wiring were reconciled, with a passing macOS baseline of simulated tests before and after the files moved.
2. Done on 2026-12-19: the command is in `src/cmd/toolazy` and everything else in packages under `src/internal`. `go.mod`, `lazy.toml` and installation instructions stay at the root, and design and test guidance in `docs/`.
3. Keep `imlazy build` and `imlazy install`. Their Go target is `./src/cmd/toolazy`, with `toolazy.exe` on Windows. Both were dry-run on macOS. Validate on each other host. No Makefile.
4. Extract shared types into `src/internal/platform/`. Select backends through OS-specific Go files. Isolate Darwin sources and fixture startup. Keep policy and simulated tests portable. Add dependencies only for a demonstrated backend need.
5. Run `go test ./...` and native builds separately. Test stale targets, approval races, dropped streams, echo and interruption with synthetic inputs. With explicit consent, verify each backend against a dedicated fixture, including scaling, annotations, input release and voice. Record capabilities by OS and desktop session. A dry run, successful build or model completion alone cannot establish desktop control.
