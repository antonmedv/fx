package jsonx

import (
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParser_DropsParsedInput(t *testing.T) {
	const count = 20_000
	var src strings.Builder
	for i := range count {
		fmt.Fprintf(&src, "{\"id\": %d, \"name\": \"user%d\"}\n", i, i)
	}

	p := NewJsonParser(strings.NewReader(src.String()), false)
	held := 0
	for i := range count {
		more, err := p.More()
		require.NoError(t, err)
		require.True(t, more)
		node, err := p.Parse()
		require.NoError(t, err)
		require.Equal(t, fmt.Sprintf(`{"id":%d,"name":"user%d"}`, i, i), node.String())
		held = max(held, len(p.data))
	}
	more, err := p.More()
	require.NoError(t, err)
	require.False(t, more)
	_, err = p.Parse()
	require.Equal(t, io.EOF, err)

	require.Greater(t, src.Len(), 4*compactAfter)
	assert.Less(t, held, 2*compactAfter, "the input of parsed values is dropped")
}

// droppedAt returns which Parse call first drops input, reading value over
// and over.
func droppedAt(t *testing.T, value string) int {
	t.Helper()
	const count = 50_000
	p := NewJsonParser(strings.NewReader(strings.Repeat(value, count)), false)
	for i := range count {
		held := len(p.data)
		_, err := p.Parse()
		require.NoError(t, err)
		if len(p.data) < held {
			return i
		}
	}
	t.Fatal("no input was dropped")
	return 0
}

func TestParser_ErrorSnippetAfterDroppedInput(t *testing.T) {
	saved := snippetWidth
	t.Cleanup(func() { snippetWidth = saved })
	snippetWidth = func() int { return 80 }

	// All on one line, so the snippet looks back into the values before.
	const value = `{"k": "日本語"} `
	errorAfter := func(values int) string {
		p := NewJsonParser(strings.NewReader(strings.Repeat(value, values)+`{"k": x}`), false)
		for range values {
			_, err := p.Parse()
			require.NoError(t, err)
		}
		_, err := p.Parse()
		require.Error(t, err)
		return err.Error()
	}

	want := errorAfter(10)
	require.Contains(t, want, "Unexpected character 'x' on line 1.")
	require.Contains(t, want, `"日本語"} {"k": x}`)

	// The Parse call that fails is the one that dropped the input before.
	dropped := droppedAt(t, value)
	for _, values := range []int{dropped - 1, dropped, dropped + 1} {
		assert.Equal(t, want, errorAfter(values))
	}
}

func TestParser_RecoverAfterDroppedInput(t *testing.T) {
	const value = "{\"a\": 1}\n"
	dropped := droppedAt(t, value)
	for _, values := range []int{dropped - 1, dropped, dropped + 1} {
		input := strings.Repeat(value, values) + "ERROR something broke\n{\"b\": 2}"
		p := NewJsonParser(strings.NewReader(input), false)
		for range values {
			_, err := p.Parse()
			require.NoError(t, err)
		}

		_, err := p.Parse()
		require.Error(t, err)
		assert.Contains(t, err.Error(), fmt.Sprintf("on line %d.", values+1))

		text := p.Recover()
		require.NotNil(t, text)
		assert.Equal(t, "ERROR something broke", text.Value)

		node, err := p.Parse()
		require.NoError(t, err)
		assert.Equal(t, `{"b":2}`, node.String())
	}
}

func TestParser_ReleasesTheBufferOfALargeValue(t *testing.T) {
	large := `"` + strings.Repeat("x", 4*maxIdleBuffer) + `"`
	p := NewJsonParser(strings.NewReader(large+"\n1\n2\n"), false)

	node, err := p.Parse()
	require.NoError(t, err)
	require.Len(t, node.Value, len(large))
	require.Greater(t, cap(p.data), 4*maxIdleBuffer)

	for _, want := range []string{"1", "2"} {
		node, err = p.Parse()
		require.NoError(t, err)
		require.Equal(t, want, node.Value)
		assert.Less(t, cap(p.data), maxIdleBuffer)
	}
	_, err = p.Parse()
	require.Equal(t, io.EOF, err)
}
