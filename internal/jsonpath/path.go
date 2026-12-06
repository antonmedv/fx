package jsonpath

import (
	"regexp"
)

var Identifier = regexp.MustCompile(`^[$a-zA-Z_][$a-zA-Z0-9_]*$`)
