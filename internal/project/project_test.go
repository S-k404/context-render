package project

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
)

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestScanAndContaining(t *testing.T) {
	root := t.TempDir()
	for _, d := range []string{"Card Wallet/src/deep", "empty", "alpha", ".hidden", "skip-me"} {
		os.MkdirAll(filepath.Join(root, d), 0o755)
	}
	write(t, filepath.Join(root, "loose.md"), "x")
	os.Symlink(filepath.Join(root, "alpha"), filepath.Join(root, "link"))
	os.Symlink(filepath.Join(root, "loose.md"), filepath.Join(root, "filelink"))

	ps := Scan([]string{root, "/does/not/exist"}, []string{"skip-*"})
	var names []string
	for _, p := range ps {
		names = append(names, p.Name)
	}
	if want := []string{"alpha", "Card Wallet", "empty", "link"}; !slices.Equal(names, want) {
		t.Fatalf("got %q", names)
	}
	at := func(dir string) string {
		if i := Containing(ps, dir); i >= 0 {
			return ps[i].Name
		}
		return ""
	}
	for dir, want := range map[string]string{
		filepath.Join(root, "Card Wallet"):          "Card Wallet",
		filepath.Join(root, "Card Wallet/src/deep"): "Card Wallet",
		filepath.Join(root, "link"):                 "link",
		root:                                        "",
		"/":                                         "",
		"relative":                                  "",
	} {
		if got := at(dir); got != want {
			t.Errorf("Containing(%q) = %q, want %q", dir, got, want)
		}
	}
	if d := Load(filepath.Join(root, "empty")); !d.Empty || d.Purpose != "" || len(d.Tree) != 0 {
		t.Errorf("empty folder: %+v", d)
	}
}

func TestLoad(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "README.md"), "---\nt: 1\n---\n<p align=\"center\"><img src=\"x.png\"></p>\n"+
		"<!-- hidden\ncomment -->\n# Title\n\n[![CI](badge.svg)](url) ![shot](a.png)\n\n```sh\nnot this\n```\n\n"+
		"A **small** tool that [does things](http://x)\nover two lines.\n\nSecond paragraph.\x1b]0;pwn\x07\n")
	write(t, filepath.Join(dir, "PLAN.md"), "- [x] done\n- [ ] first `task`\n* [ ] second\x1b[2J\n```\n- [ ] in code\n```\n1. [ ] third\n")
	write(t, filepath.Join(dir, "TODO.md"), "- plain item\n")
	write(t, filepath.Join(dir, "package.json"), `{"scripts":{"zz":"x","test":"y","dev":"SECRET=abc z","bad name\u001b":"q"}}`)
	write(t, filepath.Join(dir, "pnpm-lock.yaml"), "")
	write(t, filepath.Join(dir, "go.mod"), "module x")
	write(t, filepath.Join(dir, "cmd/tool/main.go"), "package main")
	write(t, filepath.Join(dir, "Makefile"), "VAR:=1\nall: build\n\techo\n.PHONY: all\nbuild:\n")
	write(t, filepath.Join(dir, "pyproject.toml"), "[project.scripts]\nmytool = \"a:b\"\n")
	write(t, filepath.Join(dir, "compose.yml"), "")
	write(t, filepath.Join(dir, "node_modules/x/y.js"), "")
	write(t, filepath.Join(dir, ".env"), "TOKEN=1")

	d := Load(dir)
	if want := "A small tool that does things over two lines."; d.Purpose != want {
		t.Errorf("purpose %q", d.Purpose)
	}
	if want := []string{"first task", "second", "third", "plain item"}; !slices.Equal(d.Tasks, want) {
		t.Errorf("tasks %q", d.Tasks)
	}
	want := []string{"pnpm run dev", "pnpm run test", "pnpm run zz", "go run ./cmd/tool", "go test ./...", "mytool", "docker compose up", "make all", "make build"}
	if !slices.Equal(d.Commands, want) {
		t.Errorf("commands %q", d.Commands)
	}
	tree := strings.Join(d.Tree, "|")
	if strings.Contains(tree, "node_modules") || strings.Contains(tree, ".env") || !strings.Contains(tree, "cmd/|  tool/") {
		t.Errorf("tree %q", tree)
	}
	if strings.ContainsAny(d.Readme+d.Purpose+strings.Join(d.Tasks, ""), "\x1b\x07") {
		t.Error("control characters survived")
	}
}

func TestPurposeSkipsLinkRows(t *testing.T) {
	const want = "Self-hosted game server portal."
	for _, row := range []string{
		"**Version 0.3.0** · [Changelog](CHANGELOG.md)",
		"[Install](#a) | [Use](#b) | [Docs](c.md)",
	} {
		if got := purpose("# x\n\n" + row + "\n\n" + want + "\n"); got != want {
			t.Errorf("%s: purpose %q", row, got)
		}
	}
	keep := "A small server for games · runs on a Raspberry Pi"
	if got := purpose("# x\n\n" + keep + "\n"); got != keep {
		t.Errorf("real tagline lost: %q", got)
	}
}

func TestEnvFilesAreNeverRead(t *testing.T) {
	outside := t.TempDir()
	write(t, filepath.Join(outside, "secret.md"), "OUTSIDE-SECRET")
	for _, target := range []string{".env", ".env.local", "prod.env", ".envrc", "outside"} {
		dir := t.TempDir()
		to := filepath.Join(dir, target)
		if target == "outside" {
			to = filepath.Join(outside, "secret.md")
		} else {
			write(t, to, "TOKEN=ENV-SECRET\n- [ ] ENV-SECRET\n")
		}
		for _, link := range []string{"README.md", "PLAN.md", "Makefile", "package.json"} {
			os.Symlink(to, filepath.Join(dir, link))
		}
		d := Load(dir)
		if all := d.Readme + d.Purpose + strings.Join(append(d.Tasks, d.Commands...), ""); strings.Contains(all, "SECRET") {
			t.Errorf("%s was read through a symlink: %q", target, all)
		}
		if _, _, err := readFile(dir, target, 100); err == nil && target != "outside" {
			t.Errorf("readFile(%s) succeeded", target)
		}
	}
}

func TestLimits(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "README.md"), strings.Repeat("word ", 200_000))
	// A pipe must not block the reader.
	if err := syscall.Mkfifo(filepath.Join(dir, "PLAN.md"), 0o600); err != nil {
		t.Fatal(err)
	}
	for i := range 200 {
		write(t, filepath.Join(dir, "d", "f"+strings.Repeat("x", i%7)+string(rune('a'+i%26))+strings.Repeat("y", i/26)), "")
	}
	d := Load(dir)
	if len(d.Readme) > readmeLimit || !d.Cut || len(d.Tree) > maxTree+1 || len(d.Purpose) > 1200 {
		t.Fatalf("limits: readme %d cut %v tree %d purpose %d", len(d.Readme), d.Cut, len(d.Tree), len(d.Purpose))
	}
}

func TestPurposeSkipsVersionNotes(t *testing.T) {
	for in, want := range map[string]string{
		"# X\n\nVersion 1.0.1 · [Changelog](CHANGELOG.md)\n\nReal text.":                              "Real text.",
		"# X\n\nMac version 1.3.0 (24 December 2026). What changed: [CHANGELOG.md](C).\n\nReal text.": "Real text.",
		"# X\n\nVersion 0.2.0 ([changes](C)). Private summaries.":                                     "Private summaries.",
		"# X\n\nVersion 3.0.1 ([changes](C)).\n\nReal text.":                                          "Real text.",
		"# X\n\nVersion 1.2 of the protocol, in Go.":                                                  "Version 1.2 of the protocol, in Go.",
	} {
		if got := purpose(in); got != want {
			t.Errorf("%q gave %q", in, got)
		}
	}
}
