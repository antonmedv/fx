package jsonx

import (
	"bytes"
	"fmt"
	"os"
	"strings"
	"unicode/utf8"

	"github.com/charmbracelet/x/term"
	"github.com/clipperhouse/uax29/v2/graphemes"

	"github.com/antonmedv/fx/internal/termwidth"
)

// snippetBytes bounds how far around the error the snippet looks, so an
// error on a long minified line does not copy and measure the whole line.
const snippetBytes = 4096

// snippetWidth returns the terminal width the snippet is fitted to.
var snippetWidth = func() int {
	width, _, err := term.GetSize(os.Stdout.Fd())
	if err != nil {
		return 80
	}
	return width
}

func (p *JsonParser) errorSnippet(message string) error {
	maxWidth := min(snippetWidth(), 60)
	maxWidth -= 2
	maxWidth = max(maxWidth, 10)

	// As we already moved end pointer in next(), we need to move it back.
	p.end -= 1

	line := p.realLineNumber
	before, after, atBreak := p.errorLine()
	// The terminal expands a tab to the next tab stop; draw a fixed width.
	before = strings.ReplaceAll(before, "\t", "    ")
	after = strings.ReplaceAll(after, "\t", "    ")
	before = termwidth.TruncateLeft(before, maxWidth/2, "")
	width := termwidth.String(before)
	after = termwidth.Truncate(after, maxWidth-width, "")
	if atBreak {
		// The error is the line break: show the line it ends, with the
		// caret just past its end. next() already counted the break.
		if p.end < len(p.data) && p.data[p.end] == '\n' {
			line--
		}
		width++
	}
	snippet := "  " + before + after
	snippet += "\n  " + strings.Repeat(".", max(0, width-1)) + "^"

	return fmt.Errorf(
		"%s on line %d.\n\n%s\n",
		message,
		line,
		snippet,
	)
}

// errorLine returns the line of the error split after the character at
// p.end: before ends with that character's whole grapheme cluster, so the
// caret goes under it, and after runs to the end of the line. When the
// character is a line break, before is the line it ends and atBreak is true.
func (p *JsonParser) errorLine() (before, after string, atBreak bool) {
	at := min(p.end, len(p.data))

	start := max(0, at-snippetBytes)
	if i := bytes.LastIndexByte(p.data[start:at], '\n'); i >= 0 {
		start += i + 1
	}
	for start < at && !utf8.RuneStart(p.data[start]) {
		start++
	}

	if at < len(p.data) && (p.data[at] == '\n' || p.data[at] == '\r') {
		return string(p.data[start:at]), "", true
	}

	end := min(len(p.data), at+snippetBytes)
	if i := bytes.IndexByte(p.data[at:end], '\n'); i >= 0 {
		end = at + i
		if end > at && p.data[end-1] == '\r' {
			end--
		}
	} else if end > at {
		// Drop a rune cut off by the window or by the end of the input
		// read so far.
		i := end - 1
		for i > at && !utf8.RuneStart(p.data[i]) {
			i--
		}
		if !utf8.FullRune(p.data[i:end]) {
			end = i
		}
	}

	split := at
	if g := graphemes.FromBytes(p.data[at:end]); g.Next() {
		split += g.End()
	}
	return string(p.data[start:split]), string(p.data[split:end]), false
}
