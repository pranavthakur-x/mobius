package markdown

import "testing"

func TestStripANSIEscapeSequences(t *testing.T) {
	input := "one\x1b[31mtwo\x1b[2Jthree\x1b]0;title\a" +
		"\x1b]8;;https://example.test\x1b\\four\x1b]8;;\x1b\\"
	if got := StripANSI(input); got != "onetwothreefour" {
		t.Fatalf("stripped ANSI = %q", got)
	}
}
