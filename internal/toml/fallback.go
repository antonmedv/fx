package toml

import (
	"fmt"

	toml "github.com/pelletier/go-toml/v2"
	"github.com/pelletier/go-toml/v2/unstable"
)

// decodeWithoutTracker decodes a document that go-toml's decoder rejected.
// go-toml rejects some valid documents, such as a dotted key that adds to a
// table implicitly created by a deeper table header:
//
//	[[a.b.c]]
//	[a]
//	b.p = 1     # toml: key b is already defined
//
// It walks the syntax tree itself and applies the TOML rules for defining
// tables and keys. It returns an error if the document is invalid.
func decodeWithoutTracker(in []byte) (map[string]any, error) {
	root := &tnode{kind: tTable, children: map[string]*tnode{}}
	cur := root

	p := &unstable.Parser{}
	p.Reset(in)
	for p.NextExpression() {
		e := p.Expression()
		switch e.Kind {
		case unstable.Table:
			n, err := openTable(root, keyParts(e.Key()))
			if err != nil {
				return nil, err
			}
			cur = n
		case unstable.ArrayTable:
			n, err := openArrayTable(root, keyParts(e.Key()))
			if err != nil {
				return nil, err
			}
			cur = n
		case unstable.KeyValue:
			if err := addKeyValue(p, cur, keyParts(e.Key()), e.Value()); err != nil {
				return nil, err
			}
		}
	}
	if err := p.Error(); err != nil {
		return nil, err
	}
	return root.value().(map[string]any), nil
}

type tkind int

const (
	tTable tkind = iota
	tArrayTable
	tElement // element of an array of tables
	tDotted  // table created by a dotted key
	tValue
)

type tnode struct {
	kind     tkind
	explicit bool // defined by a [table] header
	children map[string]*tnode
	elems    []*tnode // elements of an array of tables
	val      any
}

func (n *tnode) value() any {
	switch n.kind {
	case tArrayTable:
		out := make([]any, len(n.elems))
		for i, el := range n.elems {
			out[i] = el.value()
		}
		return out
	case tValue:
		return n.val
	}
	out := make(map[string]any, len(n.children))
	for k, c := range n.children {
		out[k] = c.value()
	}
	return out
}

func newTable(kind tkind) *tnode {
	return &tnode{kind: kind, children: map[string]*tnode{}}
}

// descend walks the intermediate parts of a header, creating tables as
// needed. An array of tables is entered at its last element.
func descend(root *tnode, parts []string) (*tnode, error) {
	cur := root
	for _, part := range parts {
		c, ok := cur.children[part]
		if !ok {
			c = newTable(tTable)
			cur.children[part] = c
			cur = c
			continue
		}
		switch c.kind {
		case tTable, tDotted:
			cur = c
		case tArrayTable:
			if len(c.elems) == 0 {
				return nil, fmt.Errorf("toml: key %s is an empty array of tables", part)
			}
			cur = c.elems[len(c.elems)-1]
		default:
			return nil, fmt.Errorf("toml: key %s already exists as a value", part)
		}
	}
	return cur, nil
}

func openTable(root *tnode, parts []string) (*tnode, error) {
	parent, err := descend(root, parts[:len(parts)-1])
	if err != nil {
		return nil, err
	}
	name := parts[len(parts)-1]
	c, ok := parent.children[name]
	if !ok {
		c = newTable(tTable)
		c.explicit = true
		parent.children[name] = c
		return c, nil
	}
	switch c.kind {
	case tTable:
		if c.explicit {
			return nil, fmt.Errorf("toml: table %s already exists", name)
		}
		c.explicit = true
		return c, nil
	case tDotted:
		return nil, fmt.Errorf("toml: table %s already exists as defined by a dotted key", name)
	case tArrayTable:
		return nil, fmt.Errorf("toml: table %s already exists as an array of tables", name)
	}
	return nil, fmt.Errorf("toml: key %s should be a table", name)
}

func openArrayTable(root *tnode, parts []string) (*tnode, error) {
	parent, err := descend(root, parts[:len(parts)-1])
	if err != nil {
		return nil, err
	}
	name := parts[len(parts)-1]
	c, ok := parent.children[name]
	if !ok {
		c = &tnode{kind: tArrayTable}
		parent.children[name] = c
	} else if c.kind != tArrayTable {
		return nil, fmt.Errorf("toml: key %s already exists, but should be an array table", name)
	}
	el := newTable(tElement)
	c.elems = append(c.elems, el)
	return el, nil
}

func addKeyValue(p *unstable.Parser, cur *tnode, parts []string, value *unstable.Node) error {
	for _, part := range parts[:len(parts)-1] {
		c, ok := cur.children[part]
		if !ok {
			c = newTable(tDotted)
			cur.children[part] = c
		} else if c.kind == tArrayTable || c.kind == tValue || (c.kind == tTable && c.explicit) {
			return fmt.Errorf("toml: key %s is already defined", part)
		}
		if c.kind == tTable || c.kind == tElement {
			// A dotted key defines the tables it goes through, so a later
			// [header] for such a table is a redefinition.
			c.kind = tDotted
		}
		cur = c
	}
	name := parts[len(parts)-1]
	if _, ok := cur.children[name]; ok {
		return fmt.Errorf("toml: key %s is already defined", name)
	}
	v, err := decodeValue(p, value)
	if err != nil {
		return err
	}
	cur.children[name] = &tnode{kind: tValue, val: v}
	return nil
}

// decodeValue converts a value node the way go-toml's decoder does.
func decodeValue(p *unstable.Parser, n *unstable.Node) (any, error) {
	switch n.Kind {
	case unstable.Array:
		out := []any{}
		it := n.Children()
		for it.Next() {
			v, err := decodeValue(p, it.Node())
			if err != nil {
				return nil, err
			}
			out = append(out, v)
		}
		return out, nil
	case unstable.InlineTable:
		obj := newTable(tDotted)
		obj.children = map[string]*tnode{}
		it := n.Children()
		for it.Next() {
			kv := it.Node()
			if err := addInlineKeyValue(p, obj, keyParts(kv.Key()), kv.Value()); err != nil {
				return nil, err
			}
		}
		return obj.value(), nil
	}
	var m map[string]any
	if err := toml.Unmarshal(append([]byte("v = "), p.Raw(n.Raw)...), &m); err != nil {
		return nil, err
	}
	return m["v"], nil
}

// addInlineKeyValue adds a key of an inline table. TOML 1.1 allows dotted
// keys inside inline tables.
func addInlineKeyValue(p *unstable.Parser, cur *tnode, parts []string, value *unstable.Node) error {
	for _, part := range parts[:len(parts)-1] {
		c, ok := cur.children[part]
		if !ok {
			c = newTable(tDotted)
			cur.children[part] = c
		} else if c.kind != tDotted {
			return fmt.Errorf("toml: key %s is already defined", part)
		}
		cur = c
	}
	name := parts[len(parts)-1]
	if _, ok := cur.children[name]; ok {
		return fmt.Errorf("toml: key %s is already defined", name)
	}
	v, err := decodeValue(p, value)
	if err != nil {
		return err
	}
	cur.children[name] = &tnode{kind: tValue, val: v}
	return nil
}
