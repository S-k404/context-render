package ui

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"context-render/internal/live"
)

// onStage returns a sidebar whose terminal can draw, with its first picture.
func onStage(t *testing.T, p tea.ImageProtocol) (*Model, string) {
	t.Helper()
	m, root := setup(t, true)
	os.WriteFile(filepath.Join(root, "alpha", "main.go"), []byte("package main\n"), 0o644)
	m.show.stage, m.show.filesBusy = nil, false // the first look was never run
	run(t, m, m.enter())
	m.Update(tea.ImageSupportMsg{Protocol: p, CellWidth: 8, CellHeight: 16})
	m.show.waiting = false
	run(t, m, m.nextFrame(0))
	if m.show.frame == nil {
		t.Fatal("no picture was taken")
	}
	return m, root
}

// run feeds one command's message back and returns what comes next.
func run(t *testing.T, m *Model, cmd tea.Cmd) {
	t.Helper()
	for range 2 { // a tick, then the frame it takes
		if cmd == nil {
			return
		}
		msg := cmd()
		_, cmd = m.Update(msg)
		if _, ok := msg.(frameTick); !ok {
			return
		}
	}
}

func TestPictureFollowsThePage(t *testing.T) {
	m, _ := onStage(t, tea.ImageProtocolKitty)
	im := m.pictures()
	if len(im) != 1 {
		t.Fatal("no picture in the view")
	}
	lines := strings.Split(ansi.Strip(m.Screen()), "\n")
	caption := slices.IndexFunc(lines, func(l string) bool { return strings.Contains(l, "1 file · Go") })
	if caption != im[0].Y+im[0].Height {
		t.Errorf("picture at %d+%d, caption at line %d", im[0].Y, im[0].Height, caption)
	}
	for i := im[0].Y; i < caption; i++ {
		if strings.TrimSpace(lines[i]) != "" {
			t.Errorf("text under the picture: %q", lines[i])
		}
	}
	if b := im[0].Image.Bounds(); b.Dx() != 41*8 || b.Dy() != im[0].Height*16 {
		t.Errorf("picture of %v for %dx%d cells", b, im[0].Width, im[0].Height)
	}
	y := im[0].Y
	press(m, "J")
	if m.pageTop == 1 && m.pictures()[0].Y != y-1 {
		t.Error("the picture did not scroll with the page")
	}
	list, page := m.layout()
	if c := m.pictures()[0].Clip; c.Min.Y != list+2 || c.Max.Y != list+2+page {
		t.Errorf("clip = %v", c)
	}
}

func TestSpinPauseAndSwitch(t *testing.T) {
	m, root := onStage(t, tea.ImageProtocolHalfBlocks)
	if b := m.show.frame.Bounds(); b.Dx() != 41 {
		t.Errorf("block picture is %v", b)
	}
	if !m.show.spins() || !m.show.waiting {
		t.Error("the next picture is not planned")
	}
	press(m, "p")
	if m.show.spins() {
		t.Error("p did not pause")
	}
	press(m, "p")
	if !m.show.spins() {
		t.Error("the second p did not resume")
	}
	m.Update(cwdMsg{path: filepath.Join(root, "beta")})
	if m.show.path != m.selected || m.show.frame != nil || len(m.pictures()) != 0 {
		t.Error("the old project's picture stayed")
	}
}

func TestSaverStopsSpinning(t *testing.T) {
	m, _ := onStage(t, tea.ImageProtocolKitty)
	m.Update(powerMsg{Battery: true, Percent: 31})
	if !m.show.spins() {
		t.Error("stopped at 31%")
	}
	m.Update(powerMsg{Battery: true, Percent: 30})
	if m.show.spins() || !strings.Contains(m.status, "30%") {
		t.Errorf("at 30%%: spins %v, status %q", m.show.spins(), m.status)
	}
	press(m, "p") // the user insists
	if !m.show.spins() {
		t.Error("p does not spin on a low battery")
	}
	m.Update(powerMsg{Battery: false, Percent: 30})
	m.Update(powerMsg{Battery: true, Percent: 29})
	if m.show.spins() {
		t.Error("the next low battery is ignored")
	}
	m.Update(powerMsg{Battery: false, Percent: 29})
	if !m.show.spins() {
		t.Error("does not spin when plugged in")
	}
}

func TestHiddenTabRests(t *testing.T) {
	m, _ := onStage(t, tea.ImageProtocolKitty)
	m.show.waiting, m.show.filesBusy, m.show.liveBusy, m.scanBusy, m.pageBusy, m.gitBusy = false, false, false, false, false, false
	m.Update(cwdMsg{path: m.selected, hidden: true})
	if m.nextFrame(0) != nil {
		t.Error("draws in a hidden tab")
	}
	for _, tick := range []tea.Msg{filesTick{m.show.filesRound}, liveTick{m.show.liveRound}} {
		if _, cmd := m.Update(tick); cmd != nil {
			t.Errorf("%T still works in a hidden tab", tick)
		}
	}
	m.Update(rescanTick{})
	if m.scanBusy || !m.stale {
		t.Error("asks git about every project in a hidden tab")
	}
	m.Update(cwdMsg{path: m.selected})
	if !m.show.waiting && !m.show.frameBusy {
		t.Error("does not draw again when back in sight")
	}
	if !m.show.filesBusy || !m.show.liveBusy || !m.scanBusy || m.stale {
		t.Error("does not look at everything again when back in sight")
	}
	m.show.waiting, m.show.frameBusy = false, false
	m.Update(powerMsg{Percent: 100, Locked: true})
	if m.nextFrame(0) != nil {
		t.Error("draws behind the lock screen")
	}
	m.Update(powerMsg{Percent: 100})
	if !m.show.waiting {
		t.Error("does not draw again after unlocking")
	}
}

func TestLiveMarks(t *testing.T) {
	m, root := setup(t, true)
	alpha, beta := filepath.Join(root, "alpha"), filepath.Join(root, "beta")
	os.MkdirAll(filepath.Join(beta, "src"), 0o755)
	m.Update(liveMsg(assign(m.projects, live.State{
		Agents: []live.Agent{
			{Tool: "claude", Status: "idle", PID: 1, Cwd: alpha}, {Tool: "claude", Status: "busy", PID: 2, Cwd: alpha},
			{Tool: "claude", Status: "busy", PID: 3, Cwd: alpha}, {Tool: "agy", PID: 4, Cwd: alpha},
			{Tool: "claude", Status: "waiting", PID: 5, Cwd: filepath.Join(beta, "src")}, {Tool: "codex", PID: 6, Cwd: "/"},
		},
		Servers: []live.Server{{Name: "node", Ports: []int{5173}, Cwd: alpha}, {Name: "db-1", Cwd: alpha}},
	})))
	if got := ansi.Strip(m.show.marks(alpha)); got != "◆◆" {
		t.Errorf("marks of alpha = %q", got)
	}
	if got := ansi.Strip(m.show.marks(beta)); got != "?" {
		t.Errorf("marks of beta = %q", got)
	}
	got := ansi.Strip(strings.Join(m.liveLines(alpha), "\n"))
	if want := "◆ Claude busy ×2\n◆ Antigravity running\n◇ Claude idle\n● running :5173 db-1"; got != want {
		t.Errorf("lines =\n%s", got)
	}
	for _, l := range strings.Split(m.Screen(), "\n") {
		if w := ansi.StringWidth(l); w > m.width {
			t.Errorf("line of %d columns: %q", w, ansi.Strip(l))
		}
	}
	if i := indexOf(m.projects, alpha); assign(m.projects[i:i+1], live.State{Agents: []live.Agent{{Tool: "codex", Cwd: "/"}}})[alpha].agents != nil {
		t.Error("an agent outside the projects was counted")
	}
}

func TestOneRoundOfLooks(t *testing.T) {
	m, _ := setup(t, true)
	m.show.filesBusy = false
	m.Update(filesMsg{path: m.show.path})
	old := filesTick{m.show.filesRound}
	m.show.filesBusy = false
	m.Update(filesMsg{path: m.show.path}) // an early look, as after a switch
	if _, cmd := m.Update(old); cmd != nil {
		t.Error("an outdated tick started another look")
	}
	if _, cmd := m.Update(filesTick{m.show.filesRound}); cmd == nil {
		t.Error("the newest tick did nothing")
	}
}
