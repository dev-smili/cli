// Package execx runs external programs. Commands depend on the Runner
// interface rather than os/exec directly so tests can substitute a fake.
package execx

import (
	"context"
	"os"
	"os/exec"
)

// Runner runs external commands. Each stops when its context is cancelled.
type Runner interface {
	// Output runs a command and returns its standard output. Standard error is
	// discarded. When the command exits non-zero, the output captured so far is
	// returned along with the error.
	Output(ctx context.Context, name string, args ...string) (string, error)
	// Quiet runs a command with all output discarded.
	Quiet(ctx context.Context, name string, args ...string) error
	// Interactive runs a command attached to the current terminal.
	Interactive(ctx context.Context, name string, args ...string) error
}

// System runs commands on the host machine.
type System struct{}

// Output implements Runner.
func (System) Output(
	ctx context.Context, name string, args ...string,
) (string, error) {
	//nolint:gosec // G204: runs the program directly, never through a shell
	out, err := exec.CommandContext(ctx, name, args...).Output()
	return string(out), err
}

// Quiet implements Runner.
func (System) Quiet(
	ctx context.Context, name string, args ...string,
) error {
	//nolint:gosec // G204: runs the program directly, never through a shell
	return exec.CommandContext(ctx, name, args...).Run()
}

// Interactive implements Runner.
func (System) Interactive(
	ctx context.Context, name string, args ...string,
) error {
	//nolint:gosec // G204: runs the program directly, never through a shell
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}
