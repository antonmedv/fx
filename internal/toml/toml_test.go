package toml

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/stretchr/testify/require"
)

// helper: compare JSON as exact bytes
func assertJSONBytesEqual(t *testing.T, got []byte, want string) {
	t.Helper()
	require.Equal(t, want, string(got), "unexpected JSON")
}

// helper: compare JSON by unmarshalling into interface{} (order-insensitive for objects)
func assertJSONStructEqual(t *testing.T, got []byte, want string) {
	t.Helper()
	var g any
	var w any
	require.NoErrorf(t, json.Unmarshal(got, &g), "json.Unmarshal(got) failed; json: %s", string(got))
	require.NoErrorf(t, json.Unmarshal([]byte(want), &w), "json.Unmarshal(want) failed; json: %s", want)
	if !reflect.DeepEqual(g, w) {
		gb, _ := json.Marshal(g)
		wb, _ := json.Marshal(w)
		require.Equal(t, string(wb), string(gb), "JSON structures differ")
	}
}

func TestToJSON_SimpleScalars(t *testing.T) {
	in := []byte(`a = 1
b = "x"
c = true
`)
	got, err := ToJSON(in)
	require.NoError(t, err)
	assertJSONBytesEqual(t, got, `{"a":1,"b":"x","c":true}`)
}

func TestToJSON_NestedTable(t *testing.T) {
	in := []byte(`[a]
b = 1
`)
	got, err := ToJSON(in)
	require.NoError(t, err)
	assertJSONBytesEqual(t, got, `{"a":{"b":1}}`)
}

func TestToJSON_DottedKeys(t *testing.T) {
	in := []byte(`a.b.c = 2
a.b.d = 3
`)
	got, err := ToJSON(in)
	require.NoError(t, err)
	assertJSONBytesEqual(t, got, `{"a":{"b":{"c":2,"d":3}}}`)
}

func TestToJSON_ArraysAndInlineTables(t *testing.T) {
	in := []byte(`arr = [1, 2, "x"]
obj = { b = 1, c = 2 }
`)
	got, err := ToJSON(in)
	require.NoError(t, err)
	// Inline table fields are sorted.
	assertJSONBytesEqual(t, got, `{"arr":[1,2,"x"],"obj":{"b":1,"c":2}}`)
}

func TestToJSON_InlineTableSorted(t *testing.T) {
	in := []byte(`t = { b = 1, a = { d = 2, c = 3 } }
`)
	got, err := ToJSON(in)
	require.NoError(t, err)
	assertJSONBytesEqual(t, got, `{"t":{"a":{"c":3,"d":2},"b":1}}`)
}

func TestToJSON_Invalid(t *testing.T) {
	_, err := ToJSON([]byte("a = [1"))
	require.Error(t, err)
}

func TestToJSON_ArraysOfTables(t *testing.T) {
	in := []byte(`[[fruit]]
name = "apple"
[fruit.variety]
name = "red delicious"

[[fruit]]
name = "banana"
`)
	got, err := ToJSON(in)
	require.NoError(t, err)
	assertJSONStructEqual(t, got, `{
		"fruit": [
			{"name":"apple","variety":{"name":"red delicious"}},
			{"name":"banana"}
		]
	}`)
}

func TestToJSON_NestedAOT(t *testing.T) {
	in := []byte(`[a]
[[a.b]]
x = 1
[[a.b]]
x = 2
`)
	got, err := ToJSON(in)
	require.NoError(t, err)
	assertJSONStructEqual(t, got, `{"a":{"b":[{"x":1},{"x":2}]}}`)
}

func TestToJSON_NestedAOTInEveryParentElement(t *testing.T) {
	// The example from the TOML spec: every [[fruits]] element starts its
	// own [[fruits.varieties]] array.
	in := []byte(`[[fruits]]
name = "apple"

[[fruits.varieties]]
name = "red delicious"

[[fruits.varieties]]
name = "granny smith"

[[fruits]]
name = "banana"

[[fruits.varieties]]
name = "plantain"
`)
	got, err := ToJSON(in)
	require.NoError(t, err)
	assertJSONBytesEqual(t, got, `{"fruits":[{"name":"apple","varieties":[{"name":"red delicious"},{"name":"granny smith"}]},{"name":"banana","varieties":[{"name":"plantain"}]}]}`)
}

func TestToJSON_DeeplyNestedAOT(t *testing.T) {
	in := []byte(`[[a]]
[a.b]
[[a.b.c]]
x = 1
[[a.b.c]]
x = 2

[[a]]
[a.b]
[[a.b.c]]
x = 3
`)
	got, err := ToJSON(in)
	require.NoError(t, err)
	assertJSONBytesEqual(t, got, `{"a":[{"b":{"c":[{"x":1},{"x":2}]}},{"b":{"c":[{"x":3}]}}]}`)
}

func TestToJSON_AOTWithDotInQuotedKey(t *testing.T) {
	in := []byte(`[["a.b"]]
x = 1

[a]
[[a.b]]
y = 2

[["a.b"]]
x = 3
`)
	got, err := ToJSON(in)
	require.NoError(t, err)
	assertJSONBytesEqual(t, got, `{"a.b":[{"x":1},{"x":3}],"a":{"b":[{"y":2}]}}`)
}

func TestToJSON_NestedAOTThenTableInNextParent(t *testing.T) {
	in := []byte(`[[parent]]
[[parent.child]]
x = 1

[[parent]]
[parent.child]
x = 9
`)
	got, err := ToJSON(in)
	require.NoError(t, err)
	assertJSONBytesEqual(t, got, `{"parent":[{"child":[{"x":1}]},{"child":{"x":9}}]}`)
}

func TestToJSON_NestedTableThenAOTInNextParent(t *testing.T) {
	in := []byte(`[[parent]]
[parent.child]
x = 1

[[parent]]
[[parent.child]]
x = 2
[[parent.child]]
x = 3
`)
	got, err := ToJSON(in)
	require.NoError(t, err)
	assertJSONBytesEqual(t, got, `{"parent":[{"child":{"x":1}},{"child":[{"x":2},{"x":3}]}]}`)
}

func TestToJSON_NestedAOTMissingInMiddleParent(t *testing.T) {
	in := []byte(`[[a]]
n = 1
[[a.b]]
x = 1

[[a]]
n = 2

[[a]]
n = 3
[[a.b]]
x = 3
`)
	got, err := ToJSON(in)
	require.NoError(t, err)
	assertJSONBytesEqual(t, got, `{"a":[{"n":1,"b":[{"x":1}]},{"n":2},{"n":3,"b":[{"x":3}]}]}`)
}

func TestToJSON_ThreeLevelAOTResetAtMiddleLevel(t *testing.T) {
	in := []byte(`[[a]]
[[a.b]]
[[a.b.c]]
x = 1
[[a.b.c]]
x = 2

[[a.b]]
[[a.b.c]]
x = 3

[[a]]
[[a.b]]
[[a.b.c]]
x = 4
`)
	got, err := ToJSON(in)
	require.NoError(t, err)
	assertJSONBytesEqual(t, got, `{"a":[{"b":[{"c":[{"x":1},{"x":2}]},{"c":[{"x":3}]}]},{"b":[{"c":[{"x":4}]}]}]}`)
}

func TestToJSON_AOTResetKeepsSiblingWithSharedPrefix(t *testing.T) {
	// Starting a new [[a]] element must not reset arrays under "ab".
	in := []byte(`[[ab]]
[[ab.c]]
x = 1

[[a]]
y = 1

[[ab.c]]
x = 2
`)
	got, err := ToJSON(in)
	require.NoError(t, err)
	assertJSONBytesEqual(t, got, `{"ab":[{"c":[{"x":1},{"x":2}]}],"a":[{"y":1}]}`)
}

func TestToJSON_DottedKeysInNestedAOT(t *testing.T) {
	in := []byte(`[[a]]
[[a.b]]
c.d = 1
c.e = "x"

[[a]]
[[a.b]]
c.d = 2
`)
	got, err := ToJSON(in)
	require.NoError(t, err)
	assertJSONBytesEqual(t, got, `{"a":[{"b":[{"c":{"d":1,"e":"x"}}]},{"b":[{"c":{"d":2}}]}]}`)
}

func TestToJSON_MixedTablesAndKeysOrder(t *testing.T) {
	in := []byte(`title = "TOML Example"

[owner]
name = "Tom"
age = 42

[database]
server = "192.168.1.1"
ports = [ 8001, 8001, 8002 ]
`)
	got, err := ToJSON(in)
	require.NoError(t, err)
	// Expect compact JSON and correct nesting; top-level key order preserved
	assertJSONBytesEqual(t, got, `{"title":"TOML Example","owner":{"name":"Tom","age":42},"database":{"server":"192.168.1.1","ports":[8001,8001,8002]}}`)
}

func TestToJSON_Datetime(t *testing.T) {
	in := []byte(`dt = 1979-05-27T07:32:00Z
`)
	got, err := ToJSON(in)
	require.NoError(t, err)
	// Marshal time values usually as RFC3339 strings
	var obj map[string]any
	require.NoError(t, json.Unmarshal(got, &obj))
	v, ok := obj["dt"].(string)
	require.Truef(t, ok && v != "", "expected dt to be a JSON string, got: %T %v", obj["dt"], obj["dt"])
}

func TestToJSON_InfNaN(t *testing.T) {
	in := []byte(`a = inf
b = [-inf, nan, 1.5]
c = { d = +nan }
`)
	got, err := ToJSON(in)
	require.NoError(t, err)
	assertJSONBytesEqual(t, got, `{"a":Infinity,"b":[-Infinity,NaN,1.5],"c":{"d":NaN}}`)
}

func TestToJSON_DottedKeyAddsToImplicitTable(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{
			"after array of tables",
			"[[a.b.c]]\n[a]\nb.p = 1\n",
			`{"a":{"b":{"c":[{}],"p":1}}}`,
		},
		{
			"after table",
			"[a.b.c]\n[a]\nb.p = 1\nd = 2\nb.q = 3\n",
			`{"a":{"b":{"c":{},"p":1,"q":3},"d":2}}`,
		},
		{
			"nested dotted key",
			"[[a.b.c]]\n[a]\nb.p.q = 1\n",
			`{"a":{"b":{"c":[{}],"p":{"q":1}}}}`,
		},
		{
			"inline table, date and quoted keys",
			"[[a.b.d]]\n[a]\nb.c = 1979-05-27\nb.e = { x = 1, y = \"z\" }\n\"b\".f = [1, 2]\n",
			`{"a":{"b":{"d":[{}],"c":"1979-05-27","e":{"x":1,"y":"z"},"f":[1,2]}}}`,
		},
		{
			"more array table elements after",
			"[[a.b.c]]\n[a]\nb.p = 1\n[[a.b.c]]\nc = 2\n",
			`{"a":{"b":{"c":[{},{"c":2}],"p":1}}}`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ToJSON([]byte(tt.in))
			require.NoError(t, err)
			assertJSONBytesEqual(t, got, tt.want)
		})
	}
}

func TestToJSON_StillRejectsRedefinitions(t *testing.T) {
	for _, in := range []string{
		"[[a.b.c]]\n[a]\nb.p = 1\n[a.b]\nq = 2\n",
		"[[a.b.c]]\n[a]\nb.p = 1\nb.p = 2\n",
		"[[a.b.c]]\n[a]\nb = 1\n",
		"[[a.b.c]]\n[a]\nb = { p = 1 }\n",
		"[a.b]\nc = 1\n[a]\nb.d = 2\n",
		"[a]\nb.c = 1\n[a.b]\nd = 2\n",
		"[[a.b]]\n[a]\nb.c = 1\n",
		"a = 1\na = 2\n",
		"a = { b = 1, b = 2 }\n",
	} {
		_, err := ToJSON([]byte(in))
		require.Errorf(t, err, "expected error for %q", in)
	}
}
