package engine

import (
	"strings"
	"testing"

	"github.com/mattn/go-runewidth"
	"github.com/stretchr/testify/require"
)

const family = "\U0001F468\u200d\U0001F469\u200d\U0001F467\u200d\U0001F466" // one glyph, two columns

func TestTrimLeft(t *testing.T) {
	tests := []struct {
		s    string
		ctx  int
		want string
	}{
		{"", 0, ""},
		{"abc", 3, "abc"},
		{"abcdef", 4, "…def"},
		{"abcdef", 1, "…"},
		{"abcdef", 0, "…"},
		{"日本語テキスト", 6, "…スト"},
		{"日本語テキスト", 5, "…スト"},
		{strings.Repeat(family, 5), 7, "…" + strings.Repeat(family, 3)},
		{strings.Repeat("\u0915\u094d\u0937", 5), 7, "…" + strings.Repeat("\u0915\u094d\u0937", 3)},
	}
	for _, tt := range tests {
		got := trimLeft(tt.s, tt.ctx)
		require.Equalf(t, tt.want, got, "trimLeft(%q, %d)", tt.s, tt.ctx)
		if tt.ctx > 0 {
			require.LessOrEqual(t, runewidth.StringWidth(got), tt.ctx)
		}
	}
}

func TestTrimRight(t *testing.T) {
	tests := []struct {
		s    string
		ctx  int
		want string
	}{
		{"", 0, ""},
		{"abc", 3, "abc"},
		{"abcdef", 4, "abc…"},
		{"abcdef", 1, "…"},
		{"abcdef", 0, "…"},
		{"日本語テキスト", 6, "日本…"},
		{"日本語テキスト", 5, "日本…"},
		{strings.Repeat(family, 5), 7, strings.Repeat(family, 3) + "…"},
		{strings.Repeat("\u0915\u094d\u0937", 5), 7, strings.Repeat("\u0915\u094d\u0937", 3) + "…"},
	}
	for _, tt := range tests {
		got := trimRight(tt.s, tt.ctx)
		require.Equalf(t, tt.want, got, "trimRight(%q, %d)", tt.s, tt.ctx)
		if tt.ctx > 0 {
			require.LessOrEqual(t, runewidth.StringWidth(got), tt.ctx)
		}
	}
}
