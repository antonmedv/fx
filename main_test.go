package main

import (
	"bytes"
	"io"
	"os"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/exp/teatest/v2"
	"github.com/stretchr/testify/require"

	"github.com/antonmedv/fx/internal/jsonx"
)

type options struct {
	showSizes       bool
	showLineNumbers bool
	height          int // terminal rows; 0 means 40
}

func prepare(t *testing.T, opts ...options) *teatest.TestModel {
	file, err := os.Open("testdata/example.json")
	require.NoError(t, err)

	json, err := io.ReadAll(file)
	require.NoError(t, err)

	head, err := jsonx.Parse(json)
	require.NoError(t, err)

	m := &model{
		viewState: viewState{
			top:        head,
			head:       head,
			bottom:     head,
			totalLines: int(head.Bottom().LineNumber),
			search:     newSearch(),
		},
		eof:          true,
		wrap:         true,
		showCursor:   true,
		searchInput:  newInput(),
		commandInput: newInput(),
	}

	height := 40
	if len(opts) > 0 {
		m.showSizes = opts[0].showSizes
		m.showLineNumbers = opts[0].showLineNumbers
		if opts[0].height > 0 {
			height = opts[0].height
		}
	}

	tm := teatest.NewTestModel(
		t, m,
		teatest.WithInitialTermSize(80, height),
		teatest.WithProgramOptions(
			tea.WithColorProfile(colorprofile.ANSI),
			// The renderer picks cursor moves by TERM; pin it so the golden
			// files match on CI, where TERM is unset.
			tea.WithEnvironment([]string{"TERM=xterm-256color"}),
		),
	)
	return tm
}

func read(t *testing.T, tm *teatest.TestModel) []byte {
	var out []byte
	teatest.WaitFor(t,
		tm.Output(),
		func(b []byte) bool {
			out = b
			return bytes.Contains(b, []byte("{"))
		},
		teatest.WithCheckInterval(time.Millisecond*100),
		teatest.WithDuration(time.Second),
	)
	return out
}

func TestOutput(t *testing.T) {
	tm := prepare(t)

	teatest.RequireEqualOutput(t, read(t, tm))

	tm.Send(press("q"))
	tm.WaitFinished(t, teatest.WithFinalTimeout(time.Second))
}

// TestCursorValueDecodesJsonEscapesInWrappedArrayString verifies that preview
// and print decode JSON string escapes even after the viewer wraps an array item.
func TestCursorValueDecodesJsonEscapesInWrappedArrayString(t *testing.T) {
	head, err := jsonx.Parse([]byte(`["before\ud83d\udd55\nsecond line after"]`))
	require.NoError(t, err)

	jsonx.Wrap(head, 12)
	require.NotNil(t, head.Next)
	require.NotNil(t, head.Next.ChunkEnd)

	m := &model{
		viewState: viewState{
			head:   head,
			cursor: 1,
		},
	}
	require.Equal(t, "before\U0001F555\nsecond line after", m.cursorValue())

	m.cursor = 2
	require.Equal(t, "before\U0001F555\nsecond line after", m.cursorValue())
}

func TestNavigation(t *testing.T) {
	tm := prepare(t)

	tm.Send(press("down"))
	tm.Send(press("down"))
	tm.Send(press("down"))
	teatest.RequireEqualOutput(t, read(t, tm))

	tm.Send(press("q"))
	tm.WaitFinished(t, teatest.WithFinalTimeout(time.Second))
}

func TestCollapseRecursive(t *testing.T) {
	tm := prepare(t)

	tm.Send(press("shift+left"))
	teatest.RequireEqualOutput(t, read(t, tm))

	tm.Send(press("q"))
	tm.WaitFinished(t, teatest.WithFinalTimeout(time.Second))
}

func TestCollapseRecursiveWithSizes(t *testing.T) {
	tm := prepare(t, options{showSizes: true})

	tm.Send(press("shift+left"))
	teatest.RequireEqualOutput(t, read(t, tm))

	tm.Send(press("q"))
	tm.WaitFinished(t, teatest.WithFinalTimeout(time.Second))
}

func TestGotoRefThroughArray(t *testing.T) {
	const doc = `{"$ref":"#/$defs/0/anyOf/1/title","$defs":{"0":{"anyOf":[{"title":"first"},{"title":"second"}]}}}`
	for _, event := range []tea.Msg{press("ctrl+g"), tea.MouseClickMsg{Button: tea.MouseLeft, Y: 1}} {
		m := newQueryModel(t, doc)
		m.top.FindByPath([]any{"$defs", "0", "anyOf"}).Collapse()
		m.Update(press("j"))
		m.Update(event)
		require.Equal(t, "second", m.cursorValue())
	}
}

func TestGotoRefInvalidPath(t *testing.T) {
	for _, ref := range []string{"#/items/01", "#/items/+1", "#/items/-1", "#/items/2", "#/items/0/other", "#/value/other"} {
		m := newQueryModel(t, `{"$ref":"`+ref+`","items":[0,1],"value":0,"other":"sibling"}`)
		m.Update(press("j"))
		m.Update(press("ctrl+g"))
		require.Equal(t, ref, m.cursorValue())
	}
}
