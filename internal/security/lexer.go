package security

import "strings"

type tokenKind int

const (
	invalid tokenKind = iota
	space
	comment
	literal
	quoted
	word
	symbol
)

func isLetter(c byte) bool { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c == '_' }

func digit(c byte) bool { return c >= '0' && c <= '9' }

// Consume a complete token, including doubled quotes and nested comments.
// Unknown quoting conventions fail closed in both validation and display.
func nextToken(s string) (string, string, tokenKind) {
	take := func(i int, k tokenKind) (string, string, tokenKind) { return s[:i], s[i:], k }
	c := s[0]
	switch {
	case strings.ContainsAny(s[:1], " \t\r\n\f"):
		return take(1, space)
	case strings.HasPrefix(s, "--"):
		i := strings.IndexAny(s, "\r\n")
		if i < 0 {
			i = len(s)
		}
		return take(i, comment)
	case strings.HasPrefix(s, "/*"):
		depth := 1
		for i := 2; i+1 < len(s); i++ {
			switch s[i : i+2] {
			case "/*":
				depth++
				i++
			case "*/":
				depth--
				if depth == 0 {
					return take(i+2, comment)
				}
				i++
			}
		}
		return take(len(s), invalid)
	case c == '\'' || c == '"':
		k := literal
		if c == '"' {
			k = quoted
		}
		for i := 1; i < len(s); i++ {
			if s[i] != c {
				continue
			}
			if i+1 < len(s) && s[i+1] == c {
				i++
				continue
			}
			return take(i+1, k)
		}
		return take(len(s), invalid)
	case c == '$':
		i := 1
		for i < len(s) && (isLetter(s[i]) || digit(s[i]) && i > 1) {
			i++
		}
		if i < len(s) && s[i] == '$' {
			tag := s[:i+1]
			end := strings.Index(s[i+1:], tag)
			if end < 0 {
				return take(len(s), invalid)
			}
			return take(end+2*len(tag), literal)
		}
	case isLetter(c) || digit(c):
		i := 1
		for i < len(s) && (isLetter(s[i]) || digit(s[i])) {
			i++
		}
		return take(i, word)
	case c >= 128:
		return take(len(s), invalid)
	}
	return take(1, symbol)
}
