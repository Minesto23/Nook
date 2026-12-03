package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/Minesto23/Nook/internal/ui"
)

func (a *App) newPruneCmd() *cobra.Command {
	var yes bool

	cmd := &cobra.Command{
		Use:   "prune",
		Short: "Remove nook-labeled containers, cache volumes, and committed images",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := a.Runtime.Available(cmd.Context()); err != nil {
				return err
			}

			res, err := a.Runtime.ListNookResources(cmd.Context())
			if err != nil {
				return err
			}
			if res.Empty() {
				a.Printer.Infof("nothing to prune (no Docker resources labeled nook=1)")
				return nil
			}

			_, _ = fmt.Fprintln(a.Stderr, "The following nook-managed Docker resources (label nook=1) will be removed:")
			if len(res.Containers) > 0 {
				_, _ = fmt.Fprintln(a.Stderr, "\nContainers:")
				for _, c := range res.Containers {
					_, _ = fmt.Fprintf(a.Stderr, "  - %s\n", c)
				}
			}
			if len(res.Volumes) > 0 {
				_, _ = fmt.Fprintln(a.Stderr, "\nCache volumes:")
				for _, v := range res.Volumes {
					_, _ = fmt.Fprintf(a.Stderr, "  - %s\n", v)
				}
			}
			if len(res.Images) > 0 {
				_, _ = fmt.Fprintln(a.Stderr, "\nCommitted images:")
				for _, img := range res.Images {
					_, _ = fmt.Fprintf(a.Stderr, "  - %s\n", img)
				}
			}
			_, _ = fmt.Fprintln(a.Stderr)

			if a.flags.dryRun {
				a.Printer.Infof("dry-run: no resources removed")
				return nil
			}

			if !yes {
				if !ui.PromptYesNo(a.Stdin, a.Stderr, "Proceed with removal?", false) {
					a.Printer.Infof("cancelled")
					return nil
				}
			}

			if err := a.Runtime.Prune(cmd.Context(), res); err != nil {
				return err
			}
			a.Printer.Successf("removed %d container(s), %d volume(s), %d image(s)",
				len(res.Containers), len(res.Volumes), len(res.Images))
			return nil
		},
	}

	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "Skip confirmation prompt")
	return cmd
}
