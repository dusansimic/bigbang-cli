package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/dusansimic/bigbang-cli/internal/catalog"
	"github.com/dusansimic/bigbang-cli/internal/client"
	"github.com/dusansimic/bigbang-cli/internal/model"
	"github.com/dusansimic/bigbang-cli/internal/service"
	"github.com/dusansimic/bigbang-cli/internal/site"
	"github.com/dusansimic/bigbang-cli/internal/tools/fakesite"
)

// countingService wraps a Service and counts the calls per method.
type countingService struct {
	Service
	calls map[string]*atomic.Int32
}

func newCounting(s Service) *countingService {
	c := &countingService{Service: s, calls: map[string]*atomic.Int32{}}
	for _, n := range toolNames {
		c.calls[n] = &atomic.Int32{}
	}
	return c
}

func (c *countingService) Search(ctx context.Context, in service.SearchInput) (model.ResultPage, error) {
	c.calls["search"].Add(1)
	return c.Service.Search(ctx, in)
}

func (c *countingService) Browse(ctx context.Context, in service.BrowseInput) (model.ResultPage, error) {
	c.calls["browse"].Add(1)
	return c.Service.Browse(ctx, in)
}

var toolNames = []string{"search", "categories", "facets", "browse", "product", "compare"}

func realService(t *testing.T) Service {
	t.Helper()
	fake := fakesite.NewT(t, fakesite.Options{})
	c, err := client.New(client.Options{BaseURL: fake.URL(), RPS: -1})
	if err != nil {
		t.Fatal(err)
	}
	s := site.New(c)
	cat, err := catalog.New(s, catalog.Options{Dir: filepath.Join(t.TempDir(), "cache"), BaseURL: fake.URL()})
	if err != nil {
		t.Fatal(err)
	}
	return service.New(s, cat)
}

// connect starts the server in memory and returns a client session.
func connect(t *testing.T, svc Service, opts Options) *mcp.ClientSession {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	st, ct := mcp.NewInMemoryTransports()
	ss, err := New(svc, opts).Connect(ctx, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ss.Close() })
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

func call(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any) *mcp.CallToolResult {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("CallTool %s: %v", name, err)
	}
	return res
}

func structured[T any](t *testing.T, res *mcp.CallToolResult) T {
	t.Helper()
	if res.IsError {
		t.Fatalf("tool error: %s", textOf(res))
	}
	raw, err := json.Marshal(res.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	var v T
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatalf("structured content: %v\n%s", err, raw)
	}
	return v
}

func textOf(res *mcp.CallToolResult) string {
	var b strings.Builder
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			b.WriteString(tc.Text)
		}
	}
	return b.String()
}

func TestListTools(t *testing.T) {
	cs := connect(t, realService(t), Options{Version: "9.9.9"})
	init := cs.InitializeResult()
	if init.ServerInfo.Name != "bigbang" || init.ServerInfo.Version != "9.9.9" {
		t.Errorf("server info = %+v", init.ServerInfo)
	}
	if !strings.Contains(init.Instructions, "RSD") || !strings.Contains(init.Instructions, "facets") {
		t.Errorf("instructions = %q", init.Instructions)
	}
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, tool := range res.Tools {
		got = append(got, tool.Name)
		a := tool.Annotations
		if a == nil || !a.ReadOnlyHint || !a.IdempotentHint || a.DestructiveHint == nil || *a.DestructiveHint ||
			a.OpenWorldHint == nil || !*a.OpenWorldHint {
			t.Errorf("%s annotations = %+v", tool.Name, a)
		}
		if len(tool.Description) < 80 || !strings.Contains(tool.Description, "Cost:") {
			t.Errorf("%s description = %q", tool.Name, tool.Description)
		}
		if tool.InputSchema == nil || tool.OutputSchema == nil {
			t.Errorf("%s has no schema", tool.Name)
		}
	}
	slices.Sort(got)
	want := slices.Clone(toolNames)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("tools = %v, want %v", got, want)
	}
}

func TestCallAllTools(t *testing.T) {
	cs := connect(t, realService(t), Options{})

	page := structured[model.ResultPage](t, call(t, cs, "search", map[string]any{"query": "laptop"}))
	if page.Source != "search" || len(page.Items) != 25 {
		t.Errorf("search = %+v", page)
	}

	cats := structured[service.CategoriesResult](t, call(t, cs, "categories", map[string]any{}))
	if cats.Count < 100 || len(cats.Categories[0].Children) == 0 {
		t.Errorf("categories count = %d", cats.Count)
	}
	found := structured[service.CategoriesResult](t, call(t, cs, "categories", map[string]any{"find": "monitor"}))
	if len(found.Categories) == 0 || found.Categories[0].Slug != "monitori" {
		t.Errorf("find = %+v", found.Categories)
	}

	f := structured[model.CategoryFacets](t, call(t, cs, "facets", map[string]any{"category": "laptopovi"}))
	if f.Category.Slug != "laptopovi" || len(f.Facets) < 5 {
		t.Errorf("facets = %+v", f.Category)
	}

	b := structured[model.ResultPage](t, call(t, cs, "browse", map[string]any{
		"category": "laptopovi", "filters": []string{"Proizvodjač=ACER"},
	}))
	if b.Source != "browse" || b.Total == nil || *b.Total == 0 {
		t.Errorf("browse = %+v", b)
	}
	if text := textOf(call(t, cs, "browse", map[string]any{"category": "laptopovi"})); !strings.Contains(text, `"source"`) {
		t.Errorf("text content = %.100s", text)
	}

	p := structured[service.ProductResult](t, call(t, cs, "product", map[string]any{"ref": "358132"}))
	if p.SKU != "358132" || p.Price == nil || len(p.Specs) == 0 {
		t.Errorf("product = %+v", p.Product)
	}

	c := structured[service.CompareResult](t, call(t, cs, "compare", map[string]any{"refs": []string{"358132", "333960"}}))
	if len(c.Products) != 2 || len(c.Rows) == 0 {
		t.Errorf("compare = %+v", c)
	}
}

func TestZeroHitsOutputIsValid(t *testing.T) {
	// A result with no items must pass the output schema (nil slices).
	cs := connect(t, realService(t), Options{})
	res := call(t, cs, "categories", map[string]any{"find": "qqqqzzzz"})
	r := structured[service.CategoriesResult](t, res)
	if r.Count != 0 || len(r.Hints) == 0 {
		t.Errorf("result = %+v", r)
	}
}

func TestToolErrors(t *testing.T) {
	cs := connect(t, realService(t), Options{})
	cases := []struct {
		tool string
		args map[string]any
		code string
	}{
		{"browse", map[string]any{"category": "no-such-category-zzz"}, "not_found"},
		{"browse", map[string]any{"category": "laptopovi-i-tableti"}, "group_category"},
		{"browse", map[string]any{"category": "laptopovi", "sort": "cheapest"}, "invalid_input"},
		{"compare", map[string]any{"refs": []string{"358132"}}, "invalid_input"},
		{"facets", map[string]any{"category": "no-such-category-zzz"}, "not_found"},
	}
	for _, tc := range cases {
		res := call(t, cs, tc.tool, tc.args)
		if !res.IsError {
			t.Errorf("%s %v: IsError = false", tc.tool, tc.args)
			continue
		}
		var body struct {
			Error service.Error `json:"error"`
		}
		if err := json.Unmarshal([]byte(textOf(res)), &body); err != nil {
			t.Errorf("%s: error text is not JSON: %q", tc.tool, textOf(res))
			continue
		}
		if body.Error.Code != tc.code || body.Error.Message == "" {
			t.Errorf("%s: error = %+v, want code %s", tc.tool, body.Error, tc.code)
		}
	}
}

func TestInvalidArgumentsAreToolErrors(t *testing.T) {
	cs := connect(t, realService(t), Options{})
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "search", Arguments: map[string]any{"query": 5}})
	if err == nil && !res.IsError {
		t.Error("wrong argument type was accepted")
	}
}

func TestCache(t *testing.T) {
	svc := newCounting(realService(t))
	clk := &fakeClock{t: time.Unix(1000, 0)}
	cs := connect(t, svc, Options{Now: clk.now, CacheTTL: 5 * time.Minute})

	args := map[string]any{"query": "laptop"}
	call(t, cs, "search", args)
	call(t, cs, "search", args)
	if n := svc.calls["search"].Load(); n != 1 {
		t.Fatalf("search calls = %d, want 1", n)
	}
	call(t, cs, "search", map[string]any{"query": "laptop", "page": 2})
	if n := svc.calls["search"].Load(); n != 2 {
		t.Fatalf("search calls after other input = %d, want 2", n)
	}
	// The same input in another tool does not collide.
	call(t, cs, "browse", map[string]any{"category": "laptopovi"})
	call(t, cs, "browse", map[string]any{"category": "laptopovi"})
	if n := svc.calls["browse"].Load(); n != 1 {
		t.Fatalf("browse calls = %d, want 1", n)
	}
	clk.advance(5 * time.Minute)
	call(t, cs, "search", args)
	if n := svc.calls["search"].Load(); n != 3 {
		t.Fatalf("search calls after TTL = %d, want 3", n)
	}
}

func TestErrorsAreNotCached(t *testing.T) {
	svc := newCounting(realService(t))
	cs := connect(t, svc, Options{})
	args := map[string]any{"category": "no-such-category-zzz"}
	call(t, cs, "browse", args)
	call(t, cs, "browse", args)
	if n := svc.calls["browse"].Load(); n != 2 {
		t.Errorf("browse calls = %d, want 2", n)
	}
}

type failingService struct{ Service }

func (failingService) Search(context.Context, service.SearchInput) (model.ResultPage, error) {
	return model.ResultPage{}, errors.New("plain failure <b>")
}

func TestPlainErrorBecomesSiteError(t *testing.T) {
	cs := connect(t, failingService{realService(t)}, Options{})
	res := call(t, cs, "search", map[string]any{"query": "x"})
	text := textOf(res)
	if !res.IsError || !strings.Contains(text, `"code":"site_error"`) || !strings.Contains(text, "<b>") {
		t.Errorf("result = %v %q", res.IsError, text)
	}
}

func TestToolErrorCanceled(t *testing.T) {
	if err := toolError(context.Canceled); !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v", err)
	}
}

func TestRunStopsAtEOF(t *testing.T) {
	st, ct := mcp.NewInMemoryTransports()
	done := make(chan error, 1)
	go func() { done <- Run(context.Background(), realService(t), Options{Transport: st}) }()
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(context.Background(), ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = cs.Close()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("Run = %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Run did not stop")
	}
}

func TestRunCanceledContext(t *testing.T) {
	st, _ := mcp.NewInMemoryTransports()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- Run(ctx, realService(t), Options{Transport: st}) }()
	time.Sleep(50 * time.Millisecond)
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("Run = %v, want nil on cancel", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Run did not stop")
	}
}
