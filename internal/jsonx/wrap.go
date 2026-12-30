package jsonx

import (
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
	indentWidth := termwidth.String(string(ident.IdentBytes))
	for n != nil {
		if n.Kind == String || n.Kind == Err {
			n.dropChunks()
			lines := doWrap(n, termWidth, indentWidth)
			if count := len(lines); count > 1 {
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

// doWrap returns the lines of a string node, or nil if it fits on one.
func doWrap(n *Node, termWidth, indentWidth int) []string {
	indent := int(n.Depth) * indentWidth
	width := indent

	if n.Key != "" {
		width += termwidth.String(n.Key)
		width += 2 // for ": "
	}

	comma := 0
	if n.Comma {
		comma = 1
	}
	// No glyph takes more cells than bytes, so a value whose bytes fit
	// needs no measuring. Most strings are short.
	if width+len(n.Value)+comma <= termWidth {
		return nil
	}

	var lines []string
	// The view draws the indent before every line of the string.
	limit := termWidth
	start, end := 0, 0
	last := 0 // where the last cluster starts

	// Advance a grapheme cluster at a time rather than a rune at a time, so
	// a break never lands inside a glyph such as a flag, an emoji with a
	// skin tone, a family joined by zero-width joiners or the Devanagari
	// conjunct क्ष. Measure each cluster as the renderer does.
	for end < len(n.Value) {
		cluster, w := termwidth.Cluster(n.Value[end:])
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
	if n.Comma && width+comma > limit && last > start {
		lines = append(lines, n.Value[start:last])
		start = last
	}
	if start < end {
		lines = append(lines, n.Value[start:end])
	}
	if len(lines) < 2 {
		return nil
	}
	return lines
}
