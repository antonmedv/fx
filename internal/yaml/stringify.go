package yaml

import (
	goyaml "github.com/goccy/go-yaml"
	"github.com/goccy/go-yaml/ast"
	"github.com/goccy/go-yaml/printer"
	"github.com/goccy/go-yaml/token"
)

// Stringify writes a value as YAML, quoting strings that fx reads as numbers.
func Stringify(value any) (string, error) {
	node, err := goyaml.ValueToNode(value)
	if err != nil {
		return "", err
	}
	ast.Walk(quoteNumericStrings{}, node)
	var p printer.Printer
	return string(p.PrintNode(node)), nil
}

type quoteNumericStrings struct{}

func (v quoteNumericStrings) Visit(node ast.Node) ast.Visitor {
	// goyaml leaves .inf, .nan and exponents like 1e3 unquoted, even
	// in mapping keys. Actual infinities and NaN have their own nodes.
	if s, ok := node.(*ast.StringNode); ok {
		if s.Token.Type == token.InfinityType || s.Token.Type == token.NanType || plainExp.MatchString(s.Value) {
			s.Token.Type = token.DoubleQuoteType
		}
	}
	return v
}
