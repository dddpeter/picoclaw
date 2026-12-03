package version

import (
	"github.com/spf13/cobra"

	"github.com/dddpeter/limulus/cmd/limulus/internal"
	"github.com/dddpeter/limulus/cmd/limulus/internal/cliui"
	"github.com/dddpeter/limulus/pkg/config"
)

func NewVersionCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "version",
		Aliases: []string{"v"},
		Short:   "Show version information",
		Run: func(_ *cobra.Command, _ []string) {
			printVersion()
		},
	}

	return cmd
}

func printVersion() {
	build, goVer := config.FormatBuildInfo()
	cliui.PrintVersion(internal.Logo, "Limulus "+config.FormatVersion(), build, goVer)
}
