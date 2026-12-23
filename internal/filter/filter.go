// Package filter decides which changed files count as noise.
package filter

import (
	"path"
	"strings"

	"github.com/bmatcuk/doublestar/v4"
)

// Preset is a named group of glob patterns.
type Preset struct {
	Name  string
	Label string
	Globs []string
}

// Presets are the built-in noise filters, in display order.
var Presets = []Preset{
	{"tests", "Tests", []string{
		"**/*_test.go", "**/test/**", "**/tests/**", "**/__tests__/**", "**/spec/**",
		"**/*.test.*", "**/*.spec.*", "**/*_spec.rb", "**/test_*.py", "**/*_test.py",
		"**/testdata/**", "**/fixtures/**", "**/__mocks__/**", "**/*Test.java", "**/*Tests.cs",
	}},
	{"lockfiles", "Lockfiles", []string{
		"**/package-lock.json", "**/yarn.lock", "**/pnpm-lock.yaml", "**/go.sum",
		"**/Cargo.lock", "**/Gemfile.lock", "**/poetry.lock", "**/composer.lock",
		"**/Pipfile.lock", "**/*.lock", "**/bun.lockb", "**/uv.lock",
	}},
	{"generated", "Generated code", []string{
		"**/*.pb.go", "**/*_pb2.py", "**/*.pb.*", "**/*_generated.*", "**/*.generated.*",
		"**/*.gen.*", "**/generated/**", "**/*.min.js", "**/*.min.css", "**/dist/**",
		"**/*.map", "**/schema.rb", "**/structure.sql",
	}},
	{"snapshots", "Snapshots", []string{"**/__snapshots__/**", "**/*.snap", "**/*.snapshot"}},
	{"docs", "Docs", []string{"**/*.md", "**/*.mdx", "**/*.rst", "**/docs/**", "**/doc/**", "**/CHANGELOG*", "**/LICENSE*"}},
	{"styles", "Styles", []string{"**/*.css", "**/*.scss", "**/*.sass", "**/*.less", "**/*.styl"}},
	{"vendored", "Vendored", []string{"**/vendor/**", "**/node_modules/**", "**/third_party/**", "**/third-party/**"}},
}

// PresetByName returns the preset with the given name.
func PresetByName(name string) (Preset, bool) {
	for _, p := range Presets {
		if p.Name == name {
			return p, true
		}
	}
	return Preset{}, false
}

// Match reports whether a path matches a glob. Patterns without a slash match
// the base name anywhere, like .gitignore.
func Match(glob, p string) bool {
	glob = strings.TrimSpace(glob)
	if glob == "" {
		return false
	}
	if !strings.Contains(glob, "/") {
		ok, _ := doublestar.Match(glob, path.Base(p))
		return ok
	}
	// A leading slash anchors the pattern to the repo root; otherwise it may
	// match at any depth ("migrations/**" matches "db/migrations/x.sql").
	anchored := strings.HasPrefix(glob, "/")
	glob = strings.TrimPrefix(glob, "/")
	if ok, _ := doublestar.Match(glob, p); ok {
		return true
	}
	if strings.HasPrefix(glob, "**/") {
		// "**/x/**" should also match "x/..." at the root.
		ok, _ := doublestar.Match(strings.TrimPrefix(glob, "**/"), p)
		return ok
	}
	if !anchored {
		ok, _ := doublestar.Match("**/"+glob, p)
		return ok
	}
	return false
}

// Reason returns the name of the first preset or custom glob that hides a
// path, or "" when the path is visible.
func Reason(p string, presets map[string]bool, globs []string) string {
	for _, pr := range Presets {
		if !presets[pr.Name] {
			continue
		}
		for _, g := range pr.Globs {
			if Match(g, p) {
				return pr.Label
			}
		}
	}
	for _, g := range globs {
		if Match(g, p) {
			return g
		}
	}
	return ""
}
