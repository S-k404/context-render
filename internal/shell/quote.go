// Package shell holds the rules for typing into somebody's shell: how a path is
// quoted and when typing is allowed at all.
package shell

import (
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

var ErrUnsafePath = errors.New("path has control characters; not typing it")

// CheckPath rejects paths that must never be typed into a terminal.
func CheckPath(path string) error {
	if !utf8.ValidString(path) {
		return ErrUnsafePath
	}
	for _, r := range path {
		if unicode.IsControl(r) || r == 0x2028 || r == 0x2029 || (r >= 0x202a && r <= 0x202e) || (r >= 0x2066 && r <= 0x2069) {
			return ErrUnsafePath
		}
	}
	return nil
}

// Quote returns path as one literal word for the named shell.
func Quote(sh, path string) (string, error) {
	if err := CheckPath(path); err != nil {
		return "", err
	}
	switch sh {
	case "zsh", "bash":
		return POSIXQuote(path), nil
	case "fish": // backslash is special inside fish's single quotes
		return "'" + strings.NewReplacer(`\`, `\\`, `'`, `\'`).Replace(path) + "'", nil
	}
	return "", fmt.Errorf("unknown shell %q", sh)
}

// POSIXQuote single-quotes s for sh, bash and zsh.
func POSIXQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// CDLine is the command typed to enter a folder. "--" stops a leading dash from
// being read as an option.
func CDLine(sh, path string) (string, error) {
	q, err := Quote(sh, path)
	if err != nil {
		return "", err
	}
	return "cd -- " + q, nil
}
