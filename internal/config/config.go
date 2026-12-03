package config

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"
)

const (
	ProjectFileName  = ".nook.yaml"
	ProfilesFileName = "profiles.yaml"
	LastSessionFile  = "last-session.yaml"
)

// UserConfigDir returns the nook user configuration directory (XDG-compliant).
func UserConfigDir() (string, error) {
	if override := os.Getenv("NOOK_CONFIG_DIR"); override != "" {
		return override, nil
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "nook"), nil
}

// UserProfilesPath returns the path to ~/.config/nook/profiles.yaml.
func UserProfilesPath() (string, error) {
	dir, err := UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, ProfilesFileName), nil
}

// CacheDir returns the nook cache directory (~/.cache/nook).
func CacheDir() (string, error) {
	if override := os.Getenv("NOOK_CACHE_DIR"); override != "" {
		return override, nil
	}
	base, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "nook"), nil
}

// LastSessionPath returns the path where the last session snapshot is cached.
func LastSessionPath() (string, error) {
	dir, err := CacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, LastSessionFile), nil
}

// FindProjectFile walks up from startDir looking for .nook.yaml.
// It stops at the directory containing .git or at the filesystem root.
func FindProjectFile(startDir string) (filePath, rootDir string, found bool) {
	dir, err := filepath.Abs(startDir)
	if err != nil {
		return "", "", false
	}

	for {
		candidate := filepath.Join(dir, ProjectFileName)
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return candidate, dir, true
		}

		// Stop walking up after checking the directory containing .git.
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
			return "", "", false
		}

		parent := filepath.Dir(dir)
		if parent == dir {
			return "", "", false
		}
		dir = parent
	}
}

// IsIgnoredByGitignore checks if targetFile (e.g. ".nook.env") appears in
// rootDir/.gitignore as an active ignore rule.
func IsIgnoredByGitignore(rootDir, targetFile string) bool {
	gitignorePath := filepath.Join(rootDir, ".gitignore")
	f, err := os.Open(gitignorePath)
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }()

	cleanTarget := strings.TrimPrefix(filepath.ToSlash(filepath.Clean(targetFile)), "./")
	baseTarget := filepath.Base(cleanTarget)

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "!") {
			continue
		}
		pattern := strings.TrimPrefix(line, "/")
		if pattern == cleanTarget || pattern == baseTarget {
			return true
		}
		if matched, err := filepath.Match(pattern, baseTarget); err == nil && matched {
			return true
		}
		if matched, err := filepath.Match(pattern, cleanTarget); err == nil && matched {
			return true
		}
	}
	return false
}
