//go:build integration

package runtime_test

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Minesto23/Nook/internal/runtime"
	"github.com/Minesto23/Nook/internal/state"
)

func TestDockerCLIIntegrationAlpine(t *testing.T) {
	ctx := context.Background()
	cli := runtime.NewDockerCLI(nil)
	if err := cli.Available(ctx); err != nil {
		t.Skipf("Docker not available: %v", err)
	}

	_, err := cli.EnsureImage(ctx, "alpine:3.20", false, &bytes.Buffer{}, &bytes.Buffer{})
	require.NoError(t, err)

	// 1. One-off exit code propagation and host file creation with UID/GID mapping
	tmp := t.TempDir()
	var stdout, stderr bytes.Buffer
	cli.Stdout = &stdout
	cli.Stderr = &stderr
	cli.Stdin = strings.NewReader("")

	code, err := cli.Run(ctx, runtime.RunSpec{
		Image:       "alpine:3.20",
		Workdir:     "/workspace",
		User:        runtime.HostUserSpec(),
		Mounts:      []runtime.Mount{{Source: tmp, Target: "/workspace"}},
		Env:         map[string]string{"HOME": "/tmp"},
		Command:     []string{"sh", "-c", "touch hello.txt && exit 3"},
		Interactive: false,
		TTY:         false,
	})
	require.NoError(t, err)
	assert.Equal(t, 3, code)
	_, err = os.Stat(filepath.Join(tmp, "hello.txt"))
	require.NoError(t, err)

	// 2. Session mode: baseline snapshot, exec, commit image restore, and clean removal
	sess, err := cli.Start(ctx, runtime.RunSpec{
		Image:   "alpine:3.20",
		Workdir: "/workspace",
		Mounts:  []runtime.Mount{{Source: tmp, Target: "/workspace"}},
	})
	require.NoError(t, err)
	defer func() { _ = sess.Remove(context.Background()) }()

	baseOut, err := sess.ExecAsRoot(ctx, []string{"apk", "info"})
	require.NoError(t, err)
	baseline := map[string][]string{"apk": state.ParseSnapshot("apk", string(baseOut))}
	assert.NotEmpty(t, baseline["apk"])

	// Verify ExecStreaming and Commit/Image restore locally (works offline too)
	require.NoError(t, sess.ExecStreaming(ctx, []string{"sh", "-c", "echo restored-ok > /etc/nook-marker"}, true, &bytes.Buffer{}, &bytes.Buffer{}))

	commitTag := "nook/integration-test:latest"
	require.NoError(t, sess.Commit(ctx, commitTag))
	defer func() {
		_ = cli.Prune(context.Background(), runtime.NookResources{Images: []string{commitTag}})
	}()

	require.NoError(t, sess.Remove(ctx))

	// Start from committed image and verify persisted marker
	sess2, err := cli.Start(ctx, runtime.RunSpec{
		Image:   commitTag,
		Workdir: "/workspace",
	})
	require.NoError(t, err)
	defer func() { _ = sess2.Remove(context.Background()) }()

	marker, err := sess2.Exec(ctx, []string{"cat", "/etc/nook-marker"})
	require.NoError(t, err)
	assert.Equal(t, "restored-ok", strings.TrimSpace(string(marker)))
}
