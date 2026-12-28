package sanitize

import (
	"strings"
	"testing"
)

func TestText(t *testing.T) {
	in := "a\x1b[31mred\x1b[0m \x1b]52;c;ZXZpbA==\x07b\x1b]0;title\x1b\\c\rd\x08\x00e\u009b2Jf\u202eg\th\ni"
	got := Text(in)
	if strings.ContainsAny(got, "\x1b\r\x08\x00\x07\u009b\u202e\t") {
		t.Fatalf("control left: %q", got)
	}
	if !strings.HasPrefix(got, "ared bc") || !strings.HasSuffix(got, "h\ni") {
		t.Fatalf("got %q", got)
	}
	if l := Line("a\nb\r\nc\x1b[2J"); l != "a b c" {
		t.Fatalf("Line: %q", l)
	}
}

func TestStyledKeepsOnlyColour(t *testing.T) {
	in := "\x1b[1;38;5;4mhi\x1b[0m\x1b[2J\x1b[?1049l\x1b]52;c;x\x07\x1b]8;;http://x\x1b\\y\x1bPq\x1b\\\x1bcz\u009bm\x07\n\x1b["
	want := "\x1b[1;38;5;4mhi\x1b[0myzm\n"
	if got := Styled(in); got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}
