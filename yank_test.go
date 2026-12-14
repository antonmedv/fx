package main

import (
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/require"
)

func TestYank_SendsOSC52(t *testing.T) {
	m := newQueryModel(t, `{"a": "b"}`)
	m.sshSession = true // keeps the test off this machine's clipboard

	m.Update(press("y"))
	require.True(t, m.yank)

	_, cmd := m.Update(press("y"))
	require.False(t, m.yank)
	require.NotNil(t, cmd, "OSC52 command")
	require.NotNil(t, cmd())
}

func TestYank_PathQuotes(t *testing.T) {
	const doubleQuoted = `.items[0]["a'\\\"\/\n"].value`
	for _, tt := range []struct {
		name  string
		style string
		want  string
	}{
		{"default", "", doubleQuoted},
		{"double", "double", doubleQuoted},
		{"single", "single", `.items[0]['a\'\\"/\n'].value`},
		{"unknown", "unknown", doubleQuoted},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("FX_PATH_QUOTES", tt.style)
			m := newQueryModel(t, `{"items":[{"a'\\\"\/\n":{"value":1}}]}`)
			m.sshSession = true
			for range 4 {
				m.Update(press("j"))
			}

			m.Update(press("y"))
			_, cmd := m.Update(press("p"))
			require.NotNil(t, cmd)
			require.Equal(t, tea.SetClipboard(tt.want)(), cmd())
		})
	}
}
