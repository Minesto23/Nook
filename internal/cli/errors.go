package cli

import (
	"errors"
	"fmt"

	"github.com/Minesto23/Nook/internal/profile"
	"github.com/Minesto23/Nook/internal/runtime"
	"github.com/Minesto23/Nook/internal/state"
)

const (
	ExitOK                = 0
	ExitGeneral           = 1
	ExitUsage             = 2
	ExitDockerUnavailable = 3
	ExitInvalidConfig     = 4
	ExitInterrupted       = 130
)

// ExitError carries an explicit process exit code.
// When Silent is true (e.g. propagating a container shell's non-zero exit code),
// the CLI does not print an additional error message.
type ExitError struct {
	Code   int
	Err    error
	Silent bool
}

func (e *ExitError) Error() string {
	if e.Err != nil {
		return e.Err.Error()
	}
	return fmt.Sprintf("exit status %d", e.Code)
}

func (e *ExitError) Unwrap() error { return e.Err }

func usageErr(err error) error {
	return &ExitError{Code: ExitUsage, Err: err}
}

func configErr(err error) error {
	return &ExitError{Code: ExitInvalidConfig, Err: err}
}

// ClassifyExitCode maps well-known domain errors to documented nook exit codes.
func ClassifyExitCode(err error) (code int, silent bool) {
	if err == nil {
		return ExitOK, true
	}
	var exitErr *ExitError
	if errors.As(err, &exitErr) {
		return exitErr.Code, exitErr.Silent
	}
	var dockerErr *runtime.DockerUnavailableError
	if errors.As(err, &dockerErr) {
		return ExitDockerUnavailable, false
	}
	var cfgErr *profile.ConfigError
	if errors.As(err, &cfgErr) {
		return ExitInvalidConfig, false
	}
	var fileErr *state.FileError
	if errors.As(err, &fileErr) {
		return ExitInvalidConfig, false
	}
	var unkErr *profile.UnknownProfileError
	if errors.As(err, &unkErr) {
		return ExitUsage, false
	}
	return ExitGeneral, false
}
