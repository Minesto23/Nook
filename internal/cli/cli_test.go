package cli

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Minesto23/Nook/internal/runtime"
	"github.com/Minesto23/Nook/internal/state"
	"github.com/Minesto23/Nook/internal/ui"
)

type mockSession struct {
	id         string
	exitCode   int
	removed    bool
	committed  string
	execCalls  [][]string
	pipOutputs []string
	pipIdx     int
}

func (m *mockSession) ID() string { return m.id }
func (m *mockSession) AttachShell(context.Context) (int, error) {
	return m.exitCode, nil
}
func (m *mockSession) Exec(_ context.Context, cmd []string) ([]byte, error) {
	m.execCalls = append(m.execCalls, cmd)
	joined := strings.Join(cmd, " ")
	if strings.Contains(joined, "pip freeze") && m.pipIdx < len(m.pipOutputs) {
		out := m.pipOutputs[m.pipIdx]
		m.pipIdx++
		return []byte(out), nil
	}
	return nil, nil
}
func (m *mockSession) ExecAsRoot(_ context.Context, cmd []string) ([]byte, error) {
	m.execCalls = append(m.execCalls, cmd)
	return nil, nil
}
func (m *mockSession) ExecStreaming(_ context.Context, cmd []string, _ bool, _, _ io.Writer) error {
	m.execCalls = append(m.execCalls, cmd)
	return nil
}
func (m *mockSession) Commit(_ context.Context, tag string) error {
	m.committed = tag
	return nil
}
func (m *mockSession) Remove(context.Context) error {
	m.removed = true
	return nil
}

type mockRuntime struct {
	availErr  error
	lastSpec  runtime.RunSpec
	runCode   int
	session   *mockSession
	resources runtime.NookResources
	pruned    bool
}

func (m *mockRuntime) Available(context.Context) error        { return m.availErr }
func (m *mockRuntime) CanRunContainers(context.Context) error { return m.availErr }
func (m *mockRuntime) ImageExists(context.Context, string) bool {
	return true
}
func (m *mockRuntime) PullImage(context.Context, string, io.Writer, io.Writer) error { return nil }
func (m *mockRuntime) EnsureImage(context.Context, string, bool, io.Writer, io.Writer) (string, error) {
	return "sha256:abcdef123456", nil
}
func (m *mockRuntime) InspectDigest(context.Context, string) (string, error) {
	return "sha256:abcdef123456", nil
}
func (m *mockRuntime) EnsureVolume(context.Context, string, string) (bool, error) {
	return false, nil
}
func (m *mockRuntime) Run(_ context.Context, spec runtime.RunSpec) (int, error) {
	m.lastSpec = spec
	return m.runCode, nil
}
func (m *mockRuntime) Start(_ context.Context, spec runtime.RunSpec) (runtime.Session, error) {
	m.lastSpec = spec
	return m.session, nil
}
func (m *mockRuntime) ListNookResources(context.Context) (runtime.NookResources, error) {
	return m.resources, nil
}
func (m *mockRuntime) Prune(context.Context, runtime.NookResources) error {
	m.pruned = true
	return nil
}

func newTestApp(t *testing.T, rt runtime.Runtime) (*App, *bytes.Buffer, *bytes.Buffer) {
	t.Helper()
	tmp := t.TempDir()
	cfgDir := filepath.Join(tmp, "config")
	cacheDir := filepath.Join(tmp, "cache")
	workDir := filepath.Join(tmp, "work")
	require.NoError(t, os.MkdirAll(workDir, 0o755))

	t.Setenv("NOOK_CONFIG_DIR", cfgDir)
	t.Setenv("NOOK_CACHE_DIR", cacheDir)
	t.Setenv("NO_COLOR", "1")

	var stdout, stderr bytes.Buffer
	app := &App{
		Build:   BuildInfo{Version: "1.0.0", Commit: "abc1234", Date: "2026-11-30"},
		Runtime: rt,
		Stdin:   strings.NewReader(""),
		Stdout:  &stdout,
		Stderr:  &stderr,
		Workdir: workDir,
		Printer: &ui.Printer{Out: &stdout, Err: &stderr, Color: false},
		Logger:  buildLogger(&stderr, false),
	}
	return app, &stdout, &stderr
}

func TestVersionAndList(t *testing.T) {
	app, stdout, _ := newTestApp(t, &mockRuntime{})

	cmd := app.NewRootCmd()
	cmd.SetArgs([]string{"version"})
	require.NoError(t, cmd.Execute())
	assert.Contains(t, stdout.String(), "nook 1.0.0")

	stdout.Reset()
	cmd = app.NewRootCmd()
	cmd.SetArgs([]string{"-l"})
	require.NoError(t, cmd.Execute())
	for _, tech := range []string{"python", "c", "cpp", "go", "node", "rust", "java"} {
		assert.Contains(t, stdout.String(), tech)
	}
}

func TestDryRunVersionTagFlagsAndOneOff(t *testing.T) {
	app, stdout, _ := newTestApp(t, &mockRuntime{})

	cmd := app.NewRootCmd()
	cmd.SetArgs([]string{
		"python:3.11",
		"-e", "DEBUG=1",
		"-P", "8888:8888",
		"--network", "none",
		"--read-only",
		"--root",
		"--keep",
		"--dry-run",
		"--", "python", "-c", "print(1)",
	})
	require.NoError(t, cmd.Execute())

	line := stdout.String()
	assert.Contains(t, line, "docker run ")
	assert.NotContains(t, line, "--rm")
	assert.NotContains(t, line, "--user")
	assert.Contains(t, line, "--network none")
	assert.Contains(t, line, "-p 8888:8888")
	assert.Contains(t, line, ":ro")
	assert.Contains(t, line, "-e DEBUG=1")
	assert.Contains(t, line, "python:3.11")
	assert.Contains(t, line, "python -c 'print(1)'")
}

func TestUnknownProfileSuggestionExitCode(t *testing.T) {
	app, _, _ := newTestApp(t, &mockRuntime{})
	cmd := app.NewRootCmd()
	cmd.SetArgs([]string{"pyhton", "--dry-run"})
	err := cmd.Execute()
	require.Error(t, err)
	assert.Contains(t, err.Error(), `Did you mean "python"?`)
	code, _ := ClassifyExitCode(err)
	assert.Equal(t, ExitUsage, code)
}

func TestDockerUnavailableExitCode(t *testing.T) {
	rt := &mockRuntime{
		availErr: &runtime.DockerUnavailableError{Reason: "daemon stopped"},
	}
	app, _, _ := newTestApp(t, rt)
	cmd := app.NewRootCmd()
	cmd.SetArgs([]string{"python"})
	err := cmd.Execute()
	require.Error(t, err)
	code, _ := ClassifyExitCode(err)
	assert.Equal(t, ExitDockerUnavailable, code)
}

func TestInitAndProjectOverride(t *testing.T) {
	app, stdout, _ := newTestApp(t, &mockRuntime{})

	// init creates .nook.yaml
	cmd := app.NewRootCmd()
	cmd.SetArgs([]string{"init"})
	require.NoError(t, cmd.Execute())

	nookPath := filepath.Join(app.Workdir, ".nook.yaml")
	_, err := os.Stat(nookPath)
	require.NoError(t, err)

	// second init without --force fails
	cmd = app.NewRootCmd()
	cmd.SetArgs([]string{"init"})
	require.Error(t, cmd.Execute())

	// project .nook.yaml overriding python profile marks python* in -l
	require.NoError(t, os.WriteFile(nookPath, []byte("version: 1\nprofile: python\nimage: python:3.12-alpine\n"), 0o644))
	stdout.Reset()
	cmd = app.NewRootCmd()
	cmd.SetArgs([]string{"-l"})
	require.NoError(t, cmd.Execute())
	assert.Contains(t, stdout.String(), "python*")
	assert.Contains(t, stdout.String(), "python:3.12-alpine")
}

func TestSessionSaveAndSecretMasking(t *testing.T) {
	sess := &mockSession{
		id:       "abc123container",
		exitCode: 0,
		pipOutputs: []string{
			"pip==24.0\n",
			"pip==24.0\nrequests==2.32.3\n",
		},
	}
	rt := &mockRuntime{session: sess}
	app, _, _ := newTestApp(t, rt)

	cmd := app.NewRootCmd()
	cmd.SetArgs([]string{"python", "-e", "API_TOKEN=super-secret-value", "-e", "APP_ENV=dev", "--save"})
	require.NoError(t, cmd.Execute())

	assert.True(t, sess.removed, "session container must always be removed")

	nookPath := filepath.Join(app.Workdir, ".nook.yaml")
	raw, err := os.ReadFile(nookPath)
	require.NoError(t, err)
	assert.NotContains(t, string(raw), "super-secret-value")
	assert.Contains(t, string(raw), "API_TOKEN: ${API_TOKEN}")

	pf, err := state.LoadProjectFile(nookPath)
	require.NoError(t, err)
	assert.Equal(t, "python", pf.Profile)
	assert.Equal(t, "sha256:abcdef123456", pf.ImageDigest)
	assert.Equal(t, []string{"requests==2.32.3"}, pf.Packages["pip"])
	assert.Equal(t, "dev", pf.Env["APP_ENV"])
}

func TestProfileSubcommandsAndPullDryRun(t *testing.T) {
	app, stdout, _ := newTestApp(t, &mockRuntime{})

	cmd := app.NewRootCmd()
	cmd.SetArgs([]string{"profile", "new", "ml", "--extends", "python", "--image", "python:3.12", "--description", "ML stack", "-P", "8888:8888"})
	require.NoError(t, cmd.Execute())

	stdout.Reset()
	cmd = app.NewRootCmd()
	cmd.SetArgs([]string{"profile", "show", "ml"})
	require.NoError(t, cmd.Execute())
	assert.Contains(t, stdout.String(), "image: python:3.12")
	assert.Contains(t, stdout.String(), "8888:8888")

	stdout.Reset()
	cmd = app.NewRootCmd()
	cmd.SetArgs([]string{"pull", "ml", "go", "--dry-run"})
	require.NoError(t, cmd.Execute())
	assert.Contains(t, stdout.String(), "docker pull python:3.12")
	assert.Contains(t, stdout.String(), "docker pull golang:latest")

	cmd = app.NewRootCmd()
	cmd.SetArgs([]string{"profile", "rm", "ml", "--yes"})
	require.NoError(t, cmd.Execute())
}

func TestPruneCommand(t *testing.T) {
	rt := &mockRuntime{
		resources: runtime.NookResources{
			Volumes: []string{"nook-pip"},
		},
	}
	app, _, _ := newTestApp(t, rt)
	cmd := app.NewRootCmd()
	cmd.SetArgs([]string{"prune", "--yes"})
	require.NoError(t, cmd.Execute())
	assert.True(t, rt.pruned)
}
