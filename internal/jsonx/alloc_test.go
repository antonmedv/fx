package jsonx

import (
	"runtime"
	"strings"
	"testing"
	"unsafe"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// liveHeap returns how many bytes of the heap are in use.
func liveHeap() int64 {
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return int64(m.HeapAlloc)
}

// valueOfNodes returns a value that takes count nodes, and no memory but
// those: a one-digit number is not allocated.
func valueOfNodes(count int) string {
	switch count {
	case 1:
		return "0"
	case 2:
		return "[]"
	}
	return "[" + strings.Repeat("0,", count-3) + "0]"
}

const nodeBytes = int64(unsafe.Sizeof(Node{}))

// TestParser_FreesValuesLetGoOf checks that a value shares no slab with the
// next one: the next would keep it in memory, and that one the value before.
func TestParser_FreesValuesLetGoOf(t *testing.T) {
	// Large enough to end in a part of a slab.
	const nodes = slabAfter + 100
	const count = 200
	input := strings.Repeat(valueOfNodes(nodes)+"\n", count)

	before := liveHeap()
	p := NewJsonParser(strings.NewReader(input), false)
	var last *Node
	for range count {
		node, err := p.Parse()
		require.NoError(t, err)
		last = node
	}
	held := liveHeap() - before
	runtime.KeepAlive(last)
	runtime.KeepAlive(p)

	assert.Less(t, held, 3*nodes*nodeBytes, "only the last value is held")
}

// TestParser_AllocatesFewNodesUnused checks that values of any size, all
// kept, take little more memory than their nodes do.
func TestParser_AllocatesFewNodesUnused(t *testing.T) {
	for _, nodes := range []int{1, 2, 13, 600, slabAfter, slabAfter + 1, 3*slabAfter + 7} {
		count := max(8, min(2000, 200_000/nodes))
		input := strings.Repeat(valueOfNodes(nodes)+"\n", count)
		kept := make([]*Node, 0, count)

		before := liveHeap()
		p := NewJsonParser(strings.NewReader(input), false)
		for range count {
			node, err := p.Parse()
			require.NoError(t, err)
			kept = append(kept, node)
		}
		held := liveHeap() - before
		runtime.KeepAlive(kept)
		runtime.KeepAlive(p)

		const parser = 256 * 1024 // More than its buffers take.
		used := int64(count*nodes) * nodeBytes
		assert.Less(t, held, used*9/8+parser, "%d values of %d nodes", count, nodes)
	}
}
