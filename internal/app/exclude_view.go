package app

import (
	"strings"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mte/internal/loc"
)

var (
	exclusionEditIcon = glyph(`<path d="M4 16 16 4a2.8 2.8 0 0 1 4 4L8 20l-5 1 1-5Zm10-10 4 4"/>`)
	exclusionTool     = s.Of(s.Width(23), s.Height(22), s.Opacity(0), s.GroupHover(s.Opacity(1)), s.GroupFocusWithin(s.Opacity(1)))
)

func (a *app) exclusionEditor(scope int, key string) {
	rules := a.prefs.patternsFor(scope, key)
	patterns := orderedPatterns(rules)
	// nil is the list, a pointer to an empty name adds a new pattern.
	editing := ui.NewSignal[*string](nil)
	ui.DynamicOn(editing.Get, func(current *string) {
		cancel := func() { editing.Set(nil) }
		ui.Column().Style(s.Width(s.Fill), s.NoShrink(true)).Children(func() {
			for _, pattern := range patterns {
				if current != nil && *current == pattern {
					a.exclusionInput(scope, key, pattern, rules, cancel)
					continue
				}
				ui.Row().Group().Style(fixedRow, s.Width(s.Fill), s.Height(25), s.PaddingX(5), s.Gap(3),
					s.Hover(s.Background(hover)), s.FocusWithin(s.Background(hover))).Children(func() {
					label := ui.Text(pattern).Style(single, flex, s.Font("monospace"), s.FontSize(13)).Tooltip(pattern)
					if key == filesExclude && pattern == gitMetadata {
						label.Tooltip(loc.ExcludeFixed())
						icon(lockIcon, 14).Style(s.TextColor(muted), s.MarginRight(5)).Tooltip(loc.ExcludeFixed())
						return
					}
					if !validExclusion(pattern) {
						label.Style(s.TextColor(red)).Tooltip(loc.ExcludeInvalid())
					}
					iconButton(exclusionEditIcon, loc.ExcludeEdit(pattern), func() { editing.Set(&pattern) }).Style(exclusionTool)
					iconButton(closeIcon, loc.ExcludeRemove(pattern), func() { a.editPattern(scope, key, pattern, "") }).Style(exclusionTool)
				})
			}
			if current == nil {
				ui.Row().Style(fixedRow, s.PaddingTop(6)).Children(func() {
					ui.PrimaryButton(loc.ExcludeAdd()).Style(s.Height(26), s.Radius(3), s.PaddingX(10)).
						OnClick(func() { editing.Set(new(string)) })
				})
			} else if *current == "" {
				a.exclusionInput(scope, key, "", rules, cancel)
			}
		})
	})
}

func (a *app) exclusionInput(scope int, key, previous string, rules map[string]bool, cancel func()) {
	text, problem := ui.NewSignal(previous), ui.NewSignal("")
	apply := func() {
		next := strings.TrimSpace(text.Peek())
		switch {
		case next == "" || !validExclusion(next):
			problem.Set(loc.ExcludeInvalid())
		case next == previous:
			cancel()
		case rules[next]:
			problem.Set(loc.ExcludeDuplicate())
		default:
			a.editPattern(scope, key, previous, next)
		}
	}
	ui.Row().Style(fixedRow, s.Width(s.Fill), s.PaddingY(3), s.Gap(6)).OnShortcut(0, ui.KeyEscape, cancel).Children(func() {
		in := ui.TextInputBase(text).Placeholder(loc.ExcludeExample()).OnSubmit(apply).OnChange(func() { problem.Set("") })
		in.Label(loc.ExcludeInput()).Error(problem).FocusRing(false).Style(pickInput, flex, s.Width(0), s.Radius(2), s.Font("monospace"),
			s.When(func() bool { return problem.Get() != "" }, s.BorderColor(red)))
		in.SetTextSelection(0, utf8.RuneCountInString(previous)).Focus()
		in.ScrollIntoView(ui.ScrollIntoViewOptions{NearestContainer: true})
		ui.PrimaryButton(loc.ExcludeApply()).Style(s.Height(25), s.PaddingX(10), s.Radius(3)).OnClick(apply)
		ui.Button(loc.Cancel()).Style(s.Height(25), s.PaddingX(10), s.Radius(3)).OnClick(cancel)
	})
	ui.Show(func() bool { return problem.Get() != "" }, func() {
		ui.Text(problem).Role(ui.RoleAlert).Style(small, s.TextColor(red)).ScrollIntoView(ui.ScrollIntoViewOptions{NearestContainer: true})
	})
}
