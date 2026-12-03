package profile

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLoadBuiltins(t *testing.T) {
	builtins, err := LoadBuiltins()
	require.NoError(t, err)

	expected := []string{"python", "c", "cpp", "go", "node", "rust", "java"}
	for _, name := range expected {
		p, ok := builtins[name]
		require.True(t, ok, "missing builtin %s", name)
		assert.Equal(t, SourceBuiltin, p.Source)
		assert.NotEmpty(t, p.Image)
		assert.NotEmpty(t, p.Description)
	}
}

func TestLoadUserProfilesStrictError(t *testing.T) {
	tmp := t.TempDir()
	path := filepath.Join(tmp, "profiles.yaml")
	badYAML := "profiles:\n  custom:\n    image: python:3.12\n    unknown_field: oops\n"
	require.NoError(t, os.WriteFile(path, []byte(badYAML), 0o644))

	_, err := LoadUserProfiles(path)
	require.Error(t, err)
	var cfgErr *ConfigError
	assert.True(t, errors.As(err, &cfgErr))
	assert.Contains(t, err.Error(), "unknown_field")
}

func TestRegistryPrecedenceAndExtends(t *testing.T) {
	builtins, err := LoadBuiltins()
	require.NoError(t, err)

	user := map[string]Profile{
		"python-ml": {
			Description: "Python ML",
			Extends:     "python",
			Image:       "python:3.12",
			Env:         map[string]string{"ML": "1"},
			Ports:       []string{"8888:8888"},
		},
		"go": {
			Description: "Custom Go",
			Image:       "golang:1.23",
		},
	}
	project := map[string]Profile{
		"go": {
			Description: "Project Go",
			Image:       "golang:1.22",
		},
	}

	reg := NewRegistry(builtins, user, project)

	// 1. Extends merges env and overrides image, keeps parent shell and cache_volumes
	ml, err := reg.Resolve("python-ml")
	require.NoError(t, err)
	assert.Equal(t, "python:3.12", ml.Image)
	assert.Equal(t, "bash", ml.Shell)
	assert.Equal(t, "1", ml.Env["ML"])
	assert.Equal(t, "1", ml.Env["PYTHONUNBUFFERED"])
	assert.Equal(t, []string{"8888:8888"}, ml.Ports)
	assert.NotEmpty(t, ml.CacheVolumes)

	// 2. Project overrides user and builtin
	goProf, err := reg.Resolve("go")
	require.NoError(t, err)
	assert.Equal(t, SourceProject, goProf.Source)
	assert.Equal(t, "golang:1.22", goProf.Image)

	// 3. Shadowed flag in List
	list := reg.List()
	var foundGo bool
	for _, entry := range list {
		if entry.Name == "go" {
			foundGo = true
			assert.True(t, entry.Shadowed)
			assert.Equal(t, SourceProject, entry.Source)
		}
	}
	assert.True(t, foundGo)
}

func TestRegistryCycleDetection(t *testing.T) {
	user := map[string]Profile{
		"a": {Extends: "b"},
		"b": {Extends: "a"},
	}
	reg := NewRegistry(nil, user, nil)

	_, err := reg.Resolve("a")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "circular")
}

func TestRegistrySuggestions(t *testing.T) {
	builtins, err := LoadBuiltins()
	require.NoError(t, err)
	reg := NewRegistry(builtins, nil, nil)

	_, err = reg.Resolve("pyhton")
	require.Error(t, err)
	var unk *UnknownProfileError
	require.True(t, errors.As(err, &unk))
	assert.Contains(t, unk.Suggestions, "python")
	assert.Contains(t, err.Error(), `Did you mean "python"?`)
}

func TestApplyVersionTag(t *testing.T) {
	cases := []struct {
		image string
		tag   string
		want  string
	}{
		{"python:3-slim", "3.11", "python:3.11"},
		{"python:3-slim", "", "python:3-slim"},
		{"golang", "1.23", "golang:1.23"},
		{"localhost:5000/myorg/app:v1", "v2", "localhost:5000/myorg/app:v2"},
		{"localhost:5000/myorg/app", "v2", "localhost:5000/myorg/app:v2"},
		{"python@sha256:abc123", "3.12", "python:3.12"},
	}
	for _, tc := range cases {
		assert.Equal(t, tc.want, ApplyVersionTag(tc.image, tc.tag))
	}
}

func TestSaveRemoveExportImportUserProfile(t *testing.T) {
	tmp := t.TempDir()
	path := filepath.Join(tmp, "profiles.yaml")

	p := Profile{
		Name:        "demo",
		Description: "Demo profile",
		Image:       "alpine:3.20",
		Ports:       []string{"8080:8080"},
	}
	require.NoError(t, SaveUserProfile(path, "demo", p))

	loaded, err := LoadUserProfiles(path)
	require.NoError(t, err)
	require.Contains(t, loaded, "demo")
	assert.Equal(t, "alpine:3.20", loaded["demo"].Image)

	// Export and re-import
	exported, err := ExportProfile(loaded["demo"])
	require.NoError(t, err)
	exportPath := filepath.Join(tmp, "export.yaml")
	require.NoError(t, os.WriteFile(exportPath, exported, 0o644))

	imported, err := ImportProfiles(exportPath)
	require.NoError(t, err)
	require.Contains(t, imported, "demo")
	assert.Equal(t, "Demo profile", imported["demo"].Description)

	// Remove
	require.NoError(t, RemoveUserProfile(path, "demo"))
	loaded, err = LoadUserProfiles(path)
	require.NoError(t, err)
	assert.Empty(t, loaded)
}
