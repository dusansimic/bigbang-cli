//go:build e2e

package e2e

import (
	"context"
	"encoding/json"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// mcpSession starts `bigbang mcp` and connects a client to it.
func mcpSession(t *testing.T) *mcp.ClientSession {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	t.Cleanup(cancel)
	args := append([]string{"mcp"}, siteFlags(t, fakeURL, cacheDirFor(t))...)
	cmd := exec.CommandContext(ctx, binPath, args...)
	cmd.Env = cleanEnv()
	client := mcp.NewClient(&mcp.Implementation{Name: "bigbang-e2e", Version: "1"}, nil)
	cs, err := client.Connect(ctx, &mcp.CommandTransport{Command: cmd}, nil)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

func callTool(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any) *mcp.CallToolResult {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("CallTool %s: %v", name, err)
	}
	return res
}

func resultText(res *mcp.CallToolResult) string {
	var b strings.Builder
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			b.WriteString(tc.Text)
		}
	}
	return b.String()
}

// checkOutput validates the structured output and the text content of a tool
// result against a schema.
func checkOutput(t *testing.T, res *mcp.CallToolResult, schema string) {
	t.Helper()
	if res.IsError {
		t.Fatalf("tool error: %s", resultText(res))
	}
	structured, err := json.Marshal(res.StructuredContent)
	if err != nil || res.StructuredContent == nil {
		t.Fatalf("no structured content: %v", err)
	}
	validate(t, schema, string(structured))
	validate(t, schema, resultText(res))
}

func TestMCPListTools(t *testing.T) {
	cs := mcpSession(t)
	init := cs.InitializeResult()
	if init.ServerInfo.Name != "bigbang" || init.Instructions == "" {
		t.Errorf("initialize = %+v", init.ServerInfo)
	}
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tool := range res.Tools {
		names = append(names, tool.Name)
		in, ok := tool.InputSchema.(map[string]any)
		if !ok || in["type"] != "object" {
			t.Errorf("%s input schema = %v", tool.Name, tool.InputSchema)
		}
		if tool.Description == "" || tool.Annotations == nil || !tool.Annotations.ReadOnlyHint {
			t.Errorf("%s: description or annotations missing", tool.Name)
		}
	}
	slices.Sort(names)
	want := []string{"browse", "categories", "compare", "facets", "product", "search"}
	if !slices.Equal(names, want) {
		t.Errorf("tools = %v, want %v", names, want)
	}
}

func TestMCPCallTools(t *testing.T) {
	cs := mcpSession(t)
	a, b := skus(t)
	q := "laptop"
	if live {
		q = "iphone 17"
	}

	res := callTool(t, cs, "search", map[string]any{"query": q})
	checkOutput(t, res, "result-page")

	res = callTool(t, cs, "categories", map[string]any{"find": "monitor"})
	checkOutput(t, res, "categories")

	res = callTool(t, cs, "facets", map[string]any{"category": "laptopovi"})
	checkOutput(t, res, "facets")

	res = callTool(t, cs, "browse", map[string]any{"category": "laptopovi", "sort": "price-asc"})
	checkOutput(t, res, "result-page")
	var p page
	raw, _ := json.Marshal(res.StructuredContent)
	decode(t, string(raw), &p)
	if p.Total == nil || *p.Total <= 0 || !sorted(p.Items, false) {
		t.Errorf("browse: total = %v, sorted = %v", p.Total, sorted(p.Items, false))
	}

	res = callTool(t, cs, "product", map[string]any{"ref": a})
	checkOutput(t, res, "product")

	res = callTool(t, cs, "compare", map[string]any{"refs": []string{a, b}})
	checkOutput(t, res, "compare")
}

func TestMCPErrors(t *testing.T) {
	cs := mcpSession(t)
	cases := []struct {
		tool string
		args map[string]any
		code string
	}{
		{"browse", map[string]any{"category": "no-such-category-zzz"}, "not_found"},
		{"browse", map[string]any{"category": "laptopovi-i-tableti"}, "group_category"},
		{"compare", map[string]any{"refs": []string{"358132"}}, "invalid_input"},
	}
	for _, tc := range cases {
		res := callTool(t, cs, tc.tool, tc.args)
		if !res.IsError {
			t.Errorf("%s %v: IsError = false", tc.tool, tc.args)
			continue
		}
		text := resultText(res)
		validate(t, "error", text)
		var e errBody
		decode(t, text, &e)
		if e.Error.Code != tc.code {
			t.Errorf("%s: code = %s, want %s", tc.tool, e.Error.Code, tc.code)
		}
	}
}

func TestMCPBlockedSite(t *testing.T) {
	url := startFake(t, "challenge")
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, binPath, append([]string{"mcp"}, siteFlags(t, url, t.TempDir())...)...)
	cmd.Env = cleanEnv()
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "e2e", Version: "1"}, nil).Connect(ctx, &mcp.CommandTransport{Command: cmd}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	res := callTool(t, cs, "search", map[string]any{"query": "laptop"})
	if !res.IsError || !strings.Contains(resultText(res), `"code":"blocked"`) {
		t.Errorf("result = %v %s", res.IsError, resultText(res))
	}
}
