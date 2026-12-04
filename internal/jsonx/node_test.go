package jsonx

import (
	"strconv"
	"strings"
	"testing"
	"unsafe"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNode_children(t *testing.T) {
	n, err := Parse([]byte(`{"a": 1, "b": {"f": 2}, "c": [3, 4]}`))
	require.NoError(t, err)

	paths, _ := n.Children()
	assert.Equal(t, []string{"a", "b", "c"}, paths)
}

func TestNode_expandRecursively(t *testing.T) {
	n, err := Parse([]byte(`{"a": {"b": {"c": 1}}}`))
	require.NoError(t, err)

	n.CollapseRecursively()
	n.ExpandRecursively(0, 3)
	assert.Equal(t, `"c"`, n.Next.Next.Next.Key)
}

func TestNode_Paths(t *testing.T) {
	n, err := Parse([]byte(`{"a": 1, "b": {"f": 2}, "c": [3, {"d": 4}]}`))
	require.NoError(t, err)

	paths := make([]string, 0, 10)
	nodes := make([]*Node, 0, 10)
	n.Paths(&paths, &nodes)
	assert.Equal(t, []string{
		".a",
		".b",
		".c",
		".b.f",
		".c[0]",
		".c[1]",
		".c[1].d",
	}, paths)
}

func TestNode_Paths_Collapsed(t *testing.T) {
	n, err := Parse([]byte(`{"a": 1, "b": {"f": 2}, "c": [3, {"d": 4}]}`))
	require.NoError(t, err)
	n.CollapseRecursively()

	paths := make([]string, 0, 10)
	nodes := make([]*Node, 0, 10)
	n.Paths(&paths, &nodes)
	assert.Equal(t, []string{
		".a",
		".b",
		".c",
		".b.f",
		".c[0]",
		".c[1]",
		".c[1].d",
	}, paths)
}

func TestNode_ForEach(t *testing.T) {
	n, err := Parse([]byte(`{"a": 1, "b": 2, "c": 3}`))
	require.NoError(t, err)

	var keys []string
	n.ForEach(func(node *Node) {
		if k, err := strconv.Unquote(node.Key); err == nil {
			keys = append(keys, k)
		}
	})
	assert.Equal(t, []string{"a", "b", "c"}, keys)
}

func TestNode_ForEach_Empty(t *testing.T) {
	n, err := Parse([]byte(`{}`))
	require.NoError(t, err)

	called := false
	n.ForEach(func(node *Node) {
		called = true
	})
	assert.False(t, called)
}

// TestNode_ForEach_EmptyWithSiblings checks that what follows an empty
// array or object is not taken for its children: walking it for every
// empty array made printing quadratic.
func TestNode_ForEach_EmptyWithSiblings(t *testing.T) {
	n, err := Parse([]byte(`{"a": [], "b": {}, "c": 1, "d": [2]}`))
	require.NoError(t, err)

	for _, key := range []string{"a", "b", "c"} {
		n.FindByPath([]any{key}).ForEach(func(node *Node) {
			t.Errorf("%s has no children, got %s", key, node.Value)
		})
	}

	var values []string
	n.FindByPath([]any{"d"}).ForEach(func(node *Node) {
		values = append(values, node.Value)
	})
	assert.Equal(t, []string{"2"}, values)
}

func TestNode_ForEach_SkipsNested(t *testing.T) {
	n, err := Parse([]byte(`{"a": {"b": 1}, "c": [2, {"d": 3}]}`))
	require.NoError(t, err)

	var keys []string
	n.ForEach(func(node *Node) {
		if k, err := strconv.Unquote(node.Key); err == nil {
			keys = append(keys, k)
		}
	})
	assert.Equal(t, []string{"a", "c"}, keys)
}

func TestNode_AdjacentKeepsWrapChunks(t *testing.T) {
	n, err := Parse([]byte(`"` + strings.Repeat("word ", 30) + `"`))
	require.NoError(t, err)
	Wrap(n, 20)
	require.NotNil(t, n.ChunkEnd)
	chunkEnd := n.ChunkEnd

	next, err := Parse([]byte(`1`))
	require.NoError(t, err)
	n.Adjacent(next)

	require.Same(t, next, chunkEnd.Next)
	require.Same(t, chunkEnd, next.Prev)
	require.NotSame(t, next, n.Next, "chunks must stay between the string and the next document")
}

// A key Go can't unquote (JSON's \/ escape) used to loop forever.
func TestNode_FindByPathSkipsKeyGoCantUnquote(t *testing.T) {
	n, err := Parse([]byte(`{"a\/b": 1, "c": 2}`))
	require.NoError(t, err)
	c := n.FindByPath([]any{"c"})
	require.NotNil(t, c)
	require.Equal(t, "2", c.Value)
}

func TestInDocument(t *testing.T) {
	root, err := Parse([]byte(`{"a":{"b":{"c":1,"d":2},"e":3},"f":4}`))
	require.NoError(t, err)
	key := func(k string) *Node {
		for it := root; it != nil; it = it.Next {
			if it.Key == k {
				return it
			}
		}
		t.Fatalf("no %s", k)
		return nil
	}
	a, b, c, d := key(`"a"`), key(`"b"`), key(`"c"`), key(`"d"`)

	a.Collapse()
	require.True(t, c.InDocument(), "hidden by collapsing is still in the document")
	require.True(t, b.InDocument(), "first child of a collapsed container")
	require.False(t, c.IsLinked(), "but not a displayed line")
	a.Expand()

	_, ok := DeleteNode(b)
	require.True(t, ok)
	require.False(t, b.InDocument(), "deleted")
	require.False(t, c.InDocument(), "in a deleted container")
	require.False(t, d.InDocument(), "in a deleted container")
	require.False(t, c.IsLinked())
	require.True(t, key(`"e"`).InDocument())
	require.True(t, root.InDocument())
}

// TestNodeSize keeps the node from growing unnoticed: a large input has
// millions of them, and Go allocates in size classes, so a byte more than
// 112 costs 16.
func TestNodeSize(t *testing.T) {
	require.LessOrEqual(t, unsafe.Sizeof(Node{}), uintptr(112))
}

// Keys are JSON strings: \/ and surrogate pairs are escapes Go can't unquote.
func TestNode_FindByPathDecodesJsonEscapesInKey(t *testing.T) {
	n, err := Parse([]byte(`{"a\/b": {"\ud83d\ude80": 1}}`))
	require.NoError(t, err)
	v := n.FindByPath([]any{"a/b", "🚀"})
	require.NotNil(t, v)
	require.Equal(t, "1", v.Value)

	keys, _ := n.Children()
	require.Equal(t, []string{"a/b"}, keys)
}
