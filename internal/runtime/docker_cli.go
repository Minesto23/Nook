package runtime

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"os/signal"
	goruntime "runtime"
	"strings"
	"syscall"
)

// DockerCLI implements Runtime by shelling out to the `docker` binary.
type DockerCLI struct {
	Binary string
	Stdin  io.Reader
	Stdout io.Writer
	Stderr io.Writer
	Logger *slog.Logger
}

// NewDockerCLI creates a DockerCLI wired to standard OS streams.
func NewDockerCLI(logger *slog.Logger) *DockerCLI {
	if logger == nil {
		logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	return &DockerCLI{
		Binary: "docker",
		Stdin:  os.Stdin,
		Stdout: os.Stdout,
		Stderr: os.Stderr,
		Logger: logger,
	}
}

func (d *DockerCLI) bin() string {
	if d.Binary != "" {
		return d.Binary
	}
	return "docker"
}

// Available checks that the docker CLI is installed and the daemon is reachable.
func (d *DockerCLI) Available(ctx context.Context) error {
	if _, err := exec.LookPath(d.bin()); err != nil {
		return &DockerUnavailableError{
			Reason: "Docker CLI not found in PATH",
			Hint:   "Install Docker Engine or Docker Desktop: https://docs.docker.com/get-docker/",
			Err:    err,
		}
	}
	cmd := exec.CommandContext(ctx, d.bin(), "info", "--format", "{{.ServerVersion}}")
	out, err := cmd.CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		hint := "Start Docker Desktop or the docker daemon (e.g. `sudo systemctl start docker`)."
		if strings.Contains(strings.ToLower(msg), "permission denied") {
			hint = "Your user lacks permission to access the Docker socket. Add yourself to the docker group: `sudo usermod -aG docker $USER` and re-login."
		}
		return &DockerUnavailableError{
			Reason: "Docker daemon is not reachable",
			Hint:   hint,
			Err:    fmt.Errorf("%w: %s", err, msg),
		}
	}
	return nil
}

// CanRunContainers checks that the user can inspect and interact with the daemon.
func (d *DockerCLI) CanRunContainers(ctx context.Context) error {
	cmd := exec.CommandContext(ctx, d.bin(), "ps", "-n", "1", "-q")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("cannot query containers: %s", strings.TrimSpace(string(out)))
	}
	return nil
}

// ImageExists checks whether an image reference is already present locally.
func (d *DockerCLI) ImageExists(ctx context.Context, ref string) bool {
	cmd := exec.CommandContext(ctx, d.bin(), "image", "inspect", ref)
	return cmd.Run() == nil
}

// PullImage pulls a container image with Docker's progress output attached.
func (d *DockerCLI) PullImage(ctx context.Context, ref string, out, errOut io.Writer) error {
	d.Logger.Debug("pulling docker image", "image", ref)
	cmd := exec.CommandContext(ctx, d.bin(), "pull", ref)
	if out != nil {
		cmd.Stdout = out
	} else {
		cmd.Stdout = d.Stdout
	}
	if errOut != nil {
		cmd.Stderr = errOut
	} else {
		cmd.Stderr = d.Stderr
	}
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("failed to pull image %q: %w", ref, err)
	}
	return nil
}

// EnsureImage guarantees the image is present locally (pulling when absent or forced)
// and returns its repo digest if available.
func (d *DockerCLI) EnsureImage(ctx context.Context, ref string, force bool, out, errOut io.Writer) (string, error) {
	if force || !d.ImageExists(ctx, ref) {
		if err := d.PullImage(ctx, ref, out, errOut); err != nil {
			return "", err
		}
	}
	digest, _ := d.InspectDigest(ctx, ref)
	return digest, nil
}

// InspectDigest extracts the sha256 digest of a local image, if available.
func (d *DockerCLI) InspectDigest(ctx context.Context, ref string) (string, error) {
	cmd := exec.CommandContext(ctx, d.bin(), "image", "inspect", "--format", "{{if .RepoDigests}}{{index .RepoDigests 0}}{{end}}", ref)
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	repoDigest := strings.TrimSpace(string(out))
	if _, digest, ok := strings.Cut(repoDigest, "@"); ok {
		return digest, nil
	}
	return "", nil
}

// EnsureVolume ensures a named Docker volume exists with label nook=1.
// If newly created on Linux/macOS and initImage is provided, it makes the volume
// directory world-writable (1777) once so non-root mapped UID/GID sessions can cache into it.
func (d *DockerCLI) EnsureVolume(ctx context.Context, name, initImage string) (bool, error) {
	inspect := exec.CommandContext(ctx, d.bin(), "volume", "inspect", name)
	if inspect.Run() == nil {
		return false, nil
	}

	d.Logger.Debug("creating cache volume", "volume", name)
	create := exec.CommandContext(ctx, d.bin(), "volume", "create", "--label", "nook=1", name)
	out, err := create.CombinedOutput()
	if err != nil {
		return false, fmt.Errorf("create volume %q: %s (%w)", name, strings.TrimSpace(string(out)), err)
	}

	if initImage != "" && goruntime.GOOS != "windows" {
		// Best-effort permission initialization so non-root UID/GID containers can write caches.
		chmod := exec.CommandContext(ctx, d.bin(), "run", "--rm", "--label", "nook=1", "--user", "0:0", "-v", name+":/nook-vol", initImage, "chmod", "1777", "/nook-vol")
		_ = chmod.Run()
	}
	return true, nil
}

// Run executes a container directly (`docker run`), forwarding stdio and returning
// the container process's exit code.
func (d *DockerCLI) Run(ctx context.Context, spec RunSpec) (int, error) {
	args := spec.DockerArgs()
	d.Logger.Debug("running docker container", "args", args)

	cmd := exec.CommandContext(ctx, d.bin(), args...)
	cmd.Stdin = d.Stdin
	cmd.Stdout = d.Stdout
	cmd.Stderr = d.Stderr

	err := cmd.Run()
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return ee.ExitCode(), nil
	}
	return 0, err
}

// Start creates and starts a detached session container and returns a Session handle.
func (d *DockerCLI) Start(ctx context.Context, spec RunSpec) (Session, error) {
	args := spec.DockerStartArgs()
	d.Logger.Debug("starting session container", "args", args)

	cmd := exec.CommandContext(ctx, d.bin(), args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("start session container: %s (%w)", strings.TrimSpace(stderr.String()), err)
	}
	id := strings.TrimSpace(stdout.String())
	if id == "" {
		return nil, errors.New("docker run -d returned empty container ID")
	}
	return &DockerSession{
		cli:  d,
		id:   id,
		spec: spec,
	}, nil
}

// ListNookResources lists all containers, volumes, and images labeled nook=1.
func (d *DockerCLI) ListNookResources(ctx context.Context) (NookResources, error) {
	var res NookResources
	var err error

	res.Containers, err = d.listLines(ctx, "ps", "-a", "--filter", "label=nook=1", "--format", "{{.ID}} {{.Image}} ({{.Status}})")
	if err != nil {
		return res, fmt.Errorf("list nook containers: %w", err)
	}
	res.Volumes, err = d.listLines(ctx, "volume", "ls", "--filter", "label=nook=1", "-q")
	if err != nil {
		return res, fmt.Errorf("list nook volumes: %w", err)
	}
	res.Images, err = d.listLines(ctx, "image", "ls", "--filter", "label=nook=1", "--format", "{{.Repository}}:{{.Tag}} ({{.ID}})")
	if err != nil {
		return res, fmt.Errorf("list nook images: %w", err)
	}
	return res, nil
}

// Prune removes the provided nook=1 containers, volumes, and images.
func (d *DockerCLI) Prune(ctx context.Context, res NookResources) error {
	var errs []error

	for _, line := range res.Containers {
		id := strings.Fields(line)[0]
		if out, err := exec.CommandContext(ctx, d.bin(), "rm", "-f", id).CombinedOutput(); err != nil {
			errs = append(errs, fmt.Errorf("remove container %s: %s", id, strings.TrimSpace(string(out))))
		}
	}
	for _, vol := range res.Volumes {
		if out, err := exec.CommandContext(ctx, d.bin(), "volume", "rm", "-f", vol).CombinedOutput(); err != nil {
			errs = append(errs, fmt.Errorf("remove volume %s: %s", vol, strings.TrimSpace(string(out))))
		}
	}
	for _, line := range res.Images {
		fields := strings.Fields(line)
		ref := fields[0]
		if strings.HasPrefix(ref, "<none>") && len(fields) > 1 {
			ref = strings.Trim(fields[1], "()")
		}
		if out, err := exec.CommandContext(ctx, d.bin(), "rmi", "-f", ref).CombinedOutput(); err != nil {
			errs = append(errs, fmt.Errorf("remove image %s: %s", ref, strings.TrimSpace(string(out))))
		}
	}
	return errors.Join(errs...)
}

func (d *DockerCLI) listLines(ctx context.Context, args ...string) ([]string, error) {
	cmd := exec.CommandContext(ctx, d.bin(), args...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("%s (%w)", strings.TrimSpace(string(out)), err)
	}
	var lines []string
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		line = strings.TrimSpace(line)
		if line != "" {
			lines = append(lines, line)
		}
	}
	return lines, nil
}

// DockerSession wraps a running detached Docker container.
type DockerSession struct {
	cli  *DockerCLI
	id   string
	spec RunSpec
}

func (s *DockerSession) ID() string { return s.id }

// AttachShell attaches an interactive shell (or one-off command) to the session
// container, forwarding stdio and returning the process exit code.
// It listens for SIGTERM/SIGHUP (e.g. terminal window closed) but does NOT
// intercept SIGINT so Ctrl+C goes directly to the container process.
func (s *DockerSession) AttachShell(ctx context.Context) (int, error) {
	sigCtx, stop := signal.NotifyContext(ctx, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()

	args := s.spec.DockerExecArgs(s.id)
	s.cli.Logger.Debug("attaching shell to session", "container", s.id, "args", args)

	cmd := exec.CommandContext(sigCtx, s.cli.bin(), args...)
	cmd.Stdin = s.cli.Stdin
	cmd.Stdout = s.cli.Stdout
	cmd.Stderr = s.cli.Stderr

	err := cmd.Run()
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return ee.ExitCode(), nil
	}
	return 0, err
}

// Exec runs a command inside the container as the session user and returns stdout.
func (s *DockerSession) Exec(ctx context.Context, command []string) ([]byte, error) {
	args := []string{"exec"}
	if s.spec.User != "" {
		args = append(args, "--user", s.spec.User)
	}
	if s.spec.Workdir != "" {
		args = append(args, "-w", s.spec.Workdir)
	}
	args = append(args, s.id)
	args = append(args, command...)
	cmd := exec.CommandContext(ctx, s.cli.bin(), args...)
	return cmd.Output()
}

// ExecAsRoot runs a command inside the container as root (0:0) and returns stdout.
func (s *DockerSession) ExecAsRoot(ctx context.Context, command []string) ([]byte, error) {
	args := []string{"exec", "--user", "0:0"}
	if s.spec.Workdir != "" {
		args = append(args, "-w", s.spec.Workdir)
	}
	args = append(args, s.id)
	args = append(args, command...)
	cmd := exec.CommandContext(ctx, s.cli.bin(), args...)
	return cmd.Output()
}

// ExecStreaming executes a command inside the container while streaming its output.
func (s *DockerSession) ExecStreaming(ctx context.Context, command []string, asRoot bool, out, errOut io.Writer) error {
	args := []string{"exec"}
	if asRoot {
		args = append(args, "--user", "0:0")
	} else if s.spec.User != "" {
		args = append(args, "--user", s.spec.User)
	}
	if s.spec.Workdir != "" {
		args = append(args, "-w", s.spec.Workdir)
	}
	args = append(args, s.id)
	args = append(args, command...)
	cmd := exec.CommandContext(ctx, s.cli.bin(), args...)
	cmd.Stdout = out
	cmd.Stderr = errOut
	return cmd.Run()
}

// Commit commits the current container state to a local image labeled nook=1.
func (s *DockerSession) Commit(ctx context.Context, tag string) error {
	s.cli.Logger.Debug("committing session image", "container", s.id, "tag", tag)
	cmd := exec.CommandContext(ctx, s.cli.bin(), "commit", "--change", "LABEL nook=1", s.id, tag)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("commit container to %q: %s (%w)", tag, strings.TrimSpace(string(out)), err)
	}
	return nil
}

// Remove forcefully removes the session container using a fresh background context
// so cleanup succeeds even when the parent context is canceled.
func (s *DockerSession) Remove(_ context.Context) error {
	s.cli.Logger.Debug("removing session container", "container", s.id)
	cmd := exec.CommandContext(context.Background(), s.cli.bin(), "rm", "-f", s.id)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("remove container %s: %s (%w)", s.id, strings.TrimSpace(string(out)), err)
	}
	return nil
}
