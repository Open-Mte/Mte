package languages

import (
	"slices"
	"testing"

	limnlang "ekesti.dev/limn/lang"
	"github.com/egoist/mygo/ui/editor"
)

func TestLimnLazyLoadingAndUpstreamParity(t *testing.T) {
	t.Run("lazy including markdown dynamic fences", func(t *testing.T) {
		sharedDynamicEmbeds.mu.Lock()
		sharedDynamicEmbeds.loaded = make(map[string]bool)
		sharedDynamicEmbeds.reg = nil
		sharedDynamicEmbeds.mu.Unlock()

		reg, errs := New("")
		if len(errs) != 0 {
			t.Fatalf("New(\"\") errors: %v", errs)
		}

		// Resolving names, aliases, extensions, and highlighting non-dynamic
		// languages (including Vue's embedded TS/JS/SCSS) must leave the dynamic pool empty.
		if reg.Named("c++") == nil || reg.Named("latex") == nil || reg.Named("rust") == nil {
			t.Fatal("expected limn alias lookups to resolve lazily")
		}
		goLang := reg.For("main.go")
		if goLang == nil {
			t.Fatal("expected Go language")
		}
		goToks := waitTokens(t, goLang, "package main\nfunc main() { println(42) }\n")
		if !hasTokenKind(goToks, editor.TokenKeyword) || !hasTokenKind(goToks, editor.TokenNumber) {
			t.Fatalf("unexpected Go tokens: %+v", goToks)
		}

		vueLang := reg.For("App.vue")
		if vueLang == nil {
			t.Fatal("expected Vue language")
		}
		vueToks := waitTokens(t, vueLang, "<template><div>{{ count + 1 }}</div></template>\n<script setup lang=\"ts\">\ninterface User { id: number }\n</script>\n<style lang=\"scss\">\n$c: #fff;\n.a { color: $c; }\n</style>\n")
		if !hasTokenKind(vueToks, editor.TokenType) || !hasTokenKind(vueToks, editor.TokenVariable) || !hasTokenKind(vueToks, editor.TokenNumber) {
			t.Fatalf("unexpected Vue embedded tokens: %+v", vueToks)
		}

		// Plain Markdown without code blocks must load zero embedded grammars.
		mdLang := reg.For("NOTES.md")
		if mdLang == nil {
			t.Fatal("expected Markdown language")
		}
		mdPlain := waitTokens(t, mdLang, "# Hello\n\nPlain paragraph.\n")
		if !hasTokenKind(mdPlain, editor.TokenHeading) {
			t.Fatalf("unexpected plain Markdown tokens: %+v", mdPlain)
		}
		sharedDynamicEmbeds.mu.RLock()
		plainLoaded := len(sharedDynamicEmbeds.loaded)
		sharedDynamicEmbeds.mu.RUnlock()
		if plainLoaded != 0 {
			t.Fatalf("plain Markdown loaded %d embedded grammars, want 0", plainLoaded)
		}

		// Markdown with YAML frontmatter + Go + Bash fences loads ONLY those 3 grammars.
		mdCode := waitTokens(t, mdLang, "---\ntitle: Demo\n---\n# Title\n\n```go\nfunc demo() int { return 7 }\n```\n\n```sh\necho \"hi\"\n```\n")
		if !hasTokenKind(mdCode, editor.TokenKeyword) || !hasTokenKind(mdCode, editor.TokenFunction) || !hasTokenKind(mdCode, editor.TokenString) {
			t.Fatalf("unexpected Markdown code fence tokens: %+v", mdCode)
		}
		sharedDynamicEmbeds.mu.RLock()
		loadedCount := len(sharedDynamicEmbeds.loaded)
		hasGo := sharedDynamicEmbeds.loaded["go"]
		hasBash := sharedDynamicEmbeds.loaded["bash"]
		hasYAML := sharedDynamicEmbeds.loaded["yaml"]
		sharedDynamicEmbeds.mu.RUnlock()
		if loadedCount != 3 || !hasGo || !hasBash || !hasYAML {
			t.Fatalf("Markdown loaded %d grammars (go=%v bash=%v yaml=%v), want exactly 3", loadedCount, hasGo, hasBash, hasYAML)
		}

		// AsciiDoc & Org dynamic source blocks also load only their referenced languages.
		adocLang := reg.For("guide.adoc")
		adocToks := waitTokens(t, adocLang, "[source,rust]\n----\nfn main() { let x = 1; }\n----\n")
		if !hasTokenKind(adocToks, editor.TokenKeyword) || !hasTokenKind(adocToks, editor.TokenNumber) {
			t.Fatalf("unexpected AsciiDoc tokens: %+v", adocToks)
		}
		orgLang := reg.For("notes.org")
		orgToks := waitTokens(t, orgLang, "#+BEGIN_SRC python\ndef run():\n    return 9\n#+END_SRC\n")
		if !hasTokenKind(orgToks, editor.TokenKeyword) || !hasTokenKind(orgToks, editor.TokenNumber) {
			t.Fatalf("unexpected Org tokens: %+v", orgToks)
		}
		sharedDynamicEmbeds.mu.RLock()
		afterDocCount := len(sharedDynamicEmbeds.loaded)
		sharedDynamicEmbeds.mu.RUnlock()
		if afterDocCount != 5 {
			t.Fatalf("after md+adoc+org loaded %d grammars, want 5", afterDocCount)
		}
	})

	t.Run("upstream parity", func(t *testing.T) {
		all := limnlang.All()
		wantNames := make([]string, 0, len(all.Names()))
		for _, name := range all.Names() {
			if name != "plain" {
				wantNames = append(wantNames, name)
			}
		}

		gotNames := make([]string, 0, len(limnBuiltinSpecs))
		for i := range limnBuiltinSpecs {
			spec := &limnBuiltinSpecs[i]
			gotNames = append(gotNames, spec.name)
			if spec.load == nil {
				t.Fatalf("spec %q has nil loader", spec.name)
			}
			g := spec.load()
			if g == nil || g.Name() != spec.name {
				t.Fatalf("spec %q loaded grammar %v", spec.name, g)
			}
			if !slices.Equal(spec.aliases, g.Aliases()) {
				t.Errorf("spec %q aliases = %v, want %v", spec.name, spec.aliases, g.Aliases())
			}
			for _, dep := range spec.embeds {
				if lookupLimnSpec(dep) == nil {
					t.Errorf("spec %q embed dependency %q not found in limnBuiltinSpecs", spec.name, dep)
				}
			}
		}
		if !slices.Equal(gotNames, wantNames) {
			t.Fatalf("limnBuiltinSpecs names mismatch: got %d, want %d", len(gotNames), len(wantNames))
		}
	})
}
