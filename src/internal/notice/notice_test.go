package notice

import "testing"

func TestWrapped(t *testing.T) {
	for name, test := range map[string]struct {
		text  string
		width int
		want  string
	}{
		"fits":              {"one two", 7, "one two"},
		"between words":     {"it gives these, and more", 15, "it gives these,\nand more"},
		"exactly full":      {"one two three", 7, "one two\nthree"},
		"several times":     {"aa bb cc dd ee", 5, "aa bb\ncc dd\nee"},
		"keeps line breaks": {"one\n\ntwo three", 5, "one\n\ntwo\nthree"},
		"keeps indentation": {"  one two three", 9, "  one two\n  three"},
		"a long word":       {"see https://example.com/a/b now", 8, "see\nhttps://example.com/a/b\nnow"},
		"only a long word":  {"https://example.com", 5, "https://example.com"},
		"an indented one":   {"  https://example.com", 5, "  https://example.com"},
		"not only ASCII":    {"één twée drié", 8, "één twée\ndrié"},
		"trailing spaces":   {"one two   ", 7, "one two   "},
		"no terminal":       {"one two three", 0, "one two three"},
	} {
		if got := wrapped(test.text, test.width); got != test.want {
			t.Errorf("%s: %q", name, got)
		}
	}
}
