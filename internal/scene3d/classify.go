package scene3d

import (
	"hash/fnv"
	"os"
	"path/filepath"
	"strings"
)

// Hint holds the read-only signals used to choose a project's 3D scene.
type Hint struct {
	Name     string
	Path     string
	Purpose  string
	Readme   string
	Commands []string
	Tree     []string
	Exts     Exts   // file-type counts from ScanExts; may be empty
	Override string // optional config override: built-in name or .obj/.stl path
}

// Exts counts files by type in the top levels of a project.
type Exts struct {
	Model3D, Code, Audio, Image, Doc, Minecraft int
}

type rule struct {
	kind  string
	terms []string
}

// rules map project types to 3D scenes. Order breaks ties, so the more
// specific types come first (a Minecraft server is Minecraft, not "a server").
var rules = []rule{
	{"voxel", []string{
		"minecraft", "mc server", "mc-server", "mcserver", "voxel", "fabric", "forge", "datapack", "modpack", "modded",
		"creeper", "bukkit", "spigot", "paper mc",
	}},
	{"audio", []string{
		"music", "audio", "sampler", "synthesizer", "synth", "tts", "kokoro", "speech", "lyrics",
		"visualiser", "visualizer", "sound", "midi", "screen reader", "voice", "podcast", "equalizer", "song",
		"spotify", "playlist",
	}},
	{"modelling", []string{
		"stl", "3mf", "cad", "blender", "openscad", "fusion 360", "3d print", "3d-print", "printable",
		"enclosure", "filament", "slicer", "bambu", "prusa", "3d model", "homelab rack",
	}},
	{"study", []string{
		"university", "uni", "course", "coursera", "campus", "exam", "lecture",
		"assignment", "student", "semester", "study", "homework", "quiz", "professor", "syllabus", "timetable",
	}},
	{"circuit", []string{
		"arduino", "portenta", "raspberry", "pi-5", "pi5", "thermal", "pcb", "solder",
		"silkscreen", "hardware", "firmware", "gpio", "esp32", "stm32", "microcontroller",
		"embedded", "sensor",
	}},
	{"agents", []string{
		"agent", "claude", "codex", "hermes", "antigravity", "orchestrat", "swarm", "llm", "mcp",
		"assistant", "copilot", "gpt", "ollama",
	}},
	{"router", []string{
		"router", "networking", "network", "splitnet", "wi-fi", "wifi", "vpn", "proxy", "dns",
		"mail-forwarding", "mail forwarding", "email", "forwarding", "ethernet", "firewall", "tunnel",
	}},
	{"files", []string{
		"files", "fixes", "fixer", "doctor", "convert", "converter", "rename", "backup", "download",
		"downloader", "pdf", "organize", "organiser", "organizer", "manga", "bundle", "save-tools",
		"extract", "archive", "compress", "batch", "file",
	}},
	{"server", []string{
		"game server", "serv", "server", "servers", "hosting", "docker", "daemon", "self-hosted", "deploy",
		"kubernetes",
	}},
	{"globe", []string{
		"site", "cloudflare", "portal", "website", "web", "browser", "html", "frontend", "landing", "scraper",
	}},
	{"book", []string{
		"handbook", "guide", "field guide", "field-guide", "guide-book", "wiki", "manual", "book", "docs",
		"documentation",
	}},
	{"prism", []string{
		"comfy", "diffusion", "shader", "graphics", "sprite", "battleback", "parallax", "characters",
		"tileset", "rpg", "game", "games", "pixel art", "animation", "art",
	}},
	{"airplane", []string{
		"flight", "aviation", "aircraft", "airport", "flighty", "airline",
	}},
	{"card", []string{
		"wallet", "card wallet", "credit card", "payment", "stripe", "bank", "passbook", "finance",
	}},
	{"droplet", []string{
		"water", "droplet", "hydro", "carbon", "meter", "energy", "usage meter",
	}},
	{"terminal", []string{
		"context-render", "sidebar", "ghostty", "tmux", "cmux", "terminal", "shell", "tui", "cli", "dotfiles",
	}},
	{"gear", []string{
		"reverse-engineer", "reverse engineer", "decompile", "github", "git", "tool", "tools", "utility",
		"debug", "patch", "installer", "installers", "ops",
	}},
	{"coding", []string{
		"apps", "app", "ios", "iphone", "macos", "android", "swift", "react", "tauri", "electron", "sdk",
		"api", "code", "coding", "program", "software",
	}},
}

// minScore is the score a keyword match needs to beat the file-type fallback.
const minScore = 3

// Classify chooses a rotating 3D scene that shows what kind of project it is.
func Classify(h Hint) Scene {
	accent, stackLabel := stackAccent(h)

	// 1. Explicit config override (built-in name or .obj/.stl path).
	if ov := strings.TrimSpace(h.Override); ov != "" {
		if sc, ok := Builtin(strings.ToLower(ov), accent); ok {
			return sc
		}
		path := ov
		if !filepath.IsAbs(path) && h.Path != "" {
			path = filepath.Join(h.Path, path)
		}
		if m, err := LoadPart(path, accent); err == nil {
			label := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
			return staticScene("custom", "❖", label, 0.30, m)
		}
	}

	// 2. Score keywords: the name counts most, then the README's first
	// paragraph, then the rest of the README and the file tree (both capped).
	nameLow := " " + strings.ToLower(h.Name) + " "
	purposeLow := " " + strings.ToLower(h.Purpose) + " "
	readmeExcerpt := h.Readme
	if len(readmeExcerpt) > 1800 {
		readmeExcerpt = readmeExcerpt[:1800]
	}
	bodyLow := " " + strings.ToLower(readmeExcerpt) + " "
	treeLow := " " + strings.ToLower(strings.Join(h.Tree, " ")) + " "

	bestKind, bestScore := "", 0
	for _, r := range rules {
		score, body, tree := 0, 0, 0
		for _, term := range r.terms {
			if matchTerm(nameLow, term) {
				score += 10
			}
			if matchTerm(purposeLow, term) {
				score += 3
			}
			if matchTerm(bodyLow, term) {
				body++
			}
			if matchTerm(treeLow, term) {
				tree++
			}
		}
		score += min(body, 4) + min(tree, 3)
		score += extBonus(r.kind, h.Exts)
		if score > bestScore {
			bestKind, bestScore = r.kind, score
		}
	}
	if bestKind != "" && bestScore >= minScore {
		if sc, ok := Builtin(bestKind, accent); ok {
			return sc
		}
	}

	// 3. Fall back on what the files are.
	switch {
	case h.Exts.Code > 0 || stackLabel != "":
		label := "Software / Coding"
		if stackLabel != "" {
			label += " · " + stackLabel
		}
		return codingScene(accent, label)
	case h.Exts.Image+h.Exts.Doc > 0:
		return filesScene()
	}
	return polyhedronScene(accent, "Project")
}

// extBonus adds points from the kinds of files a project holds.
func extBonus(kind string, e Exts) int {
	switch kind {
	case "modelling":
		if e.Model3D >= 2 {
			return 4 + min(e.Model3D, 6)
		}
	case "voxel":
		if e.Minecraft > 0 {
			return 6
		}
	case "audio":
		return min(e.Audio, 4)
	}
	return 0
}

func matchTerm(haystack, term string) bool {
	if len(term) > 4 {
		return strings.Contains(haystack, term)
	}
	// Short tokens (web, git, mcp, tts, uni, serv, site...) must stand alone.
	for i := 0; ; {
		j := strings.Index(haystack[i:], term)
		if j < 0 {
			return false
		}
		j += i
		before, after := byte(' '), byte(' ')
		if j > 0 {
			before = haystack[j-1]
		}
		if k := j + len(term); k < len(haystack) {
			after = haystack[k]
		}
		if !isWordByte(before) && !isWordByte(after) {
			return true
		}
		i = j + 1
	}
}

func isWordByte(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c >= 0x80
}

// stackAccent picks a colour and a label from the project's tech stack,
// falling back to a colour chosen by the project name.
func stackAccent(h Hint) (RGB, string) {
	cmds := strings.ToLower(strings.Join(h.Commands, " "))
	tree := strings.ToLower(strings.Join(h.Tree, " "))
	switch {
	case strings.Contains(cmds, "go ") || strings.Contains(tree, "go.mod"):
		return RGB{74, 212, 242}, "Go"
	case strings.Contains(cmds, "cargo") || strings.Contains(tree, "cargo.toml"):
		return RGB{242, 134, 72}, "Rust"
	case strings.Contains(cmds, "python") || strings.Contains(cmds, "pip") || strings.Contains(tree, "pyproject.toml"):
		return RGB{92, 174, 250}, "Python"
	case strings.Contains(cmds, "swift") || strings.Contains(tree, "package.swift"):
		return RGB{248, 114, 82}, "Swift"
	case strings.Contains(cmds, "npm") || strings.Contains(cmds, "pnpm") || strings.Contains(cmds, "bun") || strings.Contains(tree, "package.json"):
		return RGB{244, 204, 74}, "JS / TS"
	}
	palette := []RGB{
		{82, 216, 248}, {154, 122, 255}, {78, 224, 142},
		{252, 168, 74}, {246, 102, 164}, {98, 164, 255},
	}
	hash := fnv.New32a()
	hash.Write([]byte(strings.ToLower(h.Name)))
	return palette[int(hash.Sum32())%len(palette)], ""
}

var (
	model3DExts = map[string]bool{".stl": true, ".3mf": true, ".step": true, ".stp": true, ".obj": true,
		".blend": true, ".scad": true, ".f3d": true, ".fbx": true, ".gltf": true, ".glb": true, ".iges": true}
	codeExts = map[string]bool{".go": true, ".py": true, ".js": true, ".ts": true, ".tsx": true, ".jsx": true,
		".rs": true, ".swift": true, ".java": true, ".kt": true, ".c": true, ".cpp": true, ".h": true, ".cs": true,
		".rb": true, ".php": true, ".lua": true, ".sh": true, ".zig": true, ".ino": true, ".vue": true, ".svelte": true}
	audioExts = map[string]bool{".mp3": true, ".wav": true, ".flac": true, ".m4a": true, ".ogg": true,
		".mid": true, ".midi": true, ".aiff": true}
	imageExts = map[string]bool{".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".webp": true,
		".psd": true, ".heic": true, ".svg": true}
	docExts = map[string]bool{".pdf": true, ".docx": true, ".doc": true, ".txt": true, ".epub": true,
		".cbz": true, ".pptx": true, ".xlsx": true}
	minecraftFiles = map[string]bool{"fabric.mod.json": true, "mods.toml": true, "server.properties": true,
		"level.dat": true, "pack.mcmeta": true, "neoforge.mods.toml": true}
	skipScanDirs = map[string]bool{"node_modules": true, "dist": true, "build": true, "target": true,
		"venv": true, ".venv": true, "__pycache__": true, "vendor": true, "Pods": true, "DerivedData": true}
)

// ScanExts counts file types in dir and up to two levels of sub-folders,
// reading at most a few thousand names. It never opens files.
func ScanExts(dir string) Exts {
	var e Exts
	seen := 0
	var walk func(path string, depth int)
	walk = func(path string, depth int) {
		f, err := os.Open(path)
		if err != nil {
			return
		}
		entries, _ := f.ReadDir(600)
		f.Close()
		for _, ent := range entries {
			if seen >= 4000 {
				return
			}
			seen++
			name := ent.Name()
			if strings.HasPrefix(name, ".") {
				continue
			}
			if ent.IsDir() {
				if depth < 2 && !skipScanDirs[name] {
					walk(filepath.Join(path, name), depth+1)
				}
				continue
			}
			low := strings.ToLower(name)
			ext := filepath.Ext(low)
			switch {
			case minecraftFiles[low] || ext == ".mcfunction" || ext == ".mcmeta":
				e.Minecraft++
			case model3DExts[ext]:
				e.Model3D++
			case codeExts[ext]:
				e.Code++
			case audioExts[ext]:
				e.Audio++
			case imageExts[ext]:
				e.Image++
			case docExts[ext]:
				e.Doc++
			}
		}
	}
	walk(dir, 0)
	return e
}

// IsCode reports whether a file holds source code, by its name.
func IsCode(name string) bool { return codeExts[strings.ToLower(filepath.Ext(name))] }

var languages = map[string]string{".go": "Go", ".rs": "Rust", ".py": "Python", ".ts": "TypeScript", ".tsx": "TypeScript",
	".js": "JavaScript", ".mjs": "JavaScript", ".cjs": "JavaScript", ".jsx": "JavaScript", ".swift": "Swift", ".java": "Java",
	".kt": "Kotlin", ".c": "C", ".h": "C", ".cpp": "C++", ".cs": "C#", ".rb": "Ruby", ".php": "PHP", ".lua": "Lua",
	".sh": "Shell", ".zig": "Zig", ".ino": "Arduino", ".vue": "Vue", ".svelte": "Svelte", ".html": "HTML", ".css": "CSS"}

// Language names the programming language of a file, or "".
func Language(name string) string { return languages[strings.ToLower(filepath.Ext(name))] }

// Accent is the colour of a project, from what it is written in or its name.
func Accent(h Hint) RGB {
	c, _ := stackAccent(h)
	return c
}
