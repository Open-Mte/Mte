package app

import (
	"cmp"
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"unicode"

	"github.com/egoist/mygo/ui/editor"

	"mte/internal/loc"
)

// Language is the canonical language mode, "plain", or "*" for all modes.
// Prefixes are local to a language, so e.g. fn can expand differently in Go
// and Python. The settings editor stores the source, not the expanded text.
type snippetTemplate struct {
	Language string `json:"language"`
	Prefix   string `json:"prefix"`
	Body     string `json:"body"`
}

var builtInSnippets = []snippetTemplate{
	{"Go", "fn", "func ${1:name}($2) {\n\t$0\n}"},
	{"Go", "iferr", "if err != nil {\n\treturn ${1:err}\n}$0"},
	{"Go", "forr", "for ${1:key}, ${2:value} := range ${3:items} {\n\t$0\n}"},
	{"JavaScript", "fn", "function ${1:name}($2) {\n\t$0\n}"},
	{"JavaScript", "clg", "console.log(${1:value});$0"},
	{"TypeScript", "fn", "function ${1:name}($2) {\n\t$0\n}"},
	{"TypeScript", "clg", "console.log(${1:value});$0"},
	{"TSX", "fn", "function ${1:name}($2) {\n\t$0\n}"},
	{"TSX", "clg", "console.log(${1:value});$0"},
	{"Python", "fn", "def ${1:name}($2):\n\t$0"},
	{"Python", "main", "if __name__ == \"__main__\":\n\t$0"},
	{"Rust", "fn", "fn ${1:name}($2) {\n\t$0\n}"},
}

func snippetLanguage(lang *editor.Language) string {
	if lang == nil {
		return "plain"
	}
	return lang.Name
}

func (t snippetTemplate) validPrefix() bool {
	return t.Prefix != "" && len(t.Prefix) <= maxWordBytes && !strings.ContainsFunc(t.Prefix, unicode.IsSpace)
}

func (t snippetTemplate) validBody() bool {
	if strings.TrimSpace(t.Body) == "" || len(t.Body) > 16<<10 {
		return false
	}
	_, err := editor.ParseSnippet(t.Body)
	return err == nil
}

func (p *preferenceState) customSnippets(scope int) ([]snippetTemplate, bool) {
	data := p.layers[scope].Peek()[snippetTemplates]
	if data == "" {
		return nil, true
	}
	var templates []snippetTemplate
	if err := json.Unmarshal([]byte(data), &templates); err != nil || templates == nil {
		return nil, false
	}
	return templates, true
}

func (p *preferenceState) snippetsFor(lang *editor.Language) []snippetTemplate {
	mode := snippetLanguage(lang)
	byPrefix := make(map[string]snippetTemplate)
	// Workspace templates override user templates. Within each layer a
	// language-specific template takes precedence over a global one.
	for _, tmpl := range builtInSnippets {
		if tmpl.Language == mode {
			byPrefix[tmpl.Prefix] = tmpl
		}
	}
	for _, scope := range []int{userScope, workspaceScope} {
		templates, _ := p.customSnippets(scope)
		for _, name := range []string{"*", mode} {
			for _, tmpl := range templates {
				if tmpl.Language == name && tmpl.validPrefix() && tmpl.validBody() {
					byPrefix[tmpl.Prefix] = tmpl
				}
			}
		}
	}
	return slices.SortedFunc(maps.Values(byPrefix), func(a, b snippetTemplate) int {
		return cmp.Compare(a.Prefix, b.Prefix)
	})
}

// Parse after indenting so MyGo's byte offsets, mirrors and final stop refer
// to the actual inserted text. Only leading tabs express indentation levels.
func (t snippetTemplate) expand(d *document, src editor.Snapshot, at int) *editor.Snippet {
	body := strings.ReplaceAll(t.Body, "\r\n", "\n")
	if strings.Contains(body, "\n") {
		start := src.LineStart(src.LineOf(at))
		line := src.Slice(start, min(at, start+256))
		base := line[:len(line)-len(strings.TrimLeft(line, " \t"))]
		ind := d.indent.Peek()
		lines := strings.Split(body, "\n")
		for i, line := range lines {
			if line == "" {
				continue
			}
			if ind.Style == editor.IndentSpaces {
				rest := strings.TrimLeft(line, "\t")
				line = strings.Repeat(" ", (len(line)-len(rest))*ind.Width) + rest
			}
			if i > 0 {
				line = base + line
			}
			lines[i] = line
		}
		body = strings.Join(lines, "\n")
	}
	sn, _ := editor.ParseSnippet(body)
	return sn
}

func (a *app) configureSnippets() { a.openSettingsAt(snippetTemplates) }

func (a *app) pickSnippet(d *document) {
	st := d.edit
	snippets := a.prefs.snippetsFor(st.Buffer.Language())
	var items []pickItem
	for _, t := range snippets {
		line, _, _ := strings.Cut(t.Body, "\n")
		items = append(items, pickItem{ID: t.Prefix, Title: t.Prefix, Detail: line})
	}
	items = append(items, pickItem{ID: " ", Title: loc.ConfigureSnippets()})
	a.pick(loc.InsertSnippet(), items, func(prefix string) {
		if prefix == " " {
			a.configureSnippets()
			return
		}
		if a.current() != d || st.ReadOnly || d.showingPreview() {
			return
		}
		for _, t := range snippets {
			if t.Prefix == prefix {
				if sn := t.expand(d, st.Buffer.Snapshot(), st.Selection().Start()); sn != nil {
					st.InsertSnippet(sn)
				}
				return
			}
		}
	})
}
