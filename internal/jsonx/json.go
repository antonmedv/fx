package jsonx

import (
	"bytes"
	"fmt"
	"io"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/antonmedv/fx/internal/utils"
)

type JsonParser struct {
	strict         bool
	rd             io.Reader
	buf            []byte
	data           []byte
	end            int
	eof            bool
	char           byte
	lineNumber     int32
	realLineNumber int
	depth          uint8
	count          int
	err            error  // error found by More, until Recover
	readFailed     bool   // err is a read error: no more input
	nesting        int    // Depth without wrapping, to limit recursion.
	valueStart     int    // Offset in data of the value being parsed.
	nodes          []Node // Allocated for the value being parsed, not in use yet.
	taken          int    // How many nodes the value being parsed has.
}

// MaxNesting is the deepest nesting of arrays and objects parsed, as in
// encoding/json: the parser recurses, and a stack overflow is fatal.
const MaxNesting = 10_000

// enter descends into a value of an array or object.
func (p *JsonParser) enter() {
	p.nesting++
	if p.nesting > MaxNesting {
		panic(fmt.Sprintf("Exceeded max depth of %d nested arrays and objects", MaxNesting))
	}
	p.depth++
}

func (p *JsonParser) leave() {
	p.nesting--
	p.depth--
}

func Parse(b []byte) (*Node, error) {
	p := NewJsonParser(bytes.NewReader(b), false)
	node, err := p.Parse()
	if err == io.EOF {
		err = nil
	}
	return node, err
}

func NewJsonParser(rd io.Reader, strict bool) *JsonParser {
	p := &JsonParser{
		strict:         strict,
		rd:             rd,
		buf:            make([]byte, 4096),
		lineNumber:     1,
		realLineNumber: 1,
	}
	// Read here, to support streaming. A read error, as on a directory, is
	// returned by Parse.
	func() {
		defer p.recoverReadError()
		p.next()
		p.skipBOM()
	}()
	return p
}

// readError is the panic of a failed read of the input.
type readError struct {
	err error
}

// recoverReadError keeps a read error, which every later call returns: the
// input can't be read past it.
func (p *JsonParser) recoverReadError() {
	if r := recover(); r != nil {
		e, ok := r.(readError)
		if !ok {
			panic(r)
		}
		p.failRead(e.err)
	}
}

// failRead keeps err, the input can't be read past it.
func (p *JsonParser) failRead(err error) {
	p.err, p.eof, p.readFailed = err, true, true
}

// skipBOM skips a UTF-8 byte order mark at the start of the input.
func (p *JsonParser) skipBOM() {
	if p.char != 0xEF {
		return
	}
	for _, b := range []byte{0xEF, 0xBB, 0xBF} {
		if p.char != b {
			// Not a BOM: rewind to the first byte.
			p.end, p.char, p.eof, p.realLineNumber = 1, p.data[0], false, 1
			return
		}
		p.next()
	}
}

func (p *JsonParser) Parse() (node *Node, err error) {
	defer p.recoverError(&err)
	if err := p.start(); err != nil {
		return nil, err
	}
	node = p.parseValue(true)
	p.count++
	p.markValueStart() // Parsed: nothing to recover before here.
	return
}

// start readies the parser for the next value, or returns why there is
// none: io.EOF at the end of the input.
func (p *JsonParser) start() error {
	if p.err != nil {
		return p.err
	}
	p.compact()
	// A node keeps the nodes allocated with it in memory, and through their
	// links the rest of their value. So values share no slab: a caller
	// that lets go of each value would still hold all of them.
	p.nodes, p.taken = nil, 0
	p.nesting = 0
	p.markValueStart()
	p.skipWhitespace()
	if p.eof {
		return io.EOF
	}
	p.markValueStart()
	return nil
}

// recoverError turns the panic of a syntax or read error into err. The
// value being parsed is lost.
func (p *JsonParser) recoverError(err *error) {
	if r := recover(); r != nil {
		if e, ok := r.(readError); ok {
			p.failRead(e.err)
			*err = e.err
			return
		}
		*err = p.errorSnippet(fmt.Sprintf("%v", r))
	}
}

// More reports whether input remains after the values parsed so far. It
// reads ahead, so on a stream it blocks until more input or EOF arrives.
func (p *JsonParser) More() (more bool, err error) {
	if p.err != nil {
		return false, p.err
	}
	defer func() {
		if r := recover(); r != nil {
			if e, ok := r.(readError); ok {
				p.failRead(e.err)
			} else {
				p.err = p.errorSnippet(fmt.Sprintf("%v", r))
			}
			more, err = false, p.err
		}
	}()
	p.markValueStart()
	p.skipWhitespace()
	p.markValueStart()
	return !p.eof, nil
}

// markValueStart records the current character as where the next value
// starts: Recover returns the text of a value that failed from there. It is
// marked before skipping whitespace too, as a bad comment fails in it.
func (p *JsonParser) markValueStart() {
	p.valueStart = p.end - 1
}

// Recover returns the text from the last error to the next value, or nil
// if the input can't be read further.
func (p *JsonParser) Recover() (node *Node) {
	if p.readFailed {
		return nil
	}
	defer func() {
		if r := recover(); r != nil {
			if e, ok := r.(readError); ok {
				p.failRead(e.err)
				node = nil
				return
			}
			panic(r)
		}
	}()
	p.err = nil
	p.eof = false
	p.depth = 0
	p.nesting = 0

	// The text of the value that failed, from its start: the error is
	// somewhere in it, as in INFO, read as the start of Infinity.
	start := p.valueStart
	for {
		p.next()
		if p.eof {
			break
		}
		if p.char == '{' || p.char == '[' {
			break
		}
	}

	end := p.end - 1
	if p.data[end-1] == '\n' {
		end-- // Trim trailing newline.
	}

	start = max(0, min(start, end))
	// A value failing in a comment starts before the whitespace skipped.
	for start < end && (p.data[start] == '\n' || p.data[start] == '\r') {
		start++
	}
	text := string(p.data[start:end])
	text = strings.ReplaceAll(text, "\t", "    ")
	text = strings.ReplaceAll(text, "\r", "")
	lines := strings.Split(text, "\n")

	textNode := &Node{
		Kind:       Err,
		Value:      lines[0],
		Index:      -1,
		LineNumber: p.lineNumberPlusPlus(),
	}
	for i := 1; i < len(lines); i++ {
		textNode.Append(&Node{
			Kind:       Err,
			Value:      lines[i],
			Index:      -1,
			Parent:     textNode,
			LineNumber: p.lineNumberPlusPlus(),
		})
	}
	return textNode
}

const (
	// compactAfter is how much parsed input is held before it is dropped.
	compactAfter = 64 * 1024
	// maxIdleBuffer is the largest buffer kept once most of it is unused.
	maxIdleBuffer = 1024 * 1024
)

// compact drops the input of the values already parsed, so a long stream
// is not held in memory. What an error snippet looks back at is kept. It
// runs only where Parse starts a value: a value is parsed by offsets into
// data, and its start is marked right after.
func (p *JsonParser) compact() {
	drop := p.end - 1 - snippetBytes
	if drop < compactAfter {
		return
	}
	rest := p.data[drop:]
	if cap(p.data) > maxIdleBuffer && len(rest) < cap(p.data)/4 {
		// A large value was read: let go of its buffer too.
		p.data = append([]byte(nil), rest...)
	} else {
		p.data = p.data[:copy(p.data, rest)]
	}
	p.end -= drop
}

func (p *JsonParser) refill() {
	// A reader may return no bytes and no error; give up after many such
	// reads, as bufio does, instead of looping forever.
	for range 100 {
		n, err := p.rd.Read(p.buf)
		// Bytes come first: a reader may return them with io.EOF.
		p.data = append(p.data, p.buf[:n]...)
		switch {
		case err == io.EOF && n == 0:
			p.eof = true
			return
		case err != nil && err != io.EOF:
			panic(readError{err})
		case n > 0:
			return
		}
	}
	panic(readError{io.ErrNoProgress})
}

func (p *JsonParser) next() {
	if p.end >= len(p.data) {
		p.refill()
	}
	if p.eof {
		p.char = 0
		p.end = len(p.data) + 1
		return
	}
	p.char = p.data[p.end]
	if p.char == '\n' {
		p.realLineNumber++
	}
	p.end++
}

// errorChar returns the character at the error, the one next() read last:
// the whole rune rather than its first byte.
func (p *JsonParser) errorChar() string {
	i := p.end - 1
	if i >= 0 && i < len(p.data) && p.data[i] == p.char {
		if r, size := utf8.DecodeRune(p.data[i:]); r != utf8.RuneError || size > 1 {
			return string(r)
		}
	}
	return string([]byte{p.char})
}

// quotedChar returns errorChar quoted like %q quotes a rune.
func (p *JsonParser) quotedChar() string {
	i := p.end - 1
	if i >= 0 && i < len(p.data) && p.data[i] == p.char {
		if r, size := utf8.DecodeRune(p.data[i:]); r != utf8.RuneError || size > 1 {
			return strconv.QuoteRune(r)
		}
	}
	return fmt.Sprintf("%q", p.char)
}

func (p *JsonParser) back() {
	p.end--
	p.char = p.data[p.end]
}

func (p *JsonParser) set(pos int) {
	p.end = pos
	p.char = p.data[p.end]
}

func (p *JsonParser) lineNumberPlusPlus() int32 {
	n := p.lineNumber
	p.lineNumber++
	return n
}

func (p *JsonParser) parseValue(root bool) *Node {
	p.skipWhitespace()

	var l *Node
	switch p.char {
	case '"':
		l = p.parseString()
	case '-':
		l = p.parseMinus()
	case '0', '1', '2', '3', '4', '5', '6', '7', '8', '9':
		l = p.parseNumber(p.end - 1)
	case '{':
		l = p.parseObject()
	case '[':
		l = p.parseArray()
	case 't':
		l = p.parseKeyword("true", Bool)
	case 'f':
		l = p.parseKeyword("false", Bool)
	case 'n':
		l = p.parseNullOrNan()
	case 'N':
		l = p.parseNan(p.end - 1)
	case 'i', 'I':
		l = p.parseInfinity(p.end - 1)
	case 'u':
		if p.strict {
			panic(fmt.Sprintf("Unexpected character %s", p.quotedChar()))
		}
		l = p.parseKeyword("undefined", Undefined)
	default:
		panic(fmt.Sprintf("Unexpected character %s", p.quotedChar()))
	}

	// Skip whitespace will block parseValue (with io.Read in refill func),
	// as soon as we parsed the root value, return and ignore remining whitespaces.
	if !root {
		p.skipWhitespace()
	}

	return l
}

func (p *JsonParser) parseString() *Node {
	return p.node(String, p.scanString())
}

func (p *JsonParser) scanString() string {
	start := p.end - 1
	p.next()
	escaped := false
	for {
		if escaped {
			escaped = false
			if p.strict {
				switch p.char {
				case 'u':
					var s string
					for i := 0; i < 4; i++ {
						p.next()
						if !utils.IsHexDigit(p.char) {
							panic(fmt.Sprintf("Invalid Unicode escape sequence '\\u%s%s'", s, p.errorChar()))
						}
						s += string(p.char)
					}
					_, err := strconv.ParseInt(s, 16, 32)
					if err != nil {
						panic(fmt.Sprintf("Invalid Unicode escape sequence '\\u%s'", s))
					}
				case '"', '\\', '/', 'b', 'f', 'n', 'r', 't':
				default:
					panic(fmt.Sprintf("Invalid escape sequence '\\%s'", p.errorChar()))
				}
			}
		} else if p.char == '\\' {
			escaped = true
		} else if p.char == '"' {
			break
		} else if p.char == 0 {
			panic("Unexpected end of input in string")
		} else if p.strict && p.char < 0x20 {
			panic(fmt.Sprintf("Unescaped control character %s in string", p.quotedChar()))
		} else if rune(p.char) > unicode.MaxRune {
			panic(fmt.Sprintf("Invalid character code point %d in string", p.char))
		}
		p.next()
	}

	str := string(p.data[start:p.end])
	p.next()

	return str
}

func (p *JsonParser) parseMinus() *Node {
	start := p.end - 1
	p.next()
	switch p.char {
	case '0', '1', '2', '3', '4', '5', '6', '7', '8', '9':
		return p.parseNumber(start)
	}
	if !p.strict {
		switch p.char {
		case 'n', 'N':
			return p.parseNan(start)
		case 'i', 'I':
			return p.parseInfinity(start)
		}
	}
	panic(fmt.Sprintf("Invalid character %s in number", p.quotedChar()))
}

func (p *JsonParser) parseNumber(start int) *Node {
	num := p.node(Number, "")
	num.Value = p.scanNumber(start)
	return num
}

// scanNumber returns the text of the number that starts at start, with
// its first digit as the current character.
func (p *JsonParser) scanNumber(start int) string {
	// Leading zero
	if p.char == '0' {
		p.next()
	} else {
		for utils.IsDigit(p.char) {
			p.next()
		}
	}

	// Decimal portion
	if p.char == '.' {
		p.next()
		if !utils.IsDigit(p.char) {
			panic(fmt.Sprintf("Invalid character %s in number", p.quotedChar()))
		}
		for utils.IsDigit(p.char) {
			p.next()
		}
	}

	// Exponent
	if p.char == 'e' || p.char == 'E' {
		p.next()
		if p.char == '+' || p.char == '-' {
			p.next()
		}
		if !utils.IsDigit(p.char) {
			panic(fmt.Sprintf("Invalid character %s in number", p.quotedChar()))
		}
		for utils.IsDigit(p.char) {
			p.next()
		}
	}

	return string(p.data[start : p.end-1])
}

func (p *JsonParser) parseObject() *Node {
	object := p.node(Object, curlyBracketOpen)

	p.next()
	p.skipWhitespace()

	// Empty object
	if p.char == '}' {
		object.Value = curlyBracketPair
		p.next()
		return object
	}

	for {
		// Expecting a key which should be a string
		if p.char != '"' {
			panic(fmt.Sprintf("Expected object key to be a string, got %s", p.quotedChar()))
		}

		keyBytes := p.scanString()

		p.skipWhitespace()

		// Expecting colon after key
		if p.char != ':' {
			panic(fmt.Sprintf("Expected colon after object key, got %s", p.quotedChar()))
		}

		p.next()

		p.enter()
		value := p.parseValue(false)
		value.Key = keyBytes
		value.Parent = object
		p.leave()

		object.Append(value)
		object.Size += 1

		p.skipWhitespace()

		commaPos := p.end
		if p.char == ',' {
			object.End.Comma = true
			p.next()
			p.skipWhitespace()
			if p.char == '}' {
				if p.strict {
					p.set(commaPos)
					panic("Trailing comma is not allowed in strict mode")
				}
				object.End.Comma = false
			} else {
				continue
			}
		}

		if p.char == '}' {
			closeBracket := p.node(Object, curlyBracketClose)
			closeBracket.Parent = object
			closeBracket.Index = -1
			object.Append(closeBracket)
			p.next()
			return object
		}

		panic(fmt.Sprintf("Unexpected character %s in object", p.quotedChar()))
	}
}

func (p *JsonParser) parseArray() *Node {
	arr := p.node(Array, squareBracketOpen)

	p.next()
	p.skipWhitespace()

	if p.char == ']' {
		arr.Value = squareBracketPair
		p.next()
		return arr
	}

	for i := 0; ; i++ {
		p.enter()
		value := p.parseValue(false)
		value.Parent = arr
		arr.Size += 1
		value.Index = int32(i)
		p.leave()

		arr.Append(value)
		p.skipWhitespace()

		commaPos := p.end
		if p.char == ',' {
			arr.End.Comma = true
			p.next()
			p.skipWhitespace()
			if p.char == ']' {
				if p.strict {
					p.set(commaPos)
					panic("Trailing comma is not allowed in strict mode")
				}
				arr.End.Comma = false
			} else {
				continue
			}
		}

		if p.char == ']' {
			closeBracket := p.node(Array, squareBracketClose)
			closeBracket.Parent = arr
			closeBracket.Index = -1
			arr.Append(closeBracket)
			p.next()
			return arr
		}

		panic(fmt.Sprintf("Invalid character %s in array", p.quotedChar()))
	}
}

const (
	// nodeSlab is how many nodes a large value allocates at once: 7 pages
	// of memory.
	nodeSlab = 512
	// slabAfter is how many nodes make a value large. The nodes left
	// unused in its last slab are then an eighth of it at most.
	slabAfter = 8 * nodeSlab
)

// node returns a new node of a value or a bracket: at the current depth,
// on the next line. A large value allocates many nodes at once, which
// takes less time for the millions of a large input. Those are freed
// together.
func (p *JsonParser) node(kind Kind, value string) *Node {
	var n *Node
	if p.taken < slabAfter {
		n = new(Node)
	} else {
		if len(p.nodes) == 0 {
			p.nodes = make([]Node, nodeSlab)
		}
		n = &p.nodes[0]
		p.nodes = p.nodes[1:]
	}
	p.taken++
	n.Kind = kind
	n.Depth = p.depth
	n.Value = value
	n.LineNumber = p.lineNumberPlusPlus()
	return n
}

func (p *JsonParser) parseKeyword(name string, kind Kind) *Node {
	return p.node(kind, p.scanKeyword(name))
}

func (p *JsonParser) parseNullOrNan() *Node {
	return p.node(p.scanNullOrNan())
}

func (p *JsonParser) parseNan(start int) *Node {
	return p.node(NaN, p.scanNan(start))
}

func (p *JsonParser) parseInfinity(start int) *Node {
	return p.node(Infinity, p.scanInfinity(start))
}

// scanScalar returns the kind and the text of the value at the current
// character, which is not a string, an object or an array. parseValue reads
// the same values into nodes.
func (p *JsonParser) scanScalar() (Kind, string) {
	switch p.char {
	case '-':
		start := p.end - 1
		p.next()
		switch p.char {
		case '0', '1', '2', '3', '4', '5', '6', '7', '8', '9':
			return Number, p.scanNumber(start)
		}
		if !p.strict {
			switch p.char {
			case 'n', 'N':
				return NaN, p.scanNan(start)
			case 'i', 'I':
				return Infinity, p.scanInfinity(start)
			}
		}
		panic(fmt.Sprintf("Invalid character %s in number", p.quotedChar()))
	case '0', '1', '2', '3', '4', '5', '6', '7', '8', '9':
		return Number, p.scanNumber(p.end - 1)
	case 't':
		return Bool, p.scanKeyword("true")
	case 'f':
		return Bool, p.scanKeyword("false")
	case 'n':
		return p.scanNullOrNan()
	case 'N':
		return NaN, p.scanNan(p.end - 1)
	case 'i', 'I':
		return Infinity, p.scanInfinity(p.end - 1)
	case 'u':
		if !p.strict {
			return Undefined, p.scanKeyword("undefined")
		}
	}
	panic(fmt.Sprintf("Unexpected character %s", p.quotedChar()))
}

func (p *JsonParser) scanKeyword(name string) string {
	start := p.end - 1
	for i := 1; i < len(name); i++ {
		p.next()
		if p.char != name[i] {
			panic(fmt.Sprintf("Unexpected character %s in keyword", p.quotedChar()))
		}
	}
	p.next()
	if isEndOfValue(p.char) {
		return string(p.data[start : p.end-1])
	}

	panic(fmt.Sprintf("Unexpected character %s in keyword", p.quotedChar()))
}

func (p *JsonParser) scanNullOrNan() (Kind, string) {
	p.next()
	if p.char == 'u' {
		p.next()
		if p.char == 'l' {
			p.next()
			if p.char == 'l' {
				p.next()
				if isEndOfValue(p.char) {
					return Null, "null"
				}
			}
		}
	} else if p.char == 'a' {
		p.back() // Put back the 'a'.
		return NaN, p.scanNan(p.end - 1)
	}
	panic(fmt.Sprintf("Unexpected character %s", p.quotedChar()))
}

func (p *JsonParser) scanNan(start int) string {
	if p.strict {
		panic(fmt.Sprintf("Unexpected character %s", p.quotedChar()))
	}
	p.next()
	if p.char == 'a' || p.char == 'A' {
		p.next()
		if p.char == 'n' || p.char == 'N' {
			p.next()
			if isEndOfValue(p.char) {
				return string(p.data[start : p.end-1])
			}
		}
	}

	panic(fmt.Sprintf("Unexpected character %s", p.quotedChar()))
}

func (p *JsonParser) scanInfinity(start int) string {
	if p.strict {
		panic(fmt.Sprintf("Unexpected character %s", p.quotedChar()))
	}
	p.next()
	if p.char == 'n' || p.char == 'N' {
		p.next()
		if p.char == 'f' || p.char == 'F' {
			p.next()
			if isEndOfValue(p.char) {
				return string(p.data[start : p.end-1])
			}
			if p.char == 'i' {
				p.next()
				if p.char == 'n' {
					p.next()
					if p.char == 'i' {
						p.next()
						if p.char == 't' {
							p.next()
							if p.char == 'y' {
								p.next()
								if isEndOfValue(p.char) {
									return string(p.data[start : p.end-1])
								}
							}
						}
					}
				}
			}
		}
	}
	panic(fmt.Sprintf("Unexpected character %s", p.quotedChar()))
}

func isEndOfValue(ch byte) bool {
	return isWhitespace(ch) || ch == ',' || ch == '}' || ch == ']' || ch == 0 // 0 is EOF
}

func isWhitespace(ch byte) bool {
	return ch == ' ' || ch == '\t' || ch == '\n' || ch == '\r'
}

func (p *JsonParser) skipWhitespace() {
	for {
		switch p.char {
		case ' ', '\t', '\n', '\r':
			p.next()
		case '/':
			if p.strict {
				panic("Comments are not allowed in strict mode")
			}
			p.skipComment()
		default:
			return
		}
	}
}

func (p *JsonParser) skipComment() {
	p.next()
	switch p.char {
	case '/':
		for p.char != '\n' && p.char != 0 {
			p.next()
		}
	case '*':
		for {
			p.next()
			for p.char == '*' {
				p.next()
				if p.char == '/' {
					p.next()
					return
				}
			}
			if p.char == 0 {
				panic("Unexpected end of input in comment")
			}
		}
	default:
		panic(fmt.Sprintf("Invalid comment: '/%s'", p.errorChar()))
	}
}
