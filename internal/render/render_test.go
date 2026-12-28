package render

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"context-render/internal/gitinfo"
	"context-render/internal/project"
	"context-render/internal/sanitize"
)

const hostile = "# Title &#27;]52;c;ZXZpbA==&#7;\n\nEntities &#x1b;[2J &#27[31m &amp;#27;[?1049l &#x202E; &#13; end\n\n" +
	"[link &#27;]0;x&#7;](http://x/&#27;) `code &#27;`\n\n| a | b |\n|---|---|\n| &#27;[2J | " +
	"averyveryveryveryveryveryveryveryveryveryveryveryverylongword |\n\n```go\nfunc main() { println(\"this line of code is far wider than the sidebar is\") }\n```\n" +
	"<div>&#27;[5n</div>\n\nhttps://example.com/a/very/long/url/that/cannot/break/anywhere/at/all/ever\n\n![img](.env)\n"

func check(t *testing.T, lines []string, width int) {
	t.Helper()
	for _, l := range lines {
		if ansi.StringWidth(l) > width {
			t.Errorf("width %d: line is %d wide: %q", width, ansi.StringWidth(l), l)
		}
		if got := sanitize.Styled(l); got != l {
			t.Errorf("width %d: control sequence survived: %q", width, l)
		}
	}
}

func TestMarkdownIsSafeAndFits(t *testing.T) {
	for _, w := range []int{29, 41, 59} {
		lines := Markdown(sanitize.Text(hostile), w)
		if len(lines) == 0 {
			t.Fatal("nothing rendered")
		}
		check(t, lines, w)
		if s := ansi.Strip(strings.Join(lines, "\n")); !strings.Contains(s, "Title") || !strings.Contains(s, "end") {
			t.Errorf("content lost: %q", s)
		}
	}
}

func TestPageHidesEmptySectionsAndFits(t *testing.T) {
	bare := ansi.Strip(strings.Join(Lines(Page{Name: "x", Path: "/p/x", Loaded: true}, 29, time.Now()), "\n"))
	for _, s := range []string{"Git", "Open tasks", "Run", "Files", "README"} {
		if strings.Contains(bare, s) {
			t.Errorf("empty section %q shown:\n%s", s, bare)
		}
	}
	long := strings.Repeat("abcdefghij", 12)
	full := Page{Name: long, Path: "/p/" + long, Loaded: true, Markdown: Markdown("hi", 29),
		Details: project.Details{Purpose: long, Tasks: []string{long}, MoreTasks: 3, Commands: []string{long}, Tree: []string{long}},
		Git:     gitinfo.Info{Repo: true, Branch: long, Changes: 2, Ahead: 1, HasUpstream: true, Hash: "abc", Subject: long, Author: long}}
	lines := Lines(full, 29, time.Now())
	check(t, lines, 29)
	all := ansi.Strip(strings.Join(lines, "\n"))
	for _, s := range []string{"Git", "2 changes", "↑1 ↓0", "Open tasks", "+3 more", "Run", "Files", "README"} {
		if !strings.Contains(all, s) {
			t.Errorf("missing %q", s)
		}
	}
}

func TestWrappedQuotesStayBehindTheirBar(t *testing.T) {
	quote := "> " + strings.Repeat("alpha beta gamma delta ", 12)
	for _, w := range []int{29, 41, 59} {
		for _, l := range Markdown(quote, w) {
			if s := ansi.Strip(l); strings.TrimSpace(s) != "" && !strings.HasPrefix(s, "▎") {
				t.Errorf("width %d: text outside the quote: %q", w, s)
			}
		}
	}
}

func TestPathologicalNestingIsBounded(t *testing.T) {
	start := time.Now()
	Markdown(strings.Repeat("> ", 48<<10), 41)
	if d := time.Since(start); d > 2*renderTimeout {
		t.Errorf("took %v", d)
	}
}
