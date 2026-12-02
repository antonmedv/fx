package termwidth

import (
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/require"
)

var methods = []ansi.Method{ansi.WcWidth, ansi.GraphemeWidth}

// TestWideAlone checks the fast path in Cluster against ansi, which the
// renderer uses: every rune wideAlone accepts is two cells and a cluster of
// its own before ASCII and before any rune wideAlone accepts.
func TestWideAlone(t *testing.T) {
	var accepted []rune
	for r := rune(0); r <= 0xffff; r++ {
		if wideAlone(r) {
			accepted = append(accepted, r)
		}
	}
	require.NotEmpty(t, accepted)

	// The next runes: ASCII, and the first and last rune of every range.
	nexts := []string{"", "a", " ", "1", "~"}
	for i, r := range accepted {
		if i == 0 || accepted[i-1] != r-1 || i == len(accepted)-1 || accepted[i+1] != r+1 {
			nexts = append(nexts, string(r))
		}
	}
	for _, m := range methods {
		for _, r := range accepted {
			for _, next := range nexts {
				cluster, width := ansi.FirstGraphemeCluster(string(r)+next, m)
				if cluster != string(r) || width != 2 {
					t.Fatalf("method %d: %U before %q: ansi gives cluster %q of width %d", m, r, next, cluster, width)
				}
			}
		}
	}
}

// TestCluster checks Cluster against ansi on mixed text, fast path or not.
func TestCluster(t *testing.T) {
	t.Cleanup(func() { SetMethod(ansi.WcWidth) })
	for _, m := range methods {
		SetMethod(m)
		for _, s := range []string{
			"abc", "a\u0301", "日本語", "日\u0301", "日\ufe0f", "が", "か\u3099",
			"한국어", "\u1100\u1161\u11a8", "가\u11a8", "\U0001F468\u200d\U0001F469\u200d\U0001F467\u200d\U0001F466",
			"\U0001F1EF\U0001F1F5", "\u2764\ufe0f", "\u0915\u094d\u0937", "ｱｲｳ", "ｶﾞ", "ＡＢＣ", "\u3000\u3001",
		} {
			for i := 0; i < len(s); {
				got, gw := Cluster(s[i:])
				want, ww := ansi.FirstGraphemeCluster(s[i:], m)
				require.Equalf(t, want, got, "method %d: %q at %d", m, s, i)
				require.Equalf(t, ww, gw, "method %d: %q at %d", m, s, i)
				i += len(got)
			}
		}
	}
}
