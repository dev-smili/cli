// Package docker implements the `smili docker` commands.
package docker

import (
	"os"
	"runtime"
	"strconv"

	"github.com/dev-smili/cli/internal/execx"
	"github.com/spf13/cobra"
)

const (
	dockerUsage = "docker"
	dockerShort = "Docker utilities"
)

// NewCommand returns the `docker` command group.
func NewCommand(r execx.Runner) *cobra.Command {
	cmd := &cobra.Command{
		Use:   dockerUsage,
		Short: dockerShort,
	}
	sys := installSystem{
		goos:      runtime.GOOS,
		isRoot:    os.Geteuid() == 0,
		user:      targetUser(),
		readFile:  os.ReadFile,
		writeTemp: writeTemp,
	}
	cmd.AddCommand(
		newCleanCommand(r, prompts{choose: promptResources, confirm: promptConfirm}),
		newListCommand(r),
		newInstallCommand(r, sys, promptDistro),
	)
	return cmd
}

// plural returns "1 container" or "3 containers".
func plural(n int, singular, pluralForm string) string {
	if n == 1 {
		return "1 " + singular
	}
	return strconv.Itoa(n) + " " + pluralForm
}
