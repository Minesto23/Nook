package state

import (
	"regexp"
	"sort"
	"strings"
)

var secretSubstrings = []string{"TOKEN", "KEY", "SECRET", "PASSWORD"}

var envRefPattern = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)\}`)

// IsSecretKey reports whether an environment variable name looks like a secret.
// Matching is case-insensitive on TOKEN, KEY, SECRET, and PASSWORD.
func IsSecretKey(name string) bool {
	upper := strings.ToUpper(name)
	for _, s := range secretSubstrings {
		if strings.Contains(upper, s) {
			return true
		}
	}
	return false
}

// MaskSecrets returns a copy of env where secret variable values are replaced
// with `${NAME}` references so literal secret values are never written to disk.
func MaskSecrets(env map[string]string) map[string]string {
	if env == nil {
		return nil
	}
	out := make(map[string]string, len(env))
	for k, v := range env {
		if IsSecretKey(k) {
			out[k] = "${" + k + "}"
		} else {
			out[k] = v
		}
	}
	return out
}

// ExpandEnvVars resolves `${NAME}` placeholders using lookup (typically os.LookupEnv).
// If a variable's value is purely `${VAR}` and VAR is unset on the host, the key is
// omitted from expanded and VAR is returned in missing.
func ExpandEnvVars(env map[string]string, lookup func(string) (string, bool)) (expanded map[string]string, missing []string) {
	expanded = make(map[string]string, len(env))
	missingSet := make(map[string]struct{})

	for k, v := range env {
		// Check if the entire value is a single ${REF}
		if matches := envRefPattern.FindStringSubmatch(v); len(matches) == 2 && matches[0] == v {
			ref := matches[1]
			if val, ok := lookup(ref); ok {
				expanded[k] = val
			} else {
				missingSet[ref] = struct{}{}
			}
			continue
		}

		resolved := envRefPattern.ReplaceAllStringFunc(v, func(token string) string {
			m := envRefPattern.FindStringSubmatch(token)
			if len(m) != 2 {
				return token
			}
			if val, ok := lookup(m[1]); ok {
				return val
			}
			missingSet[m[1]] = struct{}{}
			return ""
		})
		expanded[k] = resolved
	}

	if len(missingSet) > 0 {
		missing = make([]string, 0, len(missingSet))
		for k := range missingSet {
			missing = append(missing, k)
		}
		sort.Strings(missing)
	}
	return expanded, missing
}
