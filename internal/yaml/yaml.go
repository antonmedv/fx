// Package yaml converts YAML to JSON.
package yaml

import (
	"errors"
	"fmt"
	"math"
	"math/big"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"
	"unicode/utf8"

	goyaml "github.com/goccy/go-yaml"
	"github.com/goccy/go-yaml/ast"
	"github.com/goccy/go-yaml/parser"
	"github.com/goccy/go-yaml/token"
)

// ToJSON converts a YAML stream to JSON, one document after another. Map
// keys keep their order.
func ToJSON(in []byte) ([]byte, error) {
	f, err := parser.ParseBytes(in, 0)
	if err != nil {
		return nil, err
	}
	c := newConverter()
	for _, doc := range f.Docs {
		if err := c.document(doc); err != nil {
			return nil, err
		}
	}
	return c.out, nil
}

// DocumentToJSON converts the first document of a YAML stream to JSON, as
// ToJSON does. An empty stream is null.
func DocumentToJSON(in []byte) ([]byte, error) {
	f, err := parser.ParseBytes(in, 0)
	if err != nil {
		return nil, err
	}
	c := newConverter()
	for _, doc := range f.Docs {
		if err := c.document(doc); err != nil {
			return nil, err
		}
		if len(c.out) > 0 {
			return c.out, nil
		}
	}
	return []byte("null\n"), nil
}

// maxDepth is how deep values may nest, as in goyaml's decoder.
const maxDepth = 10000

// converter writes the JSON of YAML nodes. It reads the syntax tree rather
// than decoded values, which lose the text of scalars: a plain integer too
// big for 64 bits decodes as a string, as does 1e3, and a .inf key as +Inf.
type converter struct {
	out     []byte
	anchors map[string]ast.Node
	// active holds the anchors being converted: an alias to one of them,
	// inside its own value, is null, as goyaml has it.
	active map[string]bool
	// aliased is above zero while an alias is converted. Anchors met then
	// were recorded already and may since have been redefined.
	aliased int
	depth   int
}

func newConverter() *converter {
	return &converter{anchors: map[string]ast.Node{}, active: map[string]bool{}}
}

// document writes one document on its own line. A document that is empty,
// or whose value is null without being written as null, is left out, as
// goyaml's decoder leaves it out.
func (c *converter) document(doc *ast.DocumentNode) error {
	if doc.Body == nil {
		return nil
	}
	start := len(c.out)
	if err := c.value(doc.Body); err != nil {
		return err
	}
	if string(c.out[start:]) == "null" && doc.Body.Type() != ast.NullType {
		c.out = c.out[:start]
		return nil
	}
	c.out = append(c.out, '\n')
	return nil
}

func (c *converter) value(node ast.Node) error {
	c.depth++
	defer func() { c.depth-- }()
	if c.depth > maxDepth {
		return goyaml.ErrExceededMaxDepth
	}

	switch n := node.(type) {
	case *ast.BoolNode:
		c.out = strconv.AppendBool(c.out, n.Value)
	case *ast.IntegerNode:
		c.goValue(n.GetValue())
	case *ast.FloatNode:
		c.float(n.Value)
	case *ast.InfinityNode:
		c.float(n.Value)
	case *ast.NanNode:
		c.float(math.NaN())
	case *ast.StringNode:
		c.string(n)
	case *ast.LiteralNode:
		c.out = appendQuote(c.out, n.Value.Value)
	case *ast.TagNode:
		return c.tag(n)
	case *ast.AnchorNode:
		return c.anchor(n, c.value)
	case *ast.AliasNode:
		return c.alias(n, c.value)
	case *ast.MappingKeyNode:
		return c.value(n.Value)
	case *ast.MappingNode:
		return c.mapping(n)
	case *ast.MappingValueNode:
		return c.mapping(n)
	case *ast.SequenceNode:
		c.out = append(c.out, '[')
		for i, v := range n.Values {
			if i > 0 {
				c.out = append(c.out, ", "...)
			}
			if err := c.value(v); err != nil {
				return err
			}
		}
		c.out = append(c.out, ']')
	default:
		// Null, and nodes that hold no value, as comments.
		c.out = append(c.out, "null"...)
	}
	return nil
}

// plainInt is an integer in a plain scalar, in any base goyaml reads.
var plainInt = regexp.MustCompile(`^[-+]?(0|[1-9][0-9_]*|0[0-7_]+|0o[0-7_]+|0x[0-9a-fA-F_]+|0b[01_]+)$`)

// plainExp is a float with an exponent but no dot in a plain scalar, as
// 1e3: a number in YAML 1.2, a string in YAML 1.1, which goyaml follows.
var plainExp = regexp.MustCompile(`^[-+]?[0-9]+[eE][-+]?[0-9]+$`)

// string writes a string scalar. goyaml reads a plain scalar as a string
// when it is an integer out of 64-bit range, or a float with an exponent
// and no dot: those are written as numbers, the integer with all digits.
func (c *converter) string(n *ast.StringNode) {
	if n.Token.Type == token.StringType {
		if plainInt.MatchString(n.Value) {
			if i, ok := bigInt(n.Value); ok && !i.IsInt64() && !i.IsUint64() {
				c.out = i.Append(c.out, 10)
				return
			}
		}
		if plainExp.MatchString(n.Value) {
			// Kept as written, which is JSON but for a leading + or 0.
			text := strings.TrimPrefix(n.Value, "+")
			digits := strings.TrimPrefix(text, "-")
			if digits[0] != '0' || digits[1] == 'e' || digits[1] == 'E' {
				c.out = append(c.out, text...)
				return
			}
			// Out of range is ±Inf or 0, as JSON.parse has it.
			f, err := strconv.ParseFloat(n.Value, 64)
			if err == nil || errors.Is(err, strconv.ErrRange) {
				c.float(f)
				return
			}
		}
	}
	c.out = appendQuote(c.out, n.Value)
}

// bigInt reads an integer in Go's syntax, which YAML's plain integers
// share. A leading 0 makes it octal in both.
func bigInt(s string) (*big.Int, bool) {
	sign := ""
	if s[0] == '+' || s[0] == '-' {
		sign, s = s[:1], s[1:]
	}
	if sign == "+" {
		sign = ""
	}
	i, ok := new(big.Int).SetString(sign+s, 0)
	return i, ok
}

// float writes a float as goyaml does, with ±Infinity and NaN as fx's JSON
// parser reads them.
func (c *converter) float(f float64) {
	switch {
	case math.IsInf(f, 1):
		c.out = append(c.out, "Infinity"...)
	case math.IsInf(f, -1):
		c.out = append(c.out, "-Infinity"...)
	case math.IsNaN(f):
		c.out = append(c.out, "NaN"...)
	default:
		start := len(c.out)
		c.out = strconv.AppendFloat(c.out, f, 'g', -1, 64)
		for _, b := range c.out[start:] {
			if b == '.' || b == 'e' {
				return
			}
		}
		c.out = append(c.out, ".0"...)
	}
}

// goValue writes a value goyaml decoded.
func (c *converter) goValue(v any) {
	switch x := v.(type) {
	case nil:
		c.out = append(c.out, "null"...)
	case bool:
		c.out = strconv.AppendBool(c.out, x)
	case int:
		c.out = strconv.AppendInt(c.out, int64(x), 10)
	case int64:
		c.out = strconv.AppendInt(c.out, x, 10)
	case uint64:
		c.out = strconv.AppendUint(c.out, x, 10)
	case float64:
		c.float(x)
	case string:
		c.out = appendQuote(c.out, x)
	case []byte:
		// As goyaml writes a !!binary value: the bytes as numbers.
		c.out = append(c.out, '[')
		for i, b := range x {
			if i > 0 {
				c.out = append(c.out, ", "...)
			}
			c.out = strconv.AppendUint(c.out, uint64(b), 10)
		}
		c.out = append(c.out, ']')
	case time.Time:
		c.out = appendQuote(c.out, x.Format(time.RFC3339Nano))
	default:
		c.out = appendQuote(c.out, fmt.Sprint(x))
	}
}

// tag writes a tagged value. Tags that change a scalar's type are left to
// goyaml; !!str keeps the scalar's text, and other tags change nothing.
func (c *converter) tag(n *ast.TagNode) error {
	if a, ok := n.Value.(*ast.AnchorNode); ok {
		return c.taggedAnchor(n, a, c.value)
	}
	if n.Directive != nil {
		return c.decoded(n)
	}
	switch token.ReservedTagKeyword(n.Start.Value) {
	case token.StringTag:
		if text, ok := scalarText(n.Value); ok {
			c.out = appendQuote(c.out, text)
			return nil
		}
		return c.decoded(n)
	case token.IntegerTag, token.FloatTag, token.NullTag, token.BinaryTag,
		token.BooleanTag, token.TimestampTag:
		return c.decoded(n)
	}
	return c.value(n.Value)
}

// taggedAnchor converts a tagged node whose anchor follows the tag, as in
// !!str &a b: the anchor names the tagged value.
func (c *converter) taggedAnchor(n *ast.TagNode, a *ast.AnchorNode, convert func(ast.Node) error) error {
	tagged := *n
	tagged.Value = a.Value
	return c.anchorNamed(a.Name.GetToken().Value, &tagged, convert)
}

// scalarText is the text of a scalar node, unescaped, and whether it is a
// scalar. A missing value is the empty string, as is null, as goyaml has
// it.
func scalarText(node ast.Node) (string, bool) {
	switch n := node.(type) {
	case nil, *ast.NullNode:
		return "", true
	case *ast.StringNode:
		return n.Value, true
	case *ast.LiteralNode:
		return n.Value.Value, true
	case *ast.BoolNode, *ast.IntegerNode, *ast.FloatNode,
		*ast.InfinityNode, *ast.NanNode:
		return n.GetToken().Value, true
	}
	return "", false
}

// decoded writes node as goyaml decodes it.
func (c *converter) decoded(node ast.Node) error {
	var v any
	if err := goyaml.NodeToValue(node, &v, goyaml.UseOrderedMap()); err != nil {
		return err
	}
	c.goValue(v)
	return nil
}

// anchor records an anchor and converts its value with convert.
func (c *converter) anchor(n *ast.AnchorNode, convert func(ast.Node) error) error {
	return c.anchorNamed(n.Name.GetToken().Value, n.Value, convert)
}

func (c *converter) anchorNamed(name string, node ast.Node, convert func(ast.Node) error) error {
	if c.aliased == 0 {
		c.anchors[name] = node
	}
	if c.active[name] {
		return convert(node)
	}
	c.active[name] = true
	defer delete(c.active, name)
	return convert(node)
}

// alias converts the value an alias names with convert.
func (c *converter) alias(n *ast.AliasNode, convert func(ast.Node) error) error {
	name := n.Value.GetToken().Value
	if c.active[name] {
		return convert(nil) // Itself, inside its own value.
	}
	node, ok := c.anchors[name]
	if !ok {
		pos := n.GetToken().Position
		return fmt.Errorf("[%d:%d] could not find alias %q", pos.Line, pos.Column, name)
	}
	c.active[name] = true
	c.aliased++
	defer func() {
		delete(c.active, name)
		c.aliased--
	}()
	return convert(node)
}

// mapping writes a mapping. One with a merge key goes through entries, so
// the merged keys can be overridden; others are written as they are read.
func (c *converter) mapping(node ast.Node) error {
	values := mappingValues(node)
	for _, mv := range values {
		if mv.Key.IsMergeKey() {
			entries, err := c.entries(node)
			if err != nil {
				return err
			}
			c.out = append(c.out, '{')
			for i, e := range entries {
				if i > 0 {
					c.out = append(c.out, ", "...)
				}
				c.out = appendQuote(c.out, e.key)
				c.out = append(c.out, ": "...)
				c.out = append(c.out, e.value...)
			}
			c.out = append(c.out, '}')
			return nil
		}
	}

	c.out = append(c.out, '{')
	for i, mv := range values {
		if i > 0 {
			c.out = append(c.out, ", "...)
		}
		key, err := c.key(mv.Key)
		if err != nil {
			return err
		}
		c.out = appendQuote(c.out, key)
		c.out = append(c.out, ": "...)
		if err := c.value(mv.Value); err != nil {
			return err
		}
	}
	c.out = append(c.out, '}')
	return nil
}

func mappingValues(node ast.Node) []*ast.MappingValueNode {
	switch n := node.(type) {
	case *ast.MappingNode:
		return n.Values
	case *ast.MappingValueNode:
		return []*ast.MappingValueNode{n}
	}
	return nil
}

// entry is a key of a mapping and the JSON of its value.
type entry struct {
	key    string
	value  []byte
	merged bool
}

// entries converts a mapping that has merge keys. Its own keys override
// merged ones, and a key merged earlier one merged later, as the merge key
// spec has it. A key keeps the place where it first appears.
func (c *converter) entries(node ast.Node) ([]entry, error) {
	c.depth++
	defer func() { c.depth-- }()
	if c.depth > maxDepth {
		return nil, goyaml.ErrExceededMaxDepth
	}

	var out []entry
	index := map[string]int{}
	add := func(e entry) {
		i, ok := index[e.key]
		if !ok {
			index[e.key] = len(out)
			out = append(out, e)
			return
		}
		if !e.merged {
			out[i].value, out[i].merged = e.value, false
		}
	}

	for _, mv := range mappingValues(node) {
		if mv.Key.IsMergeKey() {
			var sources []ast.Node
			if err := c.mergeSources(mv.Value, true, &sources); err != nil {
				return nil, err
			}
			for _, src := range sources {
				es, err := c.entries(src)
				if err != nil {
					return nil, err
				}
				for _, e := range es {
					e.merged = true
					add(e)
				}
			}
			continue
		}
		key, err := c.key(mv.Key)
		if err != nil {
			return nil, err
		}
		value, err := c.buffered(mv.Value)
		if err != nil {
			return nil, err
		}
		add(entry{key: key, value: value})
	}
	return out, nil
}

// buffered returns the JSON of a value, written apart from the output.
func (c *converter) buffered(node ast.Node) ([]byte, error) {
	out := c.out
	c.out = nil
	err := c.value(node)
	value := c.out
	c.out = out
	return value, err
}

// mergeSources collects the mappings a merge key's value names: a mapping,
// an alias of one, or, at the top, a sequence of those.
func (c *converter) mergeSources(node ast.Node, top bool, sources *[]ast.Node) error {
	switch n := node.(type) {
	case *ast.MappingNode, *ast.MappingValueNode:
		*sources = append(*sources, n)
		return nil
	case *ast.AnchorNode:
		if c.aliased == 0 {
			c.anchors[n.Name.GetToken().Value] = n.Value
		}
		return c.mergeSources(n.Value, top, sources)
	case *ast.AliasNode:
		name := n.Value.GetToken().Value
		target, ok := c.anchors[name]
		if !ok {
			return fmt.Errorf("cannot find anchor by alias name %s", name)
		}
		return c.mergeSources(target, top, sources)
	case *ast.SequenceNode:
		if top {
			for _, v := range n.Values {
				if err := c.mergeSources(v, false, sources); err != nil {
					return err
				}
			}
			return nil
		}
	}
	pos := node.GetToken().Position
	return fmt.Errorf("[%d:%d] %s was used where mapping is expected", pos.Line, pos.Column, node.Type())
}

// key returns a mapping key as goyaml's decoder has it, except ±Infinity
// and NaN, which it writes as Go does (+Inf), and fx as JavaScript does.
func (c *converter) key(node ast.Node) (string, error) {
	switch n := node.(type) {
	case *ast.StringNode:
		return n.Value, nil
	case *ast.MappingKeyNode:
		return c.key(n.Value)
	case *ast.InfinityNode:
		if n.Value < 0 {
			return "-Infinity", nil
		}
		return "Infinity", nil
	case *ast.NanNode:
		return "NaN", nil
	case *ast.AnchorNode:
		var key string
		err := c.anchor(n, func(v ast.Node) (err error) {
			key, err = c.key(v)
			return err
		})
		return key, err
	case *ast.AliasNode:
		var key string
		err := c.alias(n, func(v ast.Node) (err error) {
			key, err = c.key(v)
			return err
		})
		return key, err
	case *ast.TagNode:
		if a, ok := n.Value.(*ast.AnchorNode); ok {
			var key string
			err := c.taggedAnchor(n, a, func(v ast.Node) (err error) {
				key, err = c.key(v)
				return err
			})
			return key, err
		}
		switch token.ReservedTagKeyword(n.Start.Value) {
		case token.StringTag:
			if text, ok := scalarText(n.Value); ok && n.Directive == nil {
				return text, nil
			}
		case token.IntegerTag, token.FloatTag, token.NullTag, token.BinaryTag,
			token.BooleanTag, token.TimestampTag:
		default:
			if n.Directive == nil {
				return c.key(n.Value)
			}
		}
	case nil, *ast.NullNode:
		return "null", nil
	}
	var v any
	if err := goyaml.NodeToValue(node, &v, goyaml.UseOrderedMap()); err != nil {
		return "", err
	}
	switch x := v.(type) {
	case nil:
		return "null", nil
	case string:
		return x, nil
	}
	return fmt.Sprint(v), nil
}

// appendQuote appends s as a JSON string. Characters that are not
// printable are escaped, as goyaml escapes them, but with JSON's escapes.
func appendQuote(out []byte, s string) []byte {
	out = append(out, '"')
	for i := 0; i < len(s); {
		r, width := utf8.DecodeRuneInString(s[i:])
		i += width
		switch {
		case r == '"' || r == '\\':
			out = append(out, '\\', byte(r))
		case r == '\n':
			out = append(out, `\n`...)
		case r == '\r':
			out = append(out, `\r`...)
		case r == '\t':
			out = append(out, `\t`...)
		case r == '\b':
			out = append(out, `\b`...)
		case r == '\f':
			out = append(out, `\f`...)
		case r == utf8.RuneError && width == 1:
			out = append(out, `�`...)
		case strconv.IsPrint(r):
			out = utf8.AppendRune(out, r)
		case r > 0xFFFF:
			hi, lo := utf16.EncodeRune(r)
			out = appendU(appendU(out, hi), lo)
		default:
			out = appendU(out, r)
		}
	}
	return append(out, '"')
}

func appendU(out []byte, r rune) []byte {
	const hex = "0123456789abcdef"
	return append(out, '\\', 'u', hex[r>>12&0xF], hex[r>>8&0xF], hex[r>>4&0xF], hex[r&0xF])
}
