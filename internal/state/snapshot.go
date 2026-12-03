package state

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// InstallStep describes a package installation command to replay in a container.
type InstallStep struct {
	Manager  string
	Packages []string
	Command  []string
	AsRoot   bool
}

// ParseSnapshot parses raw command output for a known package manager.
func ParseSnapshot(manager, raw string) []string {
	switch strings.ToLower(manager) {
	case "pip":
		return parsePipFreeze(raw)
	case "npm":
		return parseNpmGlobalJSON(raw)
	case "cargo":
		return parseCargoInstallList(raw)
	case "apt":
		return parseLineList(raw)
	case "apk":
		return parseLineList(raw)
	default:
		return parseLineList(raw)
	}
}

func parsePipFreeze(raw string) []string {
	var pkgs []string
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "-e ") {
			continue
		}
		pkgs = append(pkgs, line)
	}
	sort.Strings(pkgs)
	return dedupSorted(pkgs)
}

func parseNpmGlobalJSON(raw string) []string {
	var doc struct {
		Dependencies map[string]struct {
			Version string `json:"version"`
		} `json:"dependencies"`
	}
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		return nil
	}
	var pkgs []string
	for name, info := range doc.Dependencies {
		if info.Version != "" {
			pkgs = append(pkgs, fmt.Sprintf("%s@%s", name, info.Version))
		} else {
			pkgs = append(pkgs, name)
		}
	}
	sort.Strings(pkgs)
	return dedupSorted(pkgs)
}

func parseCargoInstallList(raw string) []string {
	// Format:
	// ripgrep v14.1.0:
	//     rg
	var pkgs []string
	for _, line := range strings.Split(raw, "\n") {
		if line == "" || strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) >= 2 && strings.HasPrefix(fields[1], "v") {
			name := fields[0]
			ver := strings.TrimSuffix(strings.TrimPrefix(fields[1], "v"), ":")
			pkgs = append(pkgs, fmt.Sprintf("%s==%s", name, ver))
		}
	}
	sort.Strings(pkgs)
	return dedupSorted(pkgs)
}

func parseLineList(raw string) []string {
	var pkgs []string
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		pkgs = append(pkgs, line)
	}
	sort.Strings(pkgs)
	return dedupSorted(pkgs)
}

func dedupSorted(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	out := in[:1]
	for _, s := range in[1:] {
		if s != out[len(out)-1] {
			out = append(out, s)
		}
	}
	return out
}

// DiffPackages returns packages present in current that were not in baseline.
func DiffPackages(baseline, current map[string][]string) map[string][]string {
	diff := make(map[string][]string)
	for mgr, currList := range current {
		baseSet := make(map[string]struct{}, len(baseline[mgr]))
		for _, p := range baseline[mgr] {
			baseSet[p] = struct{}{}
		}
		var added []string
		for _, p := range currList {
			if _, ok := baseSet[p]; !ok {
				added = append(added, p)
			}
		}
		if len(added) > 0 {
			sort.Strings(added)
			diff[mgr] = dedupSorted(added)
		}
	}
	if len(diff) == 0 {
		return nil
	}
	return diff
}

// SnapshotRequiresRoot reports whether a package manager snapshot should run as root.
func SnapshotRequiresRoot(manager string) bool {
	switch strings.ToLower(manager) {
	case "apt", "apk":
		return true
	default:
		return false
	}
}

// BuildInstallSteps produces deterministic reinstall commands for recorded packages.
func BuildInstallSteps(packages map[string][]string) []InstallStep {
	if len(packages) == 0 {
		return nil
	}

	// Deterministic manager order: system managers first, then language managers.
	priority := []string{"apt", "apk", "pip", "npm", "cargo"}
	seen := make(map[string]bool)
	var order []string
	for _, m := range priority {
		if len(packages[m]) > 0 {
			order = append(order, m)
			seen[m] = true
		}
	}
	var extra []string
	for m, pkgs := range packages {
		if !seen[m] && len(pkgs) > 0 {
			extra = append(extra, m)
		}
	}
	sort.Strings(extra)
	order = append(order, extra...)

	var steps []InstallStep
	for _, mgr := range order {
		pkgs := packages[mgr]
		switch strings.ToLower(mgr) {
		case "apt":
			quoted := shellJoin(pkgs)
			steps = append(steps, InstallStep{
				Manager:  "apt",
				Packages: pkgs,
				Command:  []string{"sh", "-c", "apt-get update && apt-get install -y " + quoted},
				AsRoot:   true,
			})
		case "apk":
			cmd := append([]string{"apk", "add", "--no-cache"}, pkgs...)
			steps = append(steps, InstallStep{
				Manager:  "apk",
				Packages: pkgs,
				Command:  cmd,
				AsRoot:   true,
			})
		case "pip":
			cmd := append([]string{"pip", "install"}, pkgs...)
			steps = append(steps, InstallStep{
				Manager:  "pip",
				Packages: pkgs,
				Command:  cmd,
				AsRoot:   false,
			})
		case "npm":
			cmd := append([]string{"npm", "install", "-g"}, pkgs...)
			steps = append(steps, InstallStep{
				Manager:  "npm",
				Packages: pkgs,
				Command:  cmd,
				AsRoot:   true,
			})
		case "cargo":
			for _, pkg := range pkgs {
				name, ver, hasVer := strings.Cut(pkg, "==")
				cmd := []string{"cargo", "install", name}
				if hasVer && ver != "" {
					cmd = append(cmd, "--version", ver)
				}
				steps = append(steps, InstallStep{
					Manager:  "cargo",
					Packages: []string{pkg},
					Command:  cmd,
					AsRoot:   false,
				})
			}
		}
	}
	return steps
}

func shellJoin(args []string) string {
	quoted := make([]string, len(args))
	for i, a := range args {
		quoted[i] = "'" + strings.ReplaceAll(a, "'", `'\''`) + "'"
	}
	return strings.Join(quoted, " ")
}
