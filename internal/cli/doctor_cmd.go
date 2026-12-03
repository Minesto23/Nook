package cli

import (
	"github.com/spf13/cobra"

	"github.com/Minesto23/Nook/internal/config"
	"github.com/Minesto23/Nook/internal/doctor"
)

func (a *App) newDoctorCmd() *cobra.Command {
	var checkNetwork bool

	cmd := &cobra.Command{
		Use:   "doctor",
		Short: "Check Docker availability, permissions, and configuration validity",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			userPath, _ := config.UserProfilesPath()
			projPath, _, _ := config.FindProjectFile(a.Workdir)

			checks := doctor.Run(cmd.Context(), a.Runtime, doctor.Options{
				UserProfilesPath: userPath,
				ProjectFilePath:  projPath,
				CheckNetwork:     checkNetwork,
			})
			a.Printer.PrintDoctorReport(checks)

			if !doctor.AllPassed(checks) {
				return &ExitError{Code: ExitGeneral, Silent: true}
			}
			return nil
		},
	}

	cmd.Flags().BoolVar(&checkNetwork, "network", false, "Also verify referenced project image availability")
	return cmd
}
