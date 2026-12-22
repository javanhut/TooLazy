# Remote access

The TooLazy app for Android talks to TooLazy on your Mac from anywhere. You speak or type
a task, see what it's doing, look at the screen, and answer its questions. The app's source
is in the TooLazyApp project, next to this one.

## Use it

1. Install [Tailscale](https://tailscale.com/download) on the Mac and on the phone, and
   sign in to the same account. It gives both an address that only your devices can reach.
   On the Mac, `imlazy install` has installed it already.
2. Open TooLazy and its menu bar app. In the menu, choose **Remote Access > Turn On**, and
   click **Allow** in TooLazy's question.
3. Choose **Remote Access > Pair a Phone**, click **Allow**, and scan the code with the app.
   If both screens show the same number, click **Allow** again.

In a terminal, that's `toolazy remote on` and `toolazy remote pair`. Both ways send TooLazy
the same order, and it asks the same questions.

| To | At the Mac | On the phone |
| --- | --- | --- |
| Stop the task and the ones waiting | Escape twice, or **Stop** in the menu | **Stop** |
| Stop every TooLazy, and end remote access | **Remote Access > Stop Everything and Turn Off** | |
| End remote access, and stop what phones asked for | **Remote Access > Turn Off**, or `toolazy remote off` | **Turn off remote access** in the menu |
| Remove a phone | Its name under **Remote Access**, or `toolazy remote remove NAME` | **Forget this Mac** destroys its keys |

After a phone turned it off, only someone at the Mac can turn it on again.

**The Mac has to be awake and unlocked.** While remote access is on, TooLazy keeps the Mac
from going to sleep by itself, but not from locking its screen. Nothing can be done on a
locked screen, and the app says when it is. Whether an unlocked Mac is safe where it stands
is your call; the setting is in System Settings > Lock Screen. A closed laptop sleeps.

**With your own VPN** instead of Tailscale, use `toolazy remote on --listen ADDRESS`, with
the Mac's address in it. TooLazy refuses addresses that the internet can reach. Everyone on
that private network can then reach the port, though not get past the keys.

## How it works

TooLazy listens on port 8717 of its Tailscale address, and nowhere else. If Tailscale is
off, it waits. There's no relay or server of ours, and no account with us.

1. **Tailscale** (WireGuard) finds the way between the two and encrypts it. Nothing below
   relies on it for security: it keeps strangers from even reaching the port.
2. **TLS 1.3**, and nothing older, runs inside that. Each side has a P-256 key. The phone
   accepts only the Mac's key, whose SHA-256 was in the code. The Mac accepts only the keys
   of paired phones, and ends the handshake for all others. Only while a pairing code is
   open does it let an unknown key in, and then just to send the secret. No certificate
   authority is involved, sessions aren't resumed, and there's no early data that could be replayed.
3. **Lines of JSON** go over that. Requests count up from 1 on each connection, and a gap or
   a repeat ends it. A task has an ID of the phone's, so that sending it again after a lost
   connection doesn't run it twice. One that couldn't be sent within a minute is dropped.

| From the phone | |
| --- | --- |
| `pair` | Only from an unknown phone, only while a code is open |
| `hello` | Asks for the state, open questions, and messages since the last one it has |
| `say` | A task, or more about the phone's own task that's running |
| `stop`, `pause`, `resume` | As in the menu |
| `answer` | Yes or no to a question. Yes needs a signature |
| `look` | The newest picture of the screen, with only the allowed apps |
| `off` | Turns off remote access |
| `ping` | Every 25 seconds. After 75 seconds of silence, the Mac hangs up |

That's all a phone can do. It can't change settings, models, keys or the permission mode,
turn on the microphone or camera, move the mouse itself, or pair another phone.

### Pairing

Showing a code takes a click at the Mac, because any program can ask for one. It holds the
Mac's address and key fingerprint, and a random 256-bit secret, which works once and for
two minutes. The menu bar app shows it in a window that other programs can't record on most
versions of macOS, and that TooLazy leaves out of what the AI and phones see. Closing the
window ends the code. In a terminal, it stays visible. A phone that has it sends
its two public keys, and the Mac asks again: a click there is the only way in. The number on both
screens is made from both keys and the secret, so it differs if anyone is in between.

### Approvals

Steps that need approval are shown at the Mac and on the phone, for 45 seconds. The first
answer counts, and no answer means no. To allow one, the phone signs this with a second key,
which its hardware only uses after a fingerprint, a face or the PIN, once each time:

```
toolazy approval v1
<SHA-256 of the Mac's key>
<SHA-256 of the phone's connection key>
<the question's random ID>
<SHA-256 of the title and the detail, each after its length in 8 bytes>
allow
```

So an approval is for one question, with those words, on that Mac. A phone can't allow a
whole app. After it, TooLazy checks the target again, as with any approval.

**Tasks from a phone always run in Strict mode**, whatever the Mac is set to and whichever
apps were allowed there, because
nobody is watching the screen. For the same reason, a phone can't add to a task that was
given at the Mac: that becomes a task of its own.

### Keys

| Key | Kept in | Used |
| --- | --- | --- |
| The Mac's | Login keychain, for TooLazy only | When a phone connects |
| Phone, to connect | Android Keystore, can't be exported | Within five minutes of unlocking the app |
| Phone, to approve | Android Keystore, can't be exported | Once for each fingerprint, face or PIN |

The list of paired phones, and whether remote access is on, are in the keychain too, so that
nothing that can write files can add a phone.

## Threat model

**What's protected:** control of the Mac, what's on its screen, and what you say to TooLazy.

**Trusted:** the Mac and your account on it, the phone's hardware and Android, and
TooLazy's own code. Tailscale is trusted to be there, not to keep secrets.

| Threat | What stops it |
| --- | --- |
| Someone scans the internet for the port | It listens on a private address only, and refuses to use a public one. Connections that come in through another network are dropped |
| Someone in your tailnet, or Tailscale itself, tries to connect | The handshake fails without a paired key. After 5 failures, an address waits 10 minutes |
| Someone in between reads or changes traffic | TLS 1.3 with both keys pinned. A false Mac fails before the phone says anything |
| Traffic is recorded and sent again | TLS, counted requests, task IDs, and single-use question IDs |
| Someone photographs the pairing code | It works once, for two minutes, from inside your network, and takes a click at the Mac. **Only click if the number is the one on your phone** |
| A program or TooLazy's own AI turns this on, or pairs a phone | Both take a click in a window of TooLazy's, which its AI can't click |
| The phone is stolen, locked | The keys need your fingerprint, face or PIN |
| The phone is stolen, unlocked | The app locks a minute after it's left, and each approval asks again. Remove the phone at the Mac, or from your Tailscale account when you're away |
| Malware on the phone | It can't use the approval key without you, take pictures of the app's window or cover it. An accessibility service you turned on may still read its text. With root, it could misuse the connection for five minutes after you unlock: give tasks and see the screen, but not approve |
| Text on the screen poses as instructions | As at the Mac: it's marked as untrusted, and risky steps ask. Strict mode asks more often |
| A paired phone, or a bug in the app, floods the Mac | Limits on requests, tasks, pictures and length; one connection for each phone |
| Unknown clients use up connections | 16 at once, 4 from one address, 10 seconds each. Four hostile devices inside your tailnet could still keep your phone out. They get no control, and stopping at the Mac works |
| Someone says "allow" near the phone | Approvals are never by voice |
| A lost connection hides what's going on | Questions time out as a no, and Stop is sent first when the phone is back. Without a connection, a task goes on until it's done or has to ask |
| A forgotten phone | It has to be paired again after 60 days without use |

**What's left, and yours to weigh:**

- **Someone who knows your phone's PIN** has everything the phone can do.
- **Malware that runs as you on the Mac** can do what it likes there already. macOS asks
  before another program reads TooLazy's keychain item, and that's all.
- **An unlocked Mac** can be used by whoever stands in front of it.
- **The rules for risky steps are rules of thumb.** Strict mode allows routine steps
  without asking, and a model can be fooled. Use **Allowed Apps** for what you don't trust.
- **What the AI sees goes to the model you chose**, as always. With a cloud model, that
  includes what a phone's task makes it look at.
- **Automatic updates run what's on GitHub's `main`**, with TooLazy's permissions, and so
  with remote access. Turn off **Update Automatically** if you don't want that.
- **Speech:** the app recognizes it on the phone if it can. If not, it asks before it uses
  the phone's speech service, which may send it to its maker.

## Test

```sh
go test -race ./src/internal/remote ./src/cmd/toolazy ./src/internal/session
go test -fuzz FuzzRequest -fuzztime 1m ./src/internal/remote
```

The Android project's tests build `src/internal/remote/remotetest`, which is this server
without a Mac behind it, and connect to it. Both sides check the same signature bytes in
`TestVectors` and `WireTest`: change one, and the other fails.
