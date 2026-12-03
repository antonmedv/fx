package jsonx

import (
	"fmt"

	"github.com/dop251/goja"

	"github.com/antonmedv/fx/internal/utils"
)

// ParseValue parses the next value straight into a JS value: what Parse
// followed by ToValue returns, error included, without the nodes in
// between, which take more memory than the value.
func (p *JsonParser) ParseValue(vm *goja.Runtime) (value goja.Value, err error) {
	defer p.recoverError(&err)
	if err := p.start(); err != nil {
		return nil, err
	}
	value, verr := p.value(vm, true)
	p.markValueStart() // Parsed: nothing to recover before here.
	if verr != nil {
		return nil, verr
	}
	return value, nil
}

// value is parseValue and toValue in one: syntax errors panic, and values
// the parser accepts that are not valid JSON are returned as an error.
// The rest of the value is parsed after the first of those, as a syntax
// error in it comes first, and the next value is read after its end.
func (p *JsonParser) value(vm *goja.Runtime, root bool) (goja.Value, *ValueError) {
	p.skipWhitespace()

	var value goja.Value
	var err *ValueError
	switch p.char {
	case '"':
		value, err = scalarValue(vm, String, p.scanString())
	case '{':
		value, err = p.objectValue(vm)
	case '[':
		value, err = p.arrayValue(vm)
	default:
		kind, text := p.scanScalar()
		value, err = scalarValue(vm, kind, text)
	}

	// As in parseValue, whitespace after the root value is not read.
	if !root {
		p.skipWhitespace()
	}

	return value, err
}

func (p *JsonParser) objectValue(vm *goja.Runtime) (goja.Value, *ValueError) {
	object := vm.NewObject()
	var failed *ValueError // The first value or key that is not valid JSON.

	p.next()
	p.skipWhitespace()

	// Empty object
	if p.char == '}' {
		p.next()
		return object, nil
	}

	for {
		// Expecting a key which should be a string
		if p.char != '"' {
			panic(fmt.Sprintf("Expected object key to be a string, got %s", p.quotedChar()))
		}

		token := p.scanString()

		p.skipWhitespace()

		// Expecting colon after key
		if p.char != ':' {
			panic(fmt.Sprintf("Expected colon after object key, got %s", p.quotedChar()))
		}

		p.next()

		key, err := utils.Unquote(token)
		if err != nil && failed == nil {
			failed = &ValueError{kind: "key", token: token}
		}

		p.enter()
		value, verr := p.value(vm, false)
		p.leave()
		if failed == nil {
			if verr != nil {
				verr.path = append(verr.path, keyPath(key))
				failed = verr
			} else if !defineProperty(object, key, value) {
				failed = &ValueError{kind: "key", token: token}
			}
		}

		p.skipWhitespace()

		commaPos := p.end
		if p.char == ',' {
			p.next()
			p.skipWhitespace()
			if p.char == '}' {
				if p.strict {
					p.set(commaPos)
					panic("Trailing comma is not allowed in strict mode")
				}
			} else {
				continue
			}
		}

		if p.char == '}' {
			p.next()
			if failed != nil {
				return nil, failed
			}
			return object, nil
		}

		panic(fmt.Sprintf("Unexpected character %s in object", p.quotedChar()))
	}
}

func (p *JsonParser) arrayValue(vm *goja.Runtime) (goja.Value, *ValueError) {
	var values []any
	var failed *ValueError // The first value that is not valid JSON.

	p.next()
	p.skipWhitespace()

	if p.char == ']' {
		p.next()
		return vm.NewArray(), nil
	}

	for i := 0; ; i++ {
		p.enter()
		value, verr := p.value(vm, false)
		p.leave()
		if failed == nil {
			if verr != nil {
				verr.path = append(verr.path, indexPath(i))
				failed = verr
			} else {
				values = append(values, value)
			}
		}

		p.skipWhitespace()

		commaPos := p.end
		if p.char == ',' {
			p.next()
			p.skipWhitespace()
			if p.char == ']' {
				if p.strict {
					p.set(commaPos)
					panic("Trailing comma is not allowed in strict mode")
				}
			} else {
				continue
			}
		}

		if p.char == ']' {
			p.next()
			if failed != nil {
				return nil, failed
			}
			return vm.NewArray(values...), nil
		}

		panic(fmt.Sprintf("Invalid character %s in array", p.quotedChar()))
	}
}
