# TooLazy: roadmap toward Skydive

See [Architecture](ARCHITECTURE.md) for the intended behavior. This log tracks
what remains to implement and what still needs evidence. As you find a gap,
record the affected path or symbol, observed behavior, verification status and
next check. When closing it, record the revision, environment and result.
Keep private content out of reports.

## Existing implementation

These features have source and simulated test coverage. The active checkout
has changed since earlier test runs. No current full-suite or live pass is
claimed here.
1. Safety: approval rules that look at what's really hit, its hidden names, the
   dialog and the app; unclear steps ask; macOS permission prompts are refused.
   The prompt shows target and effect, and both are checked again after it.
   Screen text is fenced in, with a warning about text posing as instructions.
2. Reliability: steps are bound to the latest screen, window, element and
   picture. Batches end on a new app or dialog. Typing is verified. Held inputs
   are released on takeover, stop and exit.
3. Desktop UX: menu bar status, pause/resume/stop, task queue, movable notes,
   marks that follow or go with their subject.
4. Voice and displays: on-device streaming recognition, spoken answers,
   interruption; display choice with its own coordinates and scale.
5. Tests: simulated Mac, opt-in live suite with a fixture app, per-task metrics.

## Open implementation gaps

Source review on 2026-12-19 during concurrent edits. Recheck these findings
against the coordinated checkout before assigning work. No build was run for
this review.

| Status | Evidence | Next check |
|---|---|---|
| Startup integration incomplete | `main.go` calls `NewAgent` and `startVoice` and assigns `agent.gate` and `agent.notes`. `agent.go` defines `newAgent` and uses `session` and `speaker`. `voice.go` calls `Session.SetMicrophone`, absent from `session.go`. | Reconcile callers, including `agent_test.go`. Build and run simulated tests before assessing live behavior. |
| Widget, cursor and quick commands partially wired | `internal/mac/widget.go` defines `ShowWidget`, `MoveCompanion` and `ClickCompanion`. No application calls to these or `Desktop.Quick` in `quick.go` were found. | Trace a settled utterance through approval and input. Verify the widget reflects microphone state and a denied click produces no ring. |
| First-use desktop prompts missing | `main.go` calls `mac.RequestPermissions` from `doctor`. `desktop.go` checks `Permitted` before control. | Add contextual requests and verify grant, refusal, launcher attribution and relaunch. Keep signed app packaging as separate work. |
| MCP cancellation missing | `MCPServer.Run` in `mcp.go` waits for each call to finish before reading again. `handle` ignores notifications, including `notifications/cancelled`. | Cancel a pending fake tool by request ID. Assert prompt dismissal, input release and no later steps. |
| Linux and Windows backends missing | `lazy.toml` selects build commands by OS. `main.go` constructs `macHost` and `internal/mac/cgo.go` links Apple frameworks. | Verify native builds independently from desktop fixtures. Track Windows, X11 and Wayland separately. |

## Verification gaps

| Status | Evidence | Next check |
|---|---|---|
| Dialog and row checks passed in simulation only | Five tests in `interactions_test.go` passed in an earlier focused run. `elements.go` retains the first web area. The unfocused search in `interactions.go` checks up to 128 nodes with a 60 ms budget. Identical exposed row content can obscure reuse. | Rerun `TestPageDialog` and `TestRecycled` prefixes. Exercise multiple web areas, deep dialogs and recycled controls during approval in a local fixture. |
| Queue test blocked by environment | An earlier `TestWorkRunsTheQueueAndWritesMetrics` run stopped in `agent_test.go` when `httptest.NewServer` failed with `listen tcp6 [::1]:0: bind: operation not permitted`. Queue assertions did not run. | Rerun in an environment supporting local test listeners. |
| Clients unverified | `TestMCP` in `toolazy_test.go` uses in-memory requests and a fake caller. | Verify Claude Code and Cursor separately with discovery, text and image results, annotations, denial and local stop. |
| Providers and speech unverified end to end | `claude.go` and `openai.go` contain streaming adapters. `voice.go` splits sentences for playback. These pieces alone do not establish CLI selection or audible interruption. | Verify custom model and endpoint selection, streamed tool calls and interrupted playback. Measure first text, speech, action and stop latency. Check task effects independently of `Agent.Last`. |
| Native desktop and voice unverified | `live_test.go` includes typing, dialogs, takeover, approval timeout and second-display fixtures. Those tests do not exercise a microphone and speaker together. | With explicit consent, run isolated desktop fixtures and a separate voice check for recognition, echo suppression, mute and interruption. |
