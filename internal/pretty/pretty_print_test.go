package pretty_test

import (
	"bytes"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/antonmedv/fx/internal/jsonx"
	"github.com/antonmedv/fx/internal/pretty"
	"github.com/antonmedv/fx/internal/theme"
)

func stripEscapeSequences(s string) string {
	re := regexp.MustCompile(`\x1b\[[0-9;]*[a-zA-Z]`)
	return re.ReplaceAllString(s, "")
}

const (
	yes byte = iota
	no
	both
)

func TestPrettyPrint(t *testing.T) {
	tests := []struct {
		name     string
		json     string
		expected string
		inline   byte
	}{
		{
			name:     "standalone null with inline",
			json:     `null`,
			expected: `null`,
			inline:   both,
		},
		{
			name:     "standalone true with inline",
			json:     `true`,
			expected: `true`,
			inline:   both,
		},
		{
			name:     "standalone false with inline",
			json:     `false`,
			expected: `false`,
			inline:   both,
		},
		{
			name: "array with empty object and empty array with inline",
			json: `[{}, []]`,
			expected: `[
  {},
  []
]`,
			inline: both,
		},
		{
			name: "simple object with inline",
			json: `{"name":"John","age":30,"city":"New York"}`,
			expected: `{
  "name": "John",
  "age": 30,
  "city": "New York"
}`,
			inline: both,
		},
		{
			name: "nested object without inline",
			json: `{"person":{"name":"John","age":30,"address":{"city":"New York","zip":"10001"}}}`,
			expected: `{
  "person": {
    "name": "John",
    "age": 30,
    "address": {
      "city": "New York",
      "zip": "10001"
    }
  }
}`,
			inline: both,
		},
		{
			name: "array of numbers with inline",
			json: `{"numbers":[1,2,3,4,5]}`,
			expected: `{
  "numbers": [ 1, 2, 3, 4, 5 ]
}`,
			inline: yes,
		},
		{
			name: "array of numbers without inline",
			json: `{"numbers":[1,2,3,4,5]}`,
			expected: `{
  "numbers": [
    1,
    2,
    3,
    4,
    5
  ]
}`,
			inline: no,
		},
		{
			name: "array of objects with inline",
			json: `{"people":[{"name":"John","age":30},{"name":"Jane","age":25}]}`,
			expected: `{
  "people": [
    { "name": "John", "age": 30 },
    { "name": "Jane", "age": 25 }
  ]
}`,
			inline: yes,
		},
		{
			name: "array of objects without inline",
			json: `{"people":[{"name":"John","age":30},{"name":"Jane","age":25}]}`,
			expected: `{
  "people": [
    {
      "name": "John",
      "age": 30
    },
    {
      "name": "Jane",
      "age": 25
    }
  ]
}`,
			inline: no,
		},
		{
			name:     "empty object with inline",
			json:     `{}`,
			expected: `{}`,
			inline:   both,
		},
		{
			name:     "empty array with inline",
			json:     `[]`,
			expected: `[]`,
			inline:   both,
		},
		{
			name: "null value with inline",
			json: `{"value":null}`,
			expected: `{
  "value": null
}`,
			inline: both,
		},
		{
			name: "boolean values with inline",
			json: `{"active":true,"verified":false}`,
			expected: `{
  "active": true,
  "verified": false
}`,
			inline: both,
		},
		{
			name: "string with special characters without inline",
			json: `{"message":"Hello, \"World\"!\nNew line\tTab"}`,
			expected: `{
  "message": "Hello, \"World\"!\nNew line\tTab"
}`,
			inline: both,
		},
		{
			name: "deeply nested structure with inline",
			json: `{"level1":{"level2":{"level3":{"level4":{"level5":"deep value"}}}}}`,
			expected: `{
  "level1": {
    "level2": {
      "level3": {
        "level4": {
          "level5": "deep value"
        }
      }
    }
  }
}`,
			inline: both,
		},
		{
			name: "mixed array elements with inline",
			json: `{"mixed":[1,"string",true,null,{"key":"value"},[1,2,3]]}`,
			expected: `{
  "mixed": [
    1,
    "string",
    true,
    null,
    {
      "key": "value"
    },
    [
      1,
      2,
      3
    ]
  ]
}`,
			inline: both,
		},
		{
			name: "table-like structure with inline",
			json: `{"table":[[1,2,3],[4,5,6],[7,8,9]]}`,
			expected: `{
  "table": [
    [ 1, 2, 3 ],
    [ 4, 5, 6 ],
    [ 7, 8, 9 ]
  ]
}`,
			inline: yes,
		},
		{
			name: "table-like structure without inline",
			json: `{"table":[[1,2,3],[4,5,6],[7,8,9]]}`,
			expected: `{
  "table": [
    [
      1,
      2,
      3
    ],
    [
      4,
      5,
      6
    ],
    [
      7,
      8,
      9
    ]
  ]
}`,
			inline: no,
		},
		{
			name: "empty string with inline",
			json: `{"value":""}`,
			expected: `{
  "value": ""
}`,
			inline: both,
		},
		{
			name: "very long string with inline",
			json: `{"longText":"This is a very long string that should not be inlined because it exceeds the maximum length for inlining. It should be displayed on its own line even when inlining is enabled."}`,
			expected: `{
  "longText": "This is a very long string that should not be inlined because it exceeds the maximum length for inlining. It should be displayed on its own line even when inlining is enabled."
}`,
			inline: both,
		},
		{
			name: "very large array with inline",
			json: `{"largeArray":[1,2,3,4,5,6,7,8,9,10,11,12,13,14,15,16,17,18,19,20,21,22,23,24,25,26,27,28,29,30]}`,
			expected: `{
  "largeArray": [ 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20, 21, 22, 23, 24, 25, 26, 27, 28, 29, 30 ]
}`,
			inline: yes,
		},
		{
			name: "very large array without inline",
			json: `{"largeArray":[1,2,3,4,5,6,7,8,9,10,11,12,13,14,15,16,17,18,19,20,21,22,23,24,25,26,27,28,29,30]}`,
			expected: `{
  "largeArray": [
    1,
    2,
    3,
    4,
    5,
    6,
    7,
    8,
    9,
    10,
    11,
    12,
    13,
    14,
    15,
    16,
    17,
    18,
    19,
    20,
    21,
    22,
    23,
    24,
    25,
    26,
    27,
    28,
    29,
    30
  ]
}`,
			inline: no,
		},
		{
			name: "special number values without inline",
			json: `{"nan":NaN,"infinity":Infinity,"negInfinity":-Infinity}`,
			expected: `{
  "nan": NaN,
  "infinity": Infinity,
  "negInfinity": -Infinity
}`,
			inline: both,
		},
		{
			name: "object with empty keys without inline",
			json: `{"":"empty key"}`,
			expected: `{
  "": "empty key"
}`,
			inline: both,
		},
		{
			name: "array with single element with inline",
			json: `{"singleElement":[42]}`,
			expected: `{
  "singleElement": [ 42 ]
}`,
			inline: yes,
		},
		{
			name: "array with single element without inline",
			json: `{"singleElement":[42]}`,
			expected: `{
  "singleElement": [
    42
  ]
}`,
			inline: no,
		},
		{
			name: "nested empty structures without inline",
			json: `{"emptyObject":{},"emptyArray":[],"nestedEmpty":{"empty":{},"alsoEmpty":[]}}`,
			expected: `{
  "emptyObject": {},
  "emptyArray": [],
  "nestedEmpty": {
    "empty": {},
    "alsoEmpty": []
  }
}`,
			inline: both,
		},
		{
			name: "extremely deep nesting without inline",
			json: `{"l1":{"l2":{"l3":{"l4":{"l5":{"l6":{"l7":{"l8":{"l9":{"l10":{"l11":{"l12":{"l13":{"l14":{"l15":{"l16":{"l17":{"l18":{"l19":{"l20":"deep"}}}}}}}}}}}}}}}}}}}}`,
			expected: `{
  "l1": {
    "l2": {
      "l3": {
        "l4": {
          "l5": {
            "l6": {
              "l7": {
                "l8": {
                  "l9": {
                    "l10": {
                      "l11": {
                        "l12": {
                          "l13": {
                            "l14": {
                              "l15": {
                                "l16": {
                                  "l17": {
                                    "l18": {
                                      "l19": {
                                        "l20": "deep"
                                      }
                                    }
                                  }
                                }
                              }
                            }
                          }
                        }
                      }
                    }
                  }
                }
              }
            }
          }
        }
      }
    }
  }
}`,
			inline: both,
		},
		{
			name: "extremely long key name without inline",
			json: `{"thisIsAnExtremelyLongKeyNameThatShouldTestTheFormattingCapabilitiesOfThePrettyPrinterAndEnsureThatItHandlesVeryLongKeysCorrectlyWithoutBreakingOrCausingAnyIssuesInTheOutput":"value"}`,
			expected: `{
  "thisIsAnExtremelyLongKeyNameThatShouldTestTheFormattingCapabilitiesOfThePrettyPrinterAndEnsureThatItHandlesVeryLongKeysCorrectlyWithoutBreakingOrCausingAnyIssuesInTheOutput": "value"
}`,
			inline: both,
		},
		{
			name: "unusual escape sequences without inline",
			json: `{"escapes":"\\u0000\\u0001\\u0002\\u0003\\u0004\\u0005\\u0006\\u0007\\b\\t\\n\\u000B\\f\\r\\u000E\\u000F"}`,
			expected: `{
  "escapes": "\\u0000\\u0001\\u0002\\u0003\\u0004\\u0005\\u0006\\u0007\\b\\t\\n\\u000B\\f\\r\\u000E\\u000F"
}`,
			inline: both,
		},
		{
			name: "array with mixed sized elements without inline",
			json: `{"mixedArray":["small",{"medium":"object with some text"},{"large":"this is a much larger object with significantly more text that should cause different formatting depending on the pretty printer settings"}]}`,
			expected: `{
  "mixedArray": [
    "small",
    {
      "medium": "object with some text"
    },
    {
      "large": "this is a much larger object with significantly more text that should cause different formatting depending on the pretty printer settings"
    }
  ]
}`,
			inline: both,
		},
		{
			name: "boundary number values with inline",
			json: `{"maxInt":9007199254740991,"minInt":-9007199254740991,"smallFloat":0.0000000000000001,"largeFloat":1.7976931348623157e+308,"smallNegativeFloat":-0.0000000000000001}`,
			expected: `{
  "maxInt": 9007199254740991,
  "minInt": -9007199254740991,
  "smallFloat": 0.0000000000000001,
  "largeFloat": 1.7976931348623157e+308,
  "smallNegativeFloat": -0.0000000000000001
}`,
			inline: both,
		},
		{
			name: "boundary number values without inline",
			json: `{"maxInt":9007199254740991,"minInt":-9007199254740991,"smallFloat":0.0000000000000001,"largeFloat":1.7976931348623157e+308,"smallNegativeFloat":-0.0000000000000001}`,
			expected: `{
  "maxInt": 9007199254740991,
  "minInt": -9007199254740991,
  "smallFloat": 0.0000000000000001,
  "largeFloat": 1.7976931348623157e+308,
  "smallNegativeFloat": -0.0000000000000001
}`,
			inline: both,
		},
		{
			name: "nested arrays with an empty one are not a table",
			json: `{"a":[[1,2],[]],"b":[[],[]]}`,
			expected: `{
  "a": [
    [
      1,
      2
    ],
    []
  ],
  "b": [
    [],
    []
  ]
}`,
			inline: both,
		},
		{
			name: "empty array followed by numbers",
			json: `{"a":{"k":[],"n":1,"m":[1,2]}}`,
			expected: `{
  "a": {
    "k": [],
    "n": 1,
    "m": [ 1, 2 ]
  }
}`,
			inline: yes,
		},
		{
			name: "array with single element",
			json: `{"key":[42]}`,
			expected: `{
  "key": [ 42 ]
}`,
			inline: yes,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			node, err := jsonx.Parse([]byte(tt.json))
			require.NoError(t, err)

			inlines := []bool{tt.inline == yes}
			if tt.inline == both {
				inlines = []bool{true, false}
			}
			for _, inline := range inlines {
				output := pretty.Print(node, inline)
				strippedOutput := stripEscapeSequences(output)
				assert.Equal(t, tt.expected, strippedOutput,
					"Output doesn't match expected for %s", tt.name)

				// A Printer writes the same, and without colors what
				// stripping them leaves.
				assert.Equal(t, output+"\n", printed(t, node, inline, true))
				assert.Equal(t, tt.expected+"\n", printed(t, node, inline, false))
			}
		})
	}
}

// printed returns what a Printer writes for node.
func printed(t *testing.T, node *jsonx.Node, inline, colors bool) string {
	t.Helper()
	var out bytes.Buffer
	require.NoError(t, pretty.NewPrinter(&out, colors).Println(node, inline))
	return out.String()
}

// colorTheme sets a theme that colors every token, for the test.
func colorTheme(t *testing.T) {
	t.Helper()
	color := func(code string) theme.Color {
		return func(s string) string { return "\x1b[" + code + "m" + s + "\x1b[0m" }
	}
	current, colon, comma := theme.CurrentTheme, theme.Colon, theme.Comma
	t.Cleanup(func() {
		theme.CurrentTheme, theme.Colon, theme.Comma = current, colon, comma
	})
	theme.CurrentTheme.Key = color("1;34")
	theme.CurrentTheme.String = color("32")
	theme.CurrentTheme.Number = color("36")
	theme.CurrentTheme.Boolean = color("33")
	theme.CurrentTheme.Null = color("38;5;243")
	theme.CurrentTheme.Syntax = color("2")
	theme.CurrentTheme.Error = color("31")
	theme.Colon = theme.CurrentTheme.Syntax(": ")
	theme.Comma = theme.CurrentTheme.Syntax(",")
}

const mixedJSON = `{"a":[1,2,3],"b":[{"x":1},{"x":2}],"c":{"d":"s","e":null,"f":true,"g":NaN},"h":[[1,2],[3]],"i":[],"j":{}}`

func TestPrinter_WithoutColorsIsPrintStripped(t *testing.T) {
	colorTheme(t)
	node, err := jsonx.Parse([]byte(mixedJSON))
	require.NoError(t, err)

	for _, inline := range []bool{true, false} {
		colored := pretty.Print(node, inline)
		require.Contains(t, colored, "\x1b[")
		assert.Equal(t, colored+"\n", printed(t, node, inline, true))
		assert.Equal(t, stripEscapeSequences(colored)+"\n", printed(t, node, inline, false))
	}
}

// writes records each Write, failing from the given call on.
type writes struct {
	chunks   []string
	failFrom int // 0 to never fail
}

func (w *writes) Write(p []byte) (int, error) {
	if w.failFrom > 0 && len(w.chunks)+1 >= w.failFrom {
		return 0, errors.New("write failed")
	}
	w.chunks = append(w.chunks, string(p))
	return len(p), nil
}

func bigArray(t *testing.T) *jsonx.Node {
	t.Helper()
	var src strings.Builder
	src.WriteString(`{"items":[`)
	for i := range 20_000 {
		if i > 0 {
			src.WriteByte(',')
		}
		fmt.Fprintf(&src, `{"id":%d,"tags":["a","b"],"user":{"name":"user%d","admin":false}}`, i, i)
	}
	src.WriteString(`]}`)
	node, err := jsonx.Parse([]byte(src.String()))
	require.NoError(t, err)
	return node
}

func TestPrinter_WritesInChunksOfWholeLines(t *testing.T) {
	colorTheme(t)
	node := bigArray(t)

	for _, colors := range []bool{true, false} {
		for _, inline := range []bool{true, false} {
			var out writes
			require.NoError(t, pretty.NewPrinter(&out, colors).Println(node, inline))

			require.Greater(t, len(out.chunks), 10, "large output is written in chunks")
			for _, chunk := range out.chunks {
				// An escape sequence is never split between two writes.
				require.True(t, strings.HasSuffix(chunk, "\n"), "chunk ends with a line")
				require.Less(t, len(chunk), 128*1024)
			}

			expected := pretty.Print(node, inline)
			if !colors {
				expected = stripEscapeSequences(expected)
			}
			assert.Equal(t, expected+"\n", strings.Join(out.chunks, ""))
		}
	}
}

func TestPrinter_PrintsEachDocument(t *testing.T) {
	var out writes
	p := pretty.NewPrinter(&out, false)
	for _, src := range []string{`{"a":1}`, `[]`, `"s"`} {
		node, err := jsonx.Parse([]byte(src))
		require.NoError(t, err)
		require.NoError(t, p.Println(node, true))
	}
	// One write per document, so a stream is printed as it is read.
	assert.Equal(t, []string{"{\n  \"a\": 1\n}\n", "[]\n", "\"s\"\n"}, out.chunks)
}

func TestPrinter_StopsOnWriteError(t *testing.T) {
	node := bigArray(t)
	for _, inline := range []bool{true, false} {
		out := writes{failFrom: 3}
		p := pretty.NewPrinter(&out, false)
		require.EqualError(t, p.Println(node, inline), "write failed")
		assert.Len(t, out.chunks, 2, "nothing is written after the error")

		// The next document is printed again.
		out.failFrom = 0
		small, err := jsonx.Parse([]byte(`[]`))
		require.NoError(t, err)
		require.NoError(t, p.Println(small, inline))
		assert.Equal(t, "[]\n", out.chunks[len(out.chunks)-1])
	}
}

// capacities records the capacity of the buffer of each Write.
type capacities []int

func (c *capacities) Write(p []byte) (int, error) {
	*c = append(*c, cap(p))
	return len(p), nil
}

func TestPrinter_DropsTheBufferOfALongLine(t *testing.T) {
	const size = 8 * 1024 * 1024
	long, err := jsonx.Parse([]byte(`{"s":"` + strings.Repeat("x", size) + `"}`))
	require.NoError(t, err)
	small, err := jsonx.Parse([]byte(`[1,2]`))
	require.NoError(t, err)

	var out capacities
	p := pretty.NewPrinter(&out, false)
	require.NoError(t, p.Println(long, true))
	require.Greater(t, out[len(out)-1], size)

	require.NoError(t, p.Println(small, true))
	assert.Less(t, out[len(out)-1], 1024*1024)
}
