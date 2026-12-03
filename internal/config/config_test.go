package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFindProjectFile(t *testing.T) {
	tmp := t.TempDir()
	// tmp/.nook.yaml
	// tmp/sub/deep/
	sub := filepath.Join(tmp, "sub", "deep")
	require.NoError(t, os.MkdirAll(sub, 0o755))

	// No file yet
	_, _, found := FindProjectFile(sub)
	assert.False(t, found)

	// Add .nook.yaml in tmp
	nookFile := filepath.Join(tmp, ProjectFileName)
	require.NoError(t, os.WriteFile(nookFile, []byte("version: 1\nimage: python:3-slim\n"), 0o644))

	gotPath, gotRoot, found := FindProjectFile(sub)
	assert.True(t, found)
	assert.Equal(t, nookFile, gotPath)
	assert.Equal(t, tmp, gotRoot)

	// Add .git boundary in tmp/sub -> should stop before tmp
	require.NoError(t, os.Mkdir(filepath.Join(tmp, "sub", ".git"), 0o755))
	_, _, found = FindProjectFile(sub)
	assert.False(t, found)
}

func TestIsIgnoredByGitignore(t *testing.T) {
	tmp := t.TempDir()
	assert.False(t, IsIgnoredByGitignore(tmp, ".nook.env"))

	content := "# comment\n*.log\n.nook.env\n"
	require.NoError(t, os.WriteFile(filepath.Join(tmp, ".gitignore"), []byte(content), 0o644))

	assert.True(t, IsIgnoredByGitignore(tmp, ".nook.env"))
	assert.True(t, IsIgnoredByGitignore(tmp, "./.nook.env"))
	assert.False(t, IsIgnoredByGitignore(tmp, "other.env"))
}
