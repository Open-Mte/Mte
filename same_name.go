package main

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mte/internal/loc"
)

func (a *app) findSameName(st *editor.State, offset int) {
	name := symbolNameAt(st, offset)
	if name == "" {
		ui.Current().Toast(loc.SelectSymbol())
		return
	}
	if a.root.Peek() == "" {
		a.quickMode("@=" + name)
		return
	}
	a.quickMode("#=" + name)
}

func symbolNameAt(st *editor.State, offset int) string {
	// Bound the copy even for a huge selection or a single minified line.
	const maxName = 4096
	src, lang := st.Buffer.Snapshot(), st.Buffer.Language()
	if offset < 0 || offset > src.Len() {
		return ""
	}
	sel := st.Selection()
	start, end := min(sel.Anchor, sel.Head), max(sel.Anchor, sel.Head)
	if start != end && start <= offset && offset <= end {
		// Selected names may contain spaces or punctuation, e.g. headings
		// and quoted configuration keys.
		if end-start > maxName {
			return ""
		}
		name := strings.TrimSpace(src.Slice(start, end))
		if strings.ContainsAny(name, "\r\n") {
			return ""
		}
		return name
	}

	// Look both ways so invoking F12 just after a name still finds it.
	const radius = maxName + utf8.UTFMax
	base := max(0, offset-radius)
	text := src.Slice(base, min(src.Len(), offset+radius))
	start, end = offset-base, offset-base
	for start > 0 {
		r, n := utf8.DecodeLastRuneInString(text[:start])
		if !isIdentifierRune(r, lang) && !unicode.IsMark(r) {
			break
		}
		start -= n
	}
	for end < len(text) {
		r, n := utf8.DecodeRuneInString(text[end:])
		if !isIdentifierRune(r, lang) && !unicode.IsMark(r) {
			break
		}
		end += n
	}
	first, _ := utf8.DecodeRuneInString(text[start:end])
	if end-start > maxName || unicode.IsDigit(first) {
		return ""
	}
	return text[start:end]
}
