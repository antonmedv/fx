package utils

import (
	"encoding/json"
	"unicode/utf8"
)

func IsHexDigit(ch byte) bool {
	return (ch >= '0' && ch <= '9') || (ch >= 'a' && ch <= 'f') || (ch >= 'A' && ch <= 'F')
}

func IsDigit(ch byte) bool {
	return ch >= '0' && ch <= '9'
}

func Contains(needle int, haystack []int) bool {
	for _, i := range haystack {
		if needle == i {
			return true
		}
	}
	return false
}

// Unquote decodes a JSON string literal.
func Unquote(s string) (string, error) {
	if plain, ok := unquotePlain(s); ok {
		return plain, nil
	}
	var unquoted string
	err := json.Unmarshal([]byte(s), &unquoted)
	return unquoted, err
}

// unquotePlain is a fast path for a JSON string literal without escapes,
// control characters or invalid UTF-8: its content is its decoded value.
func unquotePlain(s string) (string, bool) {
	if len(s) < 2 || s[0] != '"' || s[len(s)-1] != '"' {
		return "", false
	}
	inner := s[1 : len(s)-1]
	for i := 0; i < len(inner); i++ {
		if c := inner[i]; c < 0x20 || c == '"' || c == '\\' {
			return "", false
		}
	}
	return inner, utf8.ValidString(inner)
}
