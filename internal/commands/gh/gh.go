// Package gh implements the `smili gh` commands.
package gh

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/dev-smili/cli/internal/execx"
	"github.com/spf13/cobra"
)

const (
	ghUsage = "gh"
	ghShort = "GitHub CLI utilities"

	loginUsage = "login"
	loginShort = "Authenticate the GitHub CLI and configure Git credential integration"
)

// NewCommand returns the `gh` command group.
func NewCommand(r execx.Runner) *cobra.Command {
	cmd := &cobra.Command{
		Use:   ghUsage,
		Short: ghShort,
	}
	cmd.AddCommand(newLoginCommand(r))
	return cmd
}

func newLoginCommand(r execx.Runner) *cobra.Command {
	return &cobra.Command{
		Use:   loginUsage,
		Short: loginShort,
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return login(cmd.Context(), r, cmd.OutOrStdout())
		},
	}
}

// IsInstalled reports whether the GitHub CLI can be run.
func IsInstalled(ctx context.Context, r execx.Runner) bool {
	return r.Quiet(ctx, "gh", "--version") == nil
}

func login(ctx context.Context, r execx.Runner, out io.Writer) error {
	if !IsInstalled(ctx, r) {
		return errors.New(
			"GitHub CLI (gh) is not installed: install it, then re-run 'smili gh login'",
		)
	}

	if r.Quiet(ctx, "gh", "auth", "status") == nil {
		_, _ = fmt.Fprintln(out, "GitHub CLI: already authenticated.")
	} else {
		_, _ = fmt.Fprintln(out, "GitHub CLI: launching interactive login...")
		if err := r.Interactive(ctx, "gh", "auth", "login"); err != nil {
			return fmt.Errorf("'gh auth login' failed: %w", err)
		}
	}

	if err := r.Interactive(ctx, "gh", "auth", "setup-git"); err != nil {
		return fmt.Errorf("'gh auth setup-git' failed: %w", err)
	}
	return nil
}
