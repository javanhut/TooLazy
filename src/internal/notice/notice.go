// Package notice has messages for the person, and errors a model can recover from.
package notice

import (
	"fmt"
	"os"
	"strings"
)

// Failure is an error whose text is written for the model (or person) that has
// to recover from it.
type Failure struct{ Text string }

func (f *Failure) Error() string { return f.Text }

// Errorf builds a failure with a formatted message.
func Errorf(format string, args ...any) error {
	return &Failure{Text: fmt.Sprintf(format, args...)}
}

// Logf writes to stderr; stdout belongs to the MCP protocol.
func Logf(format string, args ...any) {
	fmt.Fprintln(os.Stderr, wrapped(fmt.Sprintf(format, args...), columns(2)))
}

// Printf writes to stdout, for commands whose output that is.
func Printf(format string, args ...any) {
	fmt.Fprintln(os.Stdout, wrapped(fmt.Sprintf(format, args...), columns(1)))
}

// wrapped breaks lines longer than width at spaces, because a terminal breaks them
// in the middle of words. It keeps their indentation, and words that don't fit, such
// as addresses, stay whole. A width of 0 changes nothing.
func wrapped(text string, width int) string {
	if width <= 0 {
		return text
	}
	var lines []string
	for _, line := range strings.Split(text, "\n") {
		indent := line[:len(line)-len(strings.TrimLeft(line, " "))]
		for {
			at := breakAt(line, width, len(indent))
			if at < 0 {
				break
			}
			lines = append(lines, strings.TrimRight(line[:at], " "))
			line = indent + strings.TrimLeft(line[at:], " ")
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n")
}

// breakAt is the byte position of the space to break a line at: the last one that
// fits, else the first after that. It's -1 if the line fits or has none.
func breakAt(line string, width, indent int) int {
	found, column := -1, 0
	for at, symbol := range strings.TrimRight(line, " ") {
		if symbol == ' ' && at > indent && (column <= width || found < 0) {
			found = at
		}
		column++
	}
	if column <= width {
		return -1
	}
	return found
}
