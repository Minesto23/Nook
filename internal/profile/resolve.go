package profile

import (
	"fmt"
	"sort"
	"strings"
)

// Registry resolves profiles across project, user, and built-in layers.
type Registry struct {
	builtin map[string]Profile
	user    map[string]Profile
	project map[string]Profile
}

// NewRegistry creates a Registry from the three profile layers.
func NewRegistry(builtin, user, project map[string]Profile) *Registry {
	if builtin == nil {
		builtin = map[string]Profile{}
	}
	if user == nil {
		user = map[string]Profile{}
	}
	if project == nil {
		project = map[string]Profile{}
	}
	return &Registry{
		builtin: builtin,
		user:    user,
		project: project,
	}
}

// lookupRaw finds a profile in precedence order: project -> user -> builtin.
// If skipSource is non-empty, that source is skipped (used when a user or project
// profile extends a lower-priority profile of the same name).
func (r *Registry) lookupRaw(name, skipSource string) (Profile, bool) {
	if skipSource != SourceProject {
		if p, ok := r.project[name]; ok {
			p.Name = name
			p.Source = SourceProject
			return p.Clone(), true
		}
	}
	if skipSource != SourceUser && skipSource != SourceProject {
		if p, ok := r.user[name]; ok {
			p.Name = name
			p.Source = SourceUser
			return p.Clone(), true
		}
	}
	if skipSource != SourceBuiltin {
		if p, ok := r.builtin[name]; ok {
			p.Name = name
			p.Source = SourceBuiltin
			return p.Clone(), true
		}
	}
	return Profile{}, false
}

// Resolve looks up a profile by name, resolves any `extends` inheritance chain,
// and checks for circular dependencies.
func (r *Registry) Resolve(name string) (Profile, error) {
	visited := make(map[string]bool)
	return r.resolveRecursive(name, "", visited)
}

func (r *Registry) resolveRecursive(name, skipSource string, visited map[string]bool) (Profile, error) {
	key := skipSource + ":" + name
	if visited[key] {
		return Profile{}, fmt.Errorf("circular profile inheritance detected involving %q", name)
	}
	visited[key] = true
	defer delete(visited, key)

	raw, ok := r.lookupRaw(name, skipSource)
	if !ok {
		return Profile{}, &UnknownProfileError{
			Name:        name,
			Suggestions: r.Suggest(name),
		}
	}

	if raw.Extends == "" {
		return raw, nil
	}

	// If a profile extends a profile with the exact same name (e.g. user "python"
	// extending builtin "python"), look up the parent in lower-priority layers.
	parentSkip := ""
	if raw.Extends == name {
		parentSkip = raw.Source
	} else if visited[":"+raw.Extends] {
		return Profile{}, fmt.Errorf("circular profile inheritance detected: %q extends %q", name, raw.Extends)
	}

	parent, err := r.resolveRecursive(raw.Extends, parentSkip, visited)
	if err != nil {
		return Profile{}, fmt.Errorf("profile %q extends %q: %w", name, raw.Extends, err)
	}

	merged := Merge(parent, raw)
	merged.Name = raw.Name
	merged.Source = raw.Source
	merged.Extends = raw.Extends
	return merged, nil
}

// Merge overlays child onto parent:
//   - Scalars override when non-empty (or true for bool)
//   - Maps (Env, Snapshot) merge with child keys taking precedence
//   - Lists (Ports, Volumes, CacheVolumes, Setup) replace when child specifies them
func Merge(parent, child Profile) Profile {
	out := parent.Clone()

	if child.Description != "" {
		out.Description = child.Description
	}
	if child.Image != "" {
		out.Image = child.Image
	}
	if child.Shell != "" {
		out.Shell = child.Shell
	}
	if child.Network != "" {
		out.Network = child.Network
	}
	if child.User != "" {
		out.User = child.User
	}
	if child.Autosave {
		out.Autosave = true
	}

	if len(child.Env) > 0 {
		if out.Env == nil {
			out.Env = make(map[string]string, len(child.Env))
		}
		for k, v := range child.Env {
			out.Env[k] = v
		}
	}

	if len(child.Snapshot) > 0 {
		if out.Snapshot == nil {
			out.Snapshot = make(map[string]string, len(child.Snapshot))
		}
		for k, v := range child.Snapshot {
			out.Snapshot[k] = v
		}
	}

	if len(child.Ports) > 0 {
		out.Ports = append([]string(nil), child.Ports...)
	}
	if len(child.Volumes) > 0 {
		out.Volumes = append([]string(nil), child.Volumes...)
	}
	if len(child.CacheVolumes) > 0 {
		out.CacheVolumes = append([]string(nil), child.CacheVolumes...)
	}
	if len(child.Setup) > 0 {
		out.Setup = append([]string(nil), child.Setup...)
	}

	return out
}

// List returns all effective profiles sorted by name, marking shadowed profiles.
func (r *Registry) List() []ListEntry {
	namesMap := make(map[string]struct{})
	for k := range r.builtin {
		namesMap[k] = struct{}{}
	}
	for k := range r.user {
		namesMap[k] = struct{}{}
	}
	for k := range r.project {
		namesMap[k] = struct{}{}
	}

	names := make([]string, 0, len(namesMap))
	for k := range namesMap {
		names = append(names, k)
	}
	sort.Strings(names)

	entries := make([]ListEntry, 0, len(names))
	for _, name := range names {
		sources := 0
		if _, ok := r.builtin[name]; ok {
			sources++
		}
		if _, ok := r.user[name]; ok {
			sources++
		}
		if _, ok := r.project[name]; ok {
			sources++
		}

		resolved, err := r.Resolve(name)
		if err != nil {
			raw, _ := r.lookupRaw(name, "")
			resolved = raw
		}

		entries = append(entries, ListEntry{
			Name:        name,
			Source:      resolved.Source,
			Image:       resolved.Image,
			Description: resolved.Description,
			Shadowed:    sources > 1,
		})
	}
	return entries
}

// AllNames returns sorted names of all known profiles (for shell completion).
func (r *Registry) AllNames() []string {
	entries := r.List()
	names := make([]string, len(entries))
	for i, e := range entries {
		names[i] = e.Name
	}
	return names
}

// Suggest returns profile names within Levenshtein edit distance 2 of name.
func (r *Registry) Suggest(name string) []string {
	all := r.AllNames()
	type candidate struct {
		name string
		dist int
	}
	var matches []candidate
	lower := strings.ToLower(name)
	for _, n := range all {
		d := levenshtein(lower, strings.ToLower(n))
		if d > 0 && d <= 2 {
			matches = append(matches, candidate{name: n, dist: d})
		}
	}
	sort.Slice(matches, func(i, j int) bool {
		if matches[i].dist != matches[j].dist {
			return matches[i].dist < matches[j].dist
		}
		return matches[i].name < matches[j].name
	})
	out := make([]string, len(matches))
	for i, m := range matches {
		out[i] = m.name
	}
	return out
}

// ParseTechArg splits a positional argument like "python:3.11" into ("python", "3.11").
func ParseTechArg(arg string) (name, tag string) {
	name, tag, _ = strings.Cut(arg, ":")
	return name, tag
}

// ApplyVersionTag replaces the image tag on imageRef with tag.
// If tag is empty, imageRef is returned unchanged.
// Handles registry hosts containing a port (e.g. "localhost:5000/repo:old").
func ApplyVersionTag(imageRef, tag string) string {
	if tag == "" || imageRef == "" {
		return imageRef
	}
	// Strip digest if present when explicitly overriding tag
	base, _, _ := strings.Cut(imageRef, "@")

	lastSlash := strings.LastIndex(base, "/")
	lastColon := strings.LastIndex(base, ":")
	if lastColon > lastSlash {
		base = base[:lastColon]
	}
	return base + ":" + tag
}

func levenshtein(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	la, lb := len(ra), len(rb)
	if la == 0 {
		return lb
	}
	if lb == 0 {
		return la
	}
	prev := make([]int, lb+1)
	curr := make([]int, lb+1)
	for j := 0; j <= lb; j++ {
		prev[j] = j
	}
	for i := 1; i <= la; i++ {
		curr[0] = i
		for j := 1; j <= lb; j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			del := prev[j] + 1
			ins := curr[j-1] + 1
			sub := prev[j-1] + cost
			m := del
			if ins < m {
				m = ins
			}
			if sub < m {
				m = sub
			}
			curr[j] = m
		}
		prev, curr = curr, prev
	}
	return prev[lb]
}
