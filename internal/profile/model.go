package profile

import (
	"fmt"
	"strings"
)

const (
	SourceBuiltin = "builtin"
	SourceUser    = "user"
	SourceProject = "project"
)

// Profile defines a named container development environment.
type Profile struct {
	Name         string            `yaml:"-"`
	Description  string            `yaml:"description,omitempty"`
	Extends      string            `yaml:"extends,omitempty"`
	Image        string            `yaml:"image,omitempty"`
	Shell        string            `yaml:"shell,omitempty"`
	Env          map[string]string `yaml:"env,omitempty"`
	Ports        []string          `yaml:"ports,omitempty"`
	Volumes      []string          `yaml:"volumes,omitempty"`
	CacheVolumes []string          `yaml:"cache_volumes,omitempty"`
	Setup        []string          `yaml:"setup,omitempty"`
	Snapshot     map[string]string `yaml:"snapshot,omitempty"`
	Network      string            `yaml:"network,omitempty"`
	User         string            `yaml:"user,omitempty"`
	Autosave     bool              `yaml:"autosave,omitempty"`
	Source       string            `yaml:"-"` // builtin | user | project
}

// ProfilesFile represents ~/.config/nook/profiles.yaml.
type ProfilesFile struct {
	Profiles map[string]Profile `yaml:"profiles"`
}

// ListEntry is a summary item returned by Registry.List.
type ListEntry struct {
	Name        string
	Source      string
	Image       string
	Description string
	Shadowed    bool // true when this profile shadows one from a lower-priority source
}

// ConfigError wraps a YAML or schema validation error with file context.
type ConfigError struct {
	Path string
	Err  error
}

func (e *ConfigError) Error() string {
	if e.Path != "" {
		return fmt.Sprintf("invalid config in %s: %v", e.Path, e.Err)
	}
	return fmt.Sprintf("invalid config: %v", e.Err)
}

func (e *ConfigError) Unwrap() error { return e.Err }

// UnknownProfileError is returned when a requested profile cannot be found.
type UnknownProfileError struct {
	Name        string
	Suggestions []string
}

func (e *UnknownProfileError) Error() string {
	msg := fmt.Sprintf("unknown profile %q", e.Name)
	if len(e.Suggestions) == 1 {
		msg += fmt.Sprintf(". Did you mean %q?", e.Suggestions[0])
	} else if len(e.Suggestions) > 1 {
		quoted := make([]string, len(e.Suggestions))
		for i, s := range e.Suggestions {
			quoted[i] = fmt.Sprintf("%q", s)
		}
		msg += fmt.Sprintf(". Did you mean one of: %s?", strings.Join(quoted, ", "))
	}
	return msg
}

// Clone returns a deep copy of the profile.
func (p Profile) Clone() Profile {
	out := p
	if p.Env != nil {
		out.Env = make(map[string]string, len(p.Env))
		for k, v := range p.Env {
			out.Env[k] = v
		}
	}
	if p.Ports != nil {
		out.Ports = append([]string(nil), p.Ports...)
	}
	if p.Volumes != nil {
		out.Volumes = append([]string(nil), p.Volumes...)
	}
	if p.CacheVolumes != nil {
		out.CacheVolumes = append([]string(nil), p.CacheVolumes...)
	}
	if p.Setup != nil {
		out.Setup = append([]string(nil), p.Setup...)
	}
	if p.Snapshot != nil {
		out.Snapshot = make(map[string]string, len(p.Snapshot))
		for k, v := range p.Snapshot {
			out.Snapshot[k] = v
		}
	}
	return out
}
