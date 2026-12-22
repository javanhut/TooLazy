//go:build darwin

package main

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"rsc.io/qr"

	"toolazy/src/internal/control"
	"toolazy/src/internal/notice"
	"toolazy/src/internal/phrase"
)

const remoteUsage = `toolazy remote: use TooLazy from your phone.

  toolazy remote                 Show whether it's on, and the paired phones
  toolazy remote on              Turn it on. It asks on the screen first
  toolazy remote pair            Show a code for the TooLazy app on your phone to scan
  toolazy remote remove NAME     Remove a phone. Its connection ends at once
  toolazy remote off             Turn it off, and stop what phones asked for

Options
  --listen ADDRESS   With on: a private address, such as your own VPN's, instead of
                     the one from Tailscale
  --link             With pair: also print what the code says, to paste in the app`

// remoteCommand passes an order on to the TooLazy that's running, and returns the exit
// code.
func remoteCommand(arguments []string) int {
	if err := remoteOrder(arguments, os.Stdout); err != nil {
		notice.Logf("%s", sentence(err.Error()))
		return 1
	}
	return 0
}

func remoteOrder(arguments []string, out *os.File) error {
	change, text := control.RemoteChange{}, false
	var words []string
	for index := 0; index < len(arguments); index++ {
		switch argument := arguments[index]; argument {
		case "--listen":
			if index++; index == len(arguments) {
				return errors.New("--listen needs an address")
			}
			change.Listen = arguments[index]
		case "--link":
			text = true
		case "--help", "-h", "help":
			fmt.Fprintln(out, remoteUsage)
			return nil
		default:
			words = append(words, argument)
		}
	}
	if len(words) > 0 {
		change.Do, change.Phone = words[0], strings.Join(words[1:], " ")
	}
	switch {
	case change.Do == "remove" && change.Phone == "", change.Do != "remove" && change.Phone != "",
		change.Listen != "" && change.Do != "on", text && change.Do != "pair":
		return errors.New(remoteUsage)
	}
	switch change.Do {
	case "", "on", "off", "pair", "remove":
	default:
		return errors.New(remoteUsage)
	}
	socket, state, err := remoteOwner()
	if err != nil {
		return err
	}
	if change.Do == "" {
		fmt.Fprintln(out, describeRemote(*state))
		return nil
	}
	if change.Do == "on" && !state.On {
		fmt.Fprintln(out, "Click Allow on the screen to turn it on.")
	}
	if change.Do == "pair" {
		fmt.Fprintln(out, "Click Allow on the screen to show a code.")
	}
	got, err := control.Ask(socket, control.Request{Remote: &change}, 2*time.Minute)
	if err != nil {
		return err
	}
	if got.Link != "" {
		code, err := qr.Encode(got.Link, qr.L)
		if err != nil {
			return err
		}
		fmt.Fprint(out, drawCode(code.Size, code.Black))
		if text {
			fmt.Fprintln(out, got.Link)
		}
		fmt.Fprintln(out, "Scan this in the TooLazy app on your phone within two minutes. It works once.\n"+
			"Then compare the numbers, and click Allow on this Mac's screen.")
		return nil
	}
	if got.State.Remote != nil {
		fmt.Fprintln(out, describeRemote(*got.State.Remote))
	}
	return nil
}

// remoteOwner finds the running TooLazy that has remote access.
func remoteOwner() (socket string, state *control.Remote, err error) {
	folder, err := supportFolder()
	if err != nil {
		return "", nil, err
	}
	for _, socket := range control.Sockets(folder) {
		if got, err := control.Ask(socket, control.Request{}, 2*time.Second); err == nil && got.State.Remote != nil {
			return socket, got.State.Remote, nil
		}
	}
	return "", nil, errors.New("no TooLazy with remote access is running. Open the TooLazy app and choose a model, or install it again if it's an older one")
}

func describeRemote(state control.Remote) string {
	lines := []string{"Remote access is off."}
	if state.On {
		lines[0] = "Remote access is on, at " + state.Address + "."
		if state.Address == "" {
			lines[0] = "Remote access is on, but not reachable yet: " + phrase.OrElse(state.Problem, "still starting") + "."
		}
	} else if state.Problem != "" {
		lines[0] = "Remote access is off: " + state.Problem + "."
	}
	if len(state.Phones) == 0 {
		lines = append(lines, "No phones are paired.")
	}
	for _, one := range state.Phones {
		seen := "last seen " + one.Seen.Local().Format("2 Jan 15:04")
		if one.Connected {
			seen = "connected"
		}
		lines = append(lines, fmt.Sprintf("  %s (%s)", one.Name, seen))
	}
	return strings.Join(lines, "\n")
}

// drawCode draws a QR code with two rows to a line. It sets its own colors, because
// phones want it dark on light, whatever the terminal looks like.
func drawCode(size int, black func(x, y int) bool) string {
	const quiet = 4 // the empty border it needs
	var drawn strings.Builder
	for y := -quiet; y < size+quiet; y += 2 {
		drawn.WriteString("\x1b[38;5;16;48;5;231m")
		for x := -quiet; x < size+quiet; x++ {
			top, bottom := black(x, y), black(x, y+1)
			switch {
			case top && bottom:
				drawn.WriteString("█")
			case top:
				drawn.WriteString("▀")
			case bottom:
				drawn.WriteString("▄")
			default:
				drawn.WriteString(" ")
			}
		}
		drawn.WriteString("\x1b[0m\n")
	}
	return drawn.String()
}

// sentence starts with a capital, and ends with a full stop unless it has lines.
func sentence(text string) string {
	if text == "" || strings.Contains(text, "\n") {
		return text
	}
	return strings.TrimSuffix(strings.ToUpper(text[:1])+text[1:], ".") + "."
}
