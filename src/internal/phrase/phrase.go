// Package phrase shortens, tidies and takes apart text.
package phrase

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// OrElse is text, or fallback if there is none.
func OrElse(text, fallback string) string {
	if text == "" {
		return fallback
	}
	return text
}

// TypeOrder starts an order to type exactly what follows, up to a closing quote.
// Without quotes, "type a letter to Sam" is for the model.
const TypeOrder = "type “"

// Clipped shortens to at most limit characters, marking that it did.
func Clipped(text string, limit int) string {
	if utf8.RuneCountInString(text) <= limit {
		return text
	}
	return string([]rune(text)[:limit]) + "…"
}

// OneLine collapses all whitespace runs into single spaces.
func OneLine(text string) string {
	return strings.Join(strings.Fields(text), " ")
}

// FirstLine is the first line of text, for a one-line progress message.
func FirstLine(text string) string {
	line, _, _ := strings.Cut(text, "\n")
	return line
}

// Words takes text apart into lowercase words, without punctuation.
func Words(text string) []string {
	return strings.FieldsFunc(strings.ToLower(text), func(symbol rune) bool {
		return !unicode.IsLetter(symbol) && !unicode.IsNumber(symbol) && !unicode.IsMark(symbol)
	})
}
