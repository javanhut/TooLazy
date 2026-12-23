# TooLazy: roadmap toward Skydive

[Architecture](ARCHITECTURE.md) has the intended behavior. [Feature gaps](FEATURE_GAPS.md)
has the evidence: what isn't built, what isn't tested for real, and what was measured.
Keep the details there. When closing a gap, record the environment and the result, and
keep private content out of reports.

"Done" means implemented and passing on a simulated Mac. See Feature gaps for live checks on macOS.

## Done

1. Safety: approval rules that look at what's really hit, its hidden names, the dialog
   and the app; unclear steps ask; macOS permission prompts are refused. The prompt
   shows target and effect, and both are checked again after it. Screen text is fenced
   in, with a warning about text posing as instructions.
2. Reliability: steps are bound to the latest screen, window, element and picture.
   Batches end on a new app or dialog, also one inside a web page, and when the person
   speaks up. Reused table rows are noticed. Typing is verified. Held inputs are
   released on takeover, stop and exit.
3. Models: OpenAI's chat format and Claude's, both streamed. Ollama and llama.cpp say
   what a model can do. `--local` refuses anything that may leave the Mac.
4. Voice: listening all the time while the microphone is on, spoken orders that end in
   actions, answers spoken sentence by sentence, interruption that tells the model how
   far it got, dictation.
5. On the screen: the sloth with its microphone and controls, the paw beside the
   pointer, marks that follow or go with their subject, movable notes, the menu bar item.
6. Quick commands without a model.
7. Routines: a finished task can be saved by name and done again without a model, with the
   same checks. A model takes over if the screen differs.
8. MCP: calls can be cancelled, which also closes a question on the screen.
9. Permissions: asked for when they're first needed, one at a time, with an
   explanation of which app gets them. The installed app opens System Settings and
   shows its icon to drag into the list.
10. Tests: simulated Mac, every model format and MCP from request to click, opt-in runs
   with local models, opt-in live suite, per-task metrics.

## Next

1. Grant the permissions and run the live suite, also with two displays. Fix what it
   finds.
2. Try the microphone, starting with the risk named in the feature gaps.
3. Connect real clients (Claude, Cursor) and real hosted models, one task each.
4. A signed app, so permissions belong to TooLazy.
5. Measure local speech latency and echo, then connect a realtime model.
6. Pointer speeds, more kinds of drawing, a global shortcut.
7. Windows and Linux; see [Portability gaps](PORTABILITY_GAPS.md).
