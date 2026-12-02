package main

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/require"

	"github.com/antonmedv/fx/internal/termwidth"
)

// hasChunks reports whether a string of the list is wrapped.
func hasChunks(m *model) bool {
	for it := m.top; it != nil; it = it.Next {
		if it.IsWrap() {
			return true
		}
	}
	return false
}

func TestWrap_OffStaysOff(t *testing.T) {
	m := loadModel(t, `{"s": "`+strings.Repeat("word ", 40)+`", "n": 1}`, 40, 10)
	keys(m, "z")
	require.True(t, m.wrap)
	require.True(t, hasChunks(m))

	keys(m, "z")
	require.False(t, m.wrap)
	require.False(t, hasChunks(m))

	m.Update(tea.WindowSizeMsg{Width: 30, Height: 10})
	require.False(t, hasChunks(m), "resize must not wrap with wrap off")
	keys(m, "s", "l")
	require.True(t, m.showLineNumbers)
	require.False(t, hasChunks(m), "line numbers must not wrap with wrap off")

	keys(m, "z")
	require.True(t, m.wrap, "one z turns wrap back on")
	require.True(t, hasChunks(m))
}

func TestWrap_ResizeRewraps(t *testing.T) {
	m := loadModel(t, `{"s": "`+strings.Repeat("word ", 40)+`"}`, 40, 10)
	keys(m, "z")
	chunks := func() int {
		n := 0
		for it := m.top; it != nil; it = it.Next {
			if it.IsWrap() {
				n++
			}
		}
		return n
	}
	at40 := chunks()
	m.Update(tea.WindowSizeMsg{Width: 25, Height: 10})
	require.Greater(t, chunks(), at40, "narrower re-wraps into more lines")
	requireListSound(t, m)
}

// TestWrap_ModeReportRewraps checks that wrapping follows the renderer: by
// rune until the terminal reports mode 2027, then by grapheme cluster.
func TestWrap_ModeReportRewraps(t *testing.T) {
	t.Cleanup(func() { termwidth.SetMethod(ansi.WcWidth) })
	termwidth.SetMethod(ansi.WcWidth)

	family := "\U0001F468\u200d\U0001F469\u200d\U0001F467\u200d\U0001F466"
	m := loadModel(t, `["`+strings.Repeat(family, 12)+`"]`, 40, 20)
	keys(m, "z")
	chunks := func() int {
		n := 0
		for it := m.top; it != nil; it = it.Next {
			if it.IsWrap() {
				n++
			}
		}
		return n
	}
	byRune := chunks()

	m.Update(tea.ModeReportMsg{Mode: ansi.ModeUnicodeCore, Value: ansi.ModeReset})
	require.Equal(t, ansi.GraphemeWidth, termwidth.Method())
	require.Less(t, chunks(), byRune, "a family is 2 cells, not 8, once mode 2027 is reported")
	requireListSound(t, m)

	for _, line := range strings.Split(ansi.Strip(view(m)), "\n") {
		require.LessOrEqual(t, ansi.StringWidth(line), 40)
	}
}

// TestWrap_ModeReportNotSupported checks that a terminal without mode 2027
// keeps wrapping by rune.
func TestWrap_ModeReportNotSupported(t *testing.T) {
	t.Cleanup(func() { termwidth.SetMethod(ansi.WcWidth) })
	termwidth.SetMethod(ansi.WcWidth)
	m := loadModel(t, `["x"]`, 40, 20)
	m.Update(tea.ModeReportMsg{Mode: ansi.ModeUnicodeCore, Value: ansi.ModeNotRecognized})
	require.Equal(t, ansi.WcWidth, termwidth.Method())
}

// TestWrap_CommaAfterLastChunk checks that a wrapped string's comma is drawn
// after its last line only.
func TestWrap_CommaAfterLastChunk(t *testing.T) {
	// 20 CJK characters do not fill a 21-column first line, which used to
	// leave room for a stray comma to show.
	m := loadModel(t, `["`+strings.Repeat("日", 20)+`", 1]`, 21, 20)
	keys(m, "z")
	var lines []string
	for _, line := range strings.Split(ansi.Strip(view(m)), "\n") {
		if strings.Contains(line, "日") {
			lines = append(lines, strings.TrimRight(line, " "))
		}
	}
	require.Greater(t, len(lines), 1)
	for _, line := range lines[:len(lines)-1] {
		require.False(t, strings.HasSuffix(line, ","), "stray comma: %q", line)
	}
	require.True(t, strings.HasSuffix(lines[len(lines)-1], `",`), "%q", lines[len(lines)-1])
}
