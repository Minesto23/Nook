package cli

import "github.com/spf13/cobra"

func (a *App) newListCmd() *cobra.Command {
	return &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "List available profiles and their source",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			reg, _, _, err := a.loadRegistry()
			if err != nil {
				return err
			}
			a.Printer.PrintProfileTable(reg.List())
			return nil
		},
	}
}
