package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"context-render/internal/sculpt"
	"context-render/internal/ui"
)

// modelCmd explains how to make a model for a project. It is written for
// people and for the coding agents that they ask.
func modelCmd(args []string, out io.Writer) error {
	dir := "."
	switch {
	case len(args) > 1 || len(args) == 1 && strings.HasPrefix(args[0], "-"):
		return errors.New("usage: ctx model [dir]")
	case len(args) == 1:
		dir = args[0]
	}
	dir, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		return fmt.Errorf("%s is not a folder", dir)
	}
	files := ui.ModelFiles(filepath.Base(dir), dir)
	fmt.Fprintf(out, "%s\n## Where it goes\n\n%s\nor, to share it with the project:\n%s\n", sculpt.Guide, files[0], files[1])
	for _, f := range files {
		if _, err := os.Lstat(f); err == nil {
			fmt.Fprintf(out, "\nThere is one now: %s\n", f)
			break
		}
	}
	return nil
}
