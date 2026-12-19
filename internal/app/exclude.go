package app

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"

	"mte/internal/settings"
	"mte/internal/workspace"
)

const gitMetadata = "**/.git"

var defaultFileExclusions = []string{
	gitMetadata, "**/.svn", "**/.hg", "**/.jj",
	"**/.DS_Store", "**/Thumbs.db", "**/node_modules",
}

func (p *preferenceState) exclusionLayer(scope int, key string) map[string]bool {
	// Structural validation is done at the settings file boundary.
	if raw := p.layers[scope].Peek()[key]; raw != "" {
		if m, err := settings.ParseExclusions(raw); err == nil {
			return m
		}
	}
	return map[string]bool{}
}

// The user and workspace each store only their overrides. Setting a key
// to false disables that inherited pattern without freezing the rest.
func (p *preferenceState) exclusionMap(scope int, search bool) map[string]bool {
	m := make(map[string]bool)
	for _, pattern := range defaultFileExclusions {
		m[pattern] = true
	}
	if search {
		for _, pattern := range workspace.DefaultSearchExclusions() {
			m[pattern] = true
		}
	}
	for i := userScope; i <= scope; i++ {
		maps.Copy(m, p.exclusionLayer(i, filesExclude))
	}
	m[gitMetadata] = true
	return m
}

// JSON object order has no meaning. Keep the defaults in their familiar
// order and evaluate exceptions last, regardless of the order on disk.
func orderedPatterns(rules map[string]bool) []string {
	var patterns, other, exceptions []string
	for _, pattern := range defaultFileExclusions {
		if rules[pattern] {
			patterns = append(patterns, pattern)
		}
	}
	for pattern, enabled := range rules {
		if !enabled || slices.Contains(defaultFileExclusions, pattern) {
			continue
		}
		if strings.HasPrefix(pattern, "!") {
			exceptions = append(exceptions, pattern)
		} else {
			other = append(other, pattern)
		}
	}
	slices.Sort(other)
	slices.Sort(exceptions)
	return slices.Concat(patterns, other, exceptions)
}

func validExclusion(pattern string) bool {
	_, err := workspace.CompileExclusions([]string{pattern})
	return err == nil
}

func (p *preferenceState) refreshExclusions() {
	compile := func(search bool) *workspace.Exclusions {
		patterns := orderedPatterns(p.exclusionMap(workspaceScope, search))
		rules, err := workspace.CompileExclusions(patterns)
		if err != nil {
			// A malformed glob entered by hand is still editable in Settings.
			// Keep all the other patterns active and preserve the original file.
			patterns = slices.DeleteFunc(patterns, func(pattern string) bool { return !validExclusion(pattern) })
			rules, _ = workspace.CompileExclusions(patterns)
		}
		return rules
	}
	p.exclusions.Set(compile(false))
	p.searchExclusions.Set(compile(true))
}

func (p *preferenceState) patternsFor(scope int, key string) map[string]bool {
	if key == filesExclude {
		return p.exclusionMap(scope, false)
	}
	m := map[string]bool{}
	for i := userScope; i <= scope; i++ {
		maps.Copy(m, p.exclusionLayer(i, key))
	}
	return m
}

func (a *app) editExclusion(scope int, previous, next string) {
	a.editPattern(scope, filesExclude, previous, next)
}

func (a *app) editPattern(scope int, key, previous, next string) {
	if previous == next || key == filesExclude && previous == gitMetadata {
		return
	}
	inherited := a.prefs.patternsFor(scope-1, key)
	layer := a.prefs.exclusionLayer(scope, key)
	set := func(pattern string, enabled bool) {
		if pattern == "" {
			return
		}
		if inherited[pattern] == enabled {
			delete(layer, pattern)
		} else {
			layer[pattern] = enabled
		}
	}
	set(previous, false)
	set(next, true)
	value := ""
	if len(layer) > 0 {
		raw, _ := json.Marshal(layer)
		value = string(raw)
	}
	a.changePreference(scope, key, value)
}
