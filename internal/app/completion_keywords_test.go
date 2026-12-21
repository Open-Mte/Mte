package app

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui/editor"

	"mte/internal/languages"
)

func TestLanguageKeywords(t *testing.T) {
	for _, tc := range []struct {
		lang *editor.Language
		want string
		skip string
	}{
		{editor.LanguageFor("main.go"), "func", "function"},
		{editor.LanguageNamed("js"), "function", "readonly"},
		{editor.LanguageFor("component.tsx"), "readonly", "func"},
		{editor.LanguageNamed("ts"), "function", "def"},
		{editor.LanguageForText("script", "#!/usr/bin/env python3"), "def", "func"},
		{editor.LanguageFor("page.html.j2"), "endblock", "function"},
		{editor.LanguageNamed("rust"), "fn", "func"},
		{editor.LanguageNamed("postgres"), "SELECT", "package"},
		{editor.LanguageNamed("cpp"), "namespace", "restrict"},
		{editor.LanguageNamed("c"), "restrict", "namespace"},
	} {
		words := languageKeywords(tc.lang)
		if !slices.Contains(words, tc.want) || slices.Contains(words, tc.skip) {
			t.Errorf("want %q without %q, got %v", tc.want, tc.skip, words)
		}
	}
	for _, lang := range []*editor.Language{nil, {Name: "Unknown"}, editor.LanguageFor("README.md")} {
		if words := languageKeywords(lang); len(words) != 0 {
			t.Errorf("unexpected keywords for text: %v", words)
		}
	}
}

func TestLanguageKeywordTables(t *testing.T) {
	for name, words := range completionKeywords {
		lang := languages.Default().Named(name)
		if lang == nil || lang.Name != name {
			t.Errorf("unknown language name %q", name)
		}
		seen := make(map[string]bool, len(words))
		for _, word := range words {
			if seen[word] {
				t.Errorf("duplicate %s keyword %q", name, word)
			}
			seen[word] = true
		}
	}
}
