package cli

import (
	"errors"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/Minesto23/Nook/internal/config"
	"github.com/Minesto23/Nook/internal/state"
)

func (a *App) newSaveCmd() *cobra.Command {
	var outPath string
	var profName string

	cmd := &cobra.Command{
		Use:   "save",
		Short: "Write the last session or resolved profile settings to .nook.yaml",
		Long: `Write or update .nook.yaml from the last session cached for this directory,
or from a specified profile (--profile). Note that live package capture inside a
container requires launching with --save.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			target := outPath
			if target == "" {
				target = filepath.Join(a.Workdir, config.ProjectFileName)
			}

			var pf state.ProjectFile
			if profName != "" {
				reg, _, _, err := a.loadRegistry()
				if err != nil {
					return err
				}
				p, err := reg.Resolve(profName)
				if err != nil {
					return err
				}
				pf = state.ProjectFile{
					Version:      state.CurrentVersion,
					Profile:      p.Name,
					Image:        p.Image,
					Shell:        p.Shell,
					Restore:      state.RestoreReplay,
					Network:      p.Network,
					User:         p.User,
					Env:          p.Env,
					Ports:        p.Ports,
					Volumes:      p.Volumes,
					CacheVolumes: p.CacheVolumes,
					Setup:        p.Setup,
					Snapshot:     p.Snapshot,
				}
			} else {
				cachePath, err := config.LastSessionPath()
				if err != nil {
					return err
				}
				cached, err := state.LoadLastSession(cachePath)
				if err != nil {
					if errors.Is(err, os.ErrNotExist) {
						return errors.New("no recent nook session found; launch with `nook <tech> --save` or pass `nook save -p <profile>`")
					}
					return err
				}
				pf = cached.Project
			}

			if a.flags.dryRun {
				data, err := state.RenderProjectFile(pf)
				if err != nil {
					return err
				}
				_, _ = a.Stdout.Write(data)
				return nil
			}

			if err := state.WriteProjectFile(target, pf); err != nil {
				return err
			}
			a.Printer.Successf("saved environment to %s", target)
			return nil
		},
	}

	cmd.Flags().StringVarP(&outPath, "file", "f", "", "Output project file path (default .nook.yaml)")
	cmd.Flags().StringVarP(&profName, "profile", "p", "", "Save a specific profile instead of the last session")
	return cmd
}
