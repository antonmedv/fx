package pretty

import (
	"io"

	"github.com/antonmedv/fx/internal/ident"
	"github.com/antonmedv/fx/internal/jsonx"
	"github.com/antonmedv/fx/internal/theme"
)

// Print pretty prints a Node. Node must be the top (head),
// as everything will be printed.
func Print(n *jsonx.Node, withInline bool) string {
	p := printer{colors: true}
	p.print(n, withInline)
	return string(p.buf)
}

const (
	// chunkSize is how much output a Printer gathers before writing it.
	chunkSize = 64 * 1024
	// maxIdleBuffer is the largest buffer a Printer keeps for the next
	// node.
	maxIdleBuffer = 16 * chunkSize
)

// Printer pretty prints nodes to a writer in chunks, so large output is
// never held in memory as a whole.
type Printer struct {
	printer
}

// NewPrinter returns a Printer writing to w. Without colors the theme is
// not applied: keys and values are written as they are in the nodes.
func NewPrinter(w io.Writer, colors bool) *Printer {
	return &Printer{printer{w: w, colors: colors}}
}

// Println prints n as Print does, followed by a newline, and writes out
// all of it. It returns the first error of the writer.
func (p *Printer) Println(n *jsonx.Node, withInline bool) error {
	p.err = nil
	p.print(n, withInline)
	p.buf = append(p.buf, '\n')
	p.flush()
	if cap(p.buf) > maxIdleBuffer {
		p.buf = nil // It grew for a long line, as of a large string.
	}
	return p.err
}

type printer struct {
	w      io.Writer // nil to keep everything in buf
	buf    []byte
	colors bool
	err    error // of w, nothing is written after it
}

func (p *printer) print(n *jsonx.Node, withInline bool) {
	it := n
	for it != nil && p.err == nil {
		if withInline {
			if isNestedArrays(it) {
				it = p.table(it)
				continue
			}
			if isArrayOfSimpleObject(it) {
				it = p.table(it)
				continue
			}
			if isInlineable(it) {
				it = p.inline(it)
				continue
			}
		}
		p.ident(it)
		p.key(it)
		p.value(it)
		it = next(it)
		if it != nil {
			p.newline()
		}
	}
}

func (p *printer) table(n *jsonx.Node) *jsonx.Node {
	p.ident(n)
	p.key(n)
	p.value(n)
	p.newline()

	it := next(n)
	end := n.End
	for it != nil && it != end && p.err == nil {
		it = p.inline(it)
	}

	p.ident(end)
	p.value(end)

	it = next(it)
	if it != nil {
		p.newline()
	}
	return it
}

func (p *printer) inline(n *jsonx.Node) *jsonx.Node {
	p.ident(n)
	printSpace := false
	it := n
	end := afterEnd(n)
	for it != nil && it != end {
		if printSpace {
			p.buf = append(p.buf, ' ')
		} else {
			printSpace = true
		}
		p.key(it)
		p.value(it)
		it = next(it)
	}

	p.newline()
	return it
}

// newline ends a line. Chunks are written out here only, so a color escape
// sequence is never split between two writes: a writer that downsamples
// colors reads each write on its own.
func (p *printer) newline() {
	p.buf = append(p.buf, '\n')
	if p.w != nil && len(p.buf) >= chunkSize {
		p.flush()
	}
}

func (p *printer) flush() {
	if p.err == nil {
		_, p.err = p.w.Write(p.buf)
	}
	p.buf = p.buf[:0]
}

func (p *printer) ident(n *jsonx.Node) {
	for i := 0; i < int(n.Depth); i++ {
		p.buf = append(p.buf, ident.Ident...)
	}
}

func (p *printer) key(n *jsonx.Node) {
	if n.Key == "" {
		return
	}
	if p.colors {
		p.buf = append(p.buf, theme.CurrentTheme.Key(n.Key)...)
		p.buf = append(p.buf, theme.Colon...)
	} else {
		p.buf = append(p.buf, n.Key...)
		p.buf = append(p.buf, ": "...)
	}
}

func (p *printer) value(n *jsonx.Node) {
	if p.colors {
		if n.Value != "" {
			p.buf = append(p.buf, theme.Value(n.Kind)(n.Value)...)
		}
		if n.Comma {
			p.buf = append(p.buf, theme.Comma...)
		}
	} else {
		p.buf = append(p.buf, n.Value...)
		if n.Comma {
			p.buf = append(p.buf, ',')
		}
	}
}

func next(n *jsonx.Node) *jsonx.Node {
	if n.IsCollapsed() {
		return n.Collapsed
	} else {
		return n.Next
	}
}

func afterEnd(n *jsonx.Node) *jsonx.Node {
	if n.End != nil {
		return n.End.Next
	}
	return n.Next
}
