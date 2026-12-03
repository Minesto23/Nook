package profile

import (
	"bytes"
	"embed"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

//go:embed builtin/*.yaml
var builtinFS embed.FS

// LoadBuiltins loads all embedded built-in YAML profiles.
func LoadBuiltins() (map[string]Profile, error) {
	entries, err := builtinFS.ReadDir("builtin")
	if err != nil {
		return nil, fmt.Errorf("read embedded profiles: %w", err)
	}

	profiles := make(map[string]Profile, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".yaml") {
			continue
		}
		data, err := builtinFS.ReadFile("builtin/" + entry.Name())
		if err != nil {
			return nil, fmt.Errorf("read builtin profile %s: %w", entry.Name(), err)
		}
		var p Profile
		if err := decodeStrict(bytes.NewReader(data), &p); err != nil {
			return nil, &ConfigError{Path: "builtin/" + entry.Name(), Err: err}
		}
		name := strings.TrimSuffix(entry.Name(), ".yaml")
		p.Name = name
		p.Source = SourceBuiltin
		profiles[name] = p
	}
	return profiles, nil
}

// LoadUserProfiles loads profiles from ~/.config/nook/profiles.yaml.
// If the file does not exist, an empty map and nil error are returned.
func LoadUserProfiles(path string) (map[string]Profile, error) {
	if path == "" {
		return map[string]Profile{}, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return map[string]Profile{}, nil
		}
		return nil, err
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return map[string]Profile{}, nil
	}

	var pf ProfilesFile
	if err := decodeStrict(bytes.NewReader(data), &pf); err != nil {
		return nil, &ConfigError{Path: path, Err: err}
	}
	result := make(map[string]Profile, len(pf.Profiles))
	for name, p := range pf.Profiles {
		p.Name = name
		p.Source = SourceUser
		result[name] = p
	}
	return result, nil
}

// SaveUserProfile inserts or updates a profile in the user profiles YAML file atomically.
func SaveUserProfile(path, name string, p Profile) error {
	profiles, err := LoadUserProfiles(path)
	if err != nil {
		return err
	}
	p.Name = name
	p.Source = SourceUser
	profiles[name] = p
	return writeUserProfiles(path, profiles)
}

// RemoveUserProfile deletes a profile from the user profiles YAML file.
func RemoveUserProfile(path, name string) error {
	profiles, err := LoadUserProfiles(path)
	if err != nil {
		return err
	}
	if _, ok := profiles[name]; !ok {
		return &UnknownProfileError{Name: name}
	}
	delete(profiles, name)
	return writeUserProfiles(path, profiles)
}

func writeUserProfiles(path string, profiles map[string]Profile) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create config directory: %w", err)
	}
	pf := ProfilesFile{Profiles: profiles}
	var buf bytes.Buffer
	buf.WriteString("# nook user profiles\n")
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(pf); err != nil {
		return err
	}
	if err := enc.Close(); err != nil {
		return err
	}

	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, buf.Bytes(), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// ExportProfile serializes a single named profile into YAML suitable for import.
func ExportProfile(p Profile) ([]byte, error) {
	pf := ProfilesFile{
		Profiles: map[string]Profile{
			p.Name: p,
		},
	}
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(pf); err != nil {
		return nil, err
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// ImportProfiles reads one or more profiles from a YAML file (either wrapped in
// `profiles:` or a single-profile YAML with the filename as fallback name).
func ImportProfiles(path string) (map[string]Profile, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	var pf ProfilesFile
	if err := decodeStrict(bytes.NewReader(data), &pf); err == nil && len(pf.Profiles) > 0 {
		out := make(map[string]Profile, len(pf.Profiles))
		for k, v := range pf.Profiles {
			v.Name = k
			v.Source = SourceUser
			out[k] = v
		}
		return out, nil
	}

	var single Profile
	if err := decodeStrict(bytes.NewReader(data), &single); err != nil {
		return nil, &ConfigError{Path: path, Err: err}
	}
	name := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	single.Name = name
	single.Source = SourceUser
	return map[string]Profile{name: single}, nil
}

func decodeStrict(r io.Reader, out any) error {
	dec := yaml.NewDecoder(r)
	dec.KnownFields(true)
	err := dec.Decode(out)
	if errors.Is(err, io.EOF) {
		return nil
	}
	return err
}
