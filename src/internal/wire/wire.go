// Package wire reads and writes JSON the way models and their servers need it.
package wire

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"math"
	"strconv"
)

// Encode renders JSON the way Swift's JSONSerialization did: compact, without
// escaping slashes or HTML characters.
func Encode(v any) ([]byte, error) {
	var buf bytes.Buffer
	encoder := json.NewEncoder(&buf)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n")), nil
}

// Decode parses JSON while keeping numbers exactly as they were written, and
// without coercing unknown fields, so a model's reply can be sent back verbatim.
func Decode(data []byte) (any, error) {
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

// Number reads a decoded JSON number, accepting one sent as a string because models often do
// that. Anything unparseable, NaN and the infinities are rejected.
func Number(value any) (float64, bool) {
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

// Integer reads a whole number, so 12 and "12" both mean element 12 but 1.5 doesn't.
func Integer(value any) (int, bool) {
	parsed, ok := Number(value)
	if !ok || parsed != math.Trunc(parsed) || math.Abs(parsed) > 1<<53 {
		return 0, false
	}
	return int(parsed), true
}
