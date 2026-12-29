package hooks

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

const (
	agyHookName  = "ctx-sidebar"
	claudeMarker = "ctx hook claude"
	zshStartMark = "# >>> ctx-auto >>>"
	zshEndMark   = "# <<< ctx-auto <<<"
)

// TargetStatus describes one integration target (Claude Code, agy, or zsh).
type TargetStatus struct {
	Name      string
	Path      string
	Installed bool
	Detail    string
}

// AgyHooksPaths returns every unique Antigravity hooks.json path under home
// (global ~/.gemini/config/hooks.json plus any AntigravityProfiles/* configs).
func AgyHooksPaths(home string) []string {
	candidates := []string{filepath.Join(home, ".gemini", "config")}
	if matches, err := filepath.Glob(filepath.Join(home, "AntigravityProfiles", "*", ".gemini", "config")); err == nil {
		slices.Sort(matches)
		candidates = append(candidates, matches...)
	}
	var out []string
	seen := map[string]bool{}
	for _, dir := range candidates {
		st, err := os.Stat(dir)
		if err != nil || !st.IsDir() {
			continue
		}
		realDir, err := filepath.EvalSymlinks(dir)
		if err != nil {
			realDir = filepath.Clean(dir)
		}
		if seen[realDir] {
			continue
		}
		seen[realDir] = true
		out = append(out, filepath.Join(realDir, "hooks.json"))
	}
	return out
}

// ClaudeSettingsPath returns ~/.claude/settings.json resolved through symlinks.
func ClaudeSettingsPath(home string) string {
	p := filepath.Join(home, ".claude", "settings.json")
	if real, err := filepath.EvalSymlinks(p); err == nil {
		return real
	}
	return p
}

// ZshrcPath returns ~/.zshrc resolved through symlinks.
func ZshrcPath(home string) string {
	p := filepath.Join(home, ".zshrc")
	if real, err := filepath.EvalSymlinks(p); err == nil {
		return real
	}
	return p
}

// Install adds auto-open hooks for Claude Code, Antigravity (agy), and zsh
// (handling agentctl, claude, and agy). Existing settings are preserved.
func Install(home, ctxBin string) ([]TargetStatus, error) {
	var res []TargetStatus

	// 1. Claude Code SessionStart hook.
	cp := ClaudeSettingsPath(home)
	if err := installClaude(cp, ctxBin); err != nil {
		return res, fmt.Errorf("claude settings (%s): %w", cp, err)
	}
	res = append(res, TargetStatus{Name: "Claude Code", Path: cp, Installed: true, Detail: "SessionStart hook installed"})

	// 2. Antigravity (agy) SessionStart hooks across all profiles.
	agyPaths := AgyHooksPaths(home)
	if len(agyPaths) == 0 {
		// Create ~/.gemini/config/hooks.json if no profile dirs exist yet.
		agyPaths = []string{filepath.Join(home, ".gemini", "config", "hooks.json")}
	}
	for _, ap := range agyPaths {
		if err := installAgy(ap, ctxBin); err != nil {
			return res, fmt.Errorf("agy hooks (%s): %w", ap, err)
		}
		res = append(res, TargetStatus{Name: "Antigravity (agy)", Path: ap, Installed: true, Detail: "SessionStart hook installed"})
	}

	// 3. Zsh preexec hook (for agentctl attach/new/resume/ui, claude, agy).
	zp := ZshrcPath(home)
	if err := installZsh(zp, ctxBin); err != nil {
		return res, fmt.Errorf("zshrc (%s): %w", zp, err)
	}
	res = append(res, TargetStatus{Name: "zsh (agentctl/claude/agy)", Path: zp, Installed: true, Detail: "preexec auto-open installed"})

	return res, nil
}

// Uninstall cleanly removes ctx's hooks while leaving all other user config intact.
func Uninstall(home string) ([]TargetStatus, error) {
	var res []TargetStatus

	cp := ClaudeSettingsPath(home)
	if err := uninstallClaude(cp); err != nil {
		return res, fmt.Errorf("claude settings (%s): %w", cp, err)
	}
	res = append(res, TargetStatus{Name: "Claude Code", Path: cp, Installed: false, Detail: "removed"})

	for _, ap := range AgyHooksPaths(home) {
		if err := uninstallAgy(ap); err != nil {
			return res, fmt.Errorf("agy hooks (%s): %w", ap, err)
		}
		res = append(res, TargetStatus{Name: "Antigravity (agy)", Path: ap, Installed: false, Detail: "removed"})
	}

	zp := ZshrcPath(home)
	if err := uninstallZsh(zp); err != nil {
		return res, fmt.Errorf("zshrc (%s): %w", zp, err)
	}
	res = append(res, TargetStatus{Name: "zsh (agentctl/claude/agy)", Path: zp, Installed: false, Detail: "removed"})

	return res, nil
}

// Status reports whether each hook target currently has ctx installed.
func Status(home string) []TargetStatus {
	var res []TargetStatus

	cp := ClaudeSettingsPath(home)
	res = append(res, TargetStatus{Name: "Claude Code", Path: cp, Installed: hasClaude(cp)})

	for _, ap := range AgyHooksPaths(home) {
		res = append(res, TargetStatus{Name: "Antigravity (agy)", Path: ap, Installed: hasAgy(ap)})
	}

	zp := ZshrcPath(home)
	res = append(res, TargetStatus{Name: "zsh (agentctl/claude/agy)", Path: zp, Installed: hasZsh(zp)})

	return res
}

func readJSONObject(path string) (map[string]any, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) || len(strings.TrimSpace(string(data))) == 0 {
		return map[string]any{}, nil
	}
	if err != nil {
		return nil, err
	}
	var obj map[string]any
	if err := json.Unmarshal(data, &obj); err != nil {
		return nil, err
	}
	if obj == nil {
		obj = map[string]any{}
	}
	return obj, nil
}

func writeAtomic(path string, data []byte, perm os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if st, err := os.Stat(path); err == nil {
		perm = st.Mode().Perm()
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".ctx-hook-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return err
	}
	if err := tmp.Chmod(perm); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return err
	}
	return os.Rename(tmpName, path)
}

func writeJSONObject(path string, obj map[string]any) error {
	data, err := json.MarshalIndent(obj, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return writeAtomic(path, data, 0o644)
}

func claudeHookCmd(ctxBin string) string {
	return fmt.Sprintf(`"%s" hook claude`, ctxBin)
}

func isCtxClaudeEntry(entry any) bool {
	m, ok := entry.(map[string]any)
	if !ok {
		return false
	}
	list, ok := m["hooks"].([]any)
	if !ok {
		return false
	}
	for _, h := range list {
		if hm, ok := h.(map[string]any); ok {
			if cmd, ok := hm["command"].(string); ok && strings.Contains(cmd, " hook claude") && strings.Contains(cmd, "ctx") {
				return true
			}
		}
	}
	return false
}

func installClaude(path, ctxBin string) error {
	obj, err := readJSONObject(path)
	if err != nil {
		return err
	}
	hooksMap, ok := obj["hooks"].(map[string]any)
	if !ok || hooksMap == nil {
		hooksMap = map[string]any{}
	}
	var kept []any
	if existing, ok := hooksMap["SessionStart"].([]any); ok {
		for _, e := range existing {
			if !isCtxClaudeEntry(e) {
				kept = append(kept, e)
			}
		}
	}
	kept = append(kept, map[string]any{
		"hooks": []any{
			map[string]any{
				"type":    "command",
				"command": claudeHookCmd(ctxBin),
				"timeout": 5,
			},
		},
	})
	hooksMap["SessionStart"] = kept
	obj["hooks"] = hooksMap
	return writeJSONObject(path, obj)
}

func uninstallClaude(path string) error {
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	obj, err := readJSONObject(path)
	if err != nil {
		return err
	}
	hooksMap, ok := obj["hooks"].(map[string]any)
	if !ok {
		return nil
	}
	existing, ok := hooksMap["SessionStart"].([]any)
	if !ok {
		return nil
	}
	var kept []any
	for _, e := range existing {
		if !isCtxClaudeEntry(e) {
			kept = append(kept, e)
		}
	}
	if len(kept) == len(existing) {
		return nil
	}
	if len(kept) == 0 {
		delete(hooksMap, "SessionStart")
	} else {
		hooksMap["SessionStart"] = kept
	}
	obj["hooks"] = hooksMap
	return writeJSONObject(path, obj)
}

func hasClaude(path string) bool {
	obj, err := readJSONObject(path)
	if err != nil {
		return false
	}
	hooksMap, _ := obj["hooks"].(map[string]any)
	existing, _ := hooksMap["SessionStart"].([]any)
	for _, e := range existing {
		if isCtxClaudeEntry(e) {
			return true
		}
	}
	return false
}

func installAgy(path, ctxBin string) error {
	obj, err := readJSONObject(path)
	if err != nil {
		return err
	}
	obj[agyHookName] = map[string]any{
		"SessionStart": []any{
			map[string]any{
				"type":    "command",
				"command": fmt.Sprintf(`"%s" hook agy`, ctxBin),
				"timeout": 5,
			},
		},
	}
	return writeJSONObject(path, obj)
}

func uninstallAgy(path string) error {
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	obj, err := readJSONObject(path)
	if err != nil {
		return err
	}
	if _, ok := obj[agyHookName]; !ok {
		return nil
	}
	delete(obj, agyHookName)
	return writeJSONObject(path, obj)
}

func hasAgy(path string) bool {
	obj, err := readJSONObject(path)
	if err != nil {
		return false
	}
	_, ok := obj[agyHookName]
	return ok
}

func zshBlock(ctxBin string) string {
	return fmt.Sprintf(`%s
# Auto-open the ctx project sidebar when launching claude, agy, codex, opencode or agentctl.
# Set CTX_NO_AUTO=1 to disable. Remove anytime with: ctx hooks uninstall
_ctx_preexec() {
  [[ -n "${CTX_NO_AUTO:-}" ]] && return
  [[ -t 0 && -t 1 ]] || return
  local cmd="${1##[[:space:]]#}"
  case "$cmd" in
    claude|claude\ *|claude-*|agy|agy\ *|agy-*|antigravity|antigravity\ *|codex|codex\ *|opencode|opencode\ *|agentctl\ *)
      if [[ -x %q ]]; then
        (%q trigger --dir "$PWD" --tty "${TTY:-}" --cmd "$cmd" >/dev/null 2>&1 &)
      elif command -v ctx >/dev/null 2>&1; then
        (command ctx trigger --dir "$PWD" --tty "${TTY:-}" --cmd "$cmd" >/dev/null 2>&1 &)
      fi
      ;;
  esac
}
autoload -Uz add-zsh-hook
add-zsh-hook preexec _ctx_preexec
%s`, zshStartMark, ctxBin, ctxBin, zshEndMark)
}

func stripZshBlock(content string) string {
	start := strings.Index(content, zshStartMark)
	if start < 0 {
		return content
	}
	end := strings.Index(content[start:], zshEndMark)
	if end < 0 {
		return content
	}
	end += start + len(zshEndMark)
	before := strings.TrimRight(content[:start], "\n")
	after := strings.TrimLeft(content[end:], "\n")
	switch {
	case before == "" && after == "":
		return ""
	case before == "":
		return after + "\n"
	case after == "":
		return before + "\n"
	default:
		return before + "\n\n" + after
	}
}

func installZsh(path, ctxBin string) error {
	var existing string
	if data, err := os.ReadFile(path); err == nil {
		existing = string(data)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	cleaned := stripZshBlock(existing)
	block := zshBlock(ctxBin)
	out := block + "\n"
	if strings.TrimSpace(cleaned) != "" {
		out = strings.TrimRight(cleaned, "\n") + "\n\n" + block + "\n"
	}
	return writeAtomic(path, []byte(out), 0o644)
}

func uninstallZsh(path string) error {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	cleaned := stripZshBlock(string(data))
	if cleaned == string(data) {
		return nil
	}
	return writeAtomic(path, []byte(cleaned), 0o644)
}

func hasZsh(path string) bool {
	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	return strings.Contains(string(data), zshStartMark) && strings.Contains(string(data), zshEndMark)
}
