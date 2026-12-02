package jsonx

import (
	"github.com/clipperhouse/uax29/v2/graphemes"

	"github.com/antonmedv/fx/internal/ident"
	"github.com/antonmedv/fx/internal/termwidth"
)

func DropWrapAll(n *Node) {
	for n != nil {
		if n.Kind == String || n.Kind == Err {
			n.dropChunks()
		}
		if n.IsCollapsed() {
			n = n.Collapsed
		} else {
			n = n.Next
		}
	}
}

func Wrap(n *Node, termWidth int) {
	if termWidth <= 0 {
		return
	}
	for n != nil {
		if n.Kind == String || n.Kind == Err {
			n.dropChunks()
			lines, count := doWrap(n, termWidth)
			if count > 1 {
				n.Chunk = lines[0]
				for i := 1; i < count; i++ {
					child := &Node{
						Kind:   n.Kind,
						Parent: n,
						Depth:  n.Depth,
						Chunk:  lines[i],
					}
					if n.Comma && i == count-1 {
						child.Comma = true
					}
					n.insertChunk(child)
				}
			}
		}
		if n.IsCollapsed() {
			n = n.Collapsed
		} else {
			n = n.Next
		}
	}
}

// minWrapWidth is the fewest columns a continuation line gets after its
// indent, unless the terminal is narrower. When the indent leaves less than
// this, lines run past the edge rather than holding one glyph each, which
// would make a node per glyph of a long string.
const minWrapWidth = 20

func doWrap(n *Node, termWidth int) ([]string, int) {
	lines := make([]string, 0, 1)
	indent := int(n.Depth) * ident.IdentWidth
	width := indent

	if n.Key != "" {
		width += termwidth.String(n.Key)
		width += 2 // for ": "
	}

	// The view draws the indent before every line of the string.
	limit := termWidth
	start, end := 0, 0
	last := 0 // where the last cluster starts

	// Advance a grapheme cluster at a time rather than a rune at a time, so
	// a break never lands inside a glyph such as a flag, an emoji with a
	// skin tone, a family joined by zero-width joiners or the Devanagari
	// conjunct क्ष. Measure each cluster as the renderer does.
	g := graphemes.FromString(n.Value)
	for g.Next() {
		cluster := g.Value()
		w := termwidth.String(cluster)
		// Every line holds at least one cluster: the view takes an empty
		// first line for a string that is not wrapped.
		if width+w > limit && end > start {
			lines = append(lines, n.Value[start:end])
			start = end
			width = indent
			limit = max(termWidth, indent+min(minWrapWidth, termWidth))
		}
		width += w
		last = end
		end += len(cluster)
	}

	// The view draws the comma after the last line; move the last cluster
	// down if the comma would not fit.
	if n.Comma && width+1 > limit && last > start {
		lines = append(lines, n.Value[start:last])
		start = last
	}
	if start < end {
		lines = append(lines, n.Value[start:end])
	}

	return lines, len(lines)
}
