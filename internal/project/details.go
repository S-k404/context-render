package project

import (
	"encoding/json"
	"html"
	"os"
	"regexp"
	"slices"
	"strings"

	"context-render/internal/sanitize"
)

const (
	readmeLimit   = 96 << 10
	manifestLimit = 256 << 10
	maxTasks      = 10
	maxCommands   = 12
	maxTree       = 40
	maxPerDir     = 8
)

// Details is what the page shows from a project's files. All strings are
// already stripped of control characters.
type Details struct {
	Purpose   string
	Tasks     []string
	MoreTasks int
	Commands  []string
	Tree      []string
	Readme    string
	Cut       bool // the README was longer than the limit
	Empty     bool // the folder has nothing in it
}

// Load reads a project's files within fixed size limits.
func Load(dir string) Details {
	var d Details
	top := entries(dir, 2000)
	d.Empty = len(top) == 0
	// lower-case name -> real name, regular files and symlinks only
	files := map[string]string{}
	for _, e := range top {
		if !e.IsDir() {
			files[strings.ToLower(e.Name())] = e.Name()
		}
	}
	for _, n := range []string{"readme.md", "readme.markdown", "readme", "readme.txt", "readme.rst"} {
		if real, ok := files[n]; ok {
			if data, cut, err := readFile(dir, real, readmeLimit); err == nil {
				d.Readme = sanitize.Text(strings.ReplaceAll(string(data), "\r\n", "\n"))
				d.Cut = cut
				d.Purpose = purpose(d.Readme)
				break
			}
		}
	}
	for _, n := range []string{"plan.md", "todo.md"} {
		if real, ok := files[n]; ok {
			if data, _, err := readFile(dir, real, manifestLimit); err == nil {
				d.Tasks = append(d.Tasks, openTasks(string(data), n == "todo.md")...)
			}
		}
	}
	if len(d.Tasks) > maxTasks {
		d.MoreTasks = len(d.Tasks) - maxTasks
		d.Tasks = d.Tasks[:maxTasks]
	}
	d.Commands = commands(dir, files, top)
	d.Tree = tree(dir)
	return d
}

var (
	htmlComment = regexp.MustCompile(`(?s)<!--.*?(-->|\z)`)
	htmlTag     = regexp.MustCompile(`<[^>]*>`)
	mdImage     = regexp.MustCompile(`!\[[^\]]*\](\([^)]*\)|\[[^\]]*\])`)
	emptyLink   = regexp.MustCompile(`\[\s*\](\([^)]*\)|\[[^\]]*\])`)
	mdLink      = regexp.MustCompile(`\[([^\]]*)\](\([^)]*\)|\[[^\]]*\])`)
	refDef      = regexp.MustCompile(`^\[[^\]]*\]:`)
	listItem    = regexp.MustCompile(`^([-*+]|\d+[.)])\s`)
	// "Version 1.2.0 (date). What changed: CHANGELOG.md." says nothing about
	// what the project is.
	versionNote = regexp.MustCompile(`(?i)^(?:\w+ )?version v?\d+(?:\.\d+)+(?:\s*\([^)]*\))?` +
		`(?:\s*[·|—-]\s*change ?log(?:\.md)?)?(?:\.(?:\s+|$)|$|\s+(?:change ?log(?:\.md)?\.?\s*)?$)` +
		`(?:what changed:\s*\S+\s*)?`)
)

// linkRow reports a line of short labels, such as "Version 0.3.0 · Changelog"
// or "Install | Use | Docs", which describes nothing.
func linkRow(text string) bool {
	parts := strings.FieldsFunc(text, func(r rune) bool { return strings.ContainsRune("·•|", r) })
	if len(parts) < 2 {
		return false
	}
	for _, p := range parts {
		if len(strings.Fields(p)) > 3 {
			return false
		}
	}
	return true
}

// purpose returns the first real paragraph of prose in a README.
func purpose(md string) string {
	md = htmlComment.ReplaceAllString(md, "")
	lines := strings.Split(md, "\n")
	if len(lines) > 0 && strings.TrimSpace(lines[0]) == "---" { // front matter
		for i := 1; i < len(lines); i++ {
			if strings.TrimSpace(lines[i]) == "---" {
				lines = lines[i+1:]
				break
			}
		}
	}
	var para []string
	fence := ""
	for _, raw := range lines {
		l := strings.TrimSpace(raw)
		if fence != "" {
			if strings.HasPrefix(l, fence) {
				fence = ""
			}
			continue
		}
		if strings.HasPrefix(l, "```") || strings.HasPrefix(l, "~~~") {
			if len(para) > 0 {
				break
			}
			fence = l[:3]
			continue
		}
		// A line of "=" or "-" turns the text above it into a heading.
		if len(para) > 0 && l != "" && (strings.Trim(l, "=") == "" || strings.Trim(l, "-") == "") {
			para = nil
			continue
		}
		quoted := strings.TrimSpace(strings.TrimLeft(l, "> "))
		text := mdImage.ReplaceAllString(quoted, "")
		text = emptyLink.ReplaceAllString(text, "")
		text = mdLink.ReplaceAllString(text, "$1")
		text = htmlTag.ReplaceAllString(text, "")
		text = strings.TrimSpace(sanitize.Line(html.UnescapeString(text)))
		text = strings.TrimSpace(versionNote.ReplaceAllString(text, ""))
		skip := text == "" || len(para) == 0 && linkRow(text) || strings.HasPrefix(text, "#") || strings.HasPrefix(text, "|") ||
			strings.HasPrefix(text, "<") || strings.HasPrefix(text, "[!") || refDef.MatchString(quoted) ||
			listItem.MatchString(text) || strings.HasPrefix(raw, "    ") && len(para) == 0 ||
			strings.Trim(text, "-=*_ ·•|") == ""
		if skip {
			if len(para) > 0 {
				break
			}
			continue
		}
		para = append(para, text)
		if len(para) > 8 {
			break
		}
	}
	p := strings.NewReplacer("**", "", "__", "", "`", "").Replace(strings.Join(para, " "))
	if r := []rune(p); len(r) > 280 {
		p = strings.TrimSpace(string(r[:280])) + "…"
	}
	return p
}

var (
	openBox = regexp.MustCompile(`^\s*(?:[-*+]|\d+[.)])\s+\[ \]\s+(.+)$`)
	anyBox  = regexp.MustCompile(`(?m)^\s*(?:[-*+]|\d+[.)])\s+\[[ xX]\]\s`)
	bullet  = regexp.MustCompile(`^(?:[-*+]|\d+[.)])\s+(.+)$`)
)

// openTasks returns unchecked checkboxes. A TODO.md without any checkboxes is
// read as a plain list, so its top-level bullets count.
func openTasks(md string, todoFile bool) []string {
	plain := todoFile && !anyBox.MatchString(md)
	var out []string
	fenced := false
	for _, l := range strings.Split(md, "\n") {
		l = strings.TrimRight(l, "\r")
		if strings.HasPrefix(strings.TrimSpace(l), "```") {
			fenced = !fenced
		}
		if fenced {
			continue
		}
		m := openBox.FindStringSubmatch(l)
		if m == nil && plain {
			m = bullet.FindStringSubmatch(l)
		}
		if m != nil {
			t := mdLink.ReplaceAllString(m[1], "$1")
			t = strings.NewReplacer("**", "", "`", "", "~~", "").Replace(t)
			if t = strings.TrimSpace(sanitize.Line(t)); t != "" {
				out = append(out, clip(t, 160))
			}
			if len(out) >= 200 {
				break
			}
		}
	}
	return out
}

func clip(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

var (
	makeTarget = regexp.MustCompile(`(?m)^([A-Za-z0-9][A-Za-z0-9_.-]*)[ \t]*:(?:[^=:]|$)`)
	justRecipe = regexp.MustCompile(`(?m)^([A-Za-z][A-Za-z0-9_-]*)(?:[ \t]+[^:=\n]*)?:(?:[^=]|$)`)
	tomlHeader = regexp.MustCompile(`^\[([^\]]+)\]`)
	tomlKey    = regexp.MustCompile(`^"?([A-Za-z0-9_.-]+)"?\s*=`)
	safeName   = regexp.MustCompile(`^[A-Za-z0-9_.:@/-]+$`)
)

// commands detects how a project is run. Only names are shown, never the
// script bodies, which may embed secrets.
func commands(dir string, files map[string]string, top []os.DirEntry) []string {
	var out []string
	read := func(name string) (string, bool) {
		real, ok := files[strings.ToLower(name)]
		if !ok {
			return "", false
		}
		data, _, err := readFile(dir, real, manifestLimit)
		return string(data), err == nil
	}
	has := func(name string) bool { _, ok := files[strings.ToLower(name)]; return ok }
	add := func(c string) { out = append(out, clip(sanitize.Line(c), 80)) }

	if s, ok := read("package.json"); ok {
		var pkg struct {
			Scripts map[string]any `json:"scripts"`
		}
		if json.Unmarshal([]byte(s), &pkg) == nil {
			mgr := "npm"
			switch {
			case has("pnpm-lock.yaml"):
				mgr = "pnpm"
			case has("yarn.lock"):
				mgr = "yarn"
			case has("bun.lockb"), has("bun.lock"):
				mgr = "bun"
			}
			var names []string
			for n := range pkg.Scripts {
				if safeName.MatchString(n) {
					names = append(names, n)
				}
			}
			rank := func(n string) int {
				if i := slices.Index([]string{"dev", "start", "build", "test"}, n); i >= 0 {
					return i
				}
				return 4
			}
			slices.SortFunc(names, func(a, b string) int {
				if d := rank(a) - rank(b); d != 0 {
					return d
				}
				return strings.Compare(a, b)
			})
			for _, n := range names[:min(len(names), 6)] {
				add(mgr + " run " + n)
			}
		}
	}
	if has("Cargo.toml") {
		add("cargo run")
		add("cargo test")
	}
	if has("go.mod") {
		if has("main.go") {
			add("go run .")
		}
		n := 0
		for _, e := range entries(dir+"/cmd", 50) {
			if e.IsDir() && safeName.MatchString(e.Name()) && n < 4 {
				add("go run ./cmd/" + e.Name())
				n++
			}
		}
		add("go test ./...")
	}
	if s, ok := read("pyproject.toml"); ok {
		section, n := "", 0
		for _, l := range strings.Split(s, "\n") {
			l = strings.TrimSpace(l)
			if m := tomlHeader.FindStringSubmatch(l); m != nil {
				section = m[1]
				continue
			}
			if section == "project.scripts" || section == "tool.poetry.scripts" {
				if m := tomlKey.FindStringSubmatch(l); m != nil && n < 4 {
					add(m[1])
					n++
				}
			}
		}
		if n == 0 {
			add("pip install -e .")
		}
	}
	if has("manage.py") {
		add("python3 manage.py runserver")
	} else {
		for _, f := range []string{"main.py", "app.py"} {
			if has(f) {
				add("python3 " + f)
				break
			}
		}
	}
	for _, f := range []string{"compose.yaml", "compose.yml", "docker-compose.yml", "docker-compose.yaml"} {
		if has(f) {
			add("docker compose up")
			break
		}
	}
	targets := func(file, prefix string, re *regexp.Regexp) {
		if s, ok := read(file); ok {
			var seen []string
			for _, m := range re.FindAllStringSubmatch(s, -1) {
				if len(seen) < 5 && !slices.Contains(seen, m[1]) {
					seen = append(seen, m[1])
					add(prefix + " " + m[1])
				}
			}
		}
	}
	targets("Makefile", "make", makeTarget)
	targets("justfile", "just", justRecipe)
	if has("Package.swift") {
		add("swift run")
	}
	return out[:min(len(out), maxCommands)]
}

var skipDirs = map[string]bool{
	"node_modules": true, "dist": true, "build": true, "target": true, "venv": true,
	"__pycache__": true, "vendor": true, "coverage": true, "out": true, "bin": true,
	"obj": true, "DerivedData": true, "Pods": true,
}

// tree lists two levels of the folder, without hidden entries, dependencies or
// build output.
func tree(dir string) []string {
	var out []string
	more := false
	var walk func(path, indent string, depth, limit int)
	walk = func(path, indent string, depth, limit int) {
		var es []os.DirEntry
		for _, e := range entries(path, 500) {
			if strings.HasPrefix(e.Name(), ".") || e.IsDir() && skipDirs[e.Name()] {
				continue
			}
			es = append(es, e)
		}
		slices.SortFunc(es, func(a, b os.DirEntry) int {
			if a.IsDir() != b.IsDir() {
				if a.IsDir() {
					return -1
				}
				return 1
			}
			return strings.Compare(strings.ToLower(a.Name()), strings.ToLower(b.Name()))
		})
		for i, e := range es {
			if len(out) >= maxTree {
				more = true
				return
			}
			if i >= limit {
				out = append(out, indent+"…")
				return
			}
			name := sanitize.Line(e.Name())
			if e.IsDir() {
				name += "/"
			}
			out = append(out, indent+name)
			if e.IsDir() && depth > 1 {
				walk(path+"/"+e.Name(), indent+"  ", depth-1, maxPerDir)
			}
		}
	}
	walk(dir, "", 2, 20)
	if more {
		out = append(out, "…")
	}
	return out
}
