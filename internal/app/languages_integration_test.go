package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"mte/internal/languages"
	"mte/internal/settings"
)

func TestExtendedAndUserOverrideLanguagesInApp(t *testing.T) {
	root := t.TempDir()
	store := settings.Store{Dir: t.TempDir()}
	langDir := filepath.Join(store.Dir, "languages")
	if err := os.MkdirAll(langDir, 0o700); err != nil {
		t.Fatal(err)
	}
	userDef := `{
		"name": "CustomConf",
		"extensions": [".cconf"],
		"lineComment": "#",
		"rules": {
			"lineComments": ["#"],
			"words": {"server": "keyword", "on": "constant"}
		}
	}`
	if err := os.WriteFile(filepath.Join(langDir, "custom.json"), []byte(userDef), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := store.Save("", settings.Values{defaultLanguage: "CustomConf"}); err != nil {
		t.Fatal(err)
	}

	write(t, root, "App.vue", "<template><div>hi</div></template>\n")
	write(t, root, "untitled.txt", "server on # comment\n")
	write(t, root, "site.cconf", "server on\n")

	a, tt, _ := preferenceApp(t, root, store)

	vueDoc := openPreferenceFile(t, a, tt, "App.vue")
	if vueDoc.language.Peek() == nil || vueDoc.language.Peek().Name != "Vue" {
		t.Fatalf("expected Vue language for App.vue, got %+v", vueDoc.language.Peek())
	}
	if a.registry().SourceOf(vueDoc.language.Peek()) != languages.SourceMTE {
		t.Fatalf("expected MTE tier for Vue, got %v", a.registry().SourceOf(vueDoc.language.Peek()))
	}

	confDoc := openPreferenceFile(t, a, tt, "site.cconf")
	if confDoc.language.Peek() == nil || confDoc.language.Peek().Name != "CustomConf" {
		t.Fatalf("expected user override CustomConf, got %+v", confDoc.language.Peek())
	}
	if a.registry().SourceOf(confDoc.language.Peek()) != languages.SourceUser {
		t.Fatalf("expected user tier for CustomConf, got %v", a.registry().SourceOf(confDoc.language.Peek()))
	}

	// User custom language also works as files.defaultLanguage for plain files.
	txtDoc := openPreferenceFile(t, a, tt, "untitled.txt")
	if txtDoc.language.Peek() == nil || txtDoc.language.Peek().Name != "CustomConf" {
		t.Fatalf("expected defaultLanguage CustomConf on untitled.txt, got %+v", txtDoc.language.Peek())
	}

	// Status bar language picker can switch to a gotreesitter-backed language.
	click(t, tt, "CustomConf")
	tt.Type("Elixir")
	tt.Key(0, ui.KeyEnter)
	if txtDoc.language.Peek() == nil || txtDoc.language.Peek().Name != "Elixir" || !tt.HasExactText("Elixir") {
		t.Fatalf("expected Elixir after picking language, got %+v (%q)", txtDoc.language.Peek(), tt.Texts())
	}
}
