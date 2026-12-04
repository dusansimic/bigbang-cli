package cli

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/dusansimic/bigbang-cli/internal/service"
)

// Exit codes besides the ones of service.Error (1 bad input, 2 site problem).
const exitInterrupted = 130

// CodeCanceled is the error code of an interrupted command.
const CodeCanceled = "canceled"

// toServiceError maps any error of a command to a *service.Error. Errors that
// do not come from the service are cobra usage errors (unknown flag, wrong
// number of arguments) or bad global options: they are bad input.
func toServiceError(err error) (*service.Error, int) {
	var se *service.Error
	switch {
	case errors.As(err, &se):
		return se, se.ExitCode()
	case errors.Is(err, context.Canceled):
		return &service.Error{Code: CodeCanceled, Message: "interrupted"}, exitInterrupted
	}
	return &service.Error{Code: service.CodeInvalidInput, Message: err.Error()}, 1
}

// writeError prints the error as JSON to w and returns the exit code. The
// format is always JSON, also with --format text: agents read stderr.
func writeError(w io.Writer, err error) int {
	se, code := toServiceError(err)
	body := struct {
		Error *service.Error `json:"error"`
	}{se}
	if werr := writeJSON(w, body); werr != nil {
		fmt.Fprintln(w, se.Message)
	}
	return code
}

func invalidInput(format string, args ...any) error {
	return &service.Error{Code: service.CodeInvalidInput, Message: fmt.Sprintf(format, args...)}
}
