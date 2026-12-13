package yaml

import (
	"bytes"
	"encoding/json"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// compact removes the whitespace goccy puts inside each JSON document.
func compact(t *testing.T, b []byte) string {
	t.Helper()
	var lines []string
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		var buf bytes.Buffer
		require.NoError(t, json.Compact(&buf, []byte(line)))
		lines = append(lines, buf.String())
	}
	return strings.Join(lines, "\n")
}

func TestToJSON(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{"object keeps order", "zebra: 1\nalpha: 2\n", `{"zebra":1,"alpha":2}`},
		{"nested", "a:\n  b: [1, 2]\n  c: x\n", `{"a":{"b":[1,2],"c":"x"}}`},
		{"stream", "a: 1\n---\nb: 2\n", "{\"a\":1}\n{\"b\":2}"},
		{"empty", "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ToJSON([]byte(tt.in))
			require.NoError(t, err)
			if tt.want == "" {
				require.Empty(t, got)
				return
			}
			require.Equal(t, tt.want, compact(t, got))
		})
	}
}

func TestToJSON_Invalid(t *testing.T) {
	_, err := ToJSON([]byte("a: [1"))
	require.Error(t, err)
}

func TestToJSON_Specials(t *testing.T) {
	got, err := ToJSON([]byte("a: .inf\nb: [-.Inf, .NaN, 1.5]\nc: {d: .nan}\n"))
	require.NoError(t, err)
	require.Equal(t, "{\"a\": Infinity, \"b\": [-Infinity, NaN, 1.5], \"c\": {\"d\": NaN}}\n", string(got))
}

func TestToJSON_Numbers(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{"int64", "a: 9223372036854775807", `{"a":9223372036854775807}`},
		{"over uint64", "a: 18446744073709551616", `{"a":18446744073709551616}`},
		{"under int64", "a: -9223372036854775809", `{"a":-9223372036854775809}`},
		{"big hex", "a: 0x1FFFFFFFFFFFFFFFFF", `{"a":590295810358705651711}`},
		{"quoted big", `a: "18446744073709551616"`, `{"a":"18446744073709551616"}`},
		{"octal", "a: 01234", `{"a":668}`},
		{"exponent", "a: [1e3, 2e-4, -1E+3, +1e3]", `{"a":[1e3,2e-4,-1E+3,1e3]}`},
		{"exponent leading zero", "a: [01e3, +001E2, -003e-2, 000e3, -00E+1]", `{"a":[1e3,1E2,-3e-2,0e3,-0E+1]}`},
		{"exponent over uint64 with leading zero", "a: 018446744073709551617e0", `{"a":18446744073709551617e0}`},
		{"quoted exponent", "a: '1e3'", `{"a":"1e3"}`},
		{"float", "a: [1.0, 1.5e3, 0.1]", `{"a":[1.0,1500.0,0.1]}`},
		{"not a number", "a: [1e, e3, 1_e3, 0x]", `{"a":["1e","e3","1_e3","0x"]}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ToJSON([]byte(tt.in))
			require.NoError(t, err)
			require.Equal(t, tt.want, compactNumbers(t, got))
		})
	}
}

// compactNumbers removes the whitespace goccy-style output has, keeping
// numbers as written, which json.Compact would check against JSON's syntax.
func compactNumbers(t *testing.T, b []byte) string {
	t.Helper()
	s := strings.TrimSpace(string(b))
	s = strings.ReplaceAll(s, ": ", ":")
	return strings.ReplaceAll(s, ", ", ",")
}

func TestToJSON_SpecialKeys(t *testing.T) {
	got, err := ToJSON([]byte(".inf: a\n-.inf: b\n.nan: c\n1: d\n1.5: e\ntrue: f\n~: g\n"))
	require.NoError(t, err)
	require.Equal(t, `{"Infinity":"a","-Infinity":"b","NaN":"c","1":"d","1.5":"e","true":"f","null":"g"}`, compact(t, got))
}

func TestToJSON_Escapes(t *testing.T) {
	// goyaml writes these with YAML escapes JSON lacks (\x, \a, \v and
	// \U); the others check that what JSON has is left as it is.
	for _, s := range []string{
		"\x00", "\x01", "\a", "\v", "\x1b", "\x7f", "\u0085", " ",
		"\U000E0001", "\U000F0000", "\U0010FFFF",
		`\x41`, `\\`, `"`, "\t\n", "é👋",
	} {
		t.Run(strconv.QuoteToASCII(s), func(t *testing.T) {
			text := "a" + s + "b"
			// Go's escapes are also YAML's, in a double-quoted scalar.
			quoted := strconv.Quote(text)
			in := []byte(quoted + ": " + quoted)

			for _, convert := range []func([]byte) ([]byte, error){ToJSON, DocumentToJSON} {
				out, err := convert(in)
				require.NoError(t, err)
				var got map[string]string
				require.NoError(t, json.Unmarshal(out, &got), string(out))
				require.Equal(t, map[string]string{text: text}, got)
			}
		})
	}
}

func TestToJSON_MergeKeys(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{
			"own key after merge wins",
			"base: &b {a: 1, b: 2}\nx:\n  <<: *b\n  a: 3\n",
			`{"base":{"a":1,"b":2},"x":{"a":3,"b":2}}`,
		},
		{
			"own key before merge wins",
			"base: &b {a: 1, b: 2}\nx:\n  a: 3\n  <<: *b\n",
			`{"base":{"a":1,"b":2},"x":{"a":3,"b":2}}`,
		},
		{
			"earlier merged mapping wins",
			"p: &p {a: 1}\nq: &q {a: 2, b: 2}\nx:\n  <<: [*p, *q]\n",
			`{"p":{"a":1},"q":{"a":2,"b":2},"x":{"a":1,"b":2}}`,
		},
		{
			"nested merge",
			"p: &p {a: 1, b: 1}\nq: &q {<<: *p, b: 2}\nx: {<<: *q, c: 3}\n",
			`{"p":{"a":1,"b":1},"q":{"a":1,"b":2},"x":{"a":1,"b":2,"c":3}}`,
		},
		{
			"inline mapping",
			"x: {<<: {a: 1}, b: 2}\n",
			`{"x":{"a":1,"b":2}}`,
		},
		{
			"merged value is not deep",
			"p: &p {d: {a: 1}}\nx: {<<: *p, d: {b: 2}}\n",
			`{"p":{"d":{"a":1}},"x":{"d":{"b":2}}}`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ToJSON([]byte(tt.in))
			require.NoError(t, err)
			require.Equal(t, tt.want, compact(t, got))
		})
	}
}

func TestToJSON_MergeErrors(t *testing.T) {
	for _, in := range []string{
		"x: {<<: 1}\n",
		"a: &a 1\nx: {<<: *a}\n",
		"x: {<<: *nope}\n",
	} {
		_, err := ToJSON([]byte(in))
		require.Error(t, err, in)
	}
	// Itself, inside its own value, fails at once, as in goyaml.
	for _, in := range []string{"x: &a {<<: *a}\n", "a: &a {b: {<<: *a}}\n"} {
		_, err := ToJSON([]byte(in))
		require.ErrorContains(t, err, "cannot find anchor by alias name a", in)
	}
}

func TestToJSON_Anchors(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{"alias", "a: &x [1, 2]\nb: *x\n", `{"a":[1,2],"b":[1,2]}`},
		{"alias key", "a: &k key\n*k : v\n", `{"a":"key","key":"v"}`},
		{"tag before anchor", "!!str &a1 foo: !!str bar\n&a2 baz: *a1\n", `{"foo":"bar","baz":"foo"}`},
		{"tagged anchor value", "a: !!int &n '7'\nb: *n\n", `{"a":7,"b":7}`},
		{"itself", "a: &x [1, *x]\n", `{"a":[1,null]}`},
		{
			"redefined",
			"a: &y [&x 1]\nb: &x 2\nc: *y\nd: *x\n",
			`{"a":[1],"b":2,"c":[1],"d":2}`,
		},
		{
			"redefined inside",
			"a: &x [1]\nb: &y [*x, &x 2, *x]\nc: *y\n",
			`{"a":[1],"b":[[1],2,2],"c":[[1],2,2]}`,
		},
		{
			"redefined after merge",
			"p: &p {a: &x 1}\nq: &x 2\nr: {<<: *p}\ns: *x\n",
			`{"p":{"a":1},"q":2,"r":{"a":1},"s":2}`,
		},
		{"type tag on alias", "a: &n \"7\"\nb: !!int *n\nc: !!str *n\n", `{"a":"7","b":7,"c":"7"}`},
		{"str tag on alias", "a: &b 1\nc: !!str *b\n", `{"a":1,"c":"1"}`},
		{"complex key with alias", "b: &v 1\nm: &k [*v]\n? *k\n: x\n", `{"b":1,"m":[1],"[1]":"x"}`},
		{"anchored key as value", "&k a: 1\nb: *k\n", `{"a":1,"b":"a"}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ToJSON([]byte(tt.in))
			require.NoError(t, err)
			require.Equal(t, tt.want, compact(t, got))
		})
	}
}

func TestToJSON_UnknownAlias(t *testing.T) {
	_, err := ToJSON([]byte("a: *nope\n"))
	require.ErrorContains(t, err, `could not find alias "nope"`)
}

func TestToJSON_Tags(t *testing.T) {
	got, err := ToJSON([]byte("- !!str 1.50\n- !!int '7'\n- !!float 1\n- !!bool yes\n- !!binary aGk=\n- !!timestamp 2001-12-14\n- !custom x\n- !!null x\n- !!str\n"))
	require.NoError(t, err)
	require.Equal(t, `["1.50",7,1.0,true,[104,105],"2001-12-14T00:00:00Z","x",null,""]`, compactNumbers(t, got))
}

func TestToJSON_Documents(t *testing.T) {
	got, err := ToJSON([]byte("a: 1\n---\n~\n---\nb: 2\n"))
	require.NoError(t, err)
	require.Equal(t, "{\"a\": 1}\nnull\n{\"b\": 2}\n", string(got))
}

func TestDocumentToJSON(t *testing.T) {
	got, err := DocumentToJSON([]byte("---\na: 18446744073709551616\n---\nb: 2\n"))
	require.NoError(t, err)
	require.Equal(t, "{\"a\": 18446744073709551616}\n", string(got))

	got, err = DocumentToJSON([]byte(""))
	require.NoError(t, err)
	require.Equal(t, "null\n", string(got))
}

func TestToJSON_Depth(t *testing.T) {
	in := strings.Repeat("[", maxDepth+1) + strings.Repeat("]", maxDepth+1)
	_, err := ToJSON([]byte(in))
	require.Error(t, err)
}
