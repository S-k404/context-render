package hooks

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestShouldTrigger(t *testing.T) {
	yes := map[string]string{
		"claude":                   "claude",
		"claude --resume abc":      "claude",
		"claude-work":              "claude",
		"claude-home --model opus": "claude",
		"FOO=1 claude":             "claude",
		"agy":                      "agy",
		"agy-work":                 "agy",
		"agy-personal -c":          "agy",
		"agy-free --model pro":     "agy",
		"codex":                    "codex",
		"codex -m some-model 'fix the login, then review it'": "codex",
		"codex resume --last":             "codex",
		"opencode":                        "opencode",
		"opencode ~/Projects/my-app":      "opencode",
		"opencode mini":                   "opencode",
		"agentctl attach my-app":          "agentctl",
		"agentctl new ~/Projects/my-app":  "agentctl",
		"agentctl resume ab12cd":          "agentctl",
		"agentctl ui":                     "agentctl",
		"agentctl tui":                    "agentctl",
		"agentctl h local ~/Projects/api": "agentctl",
		"agentctl team ~/Projects/my-app": "agentctl",
	}
	for cmd, want := range yes {
		got, ok := ShouldTrigger(cmd)
		if !ok || got != want {
			t.Errorf("ShouldTrigger(%q) = (%q, %v), want (%q, true)", cmd, got, ok, want)
		}
	}

	no := []string{
		"",
		"ls -la",
		"git status",
		"claude -p 'hello'",
		"claude --print hello",
		"claude --help",
		"claude mcp list",
		"agy -p 'hello'",
		"agy --version",
		"agy usage",
		"agy-sync-auth work",
		"codex exec 'hello'",
		"codex -c a=b exec hello",
		"codex mcp list",
		"codex --version",
		"codexbar",
		"opencode run hello",
		"opencode serve",
		"opencode --help",
		"agentctl ls",
		"agentctl limits",
		"agentctl hook",
		"agentctl statusline",
		"agentctl new ~/Projects/my-app -d",
		"agentctl send foo hi",
		"agentctl kill foo",
	}
	for _, cmd := range no {
		if src, ok := ShouldTrigger(cmd); ok {
			t.Errorf("ShouldTrigger(%q) = (%q, true), want false", cmd, src)
		}
	}
}

func TestFolderArg(t *testing.T) {
	for cmd, want := range map[string]string{
		"codex": "", "codex -C ../app": "../app", "codex --cd=/r/app resume": "/r/app", "codex 'say hi'": "",
		"opencode": "", "opencode ~/app": "~/app", "opencode -s abc -m x/y app": "app", "A=1 opencode mini app": "app",
		"claude app": "",
	} {
		if got := FolderArg(cmd); got != want {
			t.Errorf("FolderArg(%q) = %q, want %q", cmd, got, want)
		}
	}
}

func TestAgentctlArg(t *testing.T) {
	sub, arg := AgentctlArg("agentctl new -c claude -m opus ~/Projects/my-app")
	if sub != "new" || arg != "~/Projects/my-app" {
		t.Fatalf("got (%q, %q)", sub, arg)
	}
	sub, arg = AgentctlArg("agentctl attach 'My App'")
	if sub != "attach" || arg != "My App" {
		t.Fatalf("got (%q, %q)", sub, arg)
	}
}

func TestInstallUninstallIdempotent(t *testing.T) {
	home := t.TempDir()
	claudeDir := filepath.Join(home, ".claude")
	os.MkdirAll(claudeDir, 0o755)
	// Preserve existing Claude hooks + unrelated keys.
	os.WriteFile(filepath.Join(claudeDir, "settings.json"), []byte(`{
  "theme": "dark",
  "hooks": {
    "SessionStart": [
      {"hooks": [{"type": "command", "command": "existing-hook.sh"}]}
    ]
  }
}`), 0o644)

	// Two distinct agy profiles + one symlinked profile (should deduplicate).
	os.MkdirAll(filepath.Join(home, ".gemini", "config"), 0o755)
	os.WriteFile(filepath.Join(home, ".gemini", "config", "hooks.json"), []byte(`{"other":{"Stop":[]}}`), 0o644)
	os.MkdirAll(filepath.Join(home, "AntigravityProfiles", "agy-work", ".gemini", "config"), 0o755)
	os.MkdirAll(filepath.Join(home, "AntigravityProfiles", "agy-personal", ".gemini"), 0o755)
	os.Symlink(filepath.Join(home, ".gemini", "config"), filepath.Join(home, "AntigravityProfiles", "agy-personal", ".gemini", "config"))

	os.WriteFile(filepath.Join(home, ".zshrc"), []byte("export PATH=\"$HOME/.local/bin:$PATH\"\n"), 0o644)

	// Install twice to test idempotency.
	for range 2 {
		if _, err := Install(home, "/usr/local/bin/ctx"); err != nil {
			t.Fatal(err)
		}
	}

	for _, st := range Status(home) {
		if !st.Installed {
			t.Errorf("not installed after Install: %+v", st)
		}
	}

	// Verify existing Claude hook wasn't duplicated or erased.
	raw, _ := os.ReadFile(filepath.Join(claudeDir, "settings.json"))
	var obj map[string]any
	json.Unmarshal(raw, &obj)
	if obj["theme"] != "dark" {
		t.Error("theme key lost")
	}
	ss := obj["hooks"].(map[string]any)["SessionStart"].([]any)
	if len(ss) != 2 {
		t.Fatalf("expected 2 SessionStart entries (existing + ctx), got %d", len(ss))
	}

	// Verify existing agy hook preserved.
	rawAgy, _ := os.ReadFile(filepath.Join(home, ".gemini", "config", "hooks.json"))
	if !strings.Contains(string(rawAgy), `"other"`) || !strings.Contains(string(rawAgy), `"ctx-sidebar"`) {
		t.Fatalf("agy hooks.json unexpected:\n%s", rawAgy)
	}

	// Verify zshrc has exactly one block and preserves original content.
	rawZsh, _ := os.ReadFile(filepath.Join(home, ".zshrc"))
	if strings.Count(string(rawZsh), zshStartMark) != 1 || !strings.Contains(string(rawZsh), "export PATH=") {
		t.Fatalf("zshrc unexpected:\n%s", rawZsh)
	}

	// Uninstall cleanly removes ctx while keeping everything else.
	if _, err := Uninstall(home); err != nil {
		t.Fatal(err)
	}
	for _, st := range Status(home) {
		if st.Installed {
			t.Errorf("still installed after Uninstall: %+v", st)
		}
	}
	raw, _ = os.ReadFile(filepath.Join(claudeDir, "settings.json"))
	if strings.Contains(string(raw), "hook claude") || !strings.Contains(string(raw), "existing-hook.sh") {
		t.Fatalf("claude settings after uninstall:\n%s", raw)
	}
	rawAgy, _ = os.ReadFile(filepath.Join(home, ".gemini", "config", "hooks.json"))
	if strings.Contains(string(rawAgy), agyHookName) || !strings.Contains(string(rawAgy), `"other"`) {
		t.Fatalf("agy hooks after uninstall:\n%s", rawAgy)
	}
	rawZsh, _ = os.ReadFile(filepath.Join(home, ".zshrc"))
	if strings.Contains(string(rawZsh), zshStartMark) || !strings.Contains(string(rawZsh), "export PATH=") {
		t.Fatalf("zshrc after uninstall:\n%s", rawZsh)
	}
}
