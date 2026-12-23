# Control by hand

Point, click and draw with one hand in front of the camera. The camera is off until
you turn it on, and nothing it sees is saved or sent anywhere.

## Turn it on

- While TooLazy runs, say or type "turn on the camera". "Turn off the camera" works at
  once, even in the middle of a task. Or start with `toolazy run --camera`.
- In TooLazy's own menu, or the [menu bar app](../menubar/README.md), choose **Camera On** or **Camera Off**.
- Without a model: `toolazy gestures`. With `--preview` it only shows where you point
  and draw, and leaves the pointer alone. `Ctrl-C` ends it.

The first time, macOS asks whether TooLazy may use the camera. If you refuse, TooLazy
says so and opens the right page of System Settings. On Linux you need to be allowed to
read `/dev/video0`, usually by being in the `video` group.

TooLazy's model can turn the camera off when you ask, in whatever words, and everything
else goes on running. It has no tool to turn it on, and an AI app over MCP has neither.

## Gestures

| Hand | What it does |
|---|---|
| Index finger alone | Aims. A ring shows where, and an outline what a click would hit. |
| Thumb and index finger together | Clicks once, or draws or erases for as long as they touch. It only counts right after aiming. |
| Open palm | Stops at once. |
| Two fingers held up | Picks the pen. The same again goes back to the selector. |
| Three fingers held up | Picks the eraser. The same again goes back to the selector. |
| Open palm swept right, left | Picks the next tool, or the one before: selector, pen, eraser. |
| Open palm swept down | Takes back the last stroke, of the pen or the eraser. |

Hold two or three fingers up, starting with the index finger, for a third of a second. The
icon fills up meanwhile, and nothing is picked if you stop before that. Or say "pen",
"eraser" or "selector", or "switch to the pen", while the camera is on.

Icons for the three tools appear near the bottom of the screen when you open your hand or
hold up fingers, with the one you have filled in. They stay for as long as you have the pen or the eraser.

The eraser takes away only what you rub over, and its ring is as wide as what it erases.
It works on what you drew by hand, not on what TooLazy drew. "Clear the drawings" wipes
both.

## Say what you mean by pointing

- **One thing.** Point at it and say "what's that?". The model is told which control you
  mean, for up to four seconds after you lower your hand. "Click this" doesn't even need a
  model if it's clear which control that is. Risky ones still ask first.
- **Several things.** "Put this there": rest your finger on the first for about half a
  second, then on the second. The model gets up to four places from the last six seconds,
  in order. It goes by the order, not by the moment you said each word.
- **An area.** Draw a loop around it in the air, within three seconds, and say "summarize
  this". The model is told what's inside.

If what you point at has no name, or you drew a loop, the model also gets a close-up of
that part of the screen. That's never a picture from the camera, and only what it could see
of the screen anyway. It needs Screen Recording and a model with vision.

While TooLazy uses
the Mac itself or asks for your approval, your hand does nothing, so that no
accidental pinch approves anything.

## How it works

The host in `host/` asks for permission and passes on raw pictures (AVFoundation on
macOS, V4L2 on Linux). Everything else is Go, in `src/internal/gesture`:

- `nn` runs the two networks. It knows only the operations they use.
- `hand.go` finds a palm, reads 21 joints, and follows the hand from there.
- `control.go` turns the joints into aiming, clicks, strokes and signs.
- `places.go` remembers where the finger rested, and finds loops.

`src/cmd/toolazy/gestures.go` connects those to the pointer and the overlay. Only the
newest picture counts, so a delay never replays old gestures.

The networks are MediaPipe's palm detection and hand landmark models, as converted for
[OpenCV Zoo](https://github.com/opencv/opencv_zoo), under the Apache License 2.0.

## Test

`go test ./src/internal/gesture/... ./src/cmd/toolazy` needs no camera. To also compare
with MediaPipe's own results, put `NAME.jpg` and `NAME_landmarks.pbtxt` for
`pointing_up`, `fist`, `victory` and `thumb_up` from
`https://storage.googleapis.com/mediapipe-assets/` in a folder, and set
`TOOLAZY_TEST_HANDS` to it.

## Limits

- One hand, one display, and clicks only: no dragging or scrolling.
- Under Wayland the pointer only moves if the compositor offers the wlroots
  virtual-pointer protocol. GNOME doesn't; use `--preview` there.
- No Windows.
