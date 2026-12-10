// Package execxtest provides a fake execx.Runner for tests.
package execxtest

import (
	"context"
	"strings"
)

// Mode identifies which Runner method made a call.
type Mode string

// Runner methods, as recorded in Call.Mode.
const (
	Output      Mode = "output"
	Quiet       Mode = "quiet"
	Interactive Mode = "interactive"
)

// Call is one recorded command invocation.
type Call struct {
	Mode Mode
	Name string
	Args []string
}

// String renders the call as a command line, e.g. "gh auth status".
func (c Call) String() string {
	return strings.Join(append([]string{c.Name}, c.Args...), " ")
}

// Fake records every call and answers it with Handler. A nil Handler makes
// every call succeed with empty output.
type Fake struct {
	Calls   []Call
	Handler func(c Call) (string, error)
}

func (f *Fake) do(mode Mode, name string, args []string) (string, error) {
	c := Call{Mode: mode, Name: name, Args: args}
	f.Calls = append(f.Calls, c)
	if f.Handler == nil {
		return "", nil
	}
	return f.Handler(c)
}

// Output implements execx.Runner.
func (f *Fake) Output(
	_ context.Context, name string, args ...string,
) (string, error) {
	return f.do(Output, name, args)
}

// Quiet implements execx.Runner.
func (f *Fake) Quiet(
	_ context.Context, name string, args ...string,
) error {
	_, err := f.do(Quiet, name, args)
	return err
}

// Interactive implements execx.Runner.
func (f *Fake) Interactive(
	_ context.Context, name string, args ...string,
) error {
	_, err := f.do(Interactive, name, args)
	return err
}

// Commands returns each recorded call as a "mode: command line" string, which
// keeps test expectations short and readable.
func (f *Fake) Commands() []string {
	out := make([]string, len(f.Calls))
	for i, c := range f.Calls {
		out[i] = string(c.Mode) + ": " + c.String()
	}
	return out
}
