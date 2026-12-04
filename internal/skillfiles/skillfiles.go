// Package skillfiles embeds the Claude Code skill of bigbang.
//
// skills/search/SKILL.md is the single source. go:embed cannot reach files
// outside the package directory, so `go generate` copies it to SKILL.md here.
// The lint task fails if the copy is out of date.
package skillfiles

//go:generate cp ../../skills/search/SKILL.md SKILL.md

import (
	_ "embed"
	"errors"
	"strings"
)

//go:embed SKILL.md
var skill string

// Plugin returns the SKILL.md of the plugin (skill name "search").
func Plugin() string { return skill }

// Standalone returns the SKILL.md for use without the plugin: the skill name is
// "bigbang" and only the Bash tool of the CLI is allowed, because the MCP tool
// names exist only inside the plugin.
func Standalone() (string, error) {
	return rewrite(skill)
}

// rewrite changes the single-line frontmatter fields name and allowed-tools.
func rewrite(doc string) (string, error) {
	lines := strings.Split(doc, "\n")
	if len(lines) == 0 || strings.TrimSpace(lines[0]) != "---" {
		return "", errors.New("skill has no frontmatter")
	}
	end := -1
	for i := 1; i < len(lines); i++ {
		if strings.TrimSpace(lines[i]) == "---" {
			end = i
			break
		}
	}
	if end < 0 {
		return "", errors.New("skill frontmatter is not closed")
	}
	var named, allowed bool
	for i := 1; i < end; i++ {
		switch {
		case strings.HasPrefix(lines[i], "name:"):
			lines[i] = "name: bigbang"
			named = true
		case strings.HasPrefix(lines[i], "allowed-tools:"):
			lines[i] = "allowed-tools: Bash(bigbang *)"
			allowed = true
		}
	}
	if !named || !allowed {
		return "", errors.New("skill frontmatter lacks name or allowed-tools")
	}
	return strings.Join(lines, "\n"), nil
}
