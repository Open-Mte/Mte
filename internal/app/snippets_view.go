package app

import (
	"encoding/json"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mte/internal/loc"
)

func snippetModeName(mode string) string {
	if mode == "*" {
		return loc.SnippetAll()
	}
	return preferenceName(mode)
}

func (a *app) snippetEditor(scope int) {
	templates, ok := a.prefs.customSnippets(scope)
	if !ok {
		ui.Text(loc.SnippetInvalid()).Role(ui.RoleAlert).Style(small, s.TextColor(red))
		return
	}
	save := func(next []snippetTemplate) {
		value := ""
		if len(next) > 0 {
			data, _ := json.Marshal(next)
			value = string(data)
		}
		a.changePreference(scope, snippetTemplates, value)
	}
	editing := ui.NewSignal(-1)
	ui.DynamicOn(editing.Get, func(index int) {
		for i, tmpl := range templates {
			if index == i {
				continue
			}
			ui.Row().Group().Style(fixedRow, s.Height(26), s.Gap(6), s.PaddingX(4), a.themeStyle(tpHoverBG)).Children(func() {
				ui.Text(tmpl.Prefix).Style(single, s.Font("monospace"), s.MaxWidth(s.Percent(40)))
				ui.Text(snippetModeName(tmpl.Language)).Style(small, single, flex)
				if index < 0 {
					iconButton(exclusionEditIcon, loc.SnippetEdit(tmpl.Prefix), func() { editing.Set(i) }).Style(exclusionTool)
					iconButton(closeIcon, loc.SnippetRemove(tmpl.Prefix), func() {
						save(slices.Delete(slices.Clone(templates), i, i+1))
					}).Style(exclusionTool)
				}
			})
		}
		if index < 0 {
			ui.Row().Style(fixedRow).Children(func() {
				ui.PrimaryButton(loc.SnippetAdd()).Style(s.Height(26), s.PaddingX(10), s.Radius(3)).OnClick(func() {
					editing.Set(len(templates))
				})
			})
			return
		}
		initial := snippetTemplate{Language: "*"}
		if index < len(templates) {
			initial = templates[index]
		} else if d := ui.Untrack(a.current); d != nil && d.edit != nil {
			initial.Language = snippetLanguage(d.edit.Buffer.Language())
		}
		cancel := func() { editing.Set(-1) }
		mode, prefix := ui.NewSignal(initial.Language), ui.NewSignal(initial.Prefix)
		body, problem := ui.NewSignal(initial.Body), ui.NewSignal("")
		apply := func() {
			tmpl := snippetTemplate{mode.Peek(), strings.TrimSpace(prefix.Peek()), body.Peek()}
			if !tmpl.validPrefix() {
				problem.Set(loc.SnippetBadPrefix())
				return
			}
			if !tmpl.validBody() {
				problem.Set(loc.SnippetBadBody())
				return
			}
			for i, other := range templates {
				if index != i && other.Language == tmpl.Language && other.Prefix == tmpl.Prefix {
					problem.Set(loc.SnippetDuplicate())
					return
				}
			}
			next := slices.Replace(slices.Clone(templates), index, min(index+1, len(templates)), tmpl)
			cancel()
			save(next)
		}
		form := ui.Column().Style(s.Width(s.Fill), s.NoShrink(true), s.Gap(7)).OnShortcut(0, ui.KeyEscape, cancel)
		form.Children(func() {
			ui.Row().Style(fixedRow, s.Gap(8)).Children(func() {
				in := ui.TextInputBase(prefix).Placeholder(loc.SnippetPrefix())
				in.Label(loc.SnippetPrefix()).Style(a.themeStyle(tpPickInput), flex, s.Width(0), s.Radius(3)).Focus()
				ui.SelectNamed(mode, append([]string{"*"}, languageOptions(a.registry())...), snippetModeName).
					Label(loc.StatusLanguage()).Style(s.Width(156), s.Height(26))
			})
			ui.TextArea(body).Lines(3, 6).Placeholder("print(${1:value})$0").Label(loc.SnippetBody()).
				Style(s.Width(s.Fill), s.Font("monospace"), s.FontSize(13), a.themeStyle(tpPlaceholder))
			ui.Text(problem).Role(ui.RoleAlert).Style(small, s.TextColor(red)).Hidden(func() bool { return problem.Get() == "" })
			ui.Row().Style(fixedRow, s.Gap(6)).Children(func() {
				ui.PrimaryButton(loc.Save()).Style(s.Height(26), s.PaddingX(10), s.Radius(3)).OnClick(apply)
				ui.Button(loc.Cancel()).Style(s.Height(26), s.PaddingX(10), s.Radius(3)).OnClick(cancel)
			})
		})
		form.ScrollIntoView(ui.ScrollIntoViewOptions{NearestContainer: true})
	})
}
