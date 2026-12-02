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
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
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
	if len(s) == 1 && s[0] >= 0x20 && s[0] < 0x7f {
		return 1
	}
	return Method().StringWidth(s)
}

// Cluster returns the first grapheme cluster of s and the number of cells
// the renderer gives it. s must not be empty.
func Cluster(s string) (string, int) {
	// A printable ASCII character followed by an ASCII byte is a cluster
	// of its own, one cell either way: no ASCII character joins it.
	if c := s[0]; c >= 0x20 && c < 0x7f && (len(s) == 1 || s[1] < 0x80) {
		return s[:1], 1
	}
	// Likewise a wide CJK character followed by ASCII or by another one.
	if r, size := utf8.DecodeRuneInString(s); wideAlone(r) {
		if len(s) == size || s[size] < 0x80 {
			return s[:size], 2
		}
		if next, _ := utf8.DecodeRuneInString(s[size:]); wideAlone(next) {
			return s[:size], 2
		}
	}
	return ansi.FirstGraphemeCluster(s, Method())
}

// wideAlone reports whether r is two cells by either method and joins no
// character of this set or ASCII into a grapheme cluster: common CJK
// ideographs, kana, Hangul syllables and fullwidth forms. The ranges leave
// out the combining kana marks U+3099 and U+309A. TestWideAlone checks every
// rune here against ansi.
func wideAlone(r rune) bool {
	switch {
	case r < 0x3000:
		return false
	case r <= 0x3029: // CJK symbols and punctuation, before the combining marks
		return true
	case r >= 0x3041 && r <= 0x3096: // hiragana
		return true
	case r >= 0x30a0 && r <= 0x30ff: // katakana
		return true
	case r >= 0x3400 && r <= 0x4dbf: // CJK extension A
		return true
	case r >= 0x4e00 && r <= 0x9fff: // CJK unified ideographs
		return true
	case r >= 0xac00 && r <= 0xd7a3: // Hangul syllables
		return true
	case r >= 0xff01 && r <= 0xff60: // fullwidth forms
		return true
	}
	return false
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
	for end < len(s) {
		c, cw := Cluster(s[end:])
		if width+cw > w {
			break
		}
		width += cw
		end += len(c)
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
	for i := 0; i < len(s); {
		c, cw := Cluster(s[i:])
		clusters = append(clusters, cluster{i, cw})
		i += len(c)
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
