package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestOutputNotToATerminal checks what is written to a pipe or a file.
func TestOutputNotToATerminal(t *testing.T) {
	const values = `{"a": [1, {"b": "c"}], "d": null}` + "\n" + `[true]`
	tests := []struct {
		name  string
		input string
		arg   string
		want  string
	}{
		{
			name:  "values are printed without colors",
			input: values,
			arg:   ".",
			want:  "{\n  \"a\": [\n    1,\n    {\n      \"b\": \"c\"\n    }\n  ],\n  \"d\": null\n}\n[\n  true\n]\n",
		},
		{
			name:  "a query result as well",
			input: values,
			arg:   "x => x.a ?? x",
			want:  "[\n  1,\n  {\n    \"b\": \"c\"\n  }\n]\n[\n  true\n]\n",
		},
		{
			name:  "colors of println are stripped",
			input: values,
			arg:   `x => (println("\x1b[31mred\x1b[0m"), x.length ?? 0)`,
			want:  "red\n0\nred\n1\n",
		},
		{
			// Not valid JSON, but read: nothing of the string is lost.
			name:  "a string is written as it is in the input",
			input: "{\"s\": \"a\tb\x1b[31mc\"}",
			arg:   ".",
			want:  "{\n  \"s\": \"a\tb\x1b[31mc\"\n}\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			file := filepath.Join(t.TempDir(), "t.json")
			require.NoError(t, os.WriteFile(file, []byte(tt.input), 0o644))

			stdout, stderr, exitCode := runFxArgs(t, file, tt.arg)
			assert.Equal(t, tt.want, stdout)
			assert.Empty(t, stderr)
			assert.Zero(t, exitCode)
		})
	}
}
