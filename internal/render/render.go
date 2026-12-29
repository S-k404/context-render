// Package render turns a project into the lines of its page.
package render

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"charm.land/glamour/v2"
	gansi "charm.land/glamour/v2/ansi"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"context-render/internal/config"
	"context-render/internal/gitinfo"
	"context-render/internal/project"
	"context-render/internal/sanitize"
)

// Colours are the terminal's own 16, so the sidebar follows its theme.
var (
	Title   = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("5"))
	Heading = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("4"))
	Dim     = lipgloss.NewStyle().Faint(true)
	Branch  = lipgloss.NewStyle().Foreground(lipgloss.Color("6"))
	Dirty   = lipgloss.NewStyle().Foreground(lipgloss.Color("3"))
	Good    = lipgloss.NewStyle().Foreground(lipgloss.Color("2"))
	Bad     = lipgloss.NewStyle().Foreground(lipgloss.Color("1"))
)

func ptr[T any](v T) *T { return &v }

func style() gansi.StyleConfig {
	color := func(c string) gansi.StylePrimitive { return gansi.StylePrimitive{Color: ptr(c)} }
	heading := func(prefix, c string) gansi.StyleBlock {
		return gansi.StyleBlock{StylePrimitive: gansi.StylePrimitive{Prefix: prefix, Color: ptr(c), Bold: ptr(true)}}
	}
	return gansi.StyleConfig{
		Heading:        gansi.StyleBlock{StylePrimitive: gansi.StylePrimitive{BlockSuffix: "\n", Color: ptr("4"), Bold: ptr(true)}},
		H1:             heading("", "5"),
		H2:             heading("", "4"),
		H3:             heading("", "6"),
		H4:             heading("", "6"),
		H5:             heading("", "6"),
		H6:             heading("", "6"),
		BlockQuote:     gansi.StyleBlock{StylePrimitive: gansi.StylePrimitive{Faint: ptr(true)}, Indent: ptr(uint(1)), IndentToken: ptr("▎")},
		List:           gansi.StyleList{LevelIndent: 2},
		Item:           gansi.StylePrimitive{BlockPrefix: "• "},
		Enumeration:    gansi.StylePrimitive{BlockPrefix: ". "},
		Task:           gansi.StyleTask{Ticked: "☑ ", Unticked: "☐ "},
		Emph:           gansi.StylePrimitive{Italic: ptr(true)},
		Strong:         gansi.StylePrimitive{Bold: ptr(true)},
		Strikethrough:  gansi.StylePrimitive{CrossedOut: ptr(true)},
		HorizontalRule: gansi.StylePrimitive{Faint: ptr(true), Format: "\n────────\n"},
		Link:           gansi.StylePrimitive{Color: ptr("4"), Underline: ptr(true)},
		LinkText:       color("6"),
		Image:          gansi.StylePrimitive{Faint: ptr(true)},
		ImageText:      gansi.StylePrimitive{Faint: ptr(true), Format: "[image: {{.text}}]"},
		Code:           gansi.StyleBlock{StylePrimitive: color("2")},
		CodeBlock:      gansi.StyleCodeBlock{StyleBlock: gansi.StyleBlock{StylePrimitive: color("2"), Margin: ptr(uint(2))}},
		HTMLBlock:      gansi.StyleBlock{StylePrimitive: gansi.StylePrimitive{Faint: ptr(true)}},
		HTMLSpan:       gansi.StyleBlock{StylePrimitive: gansi.StylePrimitive{Faint: ptr(true)}},
	}
}

const (
	maxMarkdownLines = 3000
	renderTimeout    = 3 * time.Second
)

// Thousands of nested quote or list markers make the parser take minutes, so
// the run of markers that starts a line is capped.
var deepPrefix = regexp.MustCompile(`(?m)^([ >*+-]{32})[ >*+-]+`)

// Markdown renders already-sanitised Markdown to lines no wider than width.
func Markdown(md string, width int) []string {
	if md == "" || width < 8 {
		return nil
	}
	md = deepPrefix.ReplaceAllString(md, "$1")
	out, err := safeRender(md, width)
	if err != nil { // show the source instead
		out = ansi.Wrap(md, width, "")
	}
	// The renderer decodes entities such as &#27;, so filter what it produced.
	out = strings.Trim(sanitize.Styled(out), "\n")
	var lines []string
	blank := false
	for _, l := range strings.Split(out, "\n") {
		if strings.TrimSpace(ansi.Strip(l)) == "" {
			if !blank {
				lines = append(lines, "")
			}
			blank = true
			continue
		}
		blank = false
		if ansi.StringWidth(l) > width {
			// Renderers pad lines with spaces; only real text is wrapped.
			if w := ansi.StringWidth(strings.TrimRight(ansi.Strip(l), " ")); w <= width {
				l = ansi.Truncate(l, width, "")
			} else {
				lines = append(lines, strings.Split(ansi.Wrap(ansi.Truncate(l, w, ""), width, ""), "\n")...)
				continue
			}
		}
		lines = append(lines, l)
		if len(lines) >= maxMarkdownLines {
			break
		}
	}
	return lines
}

func safeRender(md string, width int) (string, error) {
	type result struct {
		out string
		err error
	}
	done := make(chan result, 1)
	go func() {
		defer func() {
			if p := recover(); p != nil {
				done <- result{err: fmt.Errorf("markdown: %v", p)}
			}
		}()
		r, err := glamour.NewTermRenderer(glamour.WithStyles(style()), glamour.WithWordWrap(width))
		if err != nil {
			done <- result{err: err}
			return
		}
		out, err := r.Render(md)
		done <- result{out, err}
	}()
	select {
	case res := <-done:
		return res.out, res.err
	case <-time.After(renderTimeout):
		return "", errors.New("markdown: took too long")
	}
}

// Page is everything known about the selected project.
type Page struct {
	Name, Path    string
	Details       project.Details
	Loaded        bool // Details and Markdown have arrived
	Markdown      []string
	Visual        int      // rows kept free for the picture of the project
	VisualCaption string   // what the picture shows
	Live          []string // styled lines about what is running, under the picture
	Git           gitinfo.Info
}

// ShortPath abbreviates the home folder.
func ShortPath(p string) string {
	if home := config.HomeDir(); home != "" && strings.HasPrefix(p, home+"/") {
		p = "~" + p[len(home):]
	}
	return sanitize.Line(p)
}

// Ago is a short relative time.
func Ago(t, now time.Time) string {
	d := now.Sub(t)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	case d < 60*24*time.Hour:
		return fmt.Sprintf("%dd ago", int(d.Hours()/24))
	case d < 730*24*time.Hour:
		return fmt.Sprintf("%dmo ago", int(d.Hours()/24/30))
	}
	return fmt.Sprintf("%dy ago", int(d.Hours()/24/365))
}

// VisualRow is the line of the page on which the picture starts.
func VisualRow(p Page, width int) int {
	rows := func(text string) int { return strings.Count(ansi.Wrap(text, max(width, 1), ""), "\n") + 1 }
	return rows(sanitize.Line(p.Name)) + rows(ShortPath(p.Path)) + 1
}

// Lines lays the page out for a width. Empty sections are left out.
func Lines(p Page, width int, now time.Time) []string {
	if width < 1 {
		return nil
	}
	var out []string
	// wrap adds text, indenting continuation lines under the marker.
	wrap := func(marker, text string, st lipgloss.Style) {
		indent := ansi.StringWidth(marker)
		for i, l := range strings.Split(ansi.Wrap(text, max(width-indent, 1), ""), "\n") {
			m := Dim.Render(marker)
			if i > 0 {
				m = strings.Repeat(" ", indent)
			}
			out = append(out, m+st.Render(l))
		}
	}
	section := func(name string) {
		out = append(out, "", Heading.Render(name))
	}
	plain := lipgloss.NewStyle()

	wrap("", sanitize.Line(p.Name), Title)
	wrap("", ShortPath(p.Path), Dim)
	if p.Visual > 0 {
		out = append(out, make([]string, p.Visual+1)...)
		center := func(l string) {
			l = ansi.Truncate(l, width, "…")
			out = append(out, strings.Repeat(" ", max((width-ansi.StringWidth(l))/2, 0))+l)
		}
		if p.VisualCaption != "" {
			center(Dim.Render(sanitize.Line(p.VisualCaption)))
		}
		for _, l := range p.Live {
			center(l)
		}
	} else {
		out = append(out, p.Live...)
	}
	d := p.Details
	if d.Purpose != "" {
		out = append(out, "")
		wrap("", d.Purpose, plain)
	}

	if g := p.Git; g.Repo {
		section("Git")
		if g.Err != "" {
			wrap("", g.Err, Bad)
		} else {
			state := Good.Render("clean")
			if g.Changes > 0 {
				state = Dirty.Render(fmt.Sprintf("● %d %s", g.Changes, plural(g.Changes, "change")))
			}
			line := Branch.Render(g.Branch) + "  " + state
			if g.HasUpstream && (g.Ahead > 0 || g.Behind > 0) {
				line += fmt.Sprintf("  ↑%d ↓%d", g.Ahead, g.Behind)
			}
			out = append(out, strings.Split(ansi.Wrap(line, width, ""), "\n")...)
		}
		if g.Hash != "" {
			wrap("", g.Subject, plain)
			wrap("", g.Hash+" · "+Ago(g.When, now)+" · "+g.Author, Dim)
		}
	}

	if !p.Loaded {
		return append(out, "", Dim.Render("loading…"))
	}
	if d.Empty {
		return append(out, "", Dim.Render("Empty folder."))
	}
	if len(d.Tasks) > 0 {
		section("Open tasks")
		for _, t := range d.Tasks {
			wrap("☐ ", t, plain)
		}
		if d.MoreTasks > 0 {
			wrap("  ", fmt.Sprintf("+%d more", d.MoreTasks), Dim)
		}
	}
	if len(d.Commands) > 0 {
		section("Run")
		for _, c := range d.Commands {
			wrap("$ ", c, Good)
		}
	}
	if len(d.Tree) > 0 {
		section("Files")
		for _, f := range d.Tree {
			st := plain
			if strings.HasSuffix(f, "/") {
				st = Branch
			}
			out = append(out, st.Render(ansi.Truncate(f, width, "…")))
		}
	}
	if len(p.Markdown) > 0 {
		section("README")
		out = append(out, p.Markdown...)
		if d.Cut {
			wrap("", "(README cut off here; it is very large)", Dim)
		}
	}
	return out
}

func plural(n int, word string) string {
	if n == 1 {
		return word
	}
	return word + "s"
}
