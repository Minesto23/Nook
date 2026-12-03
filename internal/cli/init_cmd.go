package cli

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/Minesto23/Nook/internal/config"
	"github.com/Minesto23/Nook/internal/state"
)

func (a *App) newInitCmd() *cobra.Command {
	var force bool
	cmd := &cobra.Command{
		Use:   "init",
		Short: "Generate a commented .nook.yaml template in the current directory",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			target := filepath.Join(a.Workdir, config.ProjectFileName)
			if !force {
				if _, err := os.Stat(target); err == nil {
					return fmt.Errorf("%s already exists (use --force to overwrite)", target)
				} else if !errors.Is(err, os.ErrNotExist) {
					return err
				}
			}

			if a.flags.dryRun {
				_, _ = fmt.Fprint(a.Stdout, state.TemplateYAML())
				return nil
			}

			tmp := target + ".tmp"
			if err := os.WriteFile(tmp, []byte(state.TemplateYAML()), 0o644); err != nil {
				return err
			}
			if err := os.Rename(tmp, target); err != nil {
				return err
			}
			a.Printer.Successf("created %s", target)
			return nil
		},
	}
	cmd.Flags().BoolVar(&force, "force", false, "Overwrite an existing .nook.yaml")
	return cmd
}
