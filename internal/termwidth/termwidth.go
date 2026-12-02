// Package termwidth measures text the way Bubble Tea's renderer does, so the
// lines fx lays out fit the cells the renderer draws.
//
// The renderer counts cells with ansi.WcWidth, which adds up the width of
// every rune: a family emoji joined by zero-width joiners is 8 cells. Once
// the terminal reports grapheme cluster support (mode 2027), the renderer
// switches to ansi.GraphemeWidth, where the same emoji is 2 cells. A line
// measured one way and drawn the other is cut off or wraps short.
package termwidth

import (
	"sync/atomic"

	"github.com/charmbracelet/x/ansi"
	"github.com/clipperhouse/uax29/v2/graphemes"
)

var method atomic.Uint32 // an ansi.Method; the zero value is ansi.WcWidth

// Method returns the width method the renderer uses.
func Method() ansi.Method {
	return ansi.Method(method.Load())
}

// SetMethod sets the width method, to follow the renderer when the terminal
// reports mode 2027.
func SetMethod(m ansi.Method) {
	method.Store(uint32(m))
}

// String returns the number of cells the renderer gives s.
func String(s string) int {
	// A printable ASCII character is one cell either way; skip the ANSI
	// parser and the segmenter for the common case of wrapping by cluster.
	if len(s) == 1 && s[0] >= 0x20 && s[0] < 0x7f {
		return 1
	}
	return Method().StringWidth(s)
}

// Truncate returns the start of s that fits in w cells, with tail appended
// when s is cut. It cuts between grapheme clusters.
//
// ansi.Method.Truncate is not used: it checks whether s fits with grapheme
// widths even for ansi.WcWidth.
func Truncate(s string, w int, tail string) string {
	if String(s) <= w {
		return s
	}
	w -= String(tail)
	width, end := 0, 0
	g := graphemes.FromString(s)
	for g.Next() {
		cw := String(g.Value())
		if width+cw > w {
			break
		}
		width += cw
		end = g.End()
	}
	return s[:end] + tail
}

// TruncateLeft returns the end of s that fits in w cells, with prefix
// prepended when s is cut. It cuts between grapheme clusters.
func TruncateLeft(s string, w int, prefix string) string {
	if String(s) <= w {
		return s
	}
	w -= String(prefix)
	type cluster struct{ start, width int }
	var clusters []cluster
	g := graphemes.FromString(s)
	for g.Next() {
		clusters = append(clusters, cluster{g.Start(), String(g.Value())})
	}
	width, start := 0, len(s)
	for i := len(clusters) - 1; i >= 0; i-- {
		if width+clusters[i].width > w {
			break
		}
		width += clusters[i].width
		start = clusters[i].start
	}
	return prefix + s[start:]
}
