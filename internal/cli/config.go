package cli

import (
	"github.com/dusansimic/bigbang-cli/internal/client"
)

// ClientOptions builds the HTTP client options from the global flags. Empty
// values select the client defaults.
func (o *GlobalOptions) ClientOptions() client.Options {
	return client.Options{
		BaseURL:   o.BaseURL,
		UserAgent: o.UserAgent,
		RPS:       o.RPS,
	}
}

// NewClient builds the HTTP client from the global flags.
func (o *GlobalOptions) NewClient() (*client.Client, error) {
	return client.New(o.ClientOptions())
}
