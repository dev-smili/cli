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
	"strconv"
	"strings"
	"syscall"

	"github.com/dev-smili/cli/internal/cmdutil"
	"github.com/dev-smili/cli/internal/execx"
	"github.com/spf13/cobra"
)

// NewCommand returns the `port` command group.
func NewCommand(r execx.Runner) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "port",
		Short: "Network port utilities",
	}
	cmd.AddCommand(newFreeCommand(func(out, errOut io.Writer) freer {
		return freer{
			run:    r,
			goos:   runtime.GOOS,
			signal: signalProcess,
			out:    out,
			errOut: errOut,
		}
	}))
	return cmd
}

func newFreeCommand(newFreer func(out, errOut io.Writer) freer) *cobra.Command {
	var force bool
	cmd := &cobra.Command{
		Use:   "free <port>",
		Short: "Gracefully end (SIGTERM) any process on the given TCP port",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			f := newFreer(cmd.OutOrStdout(), cmd.ErrOrStderr())
			return f.free(cmd.Context(), args[0], force)
		},
	}
	cmd.Flags().BoolVar(
		&force, "force", false,
		"Forcefully end (SIGKILL) instead of the default graceful SIGTERM",
	)
	return cmd
}

type freer struct {
	run    execx.Runner
	goos   string
	signal func(pid int, sig syscall.Signal) error
	out    io.Writer
	errOut io.Writer
}

func (f freer) free(ctx context.Context, arg string, force bool) error {
	port, err := strconv.Atoi(arg)
	if err != nil || port < 1 || port > 65535 {
		return fmt.Errorf("invalid port %q: provide a number between 1 and 65535", arg)
	}

	pids, err := f.listeningPIDs(ctx, port)
	if err != nil {
		return err
	}
	if len(pids) == 0 {
		_, _ = fmt.Fprintf(f.out, "No process listening on port %d.\n", port)
		return nil
	}

	signal := "SIGTERM"
	hint := "Try again with --force, or with elevated privileges."
	if force {
		signal = "SIGKILL"
		hint = "You may need elevated privileges."
	}

	failed := false
	for _, pid := range pids {
		if err := f.endProcess(ctx, pid, force); err != nil {
			_, _ = fmt.Fprintf(
				f.errOut, "Failed to end process %d on port %d. %s\n", pid, port, hint,
			)
			failed = true
			continue
		}
		_, _ = fmt.Fprintf(f.out, "Ended process %d on port %d (%s).\n", pid, port, signal)
	}
	if failed {
		return cmdutil.ErrReported
	}
	return nil
}

// listeningPIDs returns the IDs of processes listening on the TCP port.
func (f freer) listeningPIDs(ctx context.Context, port int) ([]int, error) {
	if f.goos == "windows" {
		out, err := f.run.Output(ctx, "netstat", "-ano", "-p", "TCP")
		if err != nil {
			return nil, fmt.Errorf("could not list listening ports with netstat: %w", err)
		}
		return parseNetstat(out, port), nil
	}

	// lsof exits non-zero when nothing matches, so only a missing binary is an
	// error; any other failure is treated as "nothing listening".
	out, err := f.run.Output(
		ctx, "lsof", "-ti", fmt.Sprintf("TCP:%d", port), "-sTCP:LISTEN",
	)
	if errors.Is(err, exec.ErrNotFound) {
		return nil, errors.New(
			"lsof is required to find processes by port but was not found on PATH",
		)
	}
	return parseLsof(out), nil
}

// endProcess stops a process: gracefully by default, forcefully when force is
// set.
func (f freer) endProcess(ctx context.Context, pid int, force bool) error {
	if f.goos == "windows" {
		// taskkill defaults to a graceful close; /F forces termination.
		args := []string{"/PID", strconv.Itoa(pid)}
		if force {
			args = append(args, "/F")
		}
		return f.run.Quiet(ctx, "taskkill", args...)
	}
	if force {
		return f.signal(pid, syscall.SIGKILL)
	}
	return f.signal(pid, syscall.SIGTERM)
}

func signalProcess(pid int, sig syscall.Signal) error {
	p, err := os.FindProcess(pid)
	if err != nil {
		return err
	}
	return p.Signal(sig)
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
	for _, p := range pids {
		if p == pid {
			return pids
		}
	}
	return append(pids, pid)
}
