# Feature gaps

State on 2026-12-19, on macOS 27.3 (M5 Pro, 24 GB). Paths are under `src/internal/`
unless they say otherwise. [Portability gaps](PORTABILITY_GAPS.md) covers Windows,
Linux, web page dialogs and table rows.

- **Simulated**: passes on the simulated Mac, with fake microphone, loudspeaker and
  model servers. It says nothing about the real screen, pointer or microphone.
- **Local**: ran for real on this Mac, with made-up content only.
- **Live**: used on the real screen or with a real microphone. **Nothing is live-tested.**
  The app that starts toolazy has neither Accessibility nor Screen Recording
  permission, and was never asked about the microphone or speech recognition.

## Not built

| Gap | Where it stands | Next step |
|---|---|---|
| Realtime speech and video model | TooLazy sends text and pictures. Voice is a chain: speech to text, model, text to speech. `mac/audio.go` can record and play raw audio at once; playing passes an offline test, recording has never run, and nothing uses either yet. | Add a realtime connection to `provider`, only when asked for, and test it against a local mock server first. It needs a realtime model and key. |
| Voice through local models | Voice only uses what's built into macOS. Ollama's `phonon` and `lfm3-audio` work by themselves (see Measured) but aren't connected. | Implement `voice.Ear` and `voice.Mouth` with them, on top of `mac/audio.go`. |
| Pointer speed | The real pointer jumps; only the paw glides there, in 0.12 s. Skydive offers three speeds. | Move in steps in `desktop/input.go`, and stop them on takeover. |
| More kinds of drawing | Circle, arrow, text and movable note. No boxes, lines or freehand. | Extend `desktop.mark`, the tool's schema and `mac/overlay.m` together. |
| Global shortcut, custom instructions | Neither exists. | Decide on a shortcut and a place for the file. |
| The model doesn't know what went unheard | If its reply was complete but still being spoken when you interrupt, its history says you heard it all. | Keep the spoken position per reply, and correct it with the next message. |
| The model doesn't know about quick commands | They aren't added to its conversation. It sees their effect when it looks. | Add a short note in `agent/work.go`. |
| Two AI apps at once | Each starts its own toolazy, so there can be two sloths in the same corner, and nothing keeps them from working at the same time. | Share one lock between processes. |

## Built, but not tested for real

| What | Evidence so far | What to check |
|---|---|---|
| Clicking, typing, seeing | Simulated. The 7 live tests have never run. | Grant both permissions, then run the live tests (see [Development](DEVELOPMENT.md#test)). |
| Permission questions | Simulated with fake answers in `permission`. Finding the launcher ran for real and named the right terminal. The real questions were never triggered. | `toolazy doctor --request`, refusing and allowing, and whether recording works only after a restart. Dragging the icon from `mac/guide.m` into both lists, and whether it stays beside System Settings. |
| Permissions of its own | The restart in `mac/itself.c` ran with stand-ins on Linux, where the process id, arguments and pipes survived. It relies on a function that macOS has but doesn't document. | Run `imlazy install` and `toolazy doctor --request`: TooLazy must offer its icon to drag, and not name the terminal. Repeat from an AI app. |
| Working without Screen Recording | Simulated: looking, clicking, typing, scrolling and opening apps go on, and it asks once when a picture is needed. | The TextEdit example in the README with only Accessibility on, and whether the fixed waits are long enough. |
| **Risk: speech permission may end the program** | macOS stops a program that asks for speech recognition without giving a reason. The installed app has its own `Info.plist` and should be fine. For a plain build, macOS may look at the app that started it instead. | Press the microphone for the first time in a session you can lose. |
| Microphone, recognition, echo | Everything after recognition is simulated. `mac/voice.m` has never heard anything. | Recognition, its delay, and whether it hears itself through the loudspeaker. Without echo cancelling, only a command such as "stop" interrupts it. |
| Audible speech | macOS speech ran at volume 0: order, position and silencing work. | Listen to it. |
| The sloth | Drawn offscreen in all its moods, and checked by eye. Its logic is simulated. | Pressing, dragging, typing, VoiceOver, full-screen apps, moving aside, and that captures leave it out. |
| The paw | Simulated: it shows after each move, rings only after a real mouse-down, and not for refused clicks. | Whether it keeps up, and never catches a click. |
| Drawings and notes | Simulated from each model format to the screen: place, following a moved button, and cleanup. | Scaled and second displays, scrolling apps. |
| Claude's API | Mock server, and Ollama's version of the same API (local). Anthropic's own server has never been called, so its newer options in `provider/claude.go` are unproven. | One task with a signed-in account. |
| llama.cpp | Mock server only. The fields of `/props` in `provider/provider.go` come from its documentation as remembered, not from a running server. | A real `llama-server --jinja`, with and without `--mmproj`. |
| DeepSeek, Qwen, Kimi and others | The name and address you give are passed on unchanged, and their `reasoning_content` is sent back, both with a mock server. No such model was called, and whether a Kimi K3 is available is unverified. | One task each, with tools, and with pictures where they claim vision. |
| Claude and Cursor as clients | The MCP server answers over a real pipe, and a simulated client finds the tools, looks, acts, draws, is refused and cancels. Neither app was connected. | Register it in each and repeat that. |

## Known limits

- `--local` trusts what Ollama and llama.cpp say about themselves. llama.cpp can be set
  up to use other computers for its work, and wouldn't say so.
- Cancelling an MCP call takes effect between steps and during waits, not in the middle
  of a single native call.
- Approval rules go by names and roles. They can't know what a button really does.

## Measured

One run on this Mac each, so a hint and not a benchmark. None of it includes the real
screen, real apps, or a microphone, and none of it compares with Skydive.

| What | Result | How |
|---|---|---|
| Pointer move to mouse-up | 48 ms | 3 x 30 runs, simulated Mac. All but a little is deliberate pauses for apps. |
| One `act` with a click: checks, click, settle, describe | 200 ms | Same |
| Quick command | 153 ms (scroll, switch app), 200 ms (click) | Same; no model involved |
| Picture of 1512x982 for the model | 40 to 42 ms | Same; synthetic picture |
| Interruption to dropping the model's reply | 12 to 13 ms | 5 runs with a mock server. Before that comes 0.55 to 1.6 s of silence, to be sure you're done. |
| Cancelling a running MCP call to the next call's result | 252 to 265 ms | 5 runs, simulated Mac |
| macOS speech, first word | 1.18 s the first time, then 48 to 50 ms | 5 runs at volume 0. TooLazy loads the voice at startup to avoid the first. |
| macOS speech, silencing | 0 to 1 ms until it reports silence | Same |
| gemma4, click and draw | 14.3 s (OpenAI format, first), 8.5 s (Claude format, second) | `TestLocalModel`, one run each, 4 model calls. The first includes loading the model. |
| ornith-1.5:9b, same task | 44.7 s (first), 22.1 s (second) | Same, 5 model calls. One drawing call was wrong, and it corrected itself. |
| `phonon`, speech of one sentence | 4.40 s cold, 45 and 63 ms warm, whole file | Ollama, HTTP 200, `audio/wav`, 161 to 165 kB. Single requests, nothing played. |
| `lfm3-audio`, 3.6 s of speech to text | 3.58 s cold, 148 to 196 ms warm | Ollama, HTTP 200, synthetic voice, correct text. Single requests. |

The local models account for nearly all of the waiting: in those tasks, TooLazy's own
part was 0.2 s.
