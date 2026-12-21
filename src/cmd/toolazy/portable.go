//go:build linux

package main

import (
	"fmt"
	"os"
	"toolazy/src/internal/ink"
	"toolazy/src/internal/version"
)

func main() {
	switch {
	case len(os.Args) > 1 && os.Args[1] == "gestures":
		gestureCommand(ink.Rect{}, 1)
	case len(os.Args) == 2 && os.Args[1] == "version":
		fmt.Println(version.Current)
	case len(os.Args) == 2 && (os.Args[1] == "ink" || os.Args[1] == "mcp"):
		runInk(ink.Rect{}, 1, os.Args[1] == "mcp")
	default:
		fmt.Println("toolazy gestures [--preview]   Offline hand control\ntoolazy ink   Draw using newline-delimited JSON on stdin\ntoolazy mcp   Serve the ink drawing tool over stdio\ntoolazy version")
	}
}
