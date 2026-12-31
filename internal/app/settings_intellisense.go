package app

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/i18n"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"mte/internal/icontheme"
	"mte/internal/loc"
	"mte/internal/pathutil"
	"mte/internal/settings"
)

const settingsDiagDebounce = 150 * time.Millisecond

type settingsSchema struct {
	key         string
	title       string
	description string
	initial     string
	options     []settingsOption
	isBool      bool
	isInt       bool
	isObject    bool
	isArray     bool
	userOnly    bool
	minInt      int
	maxInt      int
	hasRange    bool
}

type settingsOption struct {
	value  string
	detail string
}

func (a *app) settingsScopeForDocument(d *document) (int, bool) {
	if a == nil || a.prefs == nil || a.prefs.store.Dir == "" || d == nil || d.isUntitled() || d.path == "" {
		return 0, false
	}
	if userPath := a.prefs.store.Path(""); userPath != "" && pathutil.Same(d.path, userPath) {
		return userScope, true
	}
	if root := a.root.Peek(); root != "" {
		if wsPath := a.prefs.store.Path(root); wsPath != "" && pathutil.Same(d.path, wsPath) {
			return workspaceScope, true
		}
	}
	return 0, false
}

func (a *app) isSettingsDocument(d *document) bool {
	_, ok := a.settingsScopeForDocument(d)
	return ok
}

func isStructuredObjectSetting(key string) bool {
	switch key {
	case filesExclude, searchExclude, localHistoryExclude, editorAssociations,
		lspServers, formatPrefCommands, settings.ColorCustomizations, settings.TokenColorCustomizations:
		return true
	default:
		return false
	}
}

func isStructuredArraySetting(key string) bool {
	return key == snippetTemplates || key == formatPrefOnSaveExclude
}

func (a *app) settingsSchemaForKey(key string) (settingsSchema, bool) {
	msgs := loc.In(i18n.Locale())
	if key == settings.ColorCustomizations {
		return settingsSchema{
			key:         key,
			title:       "Color Customizations",
			description: "Override workbench and editor theme colors as key-value hex strings.",
			initial:     "{}",
			isObject:    true,
		}, true
	}
	if key == settings.TokenColorCustomizations {
		return settingsSchema{
			key:         key,
			title:       "Token Color Customizations",
			description: "Override syntax highlighting token colors and font styles.",
			initial:     "{}",
			isObject:    true,
		}, true
	}
	for _, def := range preferences {
		if def.key != key {
			continue
		}
		sc := settingsSchema{
			key:         def.key,
			title:       def.name(msgs),
			description: def.description(),
			initial:     def.initial,
			isBool:      settings.IsBoolSetting(def.key),
			isInt:       settings.IsIntSetting(def.key),
			isObject:    isStructuredObjectSetting(def.key),
			isArray:     isStructuredArraySetting(def.key),
			userOnly:    isUserOnlyPreference(def.key),
		}
		if lo, hi, ok := historyBounds(def.key); ok {
			sc.minInt, sc.maxInt, sc.hasRange = lo, hi, true
		}
		sc.options = a.settingsOptionsForDef(def)
		return sc, true
	}
	return settingsSchema{}, false
}

func (a *app) settingsOptionsForDef(def preference) []settingsOption {
	switch def.key {
	case colorTheme:
		opts := []settingsOption{
			{value: "system", detail: loc.FollowSystem()},
			{value: "light", detail: loc.Light()},
			{value: "dark", detail: loc.Dark()},
		}
		if a != nil && a.prefs != nil && a.prefs.themes != nil {
			for _, m := range a.prefs.themes.All() {
				if m.ID == "" || m.ID == "system" || m.ID == "light" || m.ID == "dark" {
					continue
				}
				opts = append(opts, settingsOption{value: m.ID, detail: m.Name})
			}
		}
		return opts
	case iconTheme:
		var reg *icontheme.Registry
		if a != nil && a.prefs != nil {
			reg = a.prefs.iconThemes
		}
		if reg == nil {
			return []settingsOption{
				{value: icontheme.BuiltinMaterialID, detail: "Material Icon Theme"},
				{value: icontheme.BuiltinMinimalID, detail: loc.IconThemeMinimal()},
				{value: icontheme.BuiltinNoneID, detail: loc.IconThemeNone()},
			}
		}
		var opts []settingsOption
		for _, m := range reg.All() {
			opts = append(opts, settingsOption{value: m.ID, detail: iconThemeDisplayName(reg, m.ID)})
		}
		return opts
	case defaultLanguage:
		opts := []settingsOption{{value: "plain", detail: loc.PlainText()}}
		if a != nil && a.langs != nil {
			for _, l := range a.langs.All() {
				if l != nil && l.Name != "" {
					opts = append(opts, settingsOption{value: l.Name})
				}
			}
		}
		return opts
	case terminalDefaultProfile:
		opts := []settingsOption{{value: "auto", detail: loc.AutoDetect()}}
		if a != nil {
			for _, p := range a.terminalProfiles() {
				if p.id != "" {
					opts = append(opts, settingsOption{value: p.id, detail: p.name})
				}
			}
		}
		return opts
	}
	if len(def.options) > 0 {
		opts := make([]settingsOption, 0, len(def.options))
		for _, v := range def.options {
			label := preferenceName(v)
			if label == v {
				label = ""
			}
			opts = append(opts, settingsOption{value: v, detail: label})
		}
		return opts
	}
	if settings.IsBoolSetting(def.key) {
		return []settingsOption{
			{value: "true"},
			{value: "false"},
		}
	}
	return nil
}

func (a *app) allSettingsSchemas(scope int) []settingsSchema {
	out := make([]settingsSchema, 0, len(preferences)+2)
	for _, def := range preferences {
		if scope == workspaceScope && isUserOnlyPreference(def.key) {
			continue
		}
		if sc, ok := a.settingsSchemaForKey(def.key); ok {
			out = append(out, sc)
		}
	}
	for _, extra := range []string{settings.ColorCustomizations, settings.TokenColorCustomizations} {
		if sc, ok := a.settingsSchemaForKey(extra); ok {
			out = append(out, sc)
		}
	}
	return out
}

// --- Fault-tolerant JSON scanner for settings.json ---

type settingsJSONEntry struct {
	key         string
	keyStart    int // opening quote offset
	keyEnd      int // byte offset after closing quote
	colonOff    int // byte offset of ':' (-1 if absent)
	valStart    int // start offset of value (-1 if absent)
	valEnd      int // end offset of value (-1 if absent)
	valRaw      string
	valIsString bool
	valString   string
}

type settingsJSONScan struct {
	entries        []settingsJSONEntry
	presentKeys    map[string]int
	trailingCommas []int
	openBrace      int
	closeBrace     int
}

func skipJSONWS(s string, i int) int {
	for i < len(s) {
		switch s[i] {
		case ' ', '\t', '\r', '\n':
			i++
		default:
			return i
		}
	}
	return i
}

func scanJSONStringEnd(s string, quotePos int) (end int, unquoted string, closed bool) {
	if quotePos >= len(s) || s[quotePos] != '"' {
		return quotePos, "", false
	}
	i := quotePos + 1
	for i < len(s) {
		ch := s[i]
		if ch == '\\' {
			i += 2
			continue
		}
		if ch == '"' {
			raw := s[quotePos : i+1]
			var out string
			if err := json.Unmarshal([]byte(raw), &out); err != nil {
				out = s[quotePos+1 : i]
			}
			return i + 1, out, true
		}
		if ch == '\n' || ch == '\r' {
			return i, s[quotePos+1 : i], false
		}
		i++
	}
	return len(s), s[quotePos+1:], false
}

func scanJSONValueEnd(s string, start int) (end int, trailingCommas []int) {
	if start >= len(s) {
		return start, nil
	}
	switch s[start] {
	case '"':
		e, _, _ := scanJSONStringEnd(s, start)
		return e, nil
	case '{', '[':
		depth := 0
		inStr := false
		lastComma := -1
		for i := start; i < len(s); i++ {
			ch := s[i]
			if inStr {
				if ch == '\\' {
					i++
					continue
				}
				if ch == '"' {
					inStr = false
				}
				continue
			}
			switch ch {
			case '"':
				inStr = true
				lastComma = -1
			case '{', '[':
				depth++
				lastComma = -1
			case '}', ']':
				if lastComma >= 0 {
					trailingCommas = append(trailingCommas, lastComma)
					lastComma = -1
				}
				depth--
				if depth <= 0 {
					return i + 1, trailingCommas
				}
			case ',':
				lastComma = i
			case ' ', '\t', '\r', '\n':
				// keep lastComma
			default:
				lastComma = -1
			}
		}
		return len(s), trailingCommas
	default:
		i := start
		for i < len(s) {
			switch s[i] {
			case ',', '}', ']', ' ', '\t', '\r', '\n':
				return i, nil
			}
			i++
		}
		return len(s), nil
	}
}

func scanSettingsJSON(text string) settingsJSONScan {
	res := settingsJSONScan{
		presentKeys: make(map[string]int),
		openBrace:   -1,
		closeBrace:  -1,
	}
	i := skipJSONWS(text, 0)
	if i >= len(text) || text[i] != '{' {
		return res
	}
	res.openBrace = i
	i = skipJSONWS(text, i+1)
	lastComma := -1
	for i < len(text) {
		if text[i] == '}' {
			if lastComma >= 0 {
				res.trailingCommas = append(res.trailingCommas, lastComma)
			}
			res.closeBrace = i
			break
		}
		if text[i] == ',' {
			lastComma = i
			i = skipJSONWS(text, i+1)
			continue
		}
		if text[i] != '"' {
			// Skip unexpected token to recover and keep scanning subsequent entries.
			end, _ := scanJSONValueEnd(text, i)
			if end <= i {
				i++
			} else {
				i = skipJSONWS(text, end)
			}
			lastComma = -1
			continue
		}
		lastComma = -1
		keyStart := i
		keyEnd, keyText, closed := scanJSONStringEnd(text, keyStart)
		entry := settingsJSONEntry{
			key:      keyText,
			keyStart: keyStart,
			keyEnd:   keyEnd,
			colonOff: -1,
			valStart: -1,
			valEnd:   -1,
		}
		if !closed {
			res.entries = append(res.entries, entry)
			i = skipJSONWS(text, keyEnd)
			continue
		}
		j := skipJSONWS(text, keyEnd)
		if j < len(text) && text[j] == ':' {
			entry.colonOff = j
			vStart := skipJSONWS(text, j+1)
			if vStart < len(text) && text[vStart] != ',' && text[vStart] != '}' {
				vEnd, tc := scanJSONValueEnd(text, vStart)
				res.trailingCommas = append(res.trailingCommas, tc...)
				entry.valStart = vStart
				entry.valEnd = vEnd
				entry.valRaw = text[vStart:vEnd]
				if text[vStart] == '"' {
					if _, unq, ok := scanJSONStringEnd(text, vStart); ok {
						entry.valIsString = true
						entry.valString = unq
					}
				}
				j = skipJSONWS(text, vEnd)
			} else {
				j = vStart
			}
		}
		res.entries = append(res.entries, entry)
		res.presentKeys[keyText]++
		if j < len(text) && text[j] == ',' {
			lastComma = j
			i = skipJSONWS(text, j+1)
			continue
		}
		i = j
	}
	return res
}

type settingsCtxKind uint8

const (
	settingsCtxNone settingsCtxKind = iota
	settingsCtxKey
	settingsCtxValue
)

type settingsCompletionCtx struct {
	kind            settingsCtxKind
	key             string
	start           int
	inQuotes        bool
	hasClosingQuote bool
	hasColonAfter   bool
	presentKeys     map[string]int
}

func settingsCompletionContextAt(text string, off int) settingsCompletionCtx {
	if off < 0 || off > len(text) {
		return settingsCompletionCtx{}
	}
	scan := scanSettingsJSON(text)
	if scan.openBrace < 0 || off <= scan.openBrace {
		return settingsCompletionCtx{}
	}
	if scan.closeBrace >= 0 && off > scan.closeBrace {
		return settingsCompletionCtx{}
	}

	for _, e := range scan.entries {
		// Caret inside a top-level key string: `"prefix|"`
		if off > e.keyStart && off <= e.keyEnd {
			hasClose := e.keyEnd > e.keyStart+1 && e.keyEnd <= len(text) && text[e.keyEnd-1] == '"'
			if hasClose && off == e.keyEnd {
				// Caret is strictly after the closing quote of the key.
			} else {
				return settingsCompletionCtx{
					kind:            settingsCtxKey,
					key:             e.key,
					start:           e.keyStart + 1,
					inQuotes:        true,
					hasClosingQuote: hasClose,
					hasColonAfter:   e.colonOff >= 0,
					presentKeys:     scan.presentKeys,
				}
			}
		}
		// Caret in value position after ':'
		if e.colonOff >= 0 && off > e.colonOff {
			// Check if caret is inside this entry's value or in empty space right after ':'.
			if e.valStart >= 0 && off >= e.valStart && off <= e.valEnd {
				// Nested object/array internals are left alone for now.
				if text[e.valStart] == '{' || text[e.valStart] == '[' {
					return settingsCompletionCtx{}
				}
				if text[e.valStart] == '"' {
					hasClose := e.valEnd > e.valStart+1 && text[e.valEnd-1] == '"'
					if off > e.valStart && (!hasClose || off < e.valEnd) {
						return settingsCompletionCtx{
							kind:            settingsCtxValue,
							key:             e.key,
							start:           e.valStart + 1,
							inQuotes:        true,
							hasClosingQuote: hasClose,
							presentKeys:     scan.presentKeys,
						}
					}
				} else {
					return settingsCompletionCtx{
						kind:        settingsCtxValue,
						key:         e.key,
						start:       e.valStart,
						inQuotes:    false,
						presentKeys: scan.presentKeys,
					}
				}
			} else if e.valStart < 0 {
				// Nothing typed after ':' yet (or only whitespace up to caret).
				onlyWS := true
				for k := e.colonOff + 1; k < off; k++ {
					if text[k] != ' ' && text[k] != '\t' && text[k] != '\r' && text[k] != '\n' {
						onlyWS = false
						break
					}
				}
				if onlyWS {
					return settingsCompletionCtx{
						kind:        settingsCtxValue,
						key:         e.key,
						start:       off,
						inQuotes:    false,
						presentKeys: scan.presentKeys,
					}
				}
			}
		}
	}

	// Caret on an empty top-level slot inside `{ ... }` (not inside a nested object/array).
	depth := 0
	inStr := false
	for i := 0; i < off; i++ {
		ch := text[i]
		if inStr {
			if ch == '\\' {
				i++
				continue
			}
			if ch == '"' {
				inStr = false
			}
			continue
		}
		switch ch {
		case '"':
			inStr = true
		case '{', '[':
			depth++
		case '}', ']':
			depth--
		}
	}
	if depth == 1 && !inStr {
		// Ensure we aren't immediately after a value without a comma.
		j := off - 1
		for j > scan.openBrace && (text[j] == ' ' || text[j] == '\t' || text[j] == '\r' || text[j] == '\n') {
			j--
		}
		if j == scan.openBrace || text[j] == ',' {
			return settingsCompletionCtx{
				kind:        settingsCtxKey,
				start:       off,
				inQuotes:    false,
				presentKeys: scan.presentKeys,
			}
		}
	}
	return settingsCompletionCtx{}
}

func formatSchemaDocumentation(sc settingsSchema) string {
	var b strings.Builder
	if sc.description != "" {
		b.WriteString(sc.description)
	}
	if sc.initial != "" {
		if b.Len() > 0 {
			b.WriteString("\n\n")
		}
		b.WriteString(loc.SettingsDefaultValue(formatDefaultForDisplay(sc)))
	}
	if len(sc.options) > 0 && len(sc.options) <= 8 {
		vals := make([]string, 0, len(sc.options))
		for _, o := range sc.options {
			vals = append(vals, o.value)
		}
		if b.Len() > 0 {
			b.WriteString("\n")
		}
		b.WriteString(loc.SettingsAllowedValues(strings.Join(vals, ", ")))
	}
	return b.String()
}

func formatDefaultForDisplay(sc settingsSchema) string {
	if sc.isBool || sc.isInt {
		return sc.initial
	}
	if sc.isObject {
		return "{}"
	}
	if sc.isArray {
		return "[]"
	}
	return strconv.Quote(sc.initial)
}

func keyCompletionSnippet(sc settingsSchema) *editor.Snippet {
	var src string
	switch {
	case sc.isObject:
		src = fmt.Sprintf("\"%s\": {\n  $0\n}", sc.key)
	case sc.isArray:
		src = fmt.Sprintf("\"%s\": [\n  $0\n]", sc.key)
	case sc.isBool:
		def := sc.initial
		if def != "true" && def != "false" {
			def = "true"
		}
		src = fmt.Sprintf("\"%s\": ${1:%s}$0", sc.key, def)
	case sc.isInt && sc.initial != "" && sc.initial != "auto":
		src = fmt.Sprintf("\"%s\": ${1:%s}$0", sc.key, sc.initial)
	default:
		src = fmt.Sprintf("\"%s\": \"${1:%s}\"$0", sc.key, sc.initial)
	}
	sn, err := editor.ParseSnippet(src)
	if err != nil {
		return nil
	}
	return sn
}

func (a *app) settingsCompletions(d *document, req editor.CompletionRequest) (int, []editor.Completion, bool) {
	scope, ok := a.settingsScopeForDocument(d)
	if !ok || d.buffer == nil {
		return 0, nil, false
	}
	text := d.buffer.String()
	ctx := settingsCompletionContextAt(text, req.Offset)
	if ctx.kind == settingsCtxNone {
		return 0, nil, false
	}

	prefix := ""
	if ctx.start >= 0 && ctx.start <= req.Offset && req.Offset <= len(text) {
		prefix = strings.ToLower(text[ctx.start:req.Offset])
	}

	switch ctx.kind {
	case settingsCtxKey:
		schemas := a.allSettingsSchemas(scope)
		items := make([]editor.Completion, 0, len(schemas))
		for _, sc := range schemas {
			if ctx.presentKeys[sc.key] > 0 && sc.key != ctx.key {
				continue
			}
			if prefix != "" && !strings.Contains(strings.ToLower(sc.key), prefix) && !strings.Contains(strings.ToLower(sc.title), prefix) {
				continue
			}
			item := editor.Completion{
				Label:         sc.key,
				Detail:        sc.title,
				Kind:          editor.CompletionField,
				Documentation: formatSchemaDocumentation(sc),
				FilterText:    sc.key,
			}
			if ctx.inQuotes {
				item.Insert = sc.key
			} else if sn := keyCompletionSnippet(sc); sn != nil {
				item.Snippet = sn
			} else {
				item.Insert = strconv.Quote(sc.key) + ": "
			}
			items = append(items, item)
		}
		return ctx.start, items, true

	case settingsCtxValue:
		sc, found := a.settingsSchemaForKey(ctx.key)
		if !found {
			return ctx.start, nil, true
		}
		items := make([]editor.Completion, 0, len(sc.options)+1)
		for _, opt := range sc.options {
			if prefix != "" && !strings.Contains(strings.ToLower(opt.value), prefix) && !strings.Contains(strings.ToLower(opt.detail), prefix) {
				continue
			}
			detail := opt.detail
			if opt.value == sc.initial {
				if detail != "" {
					detail += " · " + loc.EditorBadgeDefault()
				} else {
					detail = loc.EditorBadgeDefault()
				}
			}
			insert := opt.value
			if !ctx.inQuotes {
				if sc.isBool && (opt.value == "true" || opt.value == "false") {
					insert = opt.value
				} else if sc.isInt && isDigitsOnly(opt.value) {
					insert = opt.value
				} else {
					insert = strconv.Quote(opt.value)
				}
			}
			items = append(items, editor.Completion{
				Label:         opt.value,
				Detail:        detail,
				Kind:          editor.CompletionConstant,
				Insert:        insert,
				Documentation: formatSchemaDocumentation(sc),
				FilterText:    opt.value,
			})
		}
		return ctx.start, items, true
	}
	return 0, nil, false
}

func isDigitsOnly(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func (a *app) maybeAutoTriggerSettingsCompletion(d *document) {
	if d == nil || d.edit == nil || d.buffer == nil || !a.isSettingsDocument(d) {
		return
	}
	sel := d.edit.Selection()
	if !sel.Empty() {
		return
	}
	off := sel.Head
	if off <= 0 || off > d.buffer.Len() {
		return
	}
	prev := d.buffer.Slice(off-1, off)
	if prev != "\"" && prev != ":" && prev != " " && prev != "." {
		return
	}
	req := editor.CompletionRequest{
		Offset:   off,
		Version:  d.buffer.Version(),
		Explicit: false,
	}
	at, items, ok := a.settingsCompletions(d, req)
	if ok && len(items) > 0 {
		d.edit.ShowCompletions(at, items)
	}
}

func renderEditorCompletions(panel ui.Element, m *editor.CompletionMenu, showKindIcon bool) {
	ct := m.Theme()
	font := m.Font()
	lh := m.LineHeight()
	panel.Style(s.Padding(4), s.MinWidth(240), s.MaxWidth(600))
	items := m.Items()
	rowPadX := float32(6)
	rowGap := float32(8)
	if !showKindIcon {
		rowPadX = 8
		rowGap = 12
	}
	row := s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(rowGap), s.Padding(1, rowPadX), s.Radius(4), s.Height(lh+2),
		s.Checked(s.Background(s.Palette.Selection)),
	)
	const maxRows = 128
	count := min(len(items), maxRows)
	rowH := lh + 2
	viewH := lh*9 + 18
	scroll := ui.NewScrollState()
	rowEls := make([]ui.Element, 0, count)
	ui.ScrollView().TrackScroll(scroll).Style(s.MaxHeight(viewH)).Children(func() {
		for i := range count {
			it := items[i]
			el := m.Item(i).Style(row)
			rowEls = append(rowEls, el)
			el.Children(func() {
				if showKindIcon {
					ui.Text(it.Kind.Icon()).Style(s.Font(font.Family), s.FontSize(font.Size-1), s.TextColor(ct.TokenColor(it.Kind.Token())), s.Width(16))
				}
				ui.Text(it.Label).Style(s.Font(font.Family), s.FontSize(font.Size), s.TextColor(ct.Text), s.NoWrap(true))
				if it.Detail != "" {
					ui.Text(it.Detail).Style(s.FontSize(font.Size-1), s.TextColor(s.Palette.TextMuted), s.NoWrap(true), s.Grow(1), s.TextAlign(s.End))
				}
			})
		}
	})
	sel := m.Selected()
	ui.Watch(sel.Get, func(idx, _ int) {
		if idx < 0 || idx >= len(rowEls) {
			return
		}
		top := float32(idx) * rowH
		bot := top + rowH
		curY := ui.Untrack(scroll.Y)
		if top < curY {
			scroll.ScrollTo(0, top)
		} else if bot > curY+viewH {
			scroll.ScrollTo(0, bot-viewH)
		}
		rowEls[idx].ScrollIntoView(ui.ScrollIntoViewOptions{NearestContainer: true})
	})
	ui.Dynamic(func() {
		idx := sel.Get()
		if idx >= 0 && idx < len(items) && items[idx].Documentation != "" {
			ui.Divider()
			ui.Text(items[idx].Documentation).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.MaxWidth(560), s.Padding(2, rowPadX))
		}
	})
}

// --- Hover documentation for settings.json ---

func (a *app) showSettingsHover(d *document, req editor.HoverRequest) bool {
	scope, ok := a.settingsScopeForDocument(d)
	if !ok || d == nil || d.edit == nil || d.buffer == nil || req.Version != d.buffer.Version() {
		return false
	}
	text := d.buffer.String()
	scan := scanSettingsJSON(text)
	var hit *settingsJSONEntry
	var onValue bool
	for i := range scan.entries {
		e := &scan.entries[i]
		if req.Offset >= e.keyStart && req.Offset < e.keyEnd {
			hit = e
			break
		}
		if e.valStart >= 0 && req.Offset >= e.valStart && req.Offset < e.valEnd {
			hit = e
			onValue = true
			break
		}
	}
	if hit == nil {
		return false
	}
	sc, found := a.settingsSchemaForKey(hit.key)
	if !found {
		return false
	}
	rangeStart, rangeEnd := hit.keyStart, hit.keyEnd
	if onValue && hit.valStart >= 0 {
		rangeStart, rangeEnd = hit.valStart, hit.valEnd
	}

	var valueNote string
	if onValue {
		curVal := hit.valString
		if !hit.valIsString {
			curVal = strings.TrimSpace(hit.valRaw)
		}
		for _, opt := range sc.options {
			if opt.value == curVal && opt.detail != "" {
				valueNote = fmt.Sprintf("%s: %s", opt.value, opt.detail)
				break
			}
		}
	}

	hc := d.ensureHoverController()
	byPointer := hc.isPointerHover(d, req.Offset)
	d.showManagedHover(rangeStart, rangeEnd, "", func() {
		ui.Column().Style(s.MaxWidth(480), s.Gap(6)).Children(func() {
			ui.Row().Style(fixedRow, s.Gap(8)).Children(func() {
				ui.Text(sc.key).Style(s.Font("monospace"), s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(ink))
				if sc.title != "" {
					ui.Text(sc.title).Style(s.FontSize(12), s.TextColor(muted))
				}
			})
			if sc.description != "" {
				ui.Text(sc.description).Selectable().Style(s.FontSize(12), s.LineHeight(1.45), s.TextColor(ink))
			}
			if valueNote != "" {
				ui.Text(valueNote).Style(s.FontSize(12), s.TextColor(muted))
			}
			if sc.initial != "" {
				ui.Text(loc.SettingsDefaultValue(formatDefaultForDisplay(sc))).
					Style(s.FontSize(11), s.Font("monospace"), s.TextColor(muted))
			}
			if sc.hasRange {
				ui.Text(loc.SettingsExpectedRange(strconv.Itoa(sc.minInt), strconv.Itoa(sc.maxInt))).
					Style(s.FontSize(11), s.TextColor(muted))
			} else if len(sc.options) > 0 && len(sc.options) <= 10 {
				vals := make([]string, 0, len(sc.options))
				for _, opt := range sc.options {
					vals = append(vals, opt.value)
				}
				ui.Text(loc.SettingsAllowedValues(strings.Join(vals, ", "))).
					Style(s.FontSize(11), s.TextColor(muted))
			}
			if scope == workspaceScope && sc.userOnly {
				ui.Row().Style(fixedRow, s.Gap(6)).Children(func() {
					icon(confirmWarningIcon, 13).Style(s.TextColor(s.Palette.Warning))
					ui.Text(loc.SettingsUserOnlyNotice()).Style(s.FontSize(11), s.TextColor(muted))
				})
			}
		})
	}, byPointer, false)
	return true
}

// --- Real-time validation diagnostics for settings.json ---

func (a *app) validateSettingsJSON(text string, scope int) []editor.Diagnostic {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return nil
	}
	var diags []editor.Diagnostic
	scan := scanSettingsJSON(text)

	// 1. Trailing commas (very common JSON editing mistake).
	for _, pos := range scan.trailingCommas {
		diags = append(diags, editor.Diagnostic{
			Start:    pos,
			End:      min(pos+1, len(text)),
			Severity: editor.SeverityError,
			Message:  loc.SettingsTrailingComma(),
			Source:   "mte-settings",
		})
	}

	// 2. Overall JSON syntax & root type check.
	var root map[string]json.RawMessage
	if err := json.Unmarshal([]byte(text), &root); err != nil {
		if len(scan.trailingCommas) == 0 {
			start, end := 0, min(1, len(text))
			var synErr *json.SyntaxError
			var typeErr *json.UnmarshalTypeError
			switch {
			case errorsAs(err, &synErr):
				off := int(synErr.Offset)
				if off > 0 {
					off--
				}
				start = clampInt(off, 0, max(0, len(text)-1))
				end = min(start+1, len(text))
				diags = append(diags, editor.Diagnostic{
					Start:    start,
					End:      end,
					Severity: editor.SeverityError,
					Message:  loc.SettingsJSONSyntaxError(synErr.Error()),
					Source:   "mte-settings",
				})
			case errorsAs(err, &typeErr):
				diags = append(diags, editor.Diagnostic{
					Start:    0,
					End:      min(1, len(text)),
					Severity: editor.SeverityError,
					Message:  loc.SettingsRootObject(),
					Source:   "mte-settings",
				})
			default:
				diags = append(diags, editor.Diagnostic{
					Start:    start,
					End:      end,
					Severity: editor.SeverityError,
					Message:  loc.SettingsJSONSyntaxError(err.Error()),
					Source:   "mte-settings",
				})
			}
		}
	} else if root == nil {
		diags = append(diags, editor.Diagnostic{
			Start:    0,
			End:      min(len(text), 4),
			Severity: editor.SeverityError,
			Message:  loc.SettingsRootObject(),
			Source:   "mte-settings",
		})
	}

	// 3. Semantic validation of each top-level key/value entry.
	seen := make(map[string]bool, len(scan.entries))
	for _, e := range scan.entries {
		if e.key == "" {
			continue
		}
		if seen[e.key] {
			diags = append(diags, editor.Diagnostic{
				Start:    e.keyStart,
				End:      e.keyEnd,
				Severity: editor.SeverityWarning,
				Message:  loc.SettingsDuplicateKey(e.key),
				Source:   "mte-settings",
			})
		}
		seen[e.key] = true

		sc, known := a.settingsSchemaForKey(e.key)
		if !known {
			diags = append(diags, editor.Diagnostic{
				Start:    e.keyStart,
				End:      e.keyEnd,
				Severity: editor.SeverityWarning,
				Message:  loc.SettingsUnknownKey(e.key),
				Source:   "mte-settings",
			})
			continue
		}
		if scope == workspaceScope && sc.userOnly {
			diags = append(diags, editor.Diagnostic{
				Start:    e.keyStart,
				End:      e.keyEnd,
				Severity: editor.SeverityWarning,
				Message:  loc.SettingsUserOnlyNotice(),
				Source:   "mte-settings",
			})
		}
		if e.valStart < 0 || e.valEnd <= e.valStart {
			continue
		}
		if msg := a.validateSettingsEntryValue(sc, e); msg != "" {
			diags = append(diags, editor.Diagnostic{
				Start:    e.valStart,
				End:      e.valEnd,
				Severity: editor.SeverityWarning,
				Message:  msg,
				Source:   "mte-settings",
			})
		}
	}
	return diags
}

func errorsAs[T error](err error, target *T) bool {
	if err == nil {
		return false
	}
	if v, ok := err.(T); ok {
		*target = v
		return true
	}
	return false
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func (a *app) validateSettingsEntryValue(sc settingsSchema, e settingsJSONEntry) string {
	raw := strings.TrimSpace(e.valRaw)
	if raw == "" {
		return ""
	}
	// Structured settings validated with their canonical parsers.
	switch sc.key {
	case filesExclude, searchExclude, localHistoryExclude:
		if _, err := settings.ParseExclusions(raw); err != nil {
			return err.Error()
		}
		return ""
	case editorAssociations:
		if _, err := settings.ParseEditorAssociations(raw); err != nil {
			return err.Error()
		}
		return ""
	case lspServers:
		if _, err := settings.ParseLSPServers(raw); err != nil {
			return err.Error()
		}
		return ""
	case formatPrefCommands:
		if _, err := settings.ParseFormatCommands(raw); err != nil {
			return err.Error()
		}
		return ""
	case formatPrefOnSaveExclude:
		if _, err := settings.ParseFormatOnSaveExclude(raw); err != nil {
			return err.Error()
		}
		return ""
	case settings.ColorCustomizations, settings.TokenColorCustomizations:
		var obj map[string]any
		if err := json.Unmarshal([]byte(raw), &obj); err != nil || obj == nil {
			return loc.SettingsInvalidValue()
		}
		return ""
	case snippetTemplates:
		var arr []any
		if err := json.Unmarshal([]byte(raw), &arr); err != nil || arr == nil {
			return loc.SettingsInvalidValue()
		}
		return ""
	}

	// Scalar settings: normalize string / native bool / native int / null for search.maxResults.
	var val string
	switch {
	case e.valIsString:
		val = e.valString
	case sc.isBool && (raw == "true" || raw == "false"):
		val = raw
	case sc.isInt:
		if sc.key == searchMaxResults && raw == "null" {
			return ""
		}
		if n, err := strconv.Atoi(raw); err == nil {
			val = strconv.Itoa(n)
		} else {
			return loc.SettingsInvalidValue()
		}
	default:
		return loc.SettingsInvalidValue()
	}

	if sc.hasRange {
		n, err := strconv.Atoi(val)
		if err != nil || n < sc.minInt || n > sc.maxInt {
			return loc.SettingsExpectedRange(strconv.Itoa(sc.minInt), strconv.Itoa(sc.maxInt))
		}
		return ""
	}

	switch sc.key {
	case colorTheme:
		if val == "system" || val == "light" || val == "dark" || (a != nil && a.prefs != nil && a.prefs.themes != nil && a.prefs.themes.Lookup(val) != nil) {
			return ""
		}
		return loc.SettingsInvalidValue()
	case iconTheme:
		if val == icontheme.BuiltinMaterialID || val == icontheme.BuiltinMinimalID || val == icontheme.BuiltinNoneID {
			return ""
		}
		if a != nil && a.prefs != nil && a.prefs.iconThemes != nil {
			if _, ok := a.prefs.iconThemes.Lookup(val); ok {
				return ""
			}
		}
		return loc.SettingsInvalidValue()
	case defaultLanguage:
		if val == "plain" || (a != nil && a.langs != nil && a.langs.Named(val) != nil) {
			return ""
		}
		return loc.SettingsInvalidValue()
	case terminalDefaultProfile:
		if val == "auto" || isKnownTerminalProfileID(val) {
			return ""
		}
		return loc.SettingsInvalidValue()
	}

	if len(sc.options) > 0 {
		allowed := make([]string, 0, len(sc.options))
		for _, opt := range sc.options {
			if opt.value == val {
				return ""
			}
			allowed = append(allowed, opt.value)
		}
		return loc.SettingsAllowedValues(strings.Join(allowed, ", "))
	}
	return ""
}

func (a *app) applySettingsDiagnostics(d *document) {
	scope, ok := a.settingsScopeForDocument(d)
	if !ok || d == nil || d.edit == nil || d.buffer == nil {
		return
	}
	ver := d.buffer.Version()
	diags := a.validateSettingsJSON(d.buffer.String(), scope)
	d.edit.SetDiagnostics(ver, diags)
}

func (a *app) watchSettingsDiagnostics(d *document) {
	if !a.isSettingsDocument(d) || d == nil || d.edit == nil || d.buffer == nil {
		return
	}
	c := ui.Current()
	a.applySettingsDiagnostics(d)
	var stop func()
	ui.OnCleanup(func() {
		if stop != nil {
			stop()
		}
	})
	lastVer := d.edit.Buffer.Version()
	ui.Watch(d.edit.Version, func(v, _ uint64) {
		if v == lastVer {
			return
		}
		lastVer = v
		if stop != nil {
			stop()
			stop = nil
		}
		stop = c.After(settingsDiagDebounce, func() {
			stop = nil
			if d.edit == nil || d.buffer == nil || !slices.Contains(a.tabs.Peek(), d) {
				return
			}
			a.applySettingsDiagnostics(d)
		})
	})
}
