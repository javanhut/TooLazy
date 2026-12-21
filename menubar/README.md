# TooLazy Menu Bar

A small app that shows the settings of a running TooLazy in the menu bar, under
TooLazy's sloth, and changes them while it runs. It's a Go module of its own, with
[fyne.io/systray](https://github.com/fyne-io/systray) for the menu, so TooLazy itself
still has no dependencies.

```sh
sh menubar/build.sh            # build .build/TooLazy Menu Bar.app
sh menubar/build.sh open       # and open it         (or: imlazy menubar)
sh menubar/build.sh install    # put it in /Applications and open it
                               #                     (or: imlazy menubar-install)
cd menubar && go test ./...    #                     (or: imlazy menubar-test)
```

It needs a TooLazy with a control channel, so install that again too if yours is older:
`sh scripts/install.sh`. It needs no macOS permissions. To have it start with your Mac,
add it in System Settings > General > Login Items.

## When changes take effect

| Setting | When |
| --- | --- |
| Microphone, sloth, pause, stop | At once |
| Speaking replies aloud | Off at once, on from the next reply |
| Model, server, only local models, thinking, turn limit, screenshots, positions, allowed apps, permission mode, display | At once if TooLazy is idle, or else after the current task |

Choose **Permission Mode** beside **Allowed Apps**. **Balanced** is the default and allows terminal commands, unlabeled buttons and Return in known web fields without a prompt. **Strict** asks first for these actions. **Autonomous** also allows Return with unknown focus and clicks in apps that expose little interface information. Both Balanced and Autonomous can execute destructive commands without confirmation. [See the approval rules](../README.md#staying-in-charge).

Another model or server starts a fresh conversation. The other settings go on with the
same one. If TooLazy can't use what you chose, it says why and nothing changes.

- **Remembered:** if you opened TooLazy as an app, it starts with the same settings next
  time. It still asks which model to use, and always starts listening. In a terminal, or
  for another AI app, changes last until that TooLazy quits.
- **Several at once:** with more than one TooLazy running, such as one for Claude and one
  of your own, choose which under **Controlling**. One that works for another AI app has
  fewer settings, because that app chooses the model.
- **API keys** come from the environment TooLazy was started with, and are never saved.
  So Claude only works in a TooLazy started from a terminal that has a key.

## How it works

Every TooLazy listens on a Unix socket, `~/Library/Application Support/TooLazy/PID.sock`,
in a folder only your account can open. A connection is one line of JSON each way:

```json
{"set": {"model": "gemma4:latest", "local": true}}
{"do": "pause"}
{"models": {"provider": "openai", "base_url": "http://localhost:11434/v1"}}
{}
```

Every answer has the `state`, and an `error` if it was refused. Tasks and approvals can't
be given this way. TooLazy's AI can't click or type in this app, so it can't loosen its
own limits. The other side is `src/internal/control` and `src/cmd/toolazy/live.go`.
