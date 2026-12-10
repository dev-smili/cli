// Package cmdutil holds helpers shared by smili's commands.
package cmdutil

import "errors"

// ErrReported signals that a command failed and has already printed why. The
// process should exit non-zero without printing anything more.
var ErrReported = errors.New("error already reported")
