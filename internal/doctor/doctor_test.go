package doctor

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Minesto23/Nook/internal/runtime"
)

type fakeRuntime struct {
	availableErr error
	canRunErr    error
	hasImage     bool
}

func (f *fakeRuntime) Available(context.Context) error        { return f.availableErr }
func (f *fakeRuntime) CanRunContainers(context.Context) error { return f.canRunErr }
func (f *fakeRuntime) ImageExists(context.Context, string) bool {
	return f.hasImage
}
func (f *fakeRuntime) PullImage(context.Context, string, io.Writer, io.Writer) error { return nil }
func (f *fakeRuntime) EnsureImage(context.Context, string, bool, io.Writer, io.Writer) (string, error) {
	return "", nil
}
func (f *fakeRuntime) InspectDigest(context.Context, string) (string, error) { return "", nil }
func (f *fakeRuntime) EnsureVolume(context.Context, string, string) (bool, error) {
	return false, nil
}
func (f *fakeRuntime) Run(context.Context, runtime.RunSpec) (int, error) { return 0, nil }
func (f *fakeRuntime) Start(context.Context, runtime.RunSpec) (runtime.Session, error) {
	return nil, nil
}
func (f *fakeRuntime) ListNookResources(context.Context) (runtime.NookResources, error) {
	return runtime.NookResources{}, nil
}
func (f *fakeRuntime) Prune(context.Context, runtime.NookResources) error { return nil }

func TestDoctorChecks(t *testing.T) {
	tmp := t.TempDir()
	badUserCfg := filepath.Join(tmp, "profiles.yaml")
	require.NoError(t, os.WriteFile(badUserCfg, []byte("profiles:\n  p:\n    bad_key: 1\n"), 0o644))

	validProj := filepath.Join(tmp, ".nook.yaml")
	require.NoError(t, os.WriteFile(validProj, []byte("version: 1\nimage: python:3-slim\n"), 0o644))

	checks := Run(context.Background(), &fakeRuntime{hasImage: true}, Options{
		DockerBinary:     "sh", // always exists in PATH for deterministic unit tests
		UserProfilesPath: badUserCfg,
		ProjectFilePath:  validProj,
		CheckNetwork:     true,
	})

	assert.False(t, AllPassed(checks))
	var foundBadUser, foundValidProj bool
	for _, c := range checks {
		if c.Name == "User profiles config" {
			foundBadUser = true
			assert.False(t, c.Passed)
			assert.NotEmpty(t, c.Hint)
		}
		if c.Name == "Project file (.nook.yaml)" {
			foundValidProj = true
			assert.True(t, c.Passed)
		}
	}
	assert.True(t, foundBadUser)
	assert.True(t, foundValidProj)
}
