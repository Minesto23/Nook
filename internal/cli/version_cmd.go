package cli

import (
	"fmt"

	"github.com/spf13/cobra"
)

func (a *App) newVersionCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print nook version, commit, and build date",
		Args:  cobra.NoArgs,
		Run: func(cmd *cobra.Command, args []string) {
			v := a.Build.Version
			if v == "" {
				v = "dev"
			}
			_, _ = fmt.Fprintf(a.Stdout, "nook %s (commit: %s, built: %s)\n", v, nonEmpty(a.Build.Commit, "none"), nonEmpty(a.Build.Date, "unknown"))
		},
	}
}

func nonEmpty(s, fallback string) string {
	if s == "" {
		return fallback
	}
	return s
}
