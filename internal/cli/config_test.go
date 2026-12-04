package cli

import (
	"strings"
	"testing"
)

// parseFlags builds the root command, parses args and returns the global options.
func parseFlags(t *testing.T, args ...string) *GlobalOptions {
	t.Helper()
	opts := &GlobalOptions{}
	if err := newRootCommand(opts).ParseFlags(args); err != nil {
		t.Fatal(err)
	}
	return opts
}

func TestClientOptionsFromFlags(t *testing.T) {
	opts := parseFlags(t,
		"--base-url", "http://127.0.0.1:1234", "--rps", "0.5", "--user-agent", "test/1")
	co := opts.ClientOptions()
	if co.BaseURL != "http://127.0.0.1:1234" || co.RPS != 0.5 || co.UserAgent != "test/1" {
		t.Errorf("client options = %+v", co)
	}
	c, err := opts.NewClient()
	if err != nil {
		t.Fatal(err)
	}
	if c.BaseURL() != "http://127.0.0.1:1234" {
		t.Errorf("BaseURL = %q", c.BaseURL())
	}
}

func TestClientOptionsDefaults(t *testing.T) {
	t.Setenv("BIGBANG_BASE_URL", "")
	t.Setenv("BIGBANG_RPS", "")
	opts := parseFlags(t)
	co := opts.ClientOptions()
	if co.BaseURL != DefaultBaseURL || co.RPS != DefaultRPS || co.UserAgent != "" {
		t.Errorf("client options = %+v", co)
	}
	c, err := opts.NewClient()
	if err != nil || c.BaseURL() != DefaultBaseURL {
		t.Errorf("client = %v, err = %v", c, err)
	}
}

func TestClientOptionsFromEnv(t *testing.T) {
	t.Setenv("BIGBANG_BASE_URL", "http://127.0.0.1:9")
	t.Setenv("BIGBANG_RPS", "3")
	co := parseFlags(t).ClientOptions()
	if co.BaseURL != "http://127.0.0.1:9" || co.RPS != 3 {
		t.Errorf("client options = %+v", co)
	}
}

func TestNewClientInvalidBaseURL(t *testing.T) {
	opts := &GlobalOptions{BaseURL: "not a url"}
	if _, err := opts.NewClient(); err == nil || !strings.Contains(err.Error(), "base URL") {
		t.Errorf("err = %v", err)
	}
}
