package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Failure is an error whose text is written for the model (or person) that has
// to recover from it.
type Failure struct{ Text string }

func (f *Failure) Error() string { return f.Text }

// fail builds a failure with a formatted message.
func fail(format string, args ...any) error {
	return &Failure{Text: fmt.Sprintf(format, args...)}
}

// ToolResult is what a tool hands back to the model.
type ToolResult struct {
	Text    string
	JPEG    []byte
	IsError bool
}

// logf writes to stderr; stdout belongs to the MCP protocol.
func logf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", args...)
}

// encode renders JSON the way Swift's JSONSerialization did: compact, without
// escaping slashes or HTML characters.
func encode(v any) ([]byte, error) {
	var buf bytes.Buffer
	encoder := json.NewEncoder(&buf)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n")), nil
}

// decode parses JSON while keeping numbers exactly as they were written, and
// without coercing unknown fields, so a model's reply can be sent back verbatim.
func decode(data []byte) (any, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, err
	}
	if _, err := decoder.Token(); err != io.EOF {
		return nil, errors.New("unexpected data after the JSON value")
	}
	return value, nil
}

// number reads a decoded JSON number, accepting one sent as a string because models often do
// that. Anything unparseable, NaN and the infinities are rejected.
func number(value any) (float64, bool) {
	var parsed float64
	var err error
	switch typed := value.(type) {
	case json.Number:
		parsed, err = typed.Float64()
	case string:
		parsed, err = strconv.ParseFloat(typed, 64)
	default:
		return 0, false
	}
	if err != nil || math.IsNaN(parsed) || math.IsInf(parsed, 0) {
		return 0, false
	}
	return parsed, true
}

// integer reads a whole number, so 12 and "12" both mean element 12 but 1.5 doesn't.
func integer(value any) (int, bool) {
	parsed, ok := number(value)
	if !ok || parsed != math.Trunc(parsed) || math.Abs(parsed) > 1<<53 {
		return 0, false
	}
	return int(parsed), true
}

// clipped shortens to at most limit characters, marking that it did.
func clipped(text string, limit int) string {
	if utf8.RuneCountInString(text) <= limit {
		return text
	}
	return string([]rune(text)[:limit]) + "…"
}

// oneLine collapses all whitespace runs into single spaces.
func oneLine(text string) string {
	return strings.Join(strings.Fields(text), " ")
}

// beforeNewline is the first line of text, for a one-line progress message.
func beforeNewline(text string) string {
	line, _, _ := strings.Cut(text, "\n")
	return line
}
