package ui

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
)

var guiEditors = []string{"code", "code-insiders", "cursor", "windsurf", "antigravity", "zed", "subl", "mate",
	"bbedit", "nova", "open", "idea", "goland", "pycharm", "webstorm", "mvim", "gvim"}

// Editor decides how to open a folder. A GUI editor is started on its own; a
// terminal editor needs a terminal, with the folder as its working directory.
func Editor(configured string, getenv func(string) string, lookPath func(string) (string, error)) (argv []string, gui bool) {
	cmd := ""
	for _, c := range []string{configured, getenv("VISUAL"), getenv("EDITOR")} {
		if cmd = strings.TrimSpace(c); cmd != "" {
			break
		}
	}
	if cmd == "" {
		for _, c := range []string{"code", "cursor", "zed", "subl", "nvim", "vim", "nano"} {
			if _, err := lookPath(c); err == nil {
				cmd = c
				break
			}
		}
	}
	if cmd == "" {
		return nil, false
	}
	argv = strings.Fields(cmd)
	if st, err := os.Stat(cmd); err == nil && !st.IsDir() {
		argv = []string{cmd} // a path with spaces
	}
	if p, err := lookPath(argv[0]); err == nil {
		argv[0] = p
	}
	gui = slices.Contains(guiEditors, filepath.Base(argv[0]))
	if gui {
		argv = slices.DeleteFunc(argv, func(a string) bool { return a == "-w" || a == "--wait" })
	}
	return argv, gui
}
