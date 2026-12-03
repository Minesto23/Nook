package cli

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/Minesto23/Nook/internal/config"
	"github.com/Minesto23/Nook/internal/profile"
	"github.com/Minesto23/Nook/internal/runtime"
	"github.com/Minesto23/Nook/internal/state"
	"github.com/Minesto23/Nook/internal/ui"
)

func (a *App) runRoot(cmd *cobra.Command, args []string) error {
	if a.flags.save && a.flags.noSave {
		return usageErr(errors.New("cannot use --save and --no-save together"))
	}
	if a.flags.restore != "" && a.flags.restore != state.RestoreReplay && a.flags.restore != state.RestoreImage {
		return usageErr(fmt.Errorf("invalid --restore value %q (expected %q or %q)", a.flags.restore, state.RestoreReplay, state.RestoreImage))
	}
	if a.flags.network != "" && a.flags.network != "none" && a.flags.network != "host" && a.flags.network != "bridge" {
		return usageErr(fmt.Errorf("invalid --network value %q (expected none, host, or bridge)", a.flags.network))
	}

	reg, projFile, projRoot, err := a.loadRegistry()
	if err != nil {
		return err
	}

	if a.flags.list {
		a.Printer.PrintProfileTable(reg.List())
		return nil
	}

	// Split positional args vs one-off command after `--`.
	dashIdx := cmd.ArgsLenAtDash()
	var posArgs, oneOffCmd []string
	if dashIdx == -1 {
		posArgs = args
	} else {
		posArgs = args[:dashIdx]
		oneOffCmd = args[dashIdx:]
	}

	if len(posArgs) > 1 {
		return usageErr(fmt.Errorf("expected at most one technology/profile argument before --, got %d (%s)", len(posArgs), strings.Join(posArgs, " ")))
	}
	if a.flags.profileName != "" && len(posArgs) > 0 {
		return usageErr(errors.New("cannot specify both -p/--profile and a positional technology name"))
	}

	// Resolve target profile and project context.
	var resolved profile.Profile
	var activeProject *state.ProjectFile
	var explicitTag string
	workspaceRoot := a.Workdir
	if projRoot != "" && (a.flags.filePath != "" || (a.flags.profileName == "" && len(posArgs) == 0)) {
		workspaceRoot = projRoot
	}

	switch {
	case a.flags.filePath != "":
		if projFile == nil {
			return configErr(fmt.Errorf("could not load project file %q", a.flags.filePath))
		}
		resolved = projFile.ToProfile()
		activeProject = projFile
	case a.flags.profileName != "":
		resolved, err = reg.Resolve(a.flags.profileName)
		if err != nil {
			return err
		}
		if projFile != nil && projFile.Profile == a.flags.profileName {
			activeProject = projFile
		}
	case len(posArgs) == 1:
		name, tag := profile.ParseTechArg(posArgs[0])
		explicitTag = tag
		resolved, err = reg.Resolve(name)
		if err != nil {
			return err
		}
		if tag != "" {
			resolved.Image = profile.ApplyVersionTag(resolved.Image, tag)
		}
		if projFile != nil && projFile.Profile == name && tag == "" {
			activeProject = projFile
		}
	case projFile != nil:
		resolved = projFile.ToProfile()
		// If .nook.yaml references a base profile and omits fields like snapshot/shell, inherit them.
		if projFile.Profile != "" {
			if base, bErr := reg.Resolve(projFile.Profile); bErr == nil {
				resolved = profile.Merge(base, resolved)
				resolved.Source = profile.SourceProject
			}
		}
		activeProject = projFile
	default:
		_ = cmd.Help()
		return usageErr(errors.New("specify a technology (e.g. `nook python`), a profile (`nook -p <name>`), or run `nook init` to create .nook.yaml"))
	}

	if resolved.Image == "" {
		return configErr(fmt.Errorf("profile %q does not specify a container image", resolved.Name))
	}

	// Parse CLI -e flags.
	cliEnv, err := parseEnvFlags(a.flags.envs)
	if err != nil {
		return usageErr(err)
	}

	// Load env_file if specified by the project file, and warn if not gitignored.
	var envFileMap map[string]string
	if activeProject != nil && activeProject.EnvFile != "" {
		envPath := activeProject.EnvFile
		if !filepath.IsAbs(envPath) {
			envPath = filepath.Join(workspaceRoot, envPath)
		}
		if !config.IsIgnoredByGitignore(workspaceRoot, activeProject.EnvFile) {
			a.Printer.Warnf("env_file %q is not listed in .gitignore; consider adding it so secrets are not committed", activeProject.EnvFile)
		}
		if m, envErr := state.LoadEnvFile(envPath); envErr == nil {
			envFileMap = m
		} else if !errors.Is(envErr, os.ErrNotExist) {
			return configErr(envErr)
		}
	}

	// Determine user mapping (UID/GID unless --root or profile overrides).
	containerUser := ""
	if !a.flags.asRoot {
		if resolved.User != "" {
			containerUser = resolved.User
		} else {
			containerUser = runtime.HostUserSpec()
		}
	}

	// Environment variable precedence:
	// default HOME -> profile -> env_file -> project -> CLI -e flag.
	baseEnv := map[string]string{}
	if containerUser != "" {
		baseEnv["HOME"] = "/home/nook"
	}
	var projEnv map[string]string
	if activeProject != nil {
		projEnv = activeProject.Env
	}
	mergedRawEnv := state.MergeEnv(baseEnv, resolved.Env, envFileMap, projEnv, cliEnv)
	expandedEnv, missingVars := state.ExpandEnvVars(mergedRawEnv, os.LookupEnv)
	for _, mv := range missingVars {
		a.Printer.Warnf("environment variable ${%s} is not set on host; omitting", mv)
	}

	// Build mounts: workspace + profile volumes + cache volumes + CLI volumes.
	var mounts []runtime.Mount
	if !a.flags.noMount {
		absWS, absErr := filepath.Abs(workspaceRoot)
		if absErr != nil {
			return fmt.Errorf("cannot resolve workspace path %q: %w", workspaceRoot, absErr)
		}
		if _, statErr := os.Stat(absWS); statErr != nil {
			return fmt.Errorf("workspace directory %q cannot be mounted: %w", absWS, statErr)
		}
		mounts = append(mounts, runtime.Mount{
			Source:   absWS,
			Target:   "/workspace",
			ReadOnly: a.flags.readOnly,
		})
	}

	var cacheVolNames []string
	for _, v := range resolved.Volumes {
		m, mErr := runtime.ParseMountSpec(v)
		if mErr != nil {
			return configErr(mErr)
		}
		mounts = append(mounts, m)
	}
	for _, cv := range resolved.CacheVolumes {
		m, mErr := runtime.ParseMountSpec(cv)
		if mErr != nil {
			return configErr(mErr)
		}
		mounts = append(mounts, m)
		if !strings.Contains(m.Source, "/") && !strings.Contains(m.Source, `\`) {
			cacheVolNames = append(cacheVolNames, m.Source)
		}
	}
	for _, v := range a.flags.volumes {
		m, mErr := runtime.ParseMountSpec(v)
		if mErr != nil {
			return usageErr(mErr)
		}
		mounts = append(mounts, m)
	}

	// Ports and network.
	ports := append([]string(nil), resolved.Ports...)
	ports = append(ports, a.flags.ports...)
	network := resolved.Network
	if a.flags.network != "" {
		network = a.flags.network
	}

	// Determine TTY & Interactive mode.
	tty := a.isTTY()
	interactive := true
	if len(oneOffCmd) > 0 {
		// Never allocate TTY for one-off commands when stdin or stdout is piped.
		tty = false
	}

	spec := runtime.RunSpec{
		Image:       resolved.Image,
		Shell:       resolved.Shell,
		Workdir:     "/workspace",
		Mounts:      mounts,
		Env:         expandedEnv,
		Ports:       ports,
		Network:     network,
		User:        containerUser,
		Command:     oneOffCmd,
		TTY:         tty,
		Interactive: interactive,
		Keep:        a.flags.keep,
		Labels:      map[string]string{"nook": "1", "nook.profile": resolved.Name},
	}

	a.Logger.Debug("resolved launch configuration",
		"profile", resolved.Name,
		"source", resolved.Source,
		"image", spec.Image,
		"workdir", workspaceRoot,
		"one_off", len(oneOffCmd) > 0,
	)

	// --dry-run exits immediately without contacting Docker.
	if a.flags.dryRun {
		_, _ = fmt.Fprintln(a.Stdout, spec.FormatDryRun())
		return nil
	}

	ctx := cmd.Context()
	if ctx == nil {
		ctx = context.Background()
	}

	// Verify Docker is available.
	if err := a.Runtime.Available(ctx); err != nil {
		return err
	}

	// Determine whether saving is enabled.
	shouldSave := a.flags.save || (resolved.Autosave && !a.flags.noSave)
	nookFilePath := filepath.Join(workspaceRoot, config.ProjectFileName)
	if a.flags.filePath != "" {
		nookFilePath = a.flags.filePath
	}

	// First interactive launch prompt in a directory without .nook.yaml.
	if !shouldSave && !a.flags.noSave && len(oneOffCmd) == 0 && activeProject == nil && a.isStdinTTY() {
		if _, statErr := os.Stat(nookFilePath); errors.Is(statErr, os.ErrNotExist) {
			shouldSave = ui.PromptYesNo(a.Stdin, a.Stderr, "Save environment settings to .nook.yaml when this session ends?", false)
		}
	}

	restoreMode := state.RestoreReplay
	if activeProject != nil && activeProject.Restore != "" {
		restoreMode = activeProject.Restore
	}
	if a.flags.restore != "" {
		restoreMode = a.flags.restore
	}

	hasSetupOrReplay := len(resolved.Setup) > 0 || (activeProject != nil && len(activeProject.Packages) > 0)
	useSessionMode := shouldSave || hasSetupOrReplay || (restoreMode == state.RestoreImage && activeProject != nil && activeProject.RestoreImage != "")

	// Build base ProjectFile record for saving / caching last session.
	saveEnv := state.MergeEnv(resolved.Env, projEnv, cliEnv)
	projRecord := state.ProjectFile{
		Version:      state.CurrentVersion,
		Profile:      resolved.Name,
		Image:        resolved.Image,
		Shell:        resolved.Shell,
		Restore:      restoreMode,
		Network:      network,
		User:         resolved.User,
		Env:          saveEnv,
		Ports:        ports,
		Volumes:      append(append([]string(nil), resolved.Volumes...), a.flags.volumes...),
		CacheVolumes: resolved.CacheVolumes,
		Setup:        resolved.Setup,
		Snapshot:     resolved.Snapshot,
	}
	if activeProject != nil {
		projRecord.EnvFile = activeProject.EnvFile
		projRecord.ImageDigest = activeProject.ImageDigest
		projRecord.RestoreImage = activeProject.RestoreImage
		projRecord.Packages = activeProject.Packages
	}

	// Simple --rm mode when no session lifecycle is needed.
	if !useSessionMode {
		digest, err := a.Runtime.EnsureImage(ctx, spec.Image, a.flags.pull, a.Stderr, a.Stderr)
		if err != nil {
			return err
		}
		if digest != "" {
			projRecord.ImageDigest = digest
		}
		for _, vol := range cacheVolNames {
			if _, vErr := a.Runtime.EnsureVolume(ctx, vol, spec.Image); vErr != nil {
				a.Printer.Warnf("cache volume %s: %v", vol, vErr)
			}
		}

		exitCode, err := a.Runtime.Run(ctx, spec)
		if cachePath, cErr := config.LastSessionPath(); cErr == nil {
			_ = state.SaveLastSession(cachePath, state.CachedSession{
				Workdir: workspaceRoot,
				Project: projRecord,
			})
		}
		if err != nil {
			return err
		}
		if exitCode != 0 {
			return &ExitError{Code: exitCode, Silent: true}
		}
		return nil
	}

	// Session mode: start detached container, replay setup/packages, attach shell, snapshot, clean up.
	return a.runSession(ctx, spec, resolved, activeProject, projRecord, cacheVolNames, workspaceRoot, nookFilePath, explicitTag, restoreMode, shouldSave)
}

func (a *App) runSession(
	ctx context.Context,
	spec runtime.RunSpec,
	resolved profile.Profile,
	activeProject *state.ProjectFile,
	projRecord state.ProjectFile,
	cacheVolNames []string,
	workspaceRoot string,
	nookFilePath string,
	explicitTag string,
	restoreMode string,
	shouldSave bool,
) error {
	usingCommittedImage := false
	targetImage := spec.Image

	// 1. Choose image reference (local restore_image -> pinned digest -> tag).
	if restoreMode == state.RestoreImage && activeProject != nil && activeProject.RestoreImage != "" && explicitTag == "" {
		if a.Runtime.ImageExists(ctx, activeProject.RestoreImage) {
			targetImage = activeProject.RestoreImage
			usingCommittedImage = true
			a.Printer.Infof("restoring from local committed image %s", targetImage)
		} else {
			a.Printer.Warnf("committed image %s not found locally; falling back to replay mode", activeProject.RestoreImage)
		}
	}

	if !usingCommittedImage && activeProject != nil && activeProject.ImageDigest != "" && explicitTag == "" {
		pinnedRef := imageWithDigest(spec.Image, activeProject.ImageDigest)
		if _, err := a.Runtime.EnsureImage(ctx, pinnedRef, a.flags.pull, a.Stderr, a.Stderr); err == nil {
			targetImage = pinnedRef
		} else {
			if a.flags.strict {
				return fmt.Errorf("pinned digest %s unavailable (--strict): %w", pinnedRef, err)
			}
			a.Printer.Warnf("pinned digest %s unavailable; falling back to %s", pinnedRef, spec.Image)
		}
	}

	if !usingCommittedImage {
		digest, err := a.Runtime.EnsureImage(ctx, targetImage, a.flags.pull, a.Stderr, a.Stderr)
		if err != nil {
			return err
		}
		if digest != "" {
			projRecord.ImageDigest = digest
		}
	}

	spec.Image = targetImage
	for _, vol := range cacheVolNames {
		if _, vErr := a.Runtime.EnsureVolume(ctx, vol, targetImage); vErr != nil {
			a.Printer.Warnf("cache volume %s: %v", vol, vErr)
		}
	}

	// 2. Start detached container and guarantee cleanup.
	sess, err := a.Runtime.Start(ctx, spec)
	if err != nil {
		return err
	}
	if !a.flags.keep {
		defer func() {
			if rmErr := sess.Remove(context.Background()); rmErr != nil {
				a.Printer.Warnf("cleanup failed for container %s: %v", sess.ID(), rmErr)
			}
		}()
	}

	// 3. Capture baseline packages before replay/interactive shell when saving.
	var baseline map[string][]string
	if shouldSave && len(resolved.Snapshot) > 0 && !usingCommittedImage {
		baseline = captureSnapshots(ctx, sess, resolved.Snapshot)
	}

	// 4. Replay setup commands and recorded packages (unless restoring from committed image).
	if !usingCommittedImage {
		for _, setupCmd := range resolved.Setup {
			a.Printer.Infof("running setup: %s", setupCmd)
			asRoot := strings.Contains(setupCmd, "apt-get") || strings.Contains(setupCmd, "apk ")
			if err := sess.ExecStreaming(ctx, []string{"sh", "-c", setupCmd}, asRoot, a.Stderr, a.Stderr); err != nil {
				if a.flags.strict {
					return fmt.Errorf("setup command %q failed (--strict): %w", setupCmd, err)
				}
				a.Printer.Warnf("setup command %q failed: %v", setupCmd, err)
			}
		}

		if activeProject != nil && len(activeProject.Packages) > 0 {
			steps := state.BuildInstallSteps(activeProject.Packages)
			for _, step := range steps {
				a.Printer.Infof("installing %d %s package(s)...", len(step.Packages), step.Manager)
				if err := sess.ExecStreaming(ctx, step.Command, step.AsRoot, a.Stderr, a.Stderr); err != nil {
					if a.flags.strict {
						return fmt.Errorf("failed installing %s packages (%s): %w", step.Manager, strings.Join(step.Packages, ", "), err)
					}
					a.Printer.Warnf("failed installing %s packages (%s): %v", step.Manager, strings.Join(step.Packages, ", "), err)
				}
			}
		}
	}

	// 5. Attach interactive shell or run one-off command.
	exitCode, attachErr := sess.AttachShell(ctx)

	// 6. Snapshot and write .nook.yaml if saving is enabled.
	if shouldSave {
		if len(resolved.Snapshot) > 0 {
			a.Printer.Infof("capturing installed packages...")
			current := captureSnapshots(context.Background(), sess, resolved.Snapshot)
			if usingCommittedImage && activeProject != nil {
				projRecord.Packages = activeProject.Packages
			} else {
				projRecord.Packages = state.DiffPackages(baseline, current)
			}
		}

		if restoreMode == state.RestoreImage {
			tag := buildCommitTag(workspaceRoot)
			a.Printer.Infof("committing session image %s...", tag)
			if err := sess.Commit(context.Background(), tag); err != nil {
				a.Printer.Warnf("image commit failed: %v", err)
			} else {
				projRecord.RestoreImage = tag
			}
		}

		if err := state.WriteProjectFile(nookFilePath, projRecord); err != nil {
			a.Printer.Warnf("failed to write %s: %v", nookFilePath, err)
		} else {
			a.Printer.Successf("saved environment to %s", nookFilePath)
		}
	}

	if cachePath, cErr := config.LastSessionPath(); cErr == nil {
		_ = state.SaveLastSession(cachePath, state.CachedSession{
			Workdir: workspaceRoot,
			Project: projRecord,
		})
	}

	if attachErr != nil {
		return attachErr
	}
	if exitCode != 0 {
		return &ExitError{Code: exitCode, Silent: true}
	}
	return nil
}

func captureSnapshots(ctx context.Context, sess runtime.Session, snapshotCmds map[string]string) map[string][]string {
	out := make(map[string][]string)
	managers := make([]string, 0, len(snapshotCmds))
	for m := range snapshotCmds {
		managers = append(managers, m)
	}
	sort.Strings(managers)

	for _, mgr := range managers {
		cmdStr := strings.TrimSpace(snapshotCmds[mgr])
		if cmdStr == "" {
			continue
		}
		var raw []byte
		var err error
		if state.SnapshotRequiresRoot(mgr) {
			raw, err = sess.ExecAsRoot(ctx, []string{"sh", "-c", cmdStr})
		} else {
			raw, err = sess.Exec(ctx, []string{"sh", "-c", cmdStr})
		}
		if err != nil {
			// Ignore errors from managers not present in this image.
			continue
		}
		if pkgs := state.ParseSnapshot(mgr, string(raw)); len(pkgs) > 0 {
			out[mgr] = pkgs
		}
	}
	return out
}

func parseEnvFlags(items []string) (map[string]string, error) {
	if len(items) == 0 {
		return nil, nil
	}
	out := make(map[string]string, len(items))
	for _, item := range items {
		k, v, ok := strings.Cut(item, "=")
		if !ok {
			// Allow `-e VAR` to forward value from host environment.
			if hostVal, exists := os.LookupEnv(item); exists {
				out[item] = hostVal
				continue
			}
			return nil, fmt.Errorf("invalid -e/--env %q: expected KEY=VAL (or set %s in host environment)", item, item)
		}
		k = strings.TrimSpace(k)
		if k == "" {
			return nil, fmt.Errorf("invalid -e/--env %q: empty key", item)
		}
		out[k] = v
	}
	return out, nil
}

func imageWithDigest(imageRef, digest string) string {
	base, _, _ := strings.Cut(imageRef, "@")
	lastSlash := strings.LastIndex(base, "/")
	lastColon := strings.LastIndex(base, ":")
	if lastColon > lastSlash {
		base = base[:lastColon]
	}
	if !strings.HasPrefix(digest, "sha256:") {
		digest = "sha256:" + digest
	}
	return base + "@" + digest
}

func buildCommitTag(workspaceRoot string) string {
	name := strings.ToLower(filepath.Base(workspaceRoot))
	var clean strings.Builder
	for _, r := range name {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			clean.WriteRune(r)
		}
	}
	proj := clean.String()
	if proj == "" {
		proj = "project"
	}
	sum := sha256.Sum256([]byte(workspaceRoot + ":" + time.Now().UTC().Format(time.RFC3339Nano)))
	return fmt.Sprintf("nook/%s:%s", proj, hex.EncodeToString(sum[:])[:12])
}
