// Package hooks manages automatic opening and project-switching of the ctx
// sidebar when Claude Code, agentctl, agy, Codex or OpenCode loads a project.
package hooks

import (
	"path/filepath"
	"slices"
	"strings"
)

// ShouldTrigger reports whether an interactive shell command line starts
// Claude Code, agy, Codex, OpenCode or an interactive agentctl session. Non-interactive
// flags (-p/--print/--help/--version/-d) and utility subcommands are ignored.
func ShouldTrigger(cmdLine string) (source string, ok bool) {
	fields := splitShellWords(cmdLine)
	// Skip leading env assignments (KEY=VAL), exec, command, noglob, env.
	for len(fields) > 0 {
		w := fields[0]
		if strings.Contains(w, "=") && !strings.HasPrefix(w, "=") && !strings.HasPrefix(w, "-") {
			fields = fields[1:]
			continue
		}
		if w == "exec" || w == "command" || w == "noglob" || w == "env" {
			fields = fields[1:]
			continue
		}
		break
	}
	if len(fields) == 0 {
		return "", false
	}
	bin := filepath.Base(fields[0])
	args := fields[1:]

	switch {
	case bin == "claude" || strings.HasPrefix(bin, "claude-"):
		if hasAny(args, "-p", "--print", "-h", "--help", "-v", "--version", "help") {
			return "", false
		}
		if len(args) > 0 {
			switch args[0] {
			case "mcp", "doctor", "update", "login", "logout", "config", "plugin", "plugins", "hooks", "setup-token":
				return "", false
			}
		}
		return "claude", true

	case bin == "agy" || strings.HasPrefix(bin, "agy-") || bin == "antigravity":
		if bin == "agy-sync-auth" {
			return "", false
		}
		if hasAny(args, "-p", "--print", "--prompt", "-h", "--help", "-v", "--version", "help") {
			return "", false
		}
		if len(args) > 0 {
			switch args[0] {
			case "acp", "agent", "agents", "changelog", "conversations", "help", "install",
				"login", "logout", "mcp", "mic-serve", "models", "plugin", "plugins",
				"remote-control", "server", "update", "usage":
				return "", false
			}
		}
		return "agy", true

	case bin == "codex":
		// Its options may stand before the subcommand, so look at every word.
		// A prompt is one word with spaces in it.
		if hasAny(args, "-h", "--help", "-V", "--version", "agents", "exec", "e", "review", "login", "logout", "mcp",
			"plugin", "app-server", "remote-control", "app", "completion", "update", "doctor", "sandbox", "debug",
			"queue", "archive", "delete", "unarchive", "exec-server", "features", "help") ||
			slices.ContainsFunc(args, func(a string) bool { return strings.HasPrefix(a, "migrate-") }) {
			return "", false
		}
		return "codex", true

	case bin == "opencode":
		if hasAny(args, "-h", "--help", "-v", "--version", "--completions", "--wizard", "help", "upgrade", "update",
			"uninstall", "acp", "api", "debug", "auth", "mcp", "plugin", "models", "stats", "run", "session",
			"service", "reload", "machine", "pair", "serve") {
			return "", false
		}
		return "opencode", true

	case bin == "agentctl":
		if len(args) == 0 || hasAny(args, "-h", "--help", "-v", "--version", "-d", "--detach", "--dry-run", "--json") {
			return "", false
		}
		switch args[0] {
		case "new", "attach", "resume", "restore", "ui", "tui", "h", "her", "hermes", "team":
			return "agentctl", true
		}
	}
	return "", false
}

// FolderArg returns the project folder that a Codex or OpenCode command line
// names, or "" when it names none. For OpenCode it may be some other word: the
// caller checks that it is a folder.
func FolderArg(cmdLine string) string {
	fields := splitShellWords(cmdLine)
	for len(fields) > 0 && strings.Contains(fields[0], "=") {
		fields = fields[1:]
	}
	if len(fields) < 2 {
		return ""
	}
	bin, args := filepath.Base(fields[0]), fields[1:]
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case bin == "codex":
			if v, ok := strings.CutPrefix(a, "--cd="); ok {
				return v
			}
			if (a == "-C" || a == "--cd") && i+1 < len(args) {
				return args[i+1]
			}
		case bin != "opencode":
			return ""
		case a == "mini":
		case strings.HasPrefix(a, "-"):
			switch a {
			case "-s", "--session", "-p", "--prompt", "-m", "--model", "--agent", "--log-level", "--port", "--hostname":
				i++ // its value
			}
		default:
			return a
		}
	}
	return ""
}

// AgentctlArg extracts the subcommand and first positional argument (directory
// or agent name) from an agentctl command line.
func AgentctlArg(cmdLine string) (subcmd, arg string) {
	fields := splitShellWords(cmdLine)
	for len(fields) > 0 {
		w := fields[0]
		if (strings.Contains(w, "=") && !strings.HasPrefix(w, "-")) || w == "exec" || w == "command" || w == "env" {
			fields = fields[1:]
			continue
		}
		break
	}
	if len(fields) < 2 || filepath.Base(fields[0]) != "agentctl" {
		return "", ""
	}
	subcmd = fields[1]
	// Flags that consume a following value argument.
	takesVal := map[string]bool{
		"-t": true, "-c": true, "-a": true, "-m": true, "--effort": true, "--role": true, "--task": true,
	}
	for i := 2; i < len(fields); i++ {
		f := fields[i]
		if takesVal[f] {
			i++
			continue
		}
		if strings.HasPrefix(f, "-") {
			continue
		}
		return subcmd, f
	}
	return subcmd, ""
}

func hasAny(args []string, targets ...string) bool {
	for _, a := range args {
		for _, t := range targets {
			if a == t || strings.HasPrefix(a, t+"=") {
				return true
			}
		}
	}
	return false
}

// splitShellWords splits a simple command line into words while honoring single
// and double quotes and stopping before pipes/chains.
func splitShellWords(s string) []string {
	var out []string
	var cur strings.Builder
	var quote rune
	flush := func() {
		if cur.Len() > 0 {
			out = append(out, cur.String())
			cur.Reset()
		}
	}
	for i := 0; i < len(s); i++ {
		c := rune(s[i])
		if quote != 0 {
			if c == quote {
				quote = 0
			} else if quote == '"' && c == '\\' && i+1 < len(s) {
				i++
				cur.WriteByte(s[i])
			} else {
				cur.WriteRune(c)
			}
			continue
		}
		switch c {
		case '\'', '"':
			quote = c
		case '\\':
			if i+1 < len(s) {
				i++
				cur.WriteByte(s[i])
			}
		case ' ', '\t', '\n', '\r':
			flush()
		case '|', ';', '&':
			flush()
			return out
		default:
			cur.WriteRune(c)
		}
	}
	flush()
	return out
}
