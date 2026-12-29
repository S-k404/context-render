package ui

import (
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"context-render/internal/project"
	"context-render/internal/render"
	"context-render/internal/sanitize"
)

var (
	selectedStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("5"))
	followStyle   = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("2"))
	manualStyle   = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("3"))
)

func (m *Model) View() tea.View {
	v := tea.NewView(m.Screen())
	v.AltScreen = true
	v.MouseMode = tea.MouseModeCellMotion
	v.WindowTitle = "ctx"
	v.Images = m.pictures()
	return v
}

// Screen is the whole sidebar as text, exactly the window's size or smaller.
func (m *Model) Screen() string {
	if m.width < 8 || m.height < 4 {
		return ansi.Truncate("ctx: too small", max(m.width, 0), "")
	}
	rows, pageRows := m.layout()
	vis := m.visible()
	lines := []string{m.header(len(vis))}

	for i := m.listTop; i < m.listTop+rows; i++ {
		switch {
		case i < len(vis):
			lines = append(lines, m.row(vis[i]))
		case i == 0 && len(m.projects) == 0:
			lines = append(lines, render.Dim.Render("  no projects found"))
		case i == 0:
			lines = append(lines, render.Dim.Render("  no matches"))
		default:
			lines = append(lines, "")
		}
	}

	page := m.pageLines()
	top := max(0, min(m.pageTop, len(page)-pageRows))
	divider := strings.Repeat("─", m.width)
	if len(page) > pageRows && pageRows > 0 {
		pct := " " + strconv.Itoa(100*top/(len(page)-pageRows)) + "% "
		divider = strings.Repeat("─", max(m.width-len(pct)-1, 0)) + pct + "─"
	}
	lines = append(lines, render.Dim.Render(divider))
	for i := top; i < top+pageRows; i++ {
		if i < len(page) {
			lines = append(lines, page[i])
		} else {
			lines = append(lines, "")
		}
	}
	lines = append(lines, m.footer())
	for i, l := range lines {
		lines[i] = ansi.Truncate(l, m.width, "…")
	}
	return strings.Join(lines, "\n")
}

// spread puts left and right at the two edges.
func (m *Model) spread(left, right string) string {
	gap := m.width - ansi.StringWidth(left) - ansi.StringWidth(right)
	return left + strings.Repeat(" ", max(gap, 1)) + right
}

func (m *Model) header(shown int) string {
	mode := manualStyle.Render("MANUAL")
	switch {
	case m.lost:
		mode = render.Bad.Render("UNPAIRED")
	case m.follow:
		mode = followStyle.Render("FOLLOW")
	}
	count := strconv.Itoa(shown)
	if shown != len(m.projects) {
		count += "/" + strconv.Itoa(len(m.projects))
	}
	left := mode
	if m.filtering || m.filter != "" {
		f := sanitize.Line(m.filter)
		if m.filtering {
			f += "█"
		}
		// Keep the end of a long filter in view.
		room := max(m.width-ansi.StringWidth(mode)-len(count)-4, 1)
		if w := ansi.StringWidth(f); w > room {
			f = ansi.TruncateLeft(f, w-room+1, "…")
		}
		left += " /" + f
	}
	return m.spread(left, render.Dim.Render(count))
}

func (m *Model) row(p project.Project) string {
	mark, nameStyle := "  ", lipgloss.NewStyle()
	if p.Path == m.selected {
		mark, nameStyle = selectedStyle.Render("▌ "), selectedStyle
	}
	g := m.git[p.Path]
	branch := ansi.Truncate(g.Branch, max(m.width/3, 6), "…")
	dot := " "
	if g.Changes > 0 {
		dot = render.Dirty.Render("●")
	}
	right := render.Dim.Render(branch) + " " + dot
	if marks := m.show.marks(p.Path); marks != "" {
		right = marks + " " + right
	}
	room := m.width - 2 - ansi.StringWidth(right) - 1
	name := ansi.Truncate(sanitize.Line(p.Name), max(room, 4), "…")
	return m.spread(mark+nameStyle.Render(name), right)
}

// footer shows the status message, or as many key hints as fit. Quit always
// fits, and no hint is cut in half.
func (m *Model) footer() string {
	if m.status != "" {
		return render.Dirty.Render(ansi.Truncate(sanitize.Line(m.status), m.width, "…"))
	}
	hints := []string{"⏎ go", "j/k move", "f follow", "/ filter", "t tab", "e edit", "p 3D", "space scroll"}
	last := "q quit"
	switch {
	case m.filtering:
		hints, last = []string{"⏎ keep", "↑↓ move"}, "esc clear"
	case m.session == nil && m.tabs != nil:
		hints = []string{"j/k move", "/ filter", "t tab", "e edit", "p 3D", "space scroll"}
	case m.session == nil:
		hints = []string{"j/k move", "/ filter", "e edit", "p 3D", "space scroll"}
	}
	out := ""
	for _, h := range hints {
		if ansi.StringWidth(out)+ansi.StringWidth(h)+ansi.StringWidth(last)+4 > m.width {
			break
		}
		out += h + "  "
	}
	return render.Dim.Render(out + last)
}
