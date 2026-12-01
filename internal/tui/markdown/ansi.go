package markdown

import (
	"strings"
	"unicode/utf8"
)

// StripANSI removes ANSI escape sequences from untrusted hook output.
func StripANSI(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for len(s) > 0 {
		r, size := utf8.DecodeRuneInString(s)
		s = s[size:]
		switch r {
		case '\x1b':
			if len(s) == 0 {
				continue
			}
			switch s[0] {
			case '[':
				s = stripCSI(s[1:])
			case ']', 'P', 'X', '^', '_':
				s = stripControlString(s[1:])
			default:
				for len(s) > 0 && s[0] >= 0x20 && s[0] <= 0x2f {
					s = s[1:]
				}
				if len(s) > 0 && s[0] >= 0x30 && s[0] <= 0x7e {
					s = s[1:]
				}
			}
		case '\u009b':
			s = stripCSI(s)
		case '\u0090', '\u0098', '\u009d', '\u009e', '\u009f':
			s = stripControlString(s)
		case '\u009c':
		default:
			if r != utf8.RuneError || size > 1 {
				b.WriteRune(r)
			}
		}
	}
	return b.String()
}

func stripCSI(s string) string {
	for len(s) > 0 && s[0] >= 0x20 && s[0] <= 0x3f {
		s = s[1:]
	}
	if len(s) > 0 && s[0] >= 0x40 && s[0] <= 0x7e {
		return s[1:]
	}
	return s
}

func stripControlString(s string) string {
	for len(s) > 0 {
		switch {
		case s[0] == '\x07':
			return s[1:]
		case strings.HasPrefix(s, "\x1b\\") || strings.HasPrefix(s, "\u009c"):
			return s[2:]
		}
		_, size := utf8.DecodeRuneInString(s)
		s = s[size:]
	}
	return ""
}
