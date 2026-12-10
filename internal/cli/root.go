// Package cli assembles smili's command tree.
package cli

import (
	"github.com/dev-smili/cli/internal/commands/docker"
	"github.com/dev-smili/cli/internal/commands/gh"
	"github.com/dev-smili/cli/internal/commands/git"
	"github.com/dev-smili/cli/internal/commands/port"
	"github.com/dev-smili/cli/internal/execx"
	"github.com/spf13/cobra"
)

// NewRootCommand returns the `smili` command with every subcommand attached.
func NewRootCommand(version string, r execx.Runner) *cobra.Command {
	root := &cobra.Command{
		Use:     "smili",
		Short:   "Everyday developer utilities",
		Version: version,
		// main prints errors itself, without cobra's "Error:" prefix.
		SilenceErrors: true,
		// Usage is shown for mistakes in flags or arguments, which cobra
		// catches before this hook runs, but not when a command fails.
		PersistentPreRun: func(cmd *cobra.Command, _ []string) {
			cmd.SilenceUsage = true
		},
	}
	root.CompletionOptions.HiddenDefaultCmd = true
	root.AddCommand(
		docker.NewCommand(r),
		gh.NewCommand(r),
		git.NewCommand(r),
		port.NewCommand(r),
	)
	return root
}
