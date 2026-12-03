package state

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSecretMasking(t *testing.T) {
	cases := []struct {
		key      string
		isSecret bool
	}{
		{"API_TOKEN", true},
		{"github_token", true},
		{"OPENAI_API_KEY", true},
		{"DB_PASSWORD", true},
		{"APP_SECRET", true},
		{"MONKEY", true}, // contains KEY; documented conservative match
		{"DEBUG", false},
		{"PYTHONUNBUFFERED", false},
		{"PORT", false},
	}

	for _, tc := range cases {
		assert.Equal(t, tc.isSecret, IsSecretKey(tc.key), "key=%s", tc.key)
	}

	masked := MaskSecrets(map[string]string{
		"API_TOKEN":        "s3cr3t-value",
		"PYTHONUNBUFFERED": "1",
	})
	assert.Equal(t, "${API_TOKEN}", masked["API_TOKEN"])
	assert.Equal(t, "1", masked["PYTHONUNBUFFERED"])
}

func TestExpandEnvVars(t *testing.T) {
	host := map[string]string{
		"API_TOKEN": "live-token",
	}
	lookup := func(k string) (string, bool) {
		v, ok := host[k]
		return v, ok
	}

	expanded, missing := ExpandEnvVars(map[string]string{
		"API_TOKEN": "${API_TOKEN}",
		"MISSING":   "${NOT_SET}",
		"PLAIN":     "hello",
		"INLINE":    "prefix-${API_TOKEN}-suffix",
	}, lookup)

	assert.Equal(t, "live-token", expanded["API_TOKEN"])
	assert.Equal(t, "hello", expanded["PLAIN"])
	assert.Equal(t, "prefix-live-token-suffix", expanded["INLINE"])
	_, exists := expanded["MISSING"]
	assert.False(t, exists)
	assert.Equal(t, []string{"NOT_SET"}, missing)
}

func TestSnapshotParsingAndDiff(t *testing.T) {
	pipOut := "# comment\nrequests==2.32.3\nurllib3==2.2.1\n"
	assert.Equal(t, []string{"requests==2.32.3", "urllib3==2.2.1"}, ParseSnapshot("pip", pipOut))

	npmOut := `{"dependencies":{"typescript":{"version":"5.5.0"},"eslint":{"version":"9.0.0"}}}`
	assert.Equal(t, []string{"eslint@9.0.0", "typescript@5.5.0"}, ParseSnapshot("npm", npmOut))

	cargoOut := "ripgrep v14.1.0:\n    rg\nfd-find v10.1.0:\n    fd\n"
	assert.Equal(t, []string{"fd-find==10.1.0", "ripgrep==14.1.0"}, ParseSnapshot("cargo", cargoOut))

	baseline := map[string][]string{
		"pip": {"pip==24.0", "setuptools==69.0"},
		"apt": {"bash", "coreutils"},
	}
	current := map[string][]string{
		"pip": {"pip==24.0", "requests==2.32.3", "setuptools==69.0"},
		"apt": {"bash", "coreutils", "libpq-dev"},
	}
	diff := DiffPackages(baseline, current)
	assert.Equal(t, map[string][]string{
		"pip": {"requests==2.32.3"},
		"apt": {"libpq-dev"},
	}, diff)
}

func TestBuildInstallSteps(t *testing.T) {
	steps := BuildInstallSteps(map[string][]string{
		"pip":   {"requests==2.32.3"},
		"apt":   {"libpq-dev"},
		"cargo": {"ripgrep==14.1.0"},
	})
	require.Len(t, steps, 3)
	assert.Equal(t, "apt", steps[0].Manager)
	assert.True(t, steps[0].AsRoot)
	assert.Equal(t, "pip", steps[1].Manager)
	assert.Equal(t, []string{"pip", "install", "requests==2.32.3"}, steps[1].Command)
	assert.Equal(t, "cargo", steps[2].Manager)
	assert.Equal(t, []string{"cargo", "install", "ripgrep", "--version", "14.1.0"}, steps[2].Command)
}

func TestProjectFileRoundTripAndVersionCheck(t *testing.T) {
	tmp := t.TempDir()
	path := filepath.Join(tmp, ".nook.yaml")

	orig := ProjectFile{
		Version:     1,
		Profile:     "python-ml",
		Image:       "python:3.12",
		ImageDigest: "sha256:deadbeef",
		Shell:       "bash",
		Restore:     RestoreReplay,
		Env: map[string]string{
			"PYTHONUNBUFFERED": "1",
			"API_TOKEN":        "top-secret",
		},
		Ports:        []string{"8888:8888"},
		CacheVolumes: []string{"nook-pip:/home/nook/.cache/pip"},
		Packages: map[string][]string{
			"pip": {"numpy==1.26.4"},
		},
	}

	require.NoError(t, WriteProjectFile(path, orig))

	raw, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.NotContains(t, string(raw), "top-secret")
	assert.Contains(t, string(raw), "API_TOKEN: ${API_TOKEN}")

	loaded, err := LoadProjectFile(path)
	require.NoError(t, err)
	assert.Equal(t, orig.Profile, loaded.Profile)
	assert.Equal(t, orig.Image, loaded.Image)
	assert.Equal(t, orig.ImageDigest, loaded.ImageDigest)
	assert.Equal(t, "${API_TOKEN}", loaded.Env["API_TOKEN"])
	assert.Equal(t, orig.Packages, loaded.Packages)

	// Unsupported future version
	futurePath := filepath.Join(tmp, "future.yaml")
	require.NoError(t, os.WriteFile(futurePath, []byte("version: 99\nimage: python:3-slim\n"), 0o644))
	_, err = LoadProjectFile(futurePath)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "this file needs a newer nook")
}

func TestLoadEnvFile(t *testing.T) {
	tmp := t.TempDir()
	path := filepath.Join(tmp, ".nook.env")
	require.NoError(t, os.WriteFile(path, []byte("# comment\nAPI_TOKEN=\"abc123\"\nexport DEBUG=1\n"), 0o600))

	env, err := LoadEnvFile(path)
	require.NoError(t, err)
	assert.Equal(t, "abc123", env["API_TOKEN"])
	assert.Equal(t, "1", env["DEBUG"])
}

func TestSessionCacheAndHelpers(t *testing.T) {
	tmp := t.TempDir()
	cachePath := filepath.Join(tmp, "cache", "last-session.yaml")

	cs := CachedSession{
		Workdir: "/tmp/demo",
		Project: ProjectFile{
			Version: 1,
			Profile: "python",
			Image:   "python:3-slim",
			Env: map[string]string{
				"DB_PASSWORD": "secret",
				"MODE":        "dev",
			},
		},
	}
	require.NoError(t, SaveLastSession(cachePath, cs))

	loaded, err := LoadLastSession(cachePath)
	require.NoError(t, err)
	assert.Equal(t, "/tmp/demo", loaded.Workdir)
	assert.Equal(t, "${DB_PASSWORD}", loaded.Project.Env["DB_PASSWORD"])
	assert.Equal(t, "dev", loaded.Project.Env["MODE"])

	prof := loaded.Project.ToProfile()
	assert.Equal(t, "python", prof.Name)
	assert.Equal(t, "python:3-slim", prof.Image)

	profs := loaded.Project.ProjectProfiles()
	assert.Contains(t, profs, "python")

	merged := MergeEnv(map[string]string{"A": "1", "B": "2"}, map[string]string{"B": "3", "C": "4"})
	assert.Equal(t, map[string]string{"A": "1", "B": "3", "C": "4"}, merged)

	assert.True(t, SnapshotRequiresRoot("apt"))
	assert.True(t, SnapshotRequiresRoot("apk"))
	assert.False(t, SnapshotRequiresRoot("pip"))

	steps := BuildInstallSteps(map[string][]string{
		"apk": {"curl"},
		"npm": {"typescript@5.5.0"},
	})
	require.Len(t, steps, 2)
	assert.Equal(t, "apk", steps[0].Manager)
	assert.Equal(t, "npm", steps[1].Manager)

	assert.Contains(t, TemplateYAML(), "version: 1")
}
