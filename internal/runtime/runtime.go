package runtime

import (
	"context"
	"fmt"
	"io"
	"os/user"
	goruntime "runtime"
)

// DockerUnavailableError indicates Docker is missing or the daemon is unreachable.
type DockerUnavailableError struct {
	Reason string
	Hint   string
	Err    error
}

func (e *DockerUnavailableError) Error() string {
	if e.Hint != "" {
		return fmt.Sprintf("%s. %s", e.Reason, e.Hint)
	}
	return e.Reason
}

func (e *DockerUnavailableError) Unwrap() error { return e.Err }

// NookResources summarizes Docker resources carrying the label nook=1.
type NookResources struct {
	Containers []string
	Volumes    []string
	Images     []string
}

// Empty reports whether there are no nook-labeled resources to prune.
func (r NookResources) Empty() bool {
	return len(r.Containers) == 0 && len(r.Volumes) == 0 && len(r.Images) == 0
}

// Session represents a running container in session mode (detached keep-alive
// container with attached shell, exec snapshots, optional commit, and cleanup).
type Session interface {
	ID() string
	AttachShell(ctx context.Context) (int, error)
	Exec(ctx context.Context, cmd []string) ([]byte, error)
	ExecAsRoot(ctx context.Context, cmd []string) ([]byte, error)
	ExecStreaming(ctx context.Context, cmd []string, asRoot bool, out, errOut io.Writer) error
	Commit(ctx context.Context, tag string) error
	Remove(ctx context.Context) error
}

// Runtime abstracts container engine operations (Docker CLI or Docker SDK).
type Runtime interface {
	Available(ctx context.Context) error
	CanRunContainers(ctx context.Context) error
	ImageExists(ctx context.Context, ref string) bool
	PullImage(ctx context.Context, ref string, out, errOut io.Writer) error
	EnsureImage(ctx context.Context, ref string, force bool, out, errOut io.Writer) (digest string, err error)
	InspectDigest(ctx context.Context, ref string) (string, error)
	EnsureVolume(ctx context.Context, name, initImage string) (created bool, err error)
	Run(ctx context.Context, spec RunSpec) (int, error)
	Start(ctx context.Context, spec RunSpec) (Session, error)
	ListNookResources(ctx context.Context) (NookResources, error)
	Prune(ctx context.Context, res NookResources) error
}

// HostUserSpec returns "uid:gid" on Linux and macOS, or "" on Windows (where
// Docker Desktop handles host file ownership automatically).
func HostUserSpec() string {
	if goruntime.GOOS == "windows" {
		return ""
	}
	u, err := user.Current()
	if err != nil || u.Uid == "" || u.Gid == "" {
		return ""
	}
	return u.Uid + ":" + u.Gid
}
