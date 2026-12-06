// Package yaml converts YAML to JSON.
package yaml

import (
	"bytes"
	"fmt"
	"io"
	"math"
	"strconv"
	"unicode/utf16"

	goyaml "github.com/goccy/go-yaml"
)

// ToJSON converts a YAML stream to JSON, one document after another. Map
// keys keep their order.
func ToJSON(in []byte) ([]byte, error) {
	var out []byte
	decoder := goyaml.NewDecoder(
		bytes.NewReader(in),
		goyaml.UseOrderedMap(),
	)
	for {
		var v any
		if err := decoder.Decode(&v); err != nil {
			if err == io.EOF {
				break
			}
			return nil, err
		}
		j, err := goyaml.MarshalWithOptions(jsonSpecials(v), goyaml.JSON())
		if err != nil {
			return nil, err
		}
		out = append(out, jsonEscapes(j)...)
	}
	return out, nil
}

// DocumentToJSON converts the first document of a YAML stream to JSON, as
// ToJSON does. An empty stream is null.
func DocumentToJSON(in []byte) ([]byte, error) {
	var v any
	if err := goyaml.UnmarshalWithOptions(in, &v, goyaml.UseOrderedMap()); err != nil {
		return nil, err
	}
	j, err := goyaml.MarshalWithOptions(jsonSpecials(v), goyaml.JSON())
	if err != nil {
		return nil, err
	}
	return jsonEscapes(j), nil
}

// jsonEscapes rewrites the YAML escapes goyaml's JSON mode writes but JSON
// lacks: \xHH, \a and \v become \u00HH, and \UHHHHHHHH a surrogate pair.
// JSON has backslashes only in strings, so b needs no parsing. b comes back
// as is when it has none of these escapes.
func jsonEscapes(b []byte) []byte {
	var out []byte // Nil until an escape is rewritten.
	done := 0      // b[:done] is in out.
	for i := 0; i+1 < len(b); i++ {
		if b[i] != '\\' {
			continue
		}
		start := i
		i++ // The escape's letter; the loop steps past what follows.
		var repl string
		switch b[i] {
		case 'a':
			repl = `\u0007`
		case 'v':
			repl = `\u000b`
		case 'x':
			if i+2 >= len(b) {
				continue
			}
			repl = `\u00` + string(b[i+1:i+3])
			i += 2
		case 'U':
			if i+8 >= len(b) {
				continue
			}
			r, err := strconv.ParseUint(string(b[i+1:i+9]), 16, 32)
			if err != nil {
				continue
			}
			hi, lo := utf16.EncodeRune(rune(r))
			repl = fmt.Sprintf(`\u%04x\u%04x`, hi, lo)
			i += 8
		default:
			continue
		}
		out = append(out, b[done:start]...)
		out = append(out, repl...)
		done = i + 1
	}
	if out == nil {
		return b
	}
	return append(out, b[done:]...)
}

// special is written to the JSON output as is.
type special string

func (s special) MarshalYAML() ([]byte, error) { return []byte(s), nil }

// jsonSpecials replaces the floats JSON cannot hold, which goyaml would
// write as .inf or .nan, with the words fx's JSON parser reads.
func jsonSpecials(v any) any {
	switch x := v.(type) {
	case goyaml.MapSlice:
		for i := range x {
			x[i].Value = jsonSpecials(x[i].Value)
		}
		return x
	case []any:
		for i := range x {
			x[i] = jsonSpecials(x[i])
		}
		return x
	case float64:
		switch {
		case math.IsInf(x, 1):
			return special("Infinity")
		case math.IsInf(x, -1):
			return special("-Infinity")
		case math.IsNaN(x):
			return special("NaN")
		}
	}
	return v
}
