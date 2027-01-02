package jsonx

import (
	"strconv"

	"github.com/antonmedv/fx/internal/jsonpath"
)

type Kind byte

const (
	Err Kind = iota
	Null
	Bool
	Number
	String
	Object
	Array
	NaN
	Infinity
	Undefined
)

// Node is a line of the viewer. A large input has a node for every value
// and closing bracket, so the fields are ordered and sized to keep it
// small: see TestNodeSize.
type Node struct {
	Prev, Next, End *Node
	Parent          *Node
	Collapsed       *Node
	ChunkEnd        *Node
	Key             string
	Value           string
	Chunk           string
	Size            int32
	Index           int32
	LineNumber      int32
	Depth           uint8
	Kind            Kind
	Comma           bool
}

// Append ands a node as a child to the current node (body of {...} or [...]).
func (n *Node) Append(child *Node) {
	if n.End == nil {
		n.End = n
	}
	n.End.Next = child
	child.Prev = n.End
	if child.End == nil {
		n.End = child
	} else {
		n.End = child.End
	}
}

// Adjacent adds a node as a sibling to the current node ({}{}{} or [][][]).
func (n *Node) Adjacent(child *Node) {
	end := n.End
	if end == nil {
		end = n.ChunkEnd // Keep wrapped string chunks.
	}
	if end == nil {
		end = n
	}
	end.Next = child
	child.Prev = end
	if n.IsCollapsed() {
		// Also attach to collapsed node.
		n.Next = child
		child.Prev = n
	}
}

func (n *Node) insertChunk(chunk *Node) {
	if n.ChunkEnd == nil {
		n.insertAfter(chunk)
	} else {
		n.ChunkEnd.insertAfter(chunk)
	}
	n.ChunkEnd = chunk
}

func (n *Node) insertAfter(child *Node) {
	if n.Next == nil {
		n.Next = child
		child.Prev = n
	} else {
		old := n.Next
		n.Next = child
		child.Prev = n
		child.Next = old
		old.Prev = child
	}
}

func (n *Node) dropChunks() {
	if n.ChunkEnd == nil {
		return
	}

	n.Chunk = ""

	n.Next = n.ChunkEnd.Next
	if n.Next != nil {
		n.Next.Prev = n
	}

	n.ChunkEnd = nil
}

func (n *Node) HasChildren() bool {
	return n.End != nil
}

func (n *Node) Root() *Node {
	parent := n.Parent
	for parent != nil {
		n = parent
		parent = n.Parent
	}
	return n
}

func (n *Node) IsWrap() bool {
	return n.Value == "" && n.Chunk != ""
}

func (n *Node) IsCollapsed() bool {
	return n.Collapsed != nil
}

// IsLinked reports whether n is a line of the displayed list: in the
// document, and not inside a collapsed container.
func (n *Node) IsLinked() bool {
	return n.HiddenBy() == nil && n.InDocument()
}

// InDocument reports whether n is still part of its document: neither n
// nor a container it is in was deleted, and n is not a wrap chunk dropped by
// re-wrapping. A node hidden by collapsing is in the document. Nodes of a
// deleted subtree still link to each other, so every ancestor is checked.
func (n *Node) InDocument() bool {
	for it := n; it != nil; it = it.Parent {
		if !it.isAttached() {
			return false
		}
	}
	return true
}

// HiddenBy returns the outermost collapsed container n is inside, or nil.
func (n *Node) HiddenBy() *Node {
	var hiddenBy *Node
	for p := n.Parent; p != nil; p = p.Parent {
		if p.IsCollapsed() {
			hiddenBy = p
		}
	}
	return hiddenBy
}

// isAttached reports whether n is still linked into the list it was in,
// also when hidden: the first child of a collapsed container hangs off its
// Collapsed.
func (n *Node) isAttached() bool {
	if n.IsWrap() {
		for it := n.Parent.Next; it != nil && it.IsWrap() && it.Parent == n.Parent; it = it.Next {
			if it == n {
				return true
			}
		}
		return false
	}
	return n.Prev == nil || n.Prev.Next == n || n.Prev.Collapsed == n
}

func (n *Node) Collapse() *Node {
	if n.End != nil && !n.IsCollapsed() {
		n.Collapsed = n.Next
		n.Next = n.End.Next
		if n.Next != nil {
			n.Next.Prev = n
		}
	}
	return n
}

func (n *Node) CollapseRecursively() {
	var at *Node
	if n.IsCollapsed() {
		at = n.Collapsed
	} else {
		at = n.Next
	}
	for at != nil && at != n.End {
		if at.HasChildren() {
			at.CollapseRecursively()
			at.Collapse()
		}
		at = at.Next
	}
}

func (n *Node) Expand() {
	if n.IsCollapsed() {
		if n.Next != nil {
			n.Next.Prev = n.End
		}
		n.Next = n.Collapsed
		n.Collapsed = nil
	}
}

func (n *Node) ExpandRecursively(level, maxLevel int) {
	if level >= maxLevel {
		return
	}
	if n.IsCollapsed() {
		n.Expand()
	}
	it := n.Next
	for it != nil && it != n.End {
		if it.HasChildren() {
			it.ExpandRecursively(level+1, maxLevel)
			it = it.End.Next
		} else {
			it = it.Next
		}
	}
}

func (n *Node) FindByPath(path []any) *Node {
	it := n
	for _, part := range path {
		if it == nil {
			return nil
		}
		switch part := part.(type) {
		case string:
			it = it.findChildByKey(part)
		case int:
			it = it.findChildByIndex(part)
		}
	}
	return it
}

func (n *Node) findChildByKey(key string) *Node {
	var it *Node
	if n.Collapsed != nil {
		it = n.Collapsed
	} else {
		it = n.Next
	}
	for it != nil && it != n.End {
		if it.Key != "" {
			if k, err := strconv.Unquote(it.Key); err == nil && k == key {
				return it
			}
		}
		if it.ChunkEnd != nil {
			it = it.ChunkEnd.Next
		} else if it.End != nil {
			it = it.End.Next
		} else {
			it = it.Next
		}
	}
	return nil
}

func (n *Node) findChildByIndex(index int) *Node {
	var at *Node
	if n.Collapsed != nil {
		at = n.Collapsed
	} else {
		at = n.Next
	}
	for at != nil && at != n.End {
		if int(at.Index) == index {
			return at
		}
		if at.End != nil {
			at = at.End.Next
		} else {
			at = at.Next
		}
	}
	return nil
}

func (n *Node) FindNextNonErr() *Node {
	it := n
	for it != nil && it.Kind == Err {
		it = it.Next
	}
	return it
}

func (n *Node) Children() ([]string, []*Node) {
	if !n.HasChildren() {
		return nil, nil
	}

	var paths []string
	var nodes []*Node

	var it *Node
	if n.IsCollapsed() {
		it = n.Collapsed
	} else {
		it = n.Next
	}

	for it != nil && it != n.End {
		if it.Key != "" {
			key := it.Key
			unquoted, err := strconv.Unquote(key)
			if err == nil {
				key = unquoted
			}
			paths = append(paths, key)
			nodes = append(nodes, it)
		}

		if it.HasChildren() {
			it = it.End.Next
		} else {
			it = it.Next
		}
	}

	return paths, nodes
}

func (n *Node) Bottom() *Node {
	it := n
	for it.Next != nil {
		if it.End != nil {
			it = it.End
		} else {
			it = it.Next
		}
	}
	return it
}

func (n *Node) Paths(paths *[]string, nodes *[]*Node) {
	joinPath := func(prefix string, n *Node) string {
		var path string
		if n.Key != "" {
			quoted := n.Key
			unquoted, err := strconv.Unquote(quoted)
			if err == nil && jsonpath.Identifier.MatchString(unquoted) {
				path = prefix + "." + unquoted
			} else {
				path = prefix + "[" + quoted + "]"
			}
		} else if n.Index >= 0 {
			path = prefix + "[" + strconv.Itoa(int(n.Index)) + "]"
		}
		return path
	}

	type item struct {
		node *Node
		path string
	}
	var queue []item
	queue = append(queue, item{node: n, path: ""})

	for len(queue) > 0 {
		curr := queue[0]
		queue = queue[1:]

		it := curr.node
		prefix := curr.path

		if it.IsCollapsed() {
			it = it.Collapsed
		} else {
			it = it.Next
		}

		for it != nil && it != curr.node.End {
			path := joinPath(prefix, it)
			if path != "" {
				if len(*paths) == cap(*paths) {
					return
				}
				*paths = append(*paths, path)
				*nodes = append(*nodes, it)
			}

			if it.HasChildren() {
				queue = append(queue, item{node: it, path: path})
				it = it.End.Next
			} else if it.ChunkEnd != nil {
				it = it.ChunkEnd.Next // Wrapped lines of a string are not values.
			} else {
				it = it.Next
			}
		}
	}
}

// ForEach calls cb for each child of n, but not for their children.
func (n *Node) ForEach(cb func(*Node)) {
	if !n.HasChildren() {
		// Next is not a child then, but what follows n, to the end of
		// the document.
		return
	}
	it := n.Next
	for it != nil && it != n.End {
		cb(it)
		if it.HasChildren() {
			it = it.End.Next
		} else {
			it = it.Next
		}
	}
}
