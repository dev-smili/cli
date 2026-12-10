// Package git implements the `smili git` commands.
package git

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/charmbracelet/huh"
	"github.com/dev-smili/cli/internal/cmdutil"
	"github.com/dev-smili/cli/internal/execx"
	"github.com/spf13/cobra"
)

const (
	gitUsage = "git"
	gitShort = "Git utilities"

	cleanUsage = "clean"
	cleanShort = "Remove local branches whose remote tracking branch was deleted"
)

// NewCommand returns the `git` command group.
func NewCommand(r execx.Runner) *cobra.Command {
	cmd := &cobra.Command{
		Use:   gitUsage,
		Short: gitShort,
	}
	cmd.AddCommand(newCleanCommand(r, promptBranches))
	return cmd
}

// selectFunc asks the user which branches to delete. It returns
// huh.ErrUserAborted when the user cancels.
type selectFunc func(branches []string) ([]string, error)

func newCleanCommand(r execx.Runner, choose selectFunc) *cobra.Command {
	var force bool
	cmd := &cobra.Command{
		Use:   cleanUsage,
		Short: cleanShort,
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			c := cleaner{
				run:    r,
				choose: choose,
				out:    cmd.OutOrStdout(),
				errOut: cmd.ErrOrStderr(),
			}
			return c.clean(cmd.Context(), force)
		},
	}
	cmd.Flags().BoolVar(
		&force, "force", false, "Delete all stale branches without prompting",
	)
	return cmd
}

// StaleBranches prunes remote-tracking refs, then returns the local branches
// whose upstream branch no longer exists.
func StaleBranches(ctx context.Context, r execx.Runner) ([]string, error) {
	if err := r.Quiet(ctx, "git", "fetch", "--prune"); err != nil {
		return nil, err
	}
	out, err := r.Output(ctx,
		"git", "for-each-ref",
		"--format=%(refname:short)%09%(upstream:track)", "refs/heads",
	)
	if err != nil {
		return nil, err
	}

	var stale []string
	for line := range strings.Lines(out) {
		name, track, ok := strings.Cut(strings.TrimRight(line, "\r\n"), "\t")
		if ok && name != "" && track == "[gone]" {
			stale = append(stale, name)
		}
	}
	return stale, nil
}

type cleaner struct {
	run    execx.Runner
	choose selectFunc
	out    io.Writer
	errOut io.Writer
}

func (c cleaner) clean(ctx context.Context, force bool) error {
	branches, err := StaleBranches(ctx, c.run)
	if err != nil {
		return errors.New(
			"could not check for stale branches: " +
				"make sure you are in a git repository with a configured remote",
		)
	}

	if len(branches) == 0 {
		_, _ = fmt.Fprintln(c.out, "No stale branches to clean up.")
		return nil
	}

	selected := branches
	if !force {
		selected, err = c.choose(branches)
		if errors.Is(err, huh.ErrUserAborted) {
			_, _ = fmt.Fprintln(c.out, "Cancelled.")
			return nil
		}
		if err != nil {
			return fmt.Errorf(
				"could not show the branch prompt (use --force to skip it): %w", err,
			)
		}
		if len(selected) == 0 {
			_, _ = fmt.Fprintln(c.out, "No branches selected.")
			return nil
		}
	}

	deleted := c.deleteBranches(ctx, selected)
	noun := "branches"
	if deleted == 1 {
		noun = "branch"
	}
	_, _ = fmt.Fprintf(c.out, "Deleted %d %s.\n", deleted, noun)
	if deleted < len(selected) {
		return cmdutil.ErrReported
	}
	return nil
}

// deleteBranches force-deletes each branch, continuing past failures, and
// returns how many were deleted.
func (c cleaner) deleteBranches(ctx context.Context, branches []string) int {
	deleted := 0
	for _, b := range branches {
		if err := c.run.Interactive(ctx, "git", "branch", "-D", b); err != nil {
			_, _ = fmt.Fprintf(c.errOut, "Failed to delete branch '%s'.\n", b)
			continue
		}
		deleted++
	}
	return deleted
}

func promptBranches(branches []string) ([]string, error) {
	selected := slices.Clone(branches)
	err := huh.NewMultiSelect[string]().
		Title("Select branches to delete (space to toggle, enter to confirm):").
		Options(huh.NewOptions(branches...)...).
		Value(&selected).
		Run()
	return selected, err
}
