package cli

import (
	"errors"
	"fmt"
	"sort"

	"github.com/spf13/cobra"

	"github.com/Minesto23/Nook/internal/profile"
)

func (a *App) newPullCmd() *cobra.Command {
	var all bool

	cmd := &cobra.Command{
		Use:               "pull [tech[:version]...]",
		Short:             "Pre-download container images for one or more profiles",
		ValidArgsFunction: a.completeProfileNames,
		RunE: func(cmd *cobra.Command, args []string) error {
			reg, _, _, err := a.loadRegistry()
			if err != nil {
				return err
			}

			var images []string
			seen := make(map[string]bool)
			addImage := func(img string) {
				if img != "" && !seen[img] {
					seen[img] = true
					images = append(images, img)
				}
			}

			if all {
				builtins, bErr := profile.LoadBuiltins()
				if bErr != nil {
					return bErr
				}
				names := make([]string, 0, len(builtins))
				for k := range builtins {
					names = append(names, k)
				}
				sort.Strings(names)
				for _, name := range names {
					addImage(builtins[name].Image)
				}
			} else if len(args) > 0 {
				for _, arg := range args {
					name, tag := profile.ParseTechArg(arg)
					p, rErr := reg.Resolve(name)
					if rErr != nil {
						return rErr
					}
					img := profile.ApplyVersionTag(p.Image, tag)
					addImage(img)
				}
			} else {
				return usageErr(errors.New("specify one or more profiles (e.g. `nook pull python go`) or use --all"))
			}

			if a.flags.dryRun {
				for _, img := range images {
					_, _ = fmt.Fprintf(a.Stdout, "docker pull %s\n", img)
				}
				return nil
			}

			if err := a.Runtime.Available(cmd.Context()); err != nil {
				return err
			}

			for _, img := range images {
				a.Printer.Infof("pulling %s...", img)
				if err := a.Runtime.PullImage(cmd.Context(), img, a.Stdout, a.Stderr); err != nil {
					return err
				}
			}
			a.Printer.Successf("pulled %d image(s)", len(images))
			return nil
		},
	}

	cmd.Flags().BoolVar(&all, "all", false, "Pull images for all built-in profiles")
	return cmd
}
