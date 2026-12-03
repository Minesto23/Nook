package state

import (
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"
)

// CachedSession stores metadata from the last session so `nook save` can write
// .nook.yaml even if the user forgot to pass --save on launch.
type CachedSession struct {
	Workdir string      `yaml:"workdir"`
	Project ProjectFile `yaml:"project"`
}

// SaveLastSession persists the last session metadata atomically.
func SaveLastSession(path string, cs CachedSession) error {
	if path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	// Ensure secrets are masked in the cache file too.
	cs.Project.Env = MaskSecrets(cs.Project.Env)
	data, err := yaml.Marshal(cs)
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// LoadLastSession reads the previously cached session metadata.
func LoadLastSession(path string) (CachedSession, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return CachedSession{}, err
	}
	var cs CachedSession
	if err := yaml.Unmarshal(data, &cs); err != nil {
		return CachedSession{}, err
	}
	return cs, nil
}
