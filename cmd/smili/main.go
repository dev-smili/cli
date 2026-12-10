// Command smili is a CLI of everyday developer utilities.
package main

import (
	"errors"
	"fmt"
	"os"

	"github.com/dev-smili/cli/internal/cli"
	"github.com/dev-smili/cli/internal/cmdutil"
	"github.com/dev-smili/cli/internal/execx"
)

// version is set at build time by GoReleaser.
var version = "dev"

func main() {
	if err := cli.NewRootCommand(version, execx.System{}).Execute(); err != nil {
		if !errors.Is(err, cmdutil.ErrReported) {
			_, _ = fmt.Fprintf(os.Stderr, "smili: %v\n", err)
		}
		os.Exit(1)
	}
}
