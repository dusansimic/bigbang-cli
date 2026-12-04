package service

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/dusansimic/bigbang-cli/internal/catalog"
	"github.com/dusansimic/bigbang-cli/internal/client"
	"github.com/dusansimic/bigbang-cli/internal/site"
)

// Error codes.
const (
	CodeInvalidInput  = "invalid_input"
	CodeNotFound      = "not_found"
	CodeAmbiguous     = "ambiguous"
	CodeGroupCategory = "group_category"
	CodeBlocked       = "blocked"
	CodeSiteError     = "site_error"
)

// Error is the one error type of the service. It matches the error JSON of the
// CLI and the MCP tools: {"error": {"code", "message", "candidates"}}.
type Error struct {
	Code       string `json:"code"`
	Message    string `json:"message"`
	Candidates any    `json:"candidates,omitempty"`
	err        error
}

func (e *Error) Error() string { return e.Message }

// Unwrap returns the cause, for errors.Is and errors.As.
func (e *Error) Unwrap() error { return e.err }

// ExitCode is the process exit code for the error: 1 for bad input, 2 for a
// site problem.
func (e *Error) ExitCode() int {
	switch e.Code {
	case CodeBlocked, CodeSiteError:
		return 2
	}
	return 1
}

func invalid(format string, args ...any) *Error {
	return &Error{Code: CodeInvalidInput, Message: fmt.Sprintf(format, args...)}
}

// ToError maps any error of the lower layers to an *Error. An *Error is
// returned as it is. A canceled context returns the context error unchanged.
func ToError(err error) error {
	if err == nil {
		return nil
	}
	var se *Error
	if errors.As(err, &se) {
		return se
	}
	if errors.Is(err, context.Canceled) {
		return err
	}
	var (
		amb *catalog.AmbiguousError
		nf  *catalog.NotFoundError
		grp *catalog.GroupError
		st  *client.StatusError
	)
	switch {
	case errors.As(err, &amb):
		return &Error{Code: CodeAmbiguous, Message: amb.Error(), Candidates: amb.Candidates, err: err}
	case errors.As(err, &nf):
		return &Error{Code: CodeNotFound, Message: nf.Error(), Candidates: nf.Suggestions, err: err}
	case errors.As(err, &grp):
		return &Error{Code: CodeGroupCategory, Message: grp.Error(), Candidates: grp.Children, err: err}
	case errors.Is(err, client.ErrBlocked):
		return &Error{Code: CodeBlocked, Message: "bigbang.rs blocked the request (site protection): " + err.Error(), err: err}
	case errors.Is(err, catalog.ErrInvalidArg), errors.Is(err, site.ErrInvalidQuery), errors.Is(err, client.ErrForeignHost):
		return &Error{Code: CodeInvalidInput, Message: err.Error(), err: err}
	case errors.As(err, &st) && st.StatusCode == http.StatusNotFound:
		return &Error{Code: CodeNotFound, Message: "page not found on bigbang.rs: " + st.URL, err: err}
	case errors.Is(err, context.DeadlineExceeded):
		return &Error{Code: CodeSiteError, Message: "request to bigbang.rs timed out: " + err.Error(), err: err}
	}
	return &Error{Code: CodeSiteError, Message: err.Error(), err: err}
}
