# TooLazy Menu Bar

A small app that shows the settings of a running TooLazy in the menu bar, under
TooLazy's sloth, and changes them while it runs. It's a Go module of its own, with
[fyne.io/systray](https://github.com/fyne-io/systray) for the menu, so TooLazy itself
doesn't need it.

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
| Microphone, camera, sloth, pause, stop | At once |
| Speaking replies aloud | Off at once, on from the next reply |
| Model, server, only local models, thinking, turn limit, screenshots, positions, allowed apps, permission mode, display | At once if TooLazy is idle, or else after the current task |

Choose **Permission Mode** beside **Allowed Apps**. **Balanced** is the default and allows terminal commands, unlabeled buttons and Return in known web fields without a prompt. **Strict** asks first for these actions. **Autonomous** also allows Enter with unknown focus, Shift-Enter in chat, clicks in apps with limited accessibility information, and routine actions in ordinary dialogs. Both Balanced and Autonomous can execute destructive commands without confirmation. [See the approval rules](../README.md#staying-in-charge).

Another model or server starts a fresh conversation. The other settings go on with the
same one. If TooLazy can't use what you chose, it says why and nothing changes.

- **Remembered:** if you opened TooLazy as an app, it starts with the same settings next
  time. It still asks which model to use, and always starts listening. In a terminal, or
  for another AI app, changes last until that TooLazy quits.
- **Camera On** and **Camera Off** switch [control by hand](../docs/GESTURES.md). The check
  mark shows which it is. This isn't remembered: the camera is off each time TooLazy starts.
- **Stop and Quit TooLazy** ends the task, turns off the camera and quits TooLazy itself,
  and then this app. With more than one TooLazy running, it quits the one you're
  controlling, and this app stays for the others. **Quit Menu Bar App** leaves TooLazy running.
- **Several at once:** with more than one TooLazy running, such as one for Claude and one
  of your own, choose which under **Controlling**. One that works for another AI app has
  fewer settings, because that app chooses the model.
- **Remote Access** is for [your phone](../docs/REMOTE.md), and off until you turn it on.
  TooLazy asks you to click **Allow** for **Turn On** and **Pair a Phone**, as it does for
  the `toolazy remote` commands. The code to scan goes away once it's used, after two
  minutes, or when you close it, and then doesn't work any more. Each paired phone is
  listed with when it was last used, and **Remove** ends its access at once. **Turn Off**
  also stops what phones asked for. **Stop Everything and Turn Off** ends the tasks of every
  TooLazy that's running too.
- **A Claude API key** goes in **Claude API Key…**, or in the question you get when you
  choose Claude without one. It's hidden as you type or paste it. TooLazy checks it with
  Anthropic and keeps it in your login keychain, not in its settings file, and only sends
  it to Anthropic. Replace or remove it in the same place. TooLazy Dev keeps its own.
- **API Tokens** lets you add, replace or remove a token for OpenAI or a compatible server. Enter the same base URL you use under **Server**, including its path. Use HTTPS or a local loopback address. Token fields mask typing and pasting. The menu shows only the saved status. TooLazy stores tokens in macOS Keychain, separately from settings. Changing the current server’s token starts a fresh conversation after the current task. A launch-time `TOOLAZY_API_KEY` takes precedence over saved tokens.
  A key for Claude in the environment comes before the saved one.

## How it works

Every TooLazy listens on a Unix socket, `~/Library/Application Support/TooLazy/PID.sock`,
in a folder only your account can open. A connection is one line of JSON each way:

```json
{"set": {"model": "gemma4:latest", "local": true}}
{"do": "pause"}
{"do": "camera_on"}
{"do": "quit"}
{"models": {"provider": "openai", "base_url": "http://localhost:11434/v1"}}
{"key": "sk-ant-..."}
{"remote": {"do": "off"}}
{}
```

Every answer has the `state`, and an `error` if it was refused. The state says where the
key for Claude comes from, but never the key. `remote` turning on or pairing waits for a
click on the screen. Tasks and approvals can't
be given this way. TooLazy's AI can't click or type in this app, so it can't loosen its
own limits. The other side is `src/internal/control` and `src/cmd/toolazy/live.go`.
