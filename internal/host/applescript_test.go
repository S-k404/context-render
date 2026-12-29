package host

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The scripts are compiled against Ghostty's dictionary. Compiling runs nothing.
func TestScriptsCompile(t *testing.T) {
	if _, err := os.Stat("/Applications/Ghostty.app"); err != nil {
		t.Skip("Ghostty not installed")
	}
	for name, src := range map[string]string{
		"list": scriptList, "list_detailed": scriptListDetailed, "pane": scriptPane, "open": scriptOpen,
		"auto_open": scriptAutoOpen,
		"focus":     scriptFocus, "type": scriptType, "newtab": scriptNewTab, "window": scriptWindow, "resize": scriptResize, "close": scriptClose,
		"shown": scriptShown,
	} {
		lang := "AppleScript"
		if name == "shown" {
			lang = "JavaScript"
		}
		cmd := exec.Command("/usr/bin/osacompile", "-l", lang, "-o", filepath.Join(t.TempDir(), name+".scpt"), "-")
		in, err := cmd.StdinPipe()
		if err != nil {
			t.Fatal(err)
		}
		go func() { in.Write([]byte(src)); in.Close() }()
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Errorf("%s: %v: %s", name, err, out)
		}
	}
}

// Which windows count as in view, tried on made-up window lists.
func TestSeen(t *testing.T) {
	if _, err := os.Stat(osascript); err != nil {
		t.Skip("not macOS")
	}
	win := func(owner string, layer int, alpha float64, x, y, w, h int) string {
		return fmt.Sprintf(`{kCGWindowOwnerName:%q,kCGWindowLayer:%d,kCGWindowAlpha:%g,kCGWindowBounds:{X:%d,Y:%d,Width:%d,Height:%d}}`, owner, layer, alpha, x, y, w, h)
	}
	term := win("Ghostty", 0, 1, 0, 33, 1000, 800)
	tests := []struct {
		name    string
		windows []string // front to back
		want    string
	}{
		{"alone", []string{term}, "true"},
		{"on another space", []string{win("Browser", 0, 1, 0, 33, 1000, 800)}, "false"},
		{"only its menu bar strip", []string{win("Ghostty", 0, 1, 0, 0, 1000, 33)}, "false"},
		{"fully covered", []string{win("Browser", 0, 1, 0, 33, 1000, 800), term}, "false"},
		{"in front of the browser", []string{term, win("Browser", 0, 1, 0, 33, 1000, 800)}, "true"},
		{"half covered", []string{win("Browser", 0, 1, 500, 33, 500, 800), term}, "true"},
		{"under a see-through window", []string{win("Pen", 0, 0.4, 0, 0, 2000, 2000), term}, "true"},
		{"under an overlay", []string{win("Pen", 25, 1, 0, 0, 2000, 2000), term}, "true"},
		{"second window in view", []string{win("Browser", 0, 1, 0, 33, 1000, 800), term, win("Ghostty", 0, 1, 1200, 33, 800, 800)}, "true"},
	}
	var ask []string
	for _, tt := range tests {
		ask = append(ask, "seen(["+strings.Join(tt.windows, ",")+"])")
	}
	src := strings.Replace(scriptShown, "function run()", "function unused()", 1) + "\n[" + strings.Join(ask, ",") + "].join(' ')"
	cmd := exec.Command(osascript, "-l", "JavaScript", "-")
	cmd.Stdin = strings.NewReader(src)
	out, err := cmd.CombinedOutput()
	got := strings.Fields(string(out))
	if err != nil || len(got) != len(tests) {
		t.Fatalf("%v: %s", err, out)
	}
	for i, tt := range tests {
		if got[i] != tt.want {
			t.Errorf("%s: in view = %s, want %s", tt.name, got[i], tt.want)
		}
	}
}
