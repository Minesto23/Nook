package cli

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/Minesto23/Nook/internal/config"
	"github.com/Minesto23/Nook/internal/profile"
	"github.com/Minesto23/Nook/internal/runtime"
	"github.com/Minesto23/Nook/internal/state"
	"github.com/Minesto23/Nook/internal/ui"
)

// BuildInfo carries build-time version metadata injected via -ldflags.
type BuildInfo struct {
	Version string
	Commit  string
	Date    string
}

// App bundles CLI dependencies so every command can be unit-tested cleanly.
type App struct {
	Build   BuildInfo
	Runtime runtime.Runtime
	Stdin   io.Reader
	Stdout  io.Writer
	Stderr  io.Writer
	Workdir string
	Printer *ui.Printer
	Logger  *slog.Logger

	// Global/root flags
	flags launchFlags
}

type launchFlags struct {
	profileName string
	list        bool
	filePath    string
	save        bool
	noSave      bool
	restore     string
	strict      bool
	ports       []string
	envs        []string
	volumes     []string
	noMount     bool
	readOnly    bool
	network     string
	asRoot      bool
	keep        bool
	pull        bool
	dryRun      bool
	verbose     bool
}

// Execute runs the root CLI and returns the final exit code.
func Execute(build BuildInfo) int {
	app := NewDefaultApp(build)
	root := app.NewRootCmd()
	err := root.Execute()
	if err == nil {
		return ExitOK
	}
	code, silent := ClassifyExitCode(err)
	if !silent {
		app.Printer.Errorf("%v", err)
	}
	return code
}

// NewDefaultApp builds an App wired to standard OS streams and DockerCLI.
func NewDefaultApp(build BuildInfo) *App {
	cwd, _ := os.Getwd()
	logger := buildLogger(os.Stderr, strings.EqualFold(os.Getenv("NOOK_LOG"), "debug"))
	return &App{
		Build:   build,
		Runtime: runtime.NewDockerCLI(logger),
		Stdin:   os.Stdin,
		Stdout:  os.Stdout,
		Stderr:  os.Stderr,
		Workdir: cwd,
		Printer: ui.NewPrinter(os.Stdout, os.Stderr),
		Logger:  logger,
	}
}

func buildLogger(w io.Writer, debug bool) *slog.Logger {
	if !debug {
		return slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	return slog.New(slog.NewTextHandler(w, &slog.HandlerOptions{Level: slog.LevelDebug}))
}

func (a *App) configureLogging() {
	if a.flags.verbose || strings.EqualFold(os.Getenv("NOOK_LOG"), "debug") {
		a.Logger = buildLogger(a.Stderr, true)
		if d, ok := a.Runtime.(*runtime.DockerCLI); ok {
			d.Logger = a.Logger
		}
	}
}

// NewRootCmd constructs the Cobra command tree for nook.
func (a *App) NewRootCmd() *cobra.Command {
	root := &cobra.Command{
		Use:   "nook [tech[:version]] [flags] [-- command [args...]]",
		Short: "Disposable, preconfigured Docker dev containers from your terminal",
		Long: `nook launches disposable, preconfigured Docker development containers with your
current directory mounted at /workspace and your host UID/GID mapped cleanly.

Examples:
  nook python
  nook python:3.11
  nook -l
  nook -p python-ml -e DEBUG=1 -P 8888:8888 --save
  nook
  nook go -- go test ./...
  nook python --dry-run`,
		SilenceUsage:  true,
		SilenceErrors: true,
		Args:          cobra.ArbitraryArgs,
		ValidArgsFunction: func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
			if len(args) > 0 {
				return nil, cobra.ShellCompDirectiveNoFileComp
			}
			reg, _, _, err := a.loadRegistry()
			if err != nil {
				return nil, cobra.ShellCompDirectiveNoFileComp
			}
			return reg.AllNames(), cobra.ShellCompDirectiveNoFileComp
		},
		PersistentPreRun: func(cmd *cobra.Command, args []string) {
			a.configureLogging()
		},
		RunE: a.runRoot,
	}

	root.SetIn(a.Stdin)
	root.SetOut(a.Stdout)
	root.SetErr(a.Stderr)

	f := root.Flags()
	f.StringVarP(&a.flags.profileName, "profile", "p", "", "Launch a named profile")
	f.BoolVarP(&a.flags.list, "list", "l", false, "List available profiles and exit")
	f.StringVarP(&a.flags.filePath, "file", "f", "", "Launch from an explicit project environment file")
	f.BoolVar(&a.flags.save, "save", false, "Save settings and installed packages to .nook.yaml on exit")
	f.BoolVar(&a.flags.noSave, "no-save", false, "Skip saving settings to .nook.yaml")
	f.StringVar(&a.flags.restore, "restore", "", "Restore strategy: replay or image")
	f.BoolVar(&a.flags.strict, "strict", false, "Abort and clean up if a digest or package fails during restore")
	f.StringSliceVarP(&a.flags.ports, "publish", "P", nil, "Publish a port (host:container)")
	f.StringArrayVarP(&a.flags.envs, "env", "e", nil, "Set environment variable KEY=VAL (overrides profile)")
	f.StringArrayVarP(&a.flags.volumes, "volume", "v", nil, "Add an extra bind mount src:dst[:ro]")
	f.BoolVar(&a.flags.noMount, "no-mount", false, "Do not mount the current directory")
	f.BoolVar(&a.flags.readOnly, "read-only", false, "Mount the workspace read-only")
	f.StringVar(&a.flags.network, "network", "", "Container network mode (none, host, bridge)")
	f.BoolVar(&a.flags.asRoot, "root", false, "Run inside the container as root")
	f.BoolVar(&a.flags.keep, "keep", false, "Keep the container after exit for inspection")
	f.BoolVar(&a.flags.pull, "pull", false, "Force a fresh image pull before starting")

	pf := root.PersistentFlags()
	pf.BoolVar(&a.flags.dryRun, "dry-run", false, "Print the equivalent docker command and exit")
	pf.BoolVar(&a.flags.verbose, "verbose", false, "Enable debug logging (or set NOOK_LOG=debug)")

	_ = root.RegisterFlagCompletionFunc("profile", func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
		reg, _, _, err := a.loadRegistry()
		if err != nil {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}
		return reg.AllNames(), cobra.ShellCompDirectiveNoFileComp
	})

	root.AddCommand(
		a.newListCmd(),
		a.newProfileCmd(),
		a.newInitCmd(),
		a.newSaveCmd(),
		a.newPullCmd(),
		a.newPruneCmd(),
		a.newDoctorCmd(),
		a.newVersionCmd(),
	)

	// Map Cobra flag/arg parsing errors to ExitUsage (code 2).
	root.SetFlagErrorFunc(func(cmd *cobra.Command, err error) error {
		return usageErr(err)
	})

	return root
}

func (a *App) loadRegistry() (*profile.Registry, *state.ProjectFile, string, error) {
	builtins, err := profile.LoadBuiltins()
	if err != nil {
		return nil, nil, "", err
	}

	userPath, err := config.UserProfilesPath()
	if err != nil {
		return nil, nil, "", err
	}
	userProfs, err := profile.LoadUserProfiles(userPath)
	if err != nil {
		return nil, nil, "", err
	}

	var projFile *state.ProjectFile
	var projRoot string
	projectProfs := map[string]profile.Profile{}

	projPath := a.flags.filePath
	if projPath != "" {
		abs, absErr := filepath.Abs(projPath)
		if absErr == nil {
			projPath = abs
		}
		pf, loadErr := state.LoadProjectFile(projPath)
		if loadErr != nil {
			if errors.Is(loadErr, os.ErrNotExist) {
				return nil, nil, "", configErr(fmt.Errorf("project file %q not found", projPath))
			}
			return nil, nil, "", loadErr
		}
		projFile = &pf
		projRoot = filepath.Dir(projPath)
		projectProfs = pf.ProjectProfiles()
	} else if foundPath, rootDir, ok := config.FindProjectFile(a.Workdir); ok {
		pf, loadErr := state.LoadProjectFile(foundPath)
		if loadErr != nil {
			return nil, nil, "", loadErr
		}
		projFile = &pf
		projRoot = rootDir
		projectProfs = pf.ProjectProfiles()
	}

	return profile.NewRegistry(builtins, userProfs, projectProfs), projFile, projRoot, nil
}

func (a *App) isTTY() bool {
	inFile, okIn := a.Stdin.(*os.File)
	outFile, okOut := a.Stdout.(*os.File)
	if !okIn || !okOut {
		return false
	}
	return term.IsTerminal(int(inFile.Fd())) && term.IsTerminal(int(outFile.Fd()))
}

func (a *App) isStdinTTY() bool {
	inFile, ok := a.Stdin.(*os.File)
	if !ok {
		return false
	}
	return term.IsTerminal(int(inFile.Fd()))
}
