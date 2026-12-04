package cli

import (
	"github.com/dusansimic/bigbang-cli/internal/catalog"
	"github.com/dusansimic/bigbang-cli/internal/service"
	"github.com/dusansimic/bigbang-cli/internal/site"
)

// backend is the service stack built from the global flags.
type backend struct {
	svc *service.Service
	cat *catalog.Catalog
}

// newBackend builds client, site, catalog and service. It makes no request.
func (o *GlobalOptions) newBackend() (*backend, error) {
	c, err := o.NewClient()
	if err != nil {
		return nil, invalidInput("%v", err)
	}
	s := site.New(c)
	cat, err := catalog.New(s, catalog.Options{
		Dir:     o.CacheDir,
		NoCache: o.NoCache,
		BaseURL: o.BaseURL,
	})
	if err != nil {
		return nil, invalidInput("%v", err)
	}
	return &backend{svc: service.New(s, cat), cat: cat}, nil
}

// NewService builds the service from the global flags. The MCP server uses it.
func (o *GlobalOptions) NewService() (*service.Service, error) {
	b, err := o.newBackend()
	if err != nil {
		return nil, err
	}
	return b.svc, nil
}
