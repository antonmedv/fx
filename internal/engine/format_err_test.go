package engine

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/require"

	"github.com/antonmedv/fx/internal/termwidth"
)

const (
	family   = "\U0001F468\u200d\U0001F469\u200d\U0001F467\u200d\U0001F466" // one glyph: 8 cells by rune, 2 as a cluster
	conjunct = "\u0915\u094d\u0937"                                         // क्ष: 2 cells by rune, 1 as a cluster
)

type trimCase struct {
	method ansi.Method
	s      string
	ctx    int
	want   string
}

func runTrim(t *testing.T, name string, trim func(string, int) string, tests []trimCase) {
	t.Helper()
	t.Cleanup(func() { termwidth.SetMethod(ansi.WcWidth) })
	for _, tt := range tests {
		termwidth.SetMethod(tt.method)
		got := trim(tt.s, tt.ctx)
		require.Equalf(t, tt.want, got, "%s(%q, %d) with method %d", name, tt.s, tt.ctx, tt.method)
		if tt.ctx > 0 {
			require.LessOrEqual(t, tt.method.StringWidth(got), tt.ctx)
		}
	}
}

func TestTrimLeft(t *testing.T) {
	wc, gr := ansi.WcWidth, ansi.GraphemeWidth
	runTrim(t, "trimLeft", trimLeft, []trimCase{
		{wc, "", 0, ""},
		{wc, "abc", 3, "abc"},
		{wc, "abcdef", 4, "…def"},
		{wc, "abcdef", 1, "…"},
		{wc, "abcdef", 0, "…"},
		{wc, "日本語テキスト", 6, "…スト"},
		{wc, "日本語テキスト", 5, "…スト"},
		{wc, "éééééé", 4, "…ééé"},
		{wc, strings.Repeat(family, 5), 17, "…" + strings.Repeat(family, 2)},
		{gr, strings.Repeat(family, 5), 7, "…" + strings.Repeat(family, 3)},
		{wc, strings.Repeat(conjunct, 5), 7, "…" + strings.Repeat(conjunct, 3)},
		{gr, strings.Repeat(conjunct, 10), 7, "…" + strings.Repeat(conjunct, 6)},
	})
}

func TestTrimRight(t *testing.T) {
	wc, gr := ansi.WcWidth, ansi.GraphemeWidth
	runTrim(t, "trimRight", trimRight, []trimCase{
		{wc, "", 0, ""},
		{wc, "abc", 3, "abc"},
		{wc, "abcdef", 4, "abc…"},
		{wc, "abcdef", 1, "…"},
		{wc, "abcdef", 0, "…"},
		{wc, "日本語テキスト", 6, "日本…"},
		{wc, "日本語テキスト", 5, "日本…"},
		{wc, "éééééé", 4, "ééé…"},
		{wc, strings.Repeat(family, 5), 17, strings.Repeat(family, 2) + "…"},
		{gr, strings.Repeat(family, 5), 7, strings.Repeat(family, 3) + "…"},
		{wc, strings.Repeat(conjunct, 5), 7, strings.Repeat(conjunct, 3) + "…"},
		{gr, strings.Repeat(conjunct, 10), 7, strings.Repeat(conjunct, 6) + "…"},
	})
}
