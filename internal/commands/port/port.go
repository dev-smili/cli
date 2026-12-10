// Package port implements the `smili port` commands.
package port

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/dev-smili/cli/internal/cmdutil"
	"github.com/dev-smili/cli/internal/execx"
	"github.com/dev-smili/cli/internal/str"
	"github.com/spf13/cobra"
)

// pollInterval is how often `port stop` checks whether a process has let go
// of its port.
const pollInterval = 100 * time.Millisecond

const (
	portUsage = "port"
	portShort = "Network port utilities"
)

// NewCommand returns the `port` command group.
func NewCommand(r execx.Runner) *cobra.Command {
	cmd := &cobra.Command{
		Use:   portUsage,
		Short: portShort,
	}
	newEnder := func(out, errOut io.Writer) ender {
		return ender{
			run:    r,
			goos:   runtime.GOOS,
			signal: signalProcess,
			sleep:  sleep,
			out:    out,
			errOut: errOut,
		}
	}
	cmd.AddCommand(newStopCommand(newEnder), newKillCommand(newEnder))
	return cmd
}

const (
	stopUsage = "stop <port>..."
	stopShort = "Gracefully stop (SIGTERM) any process listening on the given TCP ports"
	stopLong  = `
		Gracefully stop (SIGTERM) any process listening on the given TCP ports,
		then wait for each to release its port. If a process is still listening
		when the timeout passes, use ` + "`smili port kill`" + ` to force it.

		On Windows, console programs such as dev servers usually can't be
		stopped gracefully, so use ` + "`smili port kill`" + ` there.
	` + portsHelp

	killUsage = "kill <port>..."
	killShort = "Forcefully kill (SIGKILL) any process listening on the given TCP ports"
	killLong  = `
		Forcefully kill (SIGKILL) any process listening on the given TCP ports.
		The process gets no chance to clean up, so prefer ` + "`smili port stop`" + `
		when it works.
	` + portsHelp

	portsHelp = `
		Ports can be listed separately or as inclusive ranges, for example:
		  3000 5173 8000-8005
	`
)

func newStopCommand(newEnder func(out, errOut io.Writer) ender) *cobra.Command {
	var timeout time.Duration
	cmd := &cobra.Command{
		Use:   stopUsage,
		Short: stopShort,
		Long:  str.Dedent(stopLong),
		Args:  cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			e := newEnder(cmd.OutOrStdout(), cmd.ErrOrStderr())
			return e.end(cmd.Context(), args, false, timeout)
		},
	}
	cmd.Flags().DurationVar(
		&timeout, "timeout", 5*time.Second,
		"How long to wait for processes to release their ports (0 to not wait)",
	)
	return cmd
}

func newKillCommand(newEnder func(out, errOut io.Writer) ender) *cobra.Command {
	return &cobra.Command{
		Use:   killUsage,
		Short: killShort,
		Long:  str.Dedent(killLong),
		Args:  cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			e := newEnder(cmd.OutOrStdout(), cmd.ErrOrStderr())
			return e.end(cmd.Context(), args, true, 0)
		},
	}
}

// ender finds the processes listening on ports and ends them.
type ender struct {
	run    execx.Runner
	goos   string
	signal func(pid int, sig syscall.Signal) error
	sleep  func(ctx context.Context, d time.Duration) error
	out    io.Writer
	errOut io.Writer
}

// target is one process listening on one port.
type target struct {
	port, pid int
}

// end ends every process listening on the ports in args: forcefully when force
// is set, otherwise gracefully, then waits up to timeout for them to release
// their ports.
func (e ender) end(
	ctx context.Context, args []string, force bool, timeout time.Duration,
) error {
	ports, err := parsePorts(args)
	if err != nil {
		return err
	}

	failed := false
	// pending holds the processes `port stop` waits for.
	var pending []target
	// A process may listen on several of the ports; signal it only once.
	results := map[int]error{}
	for _, port := range ports {
		pids, err := e.listeningPIDs(ctx, port)
		if err != nil {
			return err
		}
		if len(pids) == 0 {
			_, _ = fmt.Fprintf(e.out, "No process listening on port %d.\n", port)
			continue
		}
		for _, pid := range pids {
			err, done := results[pid]
			if !done {
				err = e.endProcess(ctx, pid, force)
				results[pid] = err
			}
			if err != nil {
				e.reportFailure(target{port, pid}, force, err)
				failed = true
				continue
			}
			switch {
			case force:
				_, _ = fmt.Fprintf(e.out, "Killed process %d on port %d.\n", pid, port)
			case timeout <= 0:
				_, _ = fmt.Fprintf(e.out, "Asked process %d on port %d to stop.\n", pid, port)
			default:
				pending = append(pending, target{port, pid})
			}
		}
	}

	if len(pending) > 0 {
		remaining, err := e.waitForRelease(ctx, pending, timeout)
		if err != nil {
			return err
		}
		for _, t := range pending {
			if slices.Contains(remaining, t) {
				_, _ = fmt.Fprintf(e.errOut,
					"Process %d on port %d is still running after %s. "+
						"Run `smili port kill %d` to force it.\n",
					t.pid, t.port, timeout, t.port)
				failed = true
				continue
			}
			_, _ = fmt.Fprintf(e.out, "Stopped process %d on port %d.\n", t.pid, t.port)
		}
	}

	if failed {
		return cmdutil.ErrReported
	}
	return nil
}

func (e ender) reportFailure(t target, force bool, err error) {
	verb := "stop"
	if force {
		verb = "kill"
	}
	hint := "You may need elevated privileges."
	if !force && e.goos == "windows" {
		// Without /F, taskkill asks the process's window to close. Console
		// programs such as dev servers have no window, so this usually fails.
		hint = fmt.Sprintf(
			"Console programs on Windows usually can't be stopped gracefully; "+
				"run `smili port kill %d` to force it.",
			t.port,
		)
	}
	_, _ = fmt.Fprintf(e.errOut,
		"Failed to %s process %d on port %d: %v. %s\n", verb, t.pid, t.port, err, hint)
}

// waitForRelease polls until no target is listening on its port any longer,
// or timeout passes. It returns the targets still listening.
func (e ender) waitForRelease(
	ctx context.Context, targets []target, timeout time.Duration,
) ([]target, error) {
	remaining := targets
	for waited := time.Duration(0); len(remaining) > 0 && waited < timeout; {
		waited += pollInterval
		if err := e.sleep(ctx, pollInterval); err != nil {
			return nil, err
		}
		var next []target
		listening := map[int][]int{}
		for _, t := range remaining {
			pids, ok := listening[t.port]
			if !ok {
				var err error
				if pids, err = e.listeningPIDs(ctx, t.port); err != nil {
					return nil, err
				}
				listening[t.port] = pids
			}
			if slices.Contains(pids, t.pid) {
				next = append(next, t)
			}
		}
		remaining = next
	}
	return remaining, nil
}

// listeningPIDs returns the IDs of processes listening on the TCP port.
func (e ender) listeningPIDs(ctx context.Context, port int) ([]int, error) {
	if e.goos == "windows" {
		out, err := e.run.Output(ctx, "netstat", "-ano", "-p", "TCP")
		if err != nil {
			return nil, fmt.Errorf("could not list listening ports with netstat: %w", err)
		}
		return parseNetstat(out, port), nil
	}

	// lsof exits non-zero when nothing matches, so only a missing binary is an
	// error; any other failure is treated as "nothing listening". -n and -P
	// skip host and port name lookups, which can be slow.
	out, err := e.run.Output(
		ctx, "lsof", "-nP", "-ti", fmt.Sprintf("TCP:%d", port), "-sTCP:LISTEN",
	)
	if errors.Is(err, exec.ErrNotFound) {
		return nil, errors.New(
			"lsof is required to find processes by port but was not found on PATH",
		)
	}
	return parseLsof(out), nil
}

// endProcess ends a process: gracefully by default, forcefully when force is
// set. A process that has already exited counts as ended.
func (e ender) endProcess(ctx context.Context, pid int, force bool) error {
	if e.goos == "windows" {
		// taskkill defaults to a graceful close; /F forces termination.
		args := []string{"/PID", strconv.Itoa(pid)}
		if force {
			args = append(args, "/F")
		}
		return e.run.Quiet(ctx, "taskkill", args...)
	}
	sig := syscall.SIGTERM
	if force {
		sig = syscall.SIGKILL
	}
	if err := e.signal(pid, sig); err != nil && !errors.Is(err, os.ErrProcessDone) {
		return err
	}
	return nil
}

func signalProcess(pid int, sig syscall.Signal) error {
	p, err := os.FindProcess(pid)
	if err != nil {
		return err
	}
	return p.Signal(sig)
}

func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// parsePorts parses ports and inclusive ranges such as "3000" and "8000-8005"
// into a list of unique ports, in the order given.
func parsePorts(args []string) ([]int, error) {
	var ports []int
	for _, arg := range args {
		first, last, isRange := strings.Cut(arg, "-")
		start, err := parsePort(first)
		if err != nil {
			return nil, fmt.Errorf("invalid port %q: %w", arg, err)
		}
		end := start
		if isRange {
			if end, err = parsePort(last); err != nil {
				return nil, fmt.Errorf("invalid port range %q: %w", arg, err)
			}
			if end < start {
				return nil, fmt.Errorf(
					"invalid port range %q: the start must not exceed the end", arg,
				)
			}
		}
		for p := start; p <= end; p++ {
			if !slices.Contains(ports, p) {
				ports = append(ports, p)
			}
		}
	}
	return ports, nil
}

func parsePort(s string) (int, error) {
	port, err := strconv.Atoi(s)
	if err != nil || port < 1 || port > 65535 {
		return 0, errors.New("provide a number between 1 and 65535")
	}
	return port, nil
}

// parseLsof parses `lsof -t` output: one PID per line.
func parseLsof(out string) []int {
	var pids []int
	for _, field := range strings.Fields(out) {
		if pid, err := strconv.Atoi(field); err == nil && pid > 0 {
			pids = appendUnique(pids, pid)
		}
	}
	return pids
}

// parseNetstat parses `netstat -ano -p TCP` output, whose rows look like:
//
//	Proto  Local Address  Foreign Address  State  PID
//	TCP    0.0.0.0:3000   0.0.0.0:0        LISTENING  4321
func parseNetstat(out string, port int) []int {
	suffix := fmt.Sprintf(":%d", port)
	var pids []int
	for line := range strings.Lines(out) {
		fields := strings.Fields(line)
		if len(fields) < 5 || fields[3] != "LISTENING" {
			continue
		}
		// Match the port exactly, so :80 does not match :8080.
		if !strings.HasSuffix(fields[1], suffix) {
			continue
		}
		if pid, err := strconv.Atoi(fields[len(fields)-1]); err == nil && pid > 0 {
			pids = appendUnique(pids, pid)
		}
	}
	return pids
}

func appendUnique(pids []int, pid int) []int {
	if slices.Contains(pids, pid) {
		return pids
	}
	return append(pids, pid)
}
