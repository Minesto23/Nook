package doctor

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"

	"github.com/Minesto23/Nook/internal/profile"
	"github.com/Minesto23/Nook/internal/runtime"
	"github.com/Minesto23/Nook/internal/state"
)

// Check represents the outcome of one diagnostic check.
type Check struct {
	Name   string
	Passed bool
	Detail string
	Hint   string
}

// Options configures diagnostic checks without modifying any state.
type Options struct {
	DockerBinary     string
	UserProfilesPath string
	ProjectFilePath  string
	CheckNetwork     bool
}

// Run executes all doctor checks and returns the ordered checklist.
func Run(ctx context.Context, rt runtime.Runtime, opts Options) []Check {
	var checks []Check

	dockerBin := opts.DockerBinary
	if dockerBin == "" {
		dockerBin = "docker"
	}

	// 1. Docker CLI found
	cliPath, cliErr := exec.LookPath(dockerBin)
	if cliErr != nil {
		checks = append(checks, Check{
			Name:   "Docker CLI found",
			Passed: false,
			Detail: "not found in PATH",
			Hint:   "Install Docker Engine or Docker Desktop: https://docs.docker.com/get-docker/",
		})
	} else {
		checks = append(checks, Check{
			Name:   "Docker CLI found",
			Passed: true,
			Detail: cliPath,
		})
	}

	// 2. Daemon reachable
	daemonOK := false
	if cliErr == nil && rt != nil {
		if err := rt.Available(ctx); err != nil {
			hint := "Start Docker Desktop or the docker daemon."
			var unavail *runtime.DockerUnavailableError
			if errors.As(err, &unavail) && unavail.Hint != "" {
				hint = unavail.Hint
			}
			checks = append(checks, Check{
				Name:   "Docker daemon reachable",
				Passed: false,
				Detail: err.Error(),
				Hint:   hint,
			})
		} else {
			daemonOK = true
			checks = append(checks, Check{
				Name:   "Docker daemon reachable",
				Passed: true,
				Detail: "connected",
			})
		}
	} else {
		checks = append(checks, Check{
			Name:   "Docker daemon reachable",
			Passed: false,
			Detail: "skipped (Docker CLI missing)",
			Hint:   "Install Docker first.",
		})
	}

	// 3. Current user can run containers
	if daemonOK {
		if err := rt.CanRunContainers(ctx); err != nil {
			checks = append(checks, Check{
				Name:   "Container permissions",
				Passed: false,
				Detail: err.Error(),
				Hint:   "Add your user to the docker group: `sudo usermod -aG docker $USER` and start a new shell.",
			})
		} else {
			checks = append(checks, Check{
				Name:   "Container permissions",
				Passed: true,
				Detail: "current user can interact with containers",
			})
		}
	} else {
		checks = append(checks, Check{
			Name:   "Container permissions",
			Passed: false,
			Detail: "skipped (daemon unavailable)",
			Hint:   "Start the Docker daemon to verify container permissions.",
		})
	}

	// 4. User config parses
	if opts.UserProfilesPath == "" {
		checks = append(checks, Check{
			Name:   "User profiles config",
			Passed: true,
			Detail: "no user config path",
		})
	} else if _, statErr := os.Stat(opts.UserProfilesPath); errors.Is(statErr, os.ErrNotExist) {
		checks = append(checks, Check{
			Name:   "User profiles config",
			Passed: true,
			Detail: fmt.Sprintf("not created yet (%s)", opts.UserProfilesPath),
		})
	} else if profs, err := profile.LoadUserProfiles(opts.UserProfilesPath); err != nil {
		checks = append(checks, Check{
			Name:   "User profiles config",
			Passed: false,
			Detail: err.Error(),
			Hint:   fmt.Sprintf("Fix YAML syntax or unknown fields in %s.", opts.UserProfilesPath),
		})
	} else {
		checks = append(checks, Check{
			Name:   "User profiles config",
			Passed: true,
			Detail: fmt.Sprintf("%d profile(s) loaded from %s", len(profs), opts.UserProfilesPath),
		})
	}

	// 5. Project file parses and version is supported
	var loadedProject *state.ProjectFile
	if opts.ProjectFilePath == "" {
		checks = append(checks, Check{
			Name:   "Project file (.nook.yaml)",
			Passed: true,
			Detail: "none in current directory",
		})
	} else if pf, err := state.LoadProjectFile(opts.ProjectFilePath); err != nil {
		checks = append(checks, Check{
			Name:   "Project file (.nook.yaml)",
			Passed: false,
			Detail: err.Error(),
			Hint:   fmt.Sprintf("Inspect %s for invalid keys or unsupported version.", opts.ProjectFilePath),
		})
	} else {
		loadedProject = &pf
		checks = append(checks, Check{
			Name:   "Project file (.nook.yaml)",
			Passed: true,
			Detail: fmt.Sprintf("valid (v%d, image %s)", pf.Version, pf.Image),
		})
	}

	// 6. Optional image check
	if opts.CheckNetwork && daemonOK && loadedProject != nil && loadedProject.Image != "" {
		if rt.ImageExists(ctx, loadedProject.Image) {
			checks = append(checks, Check{
				Name:   "Project image availability",
				Passed: true,
				Detail: fmt.Sprintf("%s is cached locally", loadedProject.Image),
			})
		} else {
			checks = append(checks, Check{
				Name:   "Project image availability",
				Passed: false,
				Detail: fmt.Sprintf("%s is not cached locally", loadedProject.Image),
				Hint:   fmt.Sprintf("Run `docker pull %s` or `nook pull` to download it.", loadedProject.Image),
			})
		}
	}

	return checks
}

// AllPassed reports whether every check succeeded.
func AllPassed(checks []Check) bool {
	for _, c := range checks {
		if !c.Passed {
			return false
		}
	}
	return true
}
