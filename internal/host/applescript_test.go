package host

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// The scripts are compiled against Ghostty's dictionary. Compiling runs nothing.
func TestScriptsCompile(t *testing.T) {
	if _, err := os.Stat("/Applications/Ghostty.app"); err != nil {
		t.Skip("Ghostty not installed")
	}
	for name, src := range map[string]string{
		"list": scriptList, "list_detailed": scriptListDetailed, "pane": scriptPane, "shown": scriptShown, "open": scriptOpen,
		"auto_open": scriptAutoOpen,
		"focus":     scriptFocus, "type": scriptType, "newtab": scriptNewTab, "window": scriptWindow, "resize": scriptResize, "close": scriptClose,
	} {
		cmd := exec.Command("/usr/bin/osacompile", "-o", filepath.Join(t.TempDir(), name+".scpt"), "-")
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
