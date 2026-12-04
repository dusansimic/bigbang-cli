//go:build e2e

// Package e2e runs the built bigbang binary (CLI and MCP) against the fakesite
// binary, or against the real site with BIGBANG_LIVE=1.
package e2e

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

var update = flag.Bool("update", false, "rewrite the golden files in testdata")

const fakesitePkg = "github.com/dusansimic/bigbang-cli/internal/tools/fakesite/cmd/fakesite"

var (
	binPath  string
	live     bool
	fakeBin  string
	fakeURL  string
	liveRoot string // shared cache directory of live runs (fewer requests)
)

func TestMain(m *testing.M) {
	flag.Parse()
	os.Exit(run(m))
}

func run(m *testing.M) int {
	binPath = os.Getenv("BIGBANG_BIN")
	if binPath == "" {
		fmt.Fprintln(os.Stderr, "e2e: BIGBANG_BIN is not set. Run the tests with `mise run test:e2e`, which builds bin/bigbang and sets it.")
		return 1
	}
	abs, err := filepath.Abs(binPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "e2e:", err)
		return 1
	}
	binPath = abs
	if _, err := os.Stat(binPath); err != nil {
		fmt.Fprintf(os.Stderr, "e2e: BIGBANG_BIN %s: %v\n", binPath, err)
		return 1
	}
	live = os.Getenv("BIGBANG_LIVE") == "1"

	tmp, err := os.MkdirTemp("", "bigbang-e2e-")
	if err != nil {
		fmt.Fprintln(os.Stderr, "e2e:", err)
		return 1
	}
	defer os.RemoveAll(tmp)
	liveRoot = filepath.Join(tmp, "live-cache")

	if !live {
		fakeBin = filepath.Join(tmp, "fakesite")
		if out, err := exec.CommandContext(context.Background(), "go", "build", "-o", fakeBin, fakesitePkg).CombinedOutput(); err != nil {
			fmt.Fprintf(os.Stderr, "e2e: build fakesite: %v\n%s", err, out)
			return 1
		}
		proc, url, err := startFakesite()
		if err != nil {
			fmt.Fprintln(os.Stderr, "e2e:", err)
			return 1
		}
		defer proc.stop()
		fakeURL = url
	}
	return m.Run()
}

// fakeProc is a running fakesite process.
type fakeProc struct{ cmd *exec.Cmd }

func (p *fakeProc) stop() {
	_ = p.cmd.Process.Kill()
	_ = p.cmd.Wait()
}

// startFakesite starts the fakesite binary and returns its base URL, read from
// the first line of stdout. The working directory is e2e/, so the fixtures are
// found by walking up to testdata/fixtures.
func startFakesite(extraArgs ...string) (*fakeProc, string, error) {
	args := append([]string{"--addr", "127.0.0.1:0"}, extraArgs...)
	cmd := exec.CommandContext(context.Background(), fakeBin, args...)
	cmd.Stderr = os.Stderr
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, "", err
	}
	if err := cmd.Start(); err != nil {
		return nil, "", fmt.Errorf("start fakesite: %w", err)
	}
	proc := &fakeProc{cmd: cmd}
	line := make(chan string, 1)
	go func() {
		s, _ := bufio.NewReader(out).ReadString('\n')
		line <- strings.TrimSpace(s)
	}()
	select {
	case url := <-line:
		if !strings.HasPrefix(url, "http://") {
			proc.stop()
			return nil, "", fmt.Errorf("fakesite printed %q instead of a URL", url)
		}
		return proc, url, nil
	case <-time.After(30 * time.Second):
		proc.stop()
		return nil, "", fmt.Errorf("fakesite did not print its URL")
	}
}

// startFake starts a private fakesite, with a fault for all requests if fault
// is not empty. Its request counters belong to the test. It is stopped when the
// test ends. Live runs skip the test: they have no fakesite.
func startFake(t *testing.T, fault string) string {
	t.Helper()
	if live {
		t.Skip("needs the fakesite")
	}
	var args []string
	if fault != "" {
		args = []string{"--fault", fault}
	}
	proc, url, err := startFakesite(args...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(proc.stop)
	return url
}

// siteFlags returns the global flags that point bigbang to the site under test.
func siteFlags(t *testing.T, baseURL, cacheDir string) []string {
	t.Helper()
	if live {
		return []string{"--cache-dir", cacheDir, "--rps", "0.5"}
	}
	return []string{"--base-url", baseURL, "--cache-dir", cacheDir, "--rps=-1"}
}

// cacheDirFor returns the cache directory of a test. Live runs share one.
func cacheDirFor(t *testing.T) string {
	if live {
		return liveRoot
	}
	return filepath.Join(t.TempDir(), "cache")
}

// result is the outcome of one bigbang run.
type result struct {
	stdout, stderr string
	code           int
}

// bb runs bigbang with the site flags and a fresh cache directory.
func bb(t *testing.T, args ...string) result {
	t.Helper()
	return bbWith(t, fakeURL, cacheDirFor(t), args...)
}

func bbWith(t *testing.T, baseURL, cacheDir string, args ...string) result {
	t.Helper()
	full := append(siteFlags(t, baseURL, cacheDir), args...)
	timeout := 60 * time.Second
	if live {
		timeout = 5 * time.Minute
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, binPath, full...)
	cmd.Env = cleanEnv()
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	err := cmd.Run()
	code := 0
	if err != nil {
		var ee *exec.ExitError
		if !errors.As(err, &ee) {
			t.Fatalf("run bigbang %v: %v", full, err)
		}
		code = ee.ExitCode()
	}
	return result{stdout: out.String(), stderr: errb.String(), code: code}
}

// cleanEnv removes BIGBANG_* variables so that only the flags count.
func cleanEnv() []string {
	var env []string
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "BIGBANG_") {
			env = append(env, kv)
		}
	}
	return env
}

// mustOK fails the test unless the run exited with 0 and wrote nothing to stderr.
func (r result) mustOK(t *testing.T) result {
	t.Helper()
	if r.code != 0 || r.stderr != "" {
		t.Fatalf("exit %d, stderr:\n%s\nstdout:\n%.500s", r.code, r.stderr, r.stdout)
	}
	return r
}

var schemaCompiler = jsonschema.NewCompiler()

// validate checks a JSON document against e2e/schemas/<name>.json.
func validate(t *testing.T, name, doc string) {
	t.Helper()
	sch, err := schemaCompiler.Compile(filepath.Join("schemas", name+".json"))
	if err != nil {
		t.Fatalf("compile schema %s: %v", name, err)
	}
	inst, err := jsonschema.UnmarshalJSON(strings.NewReader(doc))
	if err != nil {
		t.Fatalf("not JSON: %v\n%.500s", err, doc)
	}
	if err := sch.Validate(inst); err != nil {
		t.Fatalf("output does not match %s.json:\n%v\n%.800s", name, err, doc)
	}
}

// decode parses a JSON document into v.
func decode(t *testing.T, doc string, v any) {
	t.Helper()
	if err := json.Unmarshal([]byte(doc), v); err != nil {
		t.Fatalf("not JSON: %v\n%.500s", err, doc)
	}
}

// fakeStats returns the request counts of the shared fakesite.
func fakeStats(t *testing.T, baseURL string) map[string]int {
	t.Helper()
	resp, err := http.Get(baseURL + "/_stats") //nolint:gosec,noctx // local test server
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var st struct {
		Paths map[string]int `json:"paths"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&st); err != nil {
		t.Fatal(err)
	}
	return st.Paths
}
