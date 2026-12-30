package jsonx_test

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/clipperhouse/uax29/v2/graphemes"
	"github.com/stretchr/testify/require"

	"github.com/antonmedv/fx/internal/ident"
	"github.com/antonmedv/fx/internal/jsonx"
	"github.com/antonmedv/fx/internal/termwidth"
)

const (
	family   = "\U0001F468\u200d\U0001F469\u200d\U0001F467\u200d\U0001F466" // 7 runes, 4 people joined by ZWJ, one glyph
	flag     = "\U0001F1EF\U0001F1F5"                                       // regional indicator pair
	skinTone = "\U0001F44D\U0001F3FD"                                       // emoji plus modifier
)

// methods are the two ways Bubble Tea's renderer measures text: by rune
// until the terminal reports mode 2027, then by grapheme cluster.
var methods = []ansi.Method{ansi.WcWidth, ansi.GraphemeWidth}

// eachMethod runs f with termwidth set to each renderer method.
func eachMethod(t *testing.T, f func(t *testing.T, m ansi.Method)) {
	t.Cleanup(func() { termwidth.SetMethod(ansi.WcWidth) })
	for _, m := range methods {
		termwidth.SetMethod(m)
		name := "WcWidth"
		if m == ansi.GraphemeWidth {
			name = "GraphemeWidth"
		}
		t.Run(name, func(t *testing.T) { f(t, m) })
	}
}

// chunks returns the lines Wrap produced for a string node: its own first
// chunk followed by every chunk child. A node that fitted is one line.
func chunks(node *jsonx.Node) []string {
	if node.Chunk == "" {
		return []string{node.Value}
	}
	lines := []string{node.Chunk}
	for it := node.Next; it != nil && it.Parent == node; it = it.Next {
		lines = append(lines, it.Chunk)
	}
	return lines
}

// wrapLines wraps a top-level string and returns its lines.
func wrapLines(t *testing.T, value string, termWidth int) (*jsonx.Node, []string) {
	t.Helper()
	node, err := jsonx.Parse([]byte(`"` + value + `"`))
	require.NoError(t, err)
	jsonx.Wrap(node, termWidth)
	return node, chunks(node)
}

// firstString wraps input and returns its first string node.
func firstString(t *testing.T, input string, termWidth int) *jsonx.Node {
	t.Helper()
	root, err := jsonx.Parse([]byte(input))
	require.NoError(t, err)
	jsonx.Wrap(root, termWidth)
	n := root
	for n.Kind != jsonx.String {
		n = n.Next
	}
	return n
}

// requireFits checks the lines of a wrapped string node against the
// renderer's measure m, independently of the code under test: they rejoin
// into the value, break between grapheme clusters, fit the terminal after
// the indent (and key, and comma), and are full: the next line's first
// cluster would not have fit.
func requireFits(t *testing.T, m ansi.Method, node *jsonx.Node, termWidth int) {
	t.Helper()
	lines := chunks(node)
	require.Equal(t, node.Value, strings.Join(lines, ""), "the lines must rejoin into the value")

	at := map[int]bool{}
	g := graphemes.FromString(node.Value)
	for g.Next() {
		at[g.End()] = true
	}
	indent := int(node.Depth) * m.StringWidth(string(ident.IdentBytes))
	off := 0
	for i, line := range lines {
		require.NotEmptyf(t, line, "line %d is empty", i)
		cols := indent + m.StringWidth(line)
		if i == 0 && node.Key != "" {
			cols += m.StringWidth(node.Key) + 2
		}
		if i == len(lines)-1 && node.Comma {
			cols++
		}
		require.LessOrEqualf(t, cols, termWidth, "line %d %q is wider than the terminal", i, line)
		if i < len(lines)-1 {
			off += len(line)
			require.Truef(t, at[off], "the break after line %d (byte %d) falls inside a glyph", i, off)
			next := graphemes.FromString(lines[i+1])
			next.Next()
			need := cols + m.StringWidth(next.Value())
			if node.Comma && i+1 == len(lines)-1 && next.Value() == lines[i+1] {
				need++ // the last glyph moved down to make room for the comma
			}
			require.Greaterf(t, need, termWidth,
				"line %d %q has room for the next glyph %q", i, line, next.Value())
		}
	}
}

// TestWrap_MeasuresLikeTheRenderer checks that wrapped lines fit what the
// renderer draws. Before the terminal reports mode 2027 the renderer gives
// a family emoji 8 cells; lines measured at 2 would be cut off. After, it
// gives 2 cells; lines measured at 8 would break far short of the edge.
func TestWrap_MeasuresLikeTheRenderer(t *testing.T) {
	eachMethod(t, func(t *testing.T, m ansi.Method) {
		for _, value := range []string{
			strings.Repeat(family, 12),
			strings.Repeat(family+"ab"+flag+"cd"+skinTone, 4),
			strings.Repeat("\u2764\ufe0f", 30),       // ❤️: 1 cell by rune, 2 as a cluster
			strings.Repeat("\u0915\u094d\u0937", 30), // क्ष: 2 cells by rune, 1 as a cluster
			strings.Repeat("Жω", 30),
		} {
			for _, termWidth := range []int{9, 10, 17, 20, 24} {
				node, _ := wrapLines(t, value, termWidth)
				requireFits(t, m, node, termWidth)
			}
		}
	})
}

func TestWrap_FamiliesAt20Columns(t *testing.T) {
	eachMethod(t, func(t *testing.T, m ansi.Method) {
		_, lines := wrapLines(t, strings.Repeat(family, 12), 20)
		want := []string{`"` + family + family, family + family, family + family,
			family + family, family + family, family + family + `"`}
		if m == ansi.GraphemeWidth {
			want = []string{`"` + strings.Repeat(family, 9), strings.Repeat(family, 3) + `"`}
		}
		require.Equal(t, want, lines)
	})
}

// TestWrap_KeepsGlyphsWhole checks that a break never lands between the runes
// of one glyph, which would leave a dangling zero-width joiner at the end of a
// line and orphan the rest of the glyph at the start of the next.
func TestWrap_KeepsGlyphsWhole(t *testing.T) {
	eachMethod(t, func(t *testing.T, m ansi.Method) {
		for _, glyph := range []string{family, flag, skinTone} {
			value := strings.Repeat(glyph, 8)
			for _, termWidth := range []int{9, 13, 20} {
				node, _ := wrapLines(t, value, termWidth)
				requireFits(t, m, node, termWidth)
			}
		}
	})
}

// TestWrap_KeepsIndicConjunctsWhole checks conjuncts such as क्ष (ka, virama,
// ssa), which are one cluster since Unicode 15.1. It checks the lines against
// the known conjunct rather than a segmenter, so it does not share a blind
// spot with the code it tests.
func TestWrap_KeepsIndicConjunctsWhole(t *testing.T) {
	eachMethod(t, func(t *testing.T, m ansi.Method) {
		for _, conjunct := range []string{
			"\u0915\u094d\u0937", // Devanagari क्ष
			"\u0995\u09cd\u09b7", // Bengali ক্ষ
		} {
			value := strings.Repeat(conjunct, 30)
			for _, termWidth := range []int{7, 10, 20} {
				node, lines := wrapLines(t, value, termWidth)
				require.Greater(t, len(lines), 1)
				require.Equal(t, node.Value, strings.Join(lines, ""))
				for i, line := range lines {
					rest := strings.ReplaceAll(strings.Trim(line, `"`), conjunct, "")
					require.Emptyf(t, rest, "termWidth %d: line %d %q splits a conjunct", termWidth, i, line)
				}
			}
		}
	})
}

// TestWrap_ContinuationLinesUseIndentWidth checks that continuation lines are
// measured with the configured indent, which the view draws before every
// line of a wrapped string, not with a fixed two columns.
func TestWrap_ContinuationLinesUseIndentWidth(t *testing.T) {
	saved := ident.IdentBytes
	t.Cleanup(func() { ident.IdentBytes = saved })

	for _, indent := range []int{1, 2, 4, 8} {
		ident.IdentBytes = []byte(strings.Repeat(" ", indent))
		const termWidth = 60
		str := firstString(t, `[[["`+strings.Repeat("a", 200)+`"]]]`, termWidth)
		require.EqualValues(t, 3, str.Depth)
		lines := chunks(str)
		require.Greater(t, len(lines), 2)
		for i, line := range lines[:len(lines)-1] {
			require.Equalf(t, termWidth-3*indent, len(line),
				"indent %d: line %d must fill the terminal after the indent", indent, i)
		}
	}
}

// TestWrap_DeepIndentKeepsMinimumWidth checks that when the indent leaves
// no room, lines keep a minimum width instead of holding one glyph each,
// which would make a node per glyph.
func TestWrap_DeepIndentKeepsMinimumWidth(t *testing.T) {
	saved := ident.IdentBytes
	t.Cleanup(func() { ident.IdentBytes = saved })
	ident.IdentBytes = []byte("        ")

	input := strings.Repeat("[", 10) + `"` + strings.Repeat("a", 5000) + `"` + strings.Repeat("]", 10)
	str := firstString(t, input, 80)
	require.EqualValues(t, 10, str.Depth)
	require.NotEmpty(t, str.Chunk, "the string is wrapped")
	lines := chunks(str)
	require.Equal(t, str.Value, strings.Join(lines, ""))
	require.Less(t, len(lines), 300, "about 5000/20 lines, not one per glyph")
	for i, line := range lines {
		require.NotEmptyf(t, line, "line %d is empty", i)
	}
}

// TestWrap_NoEmptyFirstLine checks that a key leaving no room does not
// make an empty first line: the view takes Chunk == "" for a string that
// is not wrapped and prints the whole value before its chunks.
func TestWrap_NoEmptyFirstLine(t *testing.T) {
	eachMethod(t, func(t *testing.T, m ansi.Method) {
		str := firstString(t, `{"`+strings.Repeat("k", 30)+`": "value"}`, 20)
		lines := chunks(str)
		require.NotEmpty(t, str.Chunk)
		require.Equal(t, str.Value, strings.Join(lines, ""))
	})
}

// TestWrap_ReservesColumnForComma checks that the comma after a wrapped
// string fits on its last line.
func TestWrap_ReservesColumnForComma(t *testing.T) {
	eachMethod(t, func(t *testing.T, m ansi.Method) {
		// Indent 2 + 18 columns of string fill 20 columns, leaving none
		// for the comma.
		str := firstString(t, `["`+strings.Repeat("a", 16)+`", 1]`, 20)
		require.True(t, str.Comma)
		require.Equal(t, []string{`"` + strings.Repeat("a", 16), `"`}, chunks(str))
		requireFits(t, m, str, 20)
	})
}

func TestWrap_UnicodeIndent(t *testing.T) {
	saved := ident.IdentBytes
	t.Cleanup(func() { ident.IdentBytes = saved })
	eachMethod(t, func(t *testing.T, m ansi.Method) {
		for _, indent := range []string{"界", family} {
			ident.IdentBytes = []byte(indent)
			node := firstString(t, `["`+strings.Repeat("x", 120)+`"]`, 60)
			require.Equal(t, 60-m.StringWidth(indent), len(node.Chunk))
		}
	})
}
