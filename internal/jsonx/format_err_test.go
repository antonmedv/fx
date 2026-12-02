package jsonx

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/clipperhouse/uax29/v2/graphemes"
	"github.com/stretchr/testify/require"

	"github.com/antonmedv/fx/internal/termwidth"
)

const testFamily = "\U0001F468\u200d\U0001F469\u200d\U0001F467\u200d\U0001F466" // 7 runes, one glyph

// snippetOf returns the message, snippet and caret lines of a parse error,
// fitted to an 80-column terminal.
func snippetOf(t *testing.T, in string) (message, snippet, caret string) {
	t.Helper()
	saved := snippetWidth
	t.Cleanup(func() { snippetWidth = saved })
	snippetWidth = func() int { return 80 }

	_, err := Parse([]byte(in))
	require.Error(t, err)
	lines := strings.Split(err.Error(), "\n")
	require.GreaterOrEqual(t, len(lines), 4, "%q", err.Error())
	return lines[0], strings.TrimPrefix(lines[2], "  "), strings.TrimPrefix(lines[3], "  ")
}

// eachMethod runs f with termwidth set to each renderer method.
func eachMethod(t *testing.T, f func(t *testing.T, m ansi.Method)) {
	t.Cleanup(func() { termwidth.SetMethod(ansi.WcWidth) })
	for _, m := range []ansi.Method{ansi.WcWidth, ansi.GraphemeWidth} {
		termwidth.SetMethod(m)
		t.Run(map[ansi.Method]string{ansi.WcWidth: "WcWidth", ansi.GraphemeWidth: "GraphemeWidth"}[m],
			func(t *testing.T) { f(t, m) })
	}
}

func TestErrorSnippet_ASCII(t *testing.T) {
	_, snippet, caret := snippetOf(t, `{"a": 1 x}`)
	require.Equal(t, `{"a": 1 x}`, snippet)
	require.Equal(t, "........^", caret)

	long := `{"key":"` + strings.Repeat("abcdefghij", 10) + `" x, "more": "` + strings.Repeat("zyx", 30) + `"}`
	_, snippet, caret = snippetOf(t, long)
	require.Equal(t, `efghijabcdefghijabcdefghij" x, "more": "zyxzyxzyxzyxzyxzyx`, snippet)
	require.Equal(t, strings.Repeat(".", 28)+"^", caret)
}

func TestErrorSnippet_MultiLine(t *testing.T) {
	message, snippet, caret := snippetOf(t, "{\n  \"a\": 1,\n  \"b\": x\n}")
	require.Contains(t, message, "on line 3.")
	require.Equal(t, `  "b": x`, snippet)
	require.Equal(t, ".......^", caret)
}

// TestErrorSnippet_LineBreak checks that an error on a line break shows the
// line the break ends, with that line's number and the caret past its end.
func TestErrorSnippet_LineBreak(t *testing.T) {
	for _, eol := range []string{"\n", "\r\n"} {
		message, snippet, caret := snippetOf(t, `{"a": tru`+eol+`, "b": 2}`)
		require.Contains(t, message, "on line 1.", "%q", eol)
		require.Equal(t, `{"a": tru`, snippet, "%q", eol)
		require.Equal(t, ".........^", caret, "%q", eol)
	}
}

func TestErrorSnippet_CRLF(t *testing.T) {
	message, snippet, caret := snippetOf(t, "{\r\n  \"a\": 1 x\r\n}")
	require.Contains(t, message, "on line 2.")
	require.Equal(t, `  "a": 1 x`, snippet, "no carriage return in the snippet")
	require.Equal(t, ".........^", caret)
}

// TestErrorSnippet_Tabs checks that tabs are drawn as a fixed width, so the
// caret stays under the error.
func TestErrorSnippet_Tabs(t *testing.T) {
	_, snippet, caret := snippetOf(t, "{\"a\":\t\t1 x}")
	require.Equal(t, `{"a":        1 x}`, snippet)
	require.Equal(t, strings.Index(snippet, "x"), len(caret)-1)
}

// TestErrorSnippet_KeepsGlyphsWhole checks that the snippet is cut between
// grapheme clusters and that the caret is measured as the renderer
// measures, independently of the code under test.
func TestErrorSnippet_KeepsGlyphsWhole(t *testing.T) {
	eachMethod(t, func(t *testing.T, m ansi.Method) {
		for _, glyph := range []string{
			testFamily,
			"\U0001F1EF\U0001F1F5", // flag
			"\u0915\u094d\u0937",   // Devanagari conjunct
			"日",
			"é",
		} {
			_, snippet, caret := snippetOf(t, `{"a": "`+strings.Repeat(glyph, 40)+`" x "`+strings.Repeat(glyph, 40)+`"}`)

			at := strings.Index(snippet, `" x`) + len(`" x`)
			require.Equalf(t, m.StringWidth(snippet[:at]), len(caret),
				"%q: the caret must be under x\n%s\n%s", glyph, snippet, caret)
			require.LessOrEqual(t, m.StringWidth(snippet), 58)

			g := graphemes.FromString(snippet)
			for g.Next() {
				c := g.Value()
				require.Truef(t, c == glyph || len(c) == 1,
					"%q: the snippet has a broken glyph %q\n%s", glyph, c, snippet)
			}
		}
	})
}

func TestErrorSnippet_UnexpectedGlyph(t *testing.T) {
	eachMethod(t, func(t *testing.T, m ansi.Method) {
		_, snippet, caret := snippetOf(t, `{"a": 1 `+testFamily+` "b": 2}`)
		require.Equal(t, `{"a": 1 `+testFamily+` "b": 2}`, snippet)
		// The caret goes under the last column of the glyph, as for "x".
		require.Equal(t, m.StringWidth(`{"a": 1 `+testFamily), len(caret))
	})
}

func TestErrorSnippet_LongLine(t *testing.T) {
	// The error is far from the start and end of a single line.
	in := `["` + strings.Repeat("é", 100_000) + `" x "` + strings.Repeat("é", 100_000) + `"]`
	_, snippet, caret := snippetOf(t, in)
	require.Equal(t, strings.Repeat("é", 26)+`" x "`+strings.Repeat("é", 27), snippet)
	require.Equal(t, strings.Repeat(".", 28)+"^", caret)
}

// TestErrorLine_DropsCutRune checks that the snippet does not end with part
// of a rune when the input read so far ends inside one.
func TestErrorLine_DropsCutRune(t *testing.T) {
	data := []byte(`[1 x "日本`)
	p := &JsonParser{data: data[:len(data)-2], end: 3} // cut inside 本
	before, after, atBreak := p.errorLine()
	require.False(t, atBreak)
	require.Equal(t, "[1 x", before)
	require.Equal(t, ` "日`, after)
}

// TestErrorMessage_NamesWholeCharacter checks that a message names the
// character at the error, not the first byte of its UTF-8 encoding.
func TestErrorMessage_NamesWholeCharacter(t *testing.T) {
	for in, want := range map[string]string{
		`{"a": 1 x}`:             "Unexpected character 'x' in object",
		`{"a": 1 日}`:             "Unexpected character '日' in object",
		`[1 ` + testFamily + `]`: "Invalid character '\U0001F468' in array",
		"{\"a\": tru\n}":         "Unexpected character '\\n' in keyword",
	} {
		message, _, _ := snippetOf(t, in)
		require.Contains(t, message, want, "%q", in)
	}
}
