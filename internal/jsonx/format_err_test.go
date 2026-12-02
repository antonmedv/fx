package jsonx

import (
	"strings"
	"testing"

	"github.com/clipperhouse/uax29/v2/graphemes"
	"github.com/mattn/go-runewidth"
	"github.com/stretchr/testify/require"
)

// snippetOf returns the snippet and caret lines of a parse error.
func snippetOf(t *testing.T, in string) (snippet, caret string) {
	t.Helper()
	_, err := Parse([]byte(in))
	require.Error(t, err)
	lines := strings.Split(err.Error(), "\n")
	require.GreaterOrEqual(t, len(lines), 4, "%q", err.Error())
	return strings.TrimPrefix(lines[2], "  "), strings.TrimPrefix(lines[3], "  ")
}

func TestErrorSnippet_ASCII(t *testing.T) {
	snippet, caret := snippetOf(t, `{"a": 1 x}`)
	require.Equal(t, `{"a": 1 x}`, snippet)
	require.Equal(t, "........^", caret)

	long := `{"key":"` + strings.Repeat("abcdefghij", 10) + `" x, "more": "` + strings.Repeat("zyx", 30) + `"}`
	snippet, caret = snippetOf(t, long)
	require.Equal(t, `efghijabcdefghijabcdefghij" x, "more": "zyxzyxzyxzyxzyxzyx`, snippet)
	require.Equal(t, strings.Repeat(".", 28)+"^", caret)
}

func TestErrorSnippet_MultiLine(t *testing.T) {
	snippet, caret := snippetOf(t, "{\n  \"a\": 1,\n  \"b\": x\n}")
	require.Equal(t, `  "b": x`, snippet)
	require.Equal(t, ".......^", caret)
}

// TestErrorSnippet_KeepsGlyphsWhole checks that the snippet is cut between
// grapheme clusters and that the caret is measured in the columns a
// terminal draws, not one per rune.
func TestErrorSnippet_KeepsGlyphsWhole(t *testing.T) {
	for _, glyph := range []string{
		"\U0001F468\u200d\U0001F469\u200d\U0001F467\u200d\U0001F466", // family
		"\U0001F1EF\U0001F1F5", // flag
		"\u0915\u094d\u0937",   // Devanagari conjunct
		"日",
	} {
		snippet, caret := snippetOf(t, `{"a": "`+strings.Repeat(glyph, 40)+`" x "`+strings.Repeat(glyph, 40)+`"}`)

		at := strings.Index(snippet, `" x`) + len(`" x`)
		require.Equalf(t, runewidth.StringWidth(snippet[:at]), len(caret),
			"%q: the caret must be under x\n%s\n%s", glyph, snippet, caret)

		g := graphemes.FromString(snippet)
		for g.Next() {
			c := g.Value()
			require.Truef(t, c == glyph || len(c) == 1,
				"%q: the snippet has a broken glyph %q\n%s", glyph, c, snippet)
		}
	}
}

func TestErrorSnippet_UnexpectedGlyph(t *testing.T) {
	family := "\U0001F468\u200d\U0001F469\u200d\U0001F467\u200d\U0001F466"
	snippet, caret := snippetOf(t, `{"a": 1 `+family+` "b": 2}`)
	require.Equal(t, `{"a": 1 `+family+` "b": 2}`, snippet)
	// The caret goes under the last column of the glyph, as for "x" above.
	require.Equal(t, runewidth.StringWidth(`{"a": 1 `+family), len(caret))
}

func TestErrorSnippet_LongLine(t *testing.T) {
	// The error is far from the start and end of a single line.
	in := `["` + strings.Repeat("é", 100_000) + `" x "` + strings.Repeat("é", 100_000) + `"]`
	snippet, caret := snippetOf(t, in)
	require.Equal(t, strings.Repeat("é", 26)+`" x "`+strings.Repeat("é", 27), snippet)
	require.Equal(t, strings.Repeat(".", 28)+"^", caret)
}
