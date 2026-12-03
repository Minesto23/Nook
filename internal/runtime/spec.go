package runtime

import (
	"fmt"
	"sort"
	"strings"
)

// Mount represents a host-to-container or named-volume mount.
type Mount struct {
	Source   string
	Target   string
	ReadOnly bool
}

// RunSpec is a pure data specification of everything needed to launch a container.
// It contains no Docker-specific side effects, keeping argument generation testable.
type RunSpec struct {
	Image       string
	Shell       string
	Workdir     string            // container path, e.g. /workspace
	Mounts      []Mount           // bind mounts and cache volumes
	Env         map[string]string // sorted deterministically when building args
	Ports       []string          // host:container mappings
	Network     string            // none | host | bridge | ""
	User        string            // "uid:gid" or "" (root / Windows)
	Command     []string          // empty = interactive shell
	TTY         bool              // allocate pseudo-TTY (-t)
	Interactive bool              // keep stdin open (-i)
	Keep        bool              // if true, omit --rm
	Labels      map[string]string // always includes nook=1
}

// ShellCommand returns the command slice used to launch an interactive shell.
// If shell is empty or "bash", it falls back gracefully to "sh" on minimal images (e.g. Alpine).
func ShellCommand(shell string) []string {
	shell = strings.TrimSpace(shell)
	if shell == "" || shell == "bash" {
		return []string{"sh", "-c", "command -v bash >/dev/null 2>&1 && exec bash || exec sh"}
	}
	return []string{shell}
}

// DockerArgs converts RunSpec into deterministic arguments for `docker run`.
func (s RunSpec) DockerArgs() []string {
	args := []string{"run"}
	if !s.Keep {
		args = append(args, "--rm")
	}
	args = append(args, s.commonFlags()...)

	if s.TTY && s.Interactive {
		args = append(args, "-it")
	} else if s.TTY {
		args = append(args, "-t")
	} else if s.Interactive {
		args = append(args, "-i")
	}

	args = append(args, s.Image)
	if len(s.Command) == 0 {
		args = append(args, ShellCommand(s.Shell)...)
	} else {
		args = append(args, s.Command...)
	}
	return args
}

// DockerStartArgs converts RunSpec into deterministic arguments for starting a
// detached keep-alive container in session mode (`docker run -d ... sleep infinity`).
func (s RunSpec) DockerStartArgs() []string {
	args := []string{"run", "-d"}
	args = append(args, s.commonFlags()...)
	args = append(args, s.Image, "sh", "-c", "trap 'exit 0' TERM INT; while true; do sleep 3600 & wait $!; done")
	return args
}

// DockerExecArgs builds `docker exec` arguments for attaching a shell or one-off
// command to a running session container.
func (s RunSpec) DockerExecArgs(containerID string) []string {
	args := []string{"exec"}
	if s.TTY && s.Interactive {
		args = append(args, "-it")
	} else if s.TTY {
		args = append(args, "-t")
	} else if s.Interactive {
		args = append(args, "-i")
	}
	if s.User != "" {
		args = append(args, "--user", s.User)
	}
	if s.Workdir != "" {
		args = append(args, "-w", s.Workdir)
	}
	args = append(args, containerID)
	if len(s.Command) == 0 {
		args = append(args, ShellCommand(s.Shell)...)
	} else {
		args = append(args, s.Command...)
	}
	return args
}

func (s RunSpec) commonFlags() []string {
	var args []string

	// Always include nook=1 label; sort keys deterministically.
	labels := make(map[string]string, len(s.Labels)+1)
	for k, v := range s.Labels {
		labels[k] = v
	}
	labels["nook"] = "1"
	labelKeys := make([]string, 0, len(labels))
	for k := range labels {
		labelKeys = append(labelKeys, k)
	}
	sort.Strings(labelKeys)
	for _, k := range labelKeys {
		args = append(args, "--label", k+"="+labels[k])
	}

	if s.User != "" {
		args = append(args, "--user", s.User)
	}
	if s.Network != "" {
		args = append(args, "--network", s.Network)
	}
	for _, p := range s.Ports {
		args = append(args, "-p", p)
	}
	for _, m := range s.Mounts {
		v := m.Source + ":" + m.Target
		if m.ReadOnly {
			v += ":ro"
		}
		args = append(args, "-v", v)
	}
	if s.Workdir != "" {
		args = append(args, "-w", s.Workdir)
	}

	if len(s.Env) > 0 {
		envKeys := make([]string, 0, len(s.Env))
		for k := range s.Env {
			envKeys = append(envKeys, k)
		}
		sort.Strings(envKeys)
		for _, k := range envKeys {
			args = append(args, "-e", k+"="+s.Env[k])
		}
	}

	return args
}

// FormatDryRun formats the equivalent runnable `docker ...` command line.
func (s RunSpec) FormatDryRun() string {
	args := s.DockerArgs()
	parts := make([]string, 0, len(args)+1)
	parts = append(parts, "docker")
	for _, a := range args {
		parts = append(parts, ShellQuote(a))
	}
	return strings.Join(parts, " ")
}

// ShellQuote quotes an argument safely for POSIX shells when needed.
func ShellQuote(arg string) string {
	if arg == "" {
		return "''"
	}
	needsQuote := false
	for _, r := range arg {
		switch {
		case r >= 'a' && r <= 'z':
		case r >= 'A' && r <= 'Z':
		case r >= '0' && r <= '9':
		case strings.ContainsRune("@%+=:,./-_", r):
		default:
			needsQuote = true
		}
		if needsQuote {
			break
		}
	}
	if !needsQuote {
		return arg
	}
	return "'" + strings.ReplaceAll(arg, "'", `'\''`) + "'"
}

// ParseMountSpec parses "source:target[:ro]" into a Mount.
func ParseMountSpec(spec string) (Mount, error) {
	// Support Windows drive letters like C:\foo:/bar[:ro]
	parts := strings.Split(spec, ":")
	if len(parts) < 2 {
		return Mount{}, fmt.Errorf("invalid mount %q: expected source:target[:ro]", spec)
	}

	var src, dst string
	var ro bool

	// Check if first segment is a Windows drive letter (e.g. C)
	if len(parts[0]) == 1 && ((parts[0][0] >= 'A' && parts[0][0] <= 'Z') || (parts[0][0] >= 'a' && parts[0][0] <= 'z')) && len(parts) >= 3 {
		src = parts[0] + ":" + parts[1]
		dst = parts[2]
		if len(parts) == 4 && parts[3] == "ro" {
			ro = true
		} else if len(parts) > 3 && parts[3] != "rw" {
			return Mount{}, fmt.Errorf("invalid mount option %q in %q", parts[3], spec)
		}
	} else {
		src = parts[0]
		dst = parts[1]
		if len(parts) == 3 {
			switch parts[2] {
			case "ro":
				ro = true
			case "rw":
				ro = false
			default:
				return Mount{}, fmt.Errorf("invalid mount option %q in %q", parts[2], spec)
			}
		} else if len(parts) > 3 {
			return Mount{}, fmt.Errorf("invalid mount %q: too many colons", spec)
		}
	}

	if src == "" || dst == "" {
		return Mount{}, fmt.Errorf("invalid mount %q: source and target must be non-empty", spec)
	}
	return Mount{Source: src, Target: dst, ReadOnly: ro}, nil
}
