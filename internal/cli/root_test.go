package cli

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/dusansimic/bigbang-cli/internal/buildinfo"
)

func TestVersionCommand(t *testing.T) {
	cmd := NewRootCommand()
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"version"})

	if err := cmd.Execute(); err != nil {
		t.Fatalf("execute: %v", err)
	}

	var got buildinfo.Info
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatalf("output is not JSON: %v\n%s", err, out.String())
	}
	if got.Version == "" || got.Go == "" {
		t.Errorf("missing fields: %+v", got)
	}
}

func TestGlobalFlagDefaults(t *testing.T) {
	t.Setenv("BIGBANG_BASE_URL", "")
	t.Setenv("BIGBANG_RPS", "")
	cmd := NewRootCommand()

	checks := map[string]string{"format": "json", "rps": "1", "base-url": DefaultBaseURL, "no-cache": "false"}
	for name, want := range checks {
		f := cmd.PersistentFlags().Lookup(name)
		if f == nil {
			t.Fatalf("flag --%s missing", name)
		}
		if f.DefValue != want {
			t.Errorf("--%s default = %q, want %q", name, f.DefValue, want)
		}
	}
}

func TestInvalidFormat(t *testing.T) {
	cmd := NewRootCommand()
	cmd.SetOut(&bytes.Buffer{})
	cmd.SetArgs([]string{"--format", "xml", "version"})
	if err := cmd.Execute(); err == nil {
		t.Fatal("expected error for invalid format")
	}
}
