package runtime

import (
	"flag"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var updateGolden = flag.Bool("update", false, "update golden test files")

func TestRunSpecDockerArgs(t *testing.T) {
	cases := []struct {
		name string
		spec RunSpec
		want []string
	}{
		{
			name: "interactive shell with mounts and sorted env",
			spec: RunSpec{
				Image:       "python:3-slim",
				Shell:       "bash",
				Workdir:     "/workspace",
				User:        "1000:1000",
				TTY:         true,
				Interactive: true,
				Mounts: []Mount{
					{Source: "/tmp/proj", Target: "/workspace"},
				},
				Env: map[string]string{
					"Z_VAR": "last",
					"A_VAR": "first",
				},
			},
			want: []string{
				"run", "--rm",
				"--label", "nook=1",
				"--user", "1000:1000",
				"-v", "/tmp/proj:/workspace",
				"-w", "/workspace",
				"-e", "A_VAR=first",
				"-e", "Z_VAR=last",
				"-it",
				"python:3-slim",
				"sh", "-c", "command -v bash >/dev/null 2>&1 && exec bash || exec sh",
			},
		},
		{
			name: "read-only mount, ports, network, keep, non-TTY one-off command",
			spec: RunSpec{
				Image:       "gcc:latest",
				Workdir:     "/workspace",
				Network:     "none",
				Ports:       []string{"8080:8080"},
				Keep:        true,
				TTY:         false,
				Interactive: true,
				Mounts: []Mount{
					{Source: "/tmp/proj", Target: "/workspace", ReadOnly: true},
				},
				Command: []string{"gcc", "--version"},
			},
			want: []string{
				"run",
				"--label", "nook=1",
				"--network", "none",
				"-p", "8080:8080",
				"-v", "/tmp/proj:/workspace:ro",
				"-w", "/workspace",
				"-i",
				"gcc:latest",
				"gcc", "--version",
			},
		},
		{
			name: "no mounts and custom shell",
			spec: RunSpec{
				Image:       "alpine:3.20",
				Shell:       "ash",
				TTY:         false,
				Interactive: false,
			},
			want: []string{
				"run", "--rm",
				"--label", "nook=1",
				"alpine:3.20",
				"ash",
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, tc.spec.DockerArgs())
		})
	}
}

func TestFormatDryRunGolden(t *testing.T) {
	spec := RunSpec{
		Image:       "python:3-slim",
		Shell:       "bash",
		Workdir:     "/workspace",
		User:        "1000:1000",
		TTY:         true,
		Interactive: true,
		Mounts: []Mount{
			{Source: "/home/dev/my project", Target: "/workspace"},
			{Source: "nook-pip", Target: "/home/nook/.cache/pip"},
		},
		Env: map[string]string{
			"HOME":             "/home/nook",
			"PYTHONUNBUFFERED": "1",
		},
		Ports: []string{"8080:8080"},
	}

	got := spec.FormatDryRun() + "\n"
	goldenPath := filepath.Join("testdata", "dry_run.golden")

	if *updateGolden {
		require.NoError(t, os.MkdirAll("testdata", 0o755))
		require.NoError(t, os.WriteFile(goldenPath, []byte(got), 0o644))
	}

	want, err := os.ReadFile(goldenPath)
	require.NoError(t, err)
	assert.Equal(t, string(want), got)
}

func TestParseMountSpec(t *testing.T) {
	m, err := ParseMountSpec("/tmp/a:/data:ro")
	require.NoError(t, err)
	assert.Equal(t, Mount{Source: "/tmp/a", Target: "/data", ReadOnly: true}, m)

	m, err = ParseMountSpec("nook-pip:/home/nook/.cache/pip")
	require.NoError(t, err)
	assert.Equal(t, Mount{Source: "nook-pip", Target: "/home/nook/.cache/pip", ReadOnly: false}, m)

	m, err = ParseMountSpec(`C:\Users\me\proj:/workspace:ro`)
	require.NoError(t, err)
	assert.Equal(t, Mount{Source: `C:\Users\me\proj`, Target: "/workspace", ReadOnly: true}, m)

	_, err = ParseMountSpec("invalidmount")
	require.Error(t, err)
}
