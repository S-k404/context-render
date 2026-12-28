// Package sanitize removes terminal control codes from text that comes from
// project files or git.
package sanitize

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
)

// unsafeRune reports runes that must never reach the terminal from outside text:
// controls (C0, DEL, C1), line/paragraph separators and bidi overrides.
func unsafeRune(r rune) bool {
	return unicode.IsControl(r) || r == 0x2028 || r == 0x2029 ||
		(r >= 0x202a && r <= 0x202e) || (r >= 0x2066 && r <= 0x2069)
}

// Text cleans multi-line text, keeping newlines and turning tabs into spaces.
func Text(s string) string {
	s = strings.ToValidUTF8(s, "\uFFFD")
	s = ansi.Strip(s)
	s = strings.ReplaceAll(s, "\t", "    ")
	return strings.Map(func(r rune) rune {
		if r != '\n' && unsafeRune(r) {
			return -1
		}
		return r
	}, s)
}

// Line cleans text that must stay on one line.
func Line(s string) string {
	s = strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ").Replace(s)
	return strings.ReplaceAll(Text(s), "\n", " ")
}

// Styled filters renderer output: colour and text-style sequences (SGR) stay,
// every other escape sequence and control character is removed. It guards
// against controls that a Markdown renderer decodes from entities.
func Styled(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		if s[i] == 0x1b {
			n, keep := escape(s[i:])
			if keep {
				b.WriteString(s[i : i+n])
			}
			i += n
			continue
		}
		r, n := utf8.DecodeRuneInString(s[i:])
		i += n
		if r == '\n' || (r != utf8.RuneError && !unsafeRune(r)) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// escape measures the escape sequence at the start of s and reports whether it
// is a plain SGR sequence.
func escape(s string) (n int, sgr bool) {
	if len(s) < 2 {
		return len(s), false
	}
	switch s[1] {
	case '[':
		plain := true
		for i := 2; i < len(s); i++ {
			c := s[i]
			switch {
			case c >= '0' && c <= '9' || c == ';' || c == ':':
			case c >= 0x20 && c <= 0x3f:
				plain = false
			case c >= 0x40 && c <= 0x7e:
				return i + 1, plain && c == 'm'
			default:
				return i, false
			}
		}
		return len(s), false
	case ']', 'P', '_', '^', 'X':
		for i := 2; i < len(s); i++ {
			if s[i] == 0x07 {
				return i + 1, false
			}
			if s[i] == 0x1b && i+1 < len(s) && s[i+1] == '\\' {
				return i + 2, false
			}
		}
		return len(s), false
	}
	if s[1] >= 0x80 || s[1] < 0x20 {
		return 1, false
	}
	return 2, false
}
