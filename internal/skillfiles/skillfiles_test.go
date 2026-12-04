package skillfiles

import (
	"os"
	"strings"
	"testing"
)

func TestCopyIsCurrent(t *testing.T) {
	src, err := os.ReadFile("../../skills/search/SKILL.md")
	if err != nil {
		t.Fatal(err)
	}
	if string(src) != Plugin() {
		t.Fatal("internal/skillfiles/SKILL.md is out of date: run `go generate ./...`")
	}
}

func TestStandalone(t *testing.T) {
	doc, err := Standalone()
	if err != nil {
		t.Fatal(err)
	}
	front, body, ok := strings.Cut(strings.TrimPrefix(doc, "---\n"), "\n---\n")
	if !ok {
		t.Fatal("no frontmatter")
	}
	if !strings.Contains(front, "\nname: bigbang\n") && !strings.HasPrefix(front, "name: bigbang\n") {
		t.Errorf("name not rewritten:\n%s", front)
	}
	if !strings.Contains(front, "\nallowed-tools: Bash(bigbang *)") {
		t.Errorf("allowed-tools not rewritten:\n%s", front)
	}
	if strings.Contains(front, "mcp__") {
		t.Errorf("MCP tools left in frontmatter:\n%s", front)
	}
	_, pluginBody, _ := strings.Cut(strings.TrimPrefix(Plugin(), "---\n"), "\n---\n")
	if body != pluginBody {
		t.Error("body changed")
	}
}

func TestRewriteErrors(t *testing.T) {
	for _, doc := range []string{"", "no frontmatter", "---\nname: search\n", "---\nname: search\n---\nbody", "---\nallowed-tools: x\n---\n"} {
		if _, err := rewrite(doc); err == nil {
			t.Errorf("rewrite(%q): want error", doc)
		}
	}
}
