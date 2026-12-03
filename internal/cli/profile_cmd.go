package cli

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"

	"github.com/Minesto23/Nook/internal/config"
	"github.com/Minesto23/Nook/internal/profile"
	"github.com/Minesto23/Nook/internal/ui"
)

func (a *App) newProfileCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "profile",
		Short: "Create, inspect, edit, remove, export, or import profiles",
	}

	cmd.AddCommand(
		a.newProfileNewCmd(),
		a.newProfileShowCmd(),
		a.newProfileEditCmd(),
		a.newProfileRmCmd(),
		a.newProfileExportCmd(),
		a.newProfileImportCmd(),
	)
	return cmd
}

func (a *App) completeProfileNames(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
	if len(args) > 0 {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	reg, _, _, err := a.loadRegistry()
	if err != nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	return reg.AllNames(), cobra.ShellCompDirectiveNoFileComp
}

func (a *App) newProfileNewCmd() *cobra.Command {
	var image, desc, extends, shell string
	var ports, envs []string

	cmd := &cobra.Command{
		Use:   "new <name>",
		Short: "Create a new user profile interactively or with flags",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			name := strings.TrimSpace(args[0])
			if name == "" {
				return usageErr(errors.New("profile name cannot be empty"))
			}

			// Prompt interactively when image and extends are not passed via flags.
			if image == "" && extends == "" {
				scanner := bufio.NewScanner(a.Stdin)
				image = ui.PromptLine(scanner, a.Stderr, "Docker image (e.g. python:3.12)", "")
				if image == "" {
					extends = ui.PromptLine(scanner, a.Stderr, "Extends base profile (optional)", "")
				}
				if desc == "" {
					desc = ui.PromptLine(scanner, a.Stderr, "Description", "")
				}
				if shell == "" {
					shell = ui.PromptLine(scanner, a.Stderr, "Shell", "bash")
				}
				if len(envs) == 0 {
					rawEnv := ui.PromptLine(scanner, a.Stderr, "Env vars (comma-separated KEY=VAL, optional)", "")
					if rawEnv != "" {
						for _, part := range strings.Split(rawEnv, ",") {
							part = strings.TrimSpace(part)
							if part != "" {
								envs = append(envs, part)
							}
						}
					}
				}
				if len(ports) == 0 {
					rawPorts := ui.PromptLine(scanner, a.Stderr, "Ports (comma-separated host:container, optional)", "")
					if rawPorts != "" {
						for _, part := range strings.Split(rawPorts, ",") {
							part = strings.TrimSpace(part)
							if part != "" {
								ports = append(ports, part)
							}
						}
					}
				}
			}

			if image == "" && extends == "" {
				return usageErr(errors.New("must specify either --image or --extends"))
			}

			envMap, err := parseEnvFlags(envs)
			if err != nil {
				return usageErr(err)
			}

			userPath, err := config.UserProfilesPath()
			if err != nil {
				return err
			}

			p := profile.Profile{
				Name:        name,
				Description: desc,
				Extends:     extends,
				Image:       image,
				Shell:       shell,
				Env:         envMap,
				Ports:       ports,
			}

			if err := profile.SaveUserProfile(userPath, name, p); err != nil {
				return err
			}
			a.Printer.Successf("saved profile %q to %s", name, userPath)
			return nil
		},
	}

	cmd.Flags().StringVar(&image, "image", "", "Container image (e.g. python:3.12)")
	cmd.Flags().StringVar(&desc, "description", "", "One-line description")
	cmd.Flags().StringVar(&extends, "extends", "", "Parent profile to extend")
	cmd.Flags().StringVar(&shell, "shell", "", "Shell inside the container (default bash)")
	cmd.Flags().StringSliceVarP(&ports, "publish", "P", nil, "Ports to publish (host:container)")
	cmd.Flags().StringArrayVarP(&envs, "env", "e", nil, "Environment variables (KEY=VAL)")
	return cmd
}

func (a *App) newProfileShowCmd() *cobra.Command {
	return &cobra.Command{
		Use:               "show <name>",
		Short:             "Print the resolved profile as YAML",
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: a.completeProfileNames,
		RunE: func(cmd *cobra.Command, args []string) error {
			reg, _, _, err := a.loadRegistry()
			if err != nil {
				return err
			}
			p, err := reg.Resolve(args[0])
			if err != nil {
				return err
			}
			var buf bytes.Buffer
			_, _ = fmt.Fprintf(&buf, "# profile: %s (source: %s)\n", p.Name, p.Source)
			enc := yaml.NewEncoder(&buf)
			enc.SetIndent(2)
			if err := enc.Encode(p); err != nil {
				return err
			}
			_ = enc.Close()
			_, _ = fmt.Fprint(a.Stdout, buf.String())
			return nil
		},
	}
}

func (a *App) newProfileEditCmd() *cobra.Command {
	return &cobra.Command{
		Use:               "edit [name]",
		Short:             "Open the user profiles file in $EDITOR",
		Args:              cobra.MaximumNArgs(1),
		ValidArgsFunction: a.completeProfileNames,
		RunE: func(cmd *cobra.Command, args []string) error {
			userPath, err := config.UserProfilesPath()
			if err != nil {
				return err
			}
			if _, statErr := os.Stat(userPath); errors.Is(statErr, os.ErrNotExist) {
				if err := os.MkdirAll(filepath.Dir(userPath), 0o755); err != nil {
					return err
				}
				initial := "# nook user profiles\nprofiles: {}\n"
				if len(args) == 1 {
					initial = fmt.Sprintf("# nook user profiles\nprofiles:\n  %s:\n    description: Custom profile\n    image: python:3-slim\n", args[0])
				}
				if err := os.WriteFile(userPath, []byte(initial), 0o644); err != nil {
					return err
				}
			}

			editor := os.Getenv("EDITOR")
			if editor == "" {
				editor = os.Getenv("VISUAL")
			}
			if editor == "" {
				editor = "vi"
			}

			editCmd := exec.CommandContext(cmd.Context(), editor, userPath)
			editCmd.Stdin = a.Stdin
			editCmd.Stdout = a.Stdout
			editCmd.Stderr = a.Stderr
			if err := editCmd.Run(); err != nil {
				return fmt.Errorf("editor %q failed: %w", editor, err)
			}

			// Validate after edit so syntax errors are caught immediately.
			if _, err := profile.LoadUserProfiles(userPath); err != nil {
				return err
			}
			a.Printer.Successf("validated %s", userPath)
			return nil
		},
	}
}

func (a *App) newProfileRmCmd() *cobra.Command {
	var yes bool
	cmd := &cobra.Command{
		Use:               "rm <name>",
		Aliases:           []string{"remove", "delete"},
		Short:             "Remove a profile from the user profiles file",
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: a.completeProfileNames,
		RunE: func(cmd *cobra.Command, args []string) error {
			name := args[0]
			userPath, err := config.UserProfilesPath()
			if err != nil {
				return err
			}
			if !yes {
				if !ui.PromptYesNo(a.Stdin, a.Stderr, fmt.Sprintf("Remove user profile %q?", name), false) {
					a.Printer.Infof("cancelled")
					return nil
				}
			}
			if err := profile.RemoveUserProfile(userPath, name); err != nil {
				return err
			}
			a.Printer.Successf("removed profile %q", name)
			return nil
		},
	}
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "Skip confirmation prompt")
	return cmd
}

func (a *App) newProfileExportCmd() *cobra.Command {
	return &cobra.Command{
		Use:               "export <name>",
		Short:             "Export a resolved profile as shareable YAML",
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: a.completeProfileNames,
		RunE: func(cmd *cobra.Command, args []string) error {
			reg, _, _, err := a.loadRegistry()
			if err != nil {
				return err
			}
			p, err := reg.Resolve(args[0])
			if err != nil {
				return err
			}
			data, err := profile.ExportProfile(p)
			if err != nil {
				return err
			}
			_, _ = a.Stdout.Write(data)
			return nil
		},
	}
}

func (a *App) newProfileImportCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "import <file>",
		Short: "Import one or more profiles from a YAML file into user profiles",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			imported, err := profile.ImportProfiles(args[0])
			if err != nil {
				return err
			}
			userPath, err := config.UserProfilesPath()
			if err != nil {
				return err
			}
			for name, p := range imported {
				if err := profile.SaveUserProfile(userPath, name, p); err != nil {
					return err
				}
				a.Printer.Successf("imported profile %q into %s", name, userPath)
			}
			return nil
		},
	}
}
