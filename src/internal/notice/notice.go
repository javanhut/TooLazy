// Package notice has messages for the person, and errors a model can recover from.
package notice

import (
	"fmt"
	"os"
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
	fmt.Fprintf(os.Stderr, format+"\n", args...)
}
