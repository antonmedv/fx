package jsonx

import (
	"encoding/json"
	"io"
	"strings"
	"testing"

	"github.com/dop251/goja"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// dumpJS tells JS values apart that JSON.stringify writes the same: -0,
// NaN, undefined and big integers.
const dumpJS = `(function dump(v) {
	if (v === null) return 'null'
	if (v === undefined) return 'undefined'
	if (typeof v === 'number') return Object.is(v, -0) ? '-0' : String(v)
	if (typeof v === 'bigint') return String(v) + 'n'
	if (typeof v === 'string') return JSON.stringify(v)
	if (typeof v === 'boolean') return String(v)
	if (Array.isArray(v)) return '[' + v.map(dump).join(',') + ']'
	return '{' + Object.keys(v).map(k => JSON.stringify(k) + ':' + dump(v[k])).join(',') + '}'
})`

// readValues reads input to its end or first error with next, and returns
// the values read, then the error.
func readValues(t *testing.T, input string, strict bool, next func(p *JsonParser, vm *goja.Runtime) (goja.Value, error)) []string {
	t.Helper()
	saved := snippetWidth
	t.Cleanup(func() { snippetWidth = saved })
	snippetWidth = func() int { return 80 }

	vm := goja.New()
	dump, err := vm.RunString(dumpJS)
	require.NoError(t, err)
	call, ok := goja.AssertFunction(dump)
	require.True(t, ok)

	p := NewJsonParser(strings.NewReader(input), strict)
	var out []string
	for range 100 {
		value, err := next(p, vm)
		if err == io.EOF {
			return out
		}
		if err != nil {
			return append(out, "error: "+err.Error())
		}
		s, err := call(goja.Undefined(), value)
		require.NoError(t, err)
		out = append(out, s.String())
	}
	t.Fatal("reading did not end")
	return nil
}

func viaNodes(p *JsonParser, vm *goja.Runtime) (goja.Value, error) {
	node, err := p.Parse()
	if err != nil {
		return nil, err
	}
	return node.ToValue(vm)
}

func direct(p *JsonParser, vm *goja.Runtime) (goja.Value, error) {
	return p.ParseValue(vm)
}

func TestParseValue_SameAsParseAndToValue(t *testing.T) {
	inputs := []string{
		// Values.
		`null`, `true`, `false`, `0`, `-0`, `12`, `-12`, `1.5e3`, `1E-2`, `0.1`,
		`9007199254740991`, `9007199254740992`, `-9007199254740992`, `12345678901234567890`,
		`1e400`, `-1e400`,
		`""`, `"a\nb\u00e9\ud83d\ude00"`, `"日本語"`, `"a\/b"`,
		`[]`, `{}`, `[[]]`, `[{}]`, `{"a":[]}`,
		`[1,[2,[3,[4]]],{"a":[true,null]}]`,
		`{"a":{"b":{"c":null}},"d":"e"}`,
		`{"a":1,"a":2,"b":3}`,
		`{"__proto__":{"x":1},"ok":2,"d":{"__proto__":1,"__proto__":2}}`,
		`{"":1," ":2,"a b":3}`,
		"\ufeff[1]",
		// Whitespace, comments and trailing commas.
		" \t\r\n[ 1 , 2 ]\n", `{ "a" : 1 , "b" : [ ] }`,
		"/* c */ [1, // x\n 2 /* y */]", "// first\n{\"a\": /* in */ 1}",
		`[1,2,]`, `{"a":1,}`, `[1,]`, `[,]`, `{,}`,
		// Values that are not JSON.
		`NaN`, `nan`, `-NaN`, `Infinity`, `-Infinity`, `inf`, `-inf`, `INF`, `undefined`,
		`[undefined, NaN, -Infinity, 1]`, `{"a": undefined, "b": NaN}`,
		// Several values.
		`1 2 3`, "{\"a\":1}\n{\"a\":2}\n", `[1][2]`, `"a""b"`, `{}{}`, `1 x`, "[1]\n[2,\n", `null nul`,
		// Values the parser accepts that are not valid JSON.
		`"\g"`, `{"a":"\g"}`, `{"\g":1}`, `{"a":{"b c":["ok","\x1b"]}}`, "\"a\tb\"",
		`[1, {"k": [0, "\q"]}]`, `{"ok": 1, "a": {"\q": 1}}`, `{"\g":"\q"}`, "[1]\n[\"\\g\"]\n[3]",
		`{"a":["\g"],"b":}`, `["\g", x]`, `{"\g": [}`, `["\g", "\q", 1e999999999]`, `[["\g"], {"\q": 1}`,
		`{"a": "\g", "a": 1, "__proto__": "\q"}`, `["\g"`, `["\g",]`, `{"k":"\g",}`,
		`{"a": "\g", "\q": 1}`, `{"\g": 1, "\q": 2}`, `[{"a": ["\g"], "\q": 1}, "\h"]`,
		// Syntax errors.
		``, ` `, `{`, `[`, `[1,`, `{"a"`, `{"a" 1}`, `{"a":}`, `{"a":1 "b":2}`, `[1 2]`, `{a:1}`, `{1:2}`,
		`tru`, `truex`, `nul`, `nulll`, `fals`, `undefine`, `Infinit`, `infx`, `nax`, `Nan1`,
		`-`, `-x`, `1.`, `1e`, `1e+`, `-1.x`, `01`, `"abc`, `"a\`, `/* x`, `/x`, `]`, `}`, `,`, `:`, `é`,
		`[1,[2,{"a":[3,}]]]`,
		strings.Repeat("[", MaxNesting+1),
		strings.Repeat(`{"a":`, MaxNesting+1),
		strings.Repeat("[", 300) + strings.Repeat("]", 300),
	}
	for _, strict := range []bool{false, true} {
		for _, input := range inputs {
			want := readValues(t, input, strict, viaNodes)
			got := readValues(t, input, strict, direct)
			name := input
			if len(name) > 40 {
				name = name[:40] + "…"
			}
			assert.Equal(t, want, got, "strict=%v input=%q", strict, name)
		}
	}
}

func TestParseValue_Values(t *testing.T) {
	got := readValues(t, `{"a":[1,-2,2.5,"s",true,null,12345678901234567890],"b":{"c":NaN}} [undefined]`, false, direct)
	assert.Equal(t, []string{
		`{"a":[1,-2,2.5,"s",true,null,12345678901234567890n],"b":{"c":NaN}}`,
		`[undefined]`,
	}, got)
}

func TestParseValue_NegativeZero(t *testing.T) {
	got := readValues(t, `[0,-0,-0.0,-0e0]`, true, direct)
	assert.Equal(t, []string{`[0,-0,-0,-0]`}, got)
}

func TestParseValue_BuildsNoNodes(t *testing.T) {
	p := NewJsonParser(strings.NewReader(`{"a":[1,2,{"b":"c"}],"d":null} [true]`), false)
	vm := goja.New()
	for range 2 {
		_, err := p.ParseValue(vm)
		require.NoError(t, err)
	}
	// Every node takes a line number.
	assert.EqualValues(t, 1, p.lineNumber)

	_, err := p.ParseValue(vm)
	assert.Equal(t, io.EOF, err)
}

// A syntax error comes before a value that is not valid JSON, also when
// it is after it: Parse finds it before ToValue runs.
func TestParseValue_SyntaxErrorAfterInvalidValue(t *testing.T) {
	got := readValues(t, `{"a":["\g"],"b":}`, false, direct)
	require.Len(t, got, 1)
	assert.Contains(t, got[0], "Unexpected character '}' on line 1.")
}

func TestParseValue_ReadsOnAfterInvalidValue(t *testing.T) {
	p := NewJsonParser(strings.NewReader(`[[["\g"], 1], {"k": "\q"}] [1] {"a": 2}`), false)
	vm := goja.New()
	_, err := p.ParseValue(vm)
	require.EqualError(t, err, `Invalid JSON string "\g" at [0][0][0]`)

	for _, want := range []string{`[1]`, `{"a":2}`} {
		value, err := p.ParseValue(vm)
		require.NoError(t, err)
		got, err := json.Marshal(value.Export())
		require.NoError(t, err)
		assert.Equal(t, want, string(got))
	}
	_, err = p.ParseValue(vm)
	assert.Equal(t, io.EOF, err)
}

// As after Parse, the text recovered starts after an invalid value.
func TestParseValue_RecoverAfterInvalidValue(t *testing.T) {
	recovered := func(next func(p *JsonParser, vm *goja.Runtime) (goja.Value, error)) string {
		p := NewJsonParser(strings.NewReader(`["\g"] rest`+"\n"+`[1]`), false)
		_, err := next(p, goja.New())
		require.EqualError(t, err, `Invalid JSON string "\g" at [0]`)
		return p.Recover().Value
	}
	assert.Equal(t, " rest", recovered(direct))
	assert.Equal(t, recovered(viaNodes), recovered(direct))
}

func TestParseValue_DropsParsedInput(t *testing.T) {
	const count = 20_000
	p := NewJsonParser(strings.NewReader(strings.Repeat("{\"id\": 1, \"name\": \"user\"}\n", count)), false)
	vm := goja.New()
	held := 0
	for range count {
		_, err := p.ParseValue(vm)
		require.NoError(t, err)
		held = max(held, len(p.data))
	}
	assert.Less(t, held, 2*compactAfter)
}
