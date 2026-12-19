# TooLazy: roadmap toward Skydive

Done means implemented and covered by tests on a simulated Mac (`go test ./...`).
Nothing below has passed the live tests yet: they need Accessibility and Screen
Recording permission. Running them comes first.

## Done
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

## Next
1. Run the live suite, also with two displays, and fix what it finds. Try voice
   with a real microphone and loudspeaker; nothing tests that by itself.
2. Measure real tasks with real models. Metrics record that a model said it
   finished, not that it did.
3. Latency: stream model replies, and speak them sentence by sentence. Skydive
   uses a realtime model with live video and audio; we send pictures.
4. Recognize dialogs inside web pages, and table rows reused for other content.
5. Cancel a running MCP call when the client asks (`notifications/cancelled`).
6. A signed app, so permissions belong to TooLazy and not to the terminal.
