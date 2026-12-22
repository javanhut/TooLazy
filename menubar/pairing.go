package main

import (
	"errors"
	"slices"
	"sync"

	"rsc.io/qr"
)

// window shows a code to scan.
type window interface {
	show(title, detail string, rgba []byte, side int)
	open() bool
	close()
}

// pairing is the code that's shown, if there is one.
type pairing struct {
	window window
	socket string // of the TooLazy it's for, or "" without one
}

// show puts up what the phone needs to know. That's a secret, so it stays in memory.
func (p *pairing) show(socket, link string) error {
	rgba, side, err := draw(link)
	if err != nil {
		p.end(socket)
		return err
	}
	p.socket = socket
	p.window.show("Pair a Phone", "Scan this in the TooLazy app on your phone within two minutes. It works once. "+
		"Then click Allow in TooLazy's question, but only if it shows the same number as your phone.", rgba, side)
	return nil
}

// check takes the code away once no phone can use it. If the person closed it, no phone
// can use it from then on either.
func (p *pairing) check(all []state) {
	if p.socket == "" {
		return
	}
	usable := slices.ContainsFunc(all, func(one state) bool { return one.socket == p.socket && one.Remote != nil && one.Remote.Pairing })
	switch {
	case !p.window.open():
		p.end(p.socket)
	case usable:
		return
	default:
		p.window.close()
	}
	p.socket = ""
}

func (p *pairing) end(socket string) {
	ask(socket, request{Remote: &remoteChange{Do: "unpair"}}, quick) // or else it ends by itself soon
}

// draw makes a picture of a code, with the empty border it needs.
func draw(link string) (rgba []byte, side int, err error) {
	if link == "" {
		return nil, 0, errors.New("TooLazy didn't give a code.")
	}
	code, err := qr.Encode(link, qr.L)
	if err != nil {
		return nil, 0, err
	}
	const quiet, scale = 4, 10
	side = (code.Size + 2*quiet) * scale
	rgba = make([]byte, 0, side*side*4)
	for y := range side {
		for x := range side {
			shade := byte(255)
			if code.Black(x/scale-quiet, y/scale-quiet) {
				shade = 0
			}
			rgba = append(rgba, shade, shade, shade, 255)
		}
	}
	return rgba, side, nil
}

// stopAll ends the task of every TooLazy, and access from phones. One that doesn't
// answer doesn't keep the others going.
func stopAll(all []state) error {
	var asking sync.WaitGroup
	problems := make([]error, 2*len(all))
	for index, one := range all {
		orders := []request{{Do: "stop"}}
		if one.Remote != nil {
			orders = append(orders, request{Remote: &remoteChange{Do: "off"}})
		}
		for which, order := range orders {
			asking.Add(1)
			go func() {
				defer asking.Done()
				_, problems[2*index+which] = ask(one.socket, order, slow)
			}()
		}
	}
	asking.Wait()
	return errors.Join(problems...)
}
