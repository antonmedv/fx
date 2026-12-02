package jsonx

import (
	"bytes"
	"fmt"
	"os"
	"strings"
	"unicode/utf8"

	"github.com/charmbracelet/x/term"
	"github.com/clipperhouse/uax29/v2/graphemes"
	"github.com/mattn/go-runewidth"
)

// snippetBytes bounds how far around the error the snippet looks, so an
// error on a long minified line does not copy and measure the whole line.
const snippetBytes = 4096

func (p *JsonParser) errorSnippet(message string) error {
	termWidth, _, err := term.GetSize(os.Stdout.Fd())
	if err != nil {
		termWidth = 80
	}
	maxWidth := min(termWidth, 60)
	maxWidth -= 2
	maxWidth = max(maxWidth, 10)

	// As we already moved end pointer in next(), we need to move it back.
	p.end -= 1

	before, after := p.errorLine()
	before = runewidth.TruncatePrefix(before, maxWidth/2, "")
	width := runewidth.StringWidth(before)
	after = runewidth.Truncate(after, maxWidth-width, "")
	snippet := "  " + before + after
	snippet += "\n  " + strings.Repeat(".", max(0, width-1)) + "^"

	return fmt.Errorf(
		"%s on line %d.\n\n%s\n",
		message,
		p.realLineNumber,
		snippet,
	)
}

// errorLine returns the line of the error split after the character at
// p.end: before ends with that character's whole grapheme cluster, so the
// caret goes under it, and after runs to the end of the line.
func (p *JsonParser) errorLine() (before, after string) {
	at := min(p.end, len(p.data))

	start := max(0, at-snippetBytes)
	if i := bytes.LastIndexByte(p.data[start:at], '\n'); i >= 0 {
		start += i + 1
	}
	for start < at && !utf8.RuneStart(p.data[start]) {
		start++
	}

	end := min(len(p.data), at+snippetBytes)
	if i := bytes.IndexByte(p.data[at:end], '\n'); i >= 0 {
		end = at + i
	} else if end < len(p.data) {
		for end > at && !utf8.RuneStart(p.data[end]) {
			end--
		}
	}

	split := at
	if g := graphemes.FromBytes(p.data[at:end]); g.Next() {
		split += g.End()
	}
	return string(p.data[start:split]), string(p.data[split:end])
}
