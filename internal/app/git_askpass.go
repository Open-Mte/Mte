package app

import (
	"context"
	"strings"
	"sync"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mte/internal/gitview"
	"mte/internal/loc"
)

type gitAskpassReply struct {
	value string
	ok    bool
}

type gitAskpassPrompt struct {
	req   gitview.AskpassRequest
	reply chan gitAskpassReply
	once  sync.Once
}

func newGitAskpassPrompt(req gitview.AskpassRequest) *gitAskpassPrompt {
	return &gitAskpassPrompt{
		req:   req,
		reply: make(chan gitAskpassReply, 1),
	}
}

func (p *gitAskpassPrompt) respond(value string, ok bool) {
	p.once.Do(func() {
		p.reply <- gitAskpassReply{value: value, ok: ok}
	})
}

func (a *app) cancelGitAskpass() {
	if p := a.scm.askpass.Peek(); p != nil {
		a.scm.askpass.Set(nil)
		p.respond("", false)
	}
}

func (a *app) gitAskpassContext(c *ui.Context, ctx context.Context) context.Context {
	if a.pref(gitIntegratedAskPass) == "false" {
		return gitview.WithoutIntegratedAskpass(ctx)
	}
	return gitview.WithAskpass(ctx, func(promptCtx context.Context, req gitview.AskpassRequest) (string, bool) {
		return a.promptGitAskpass(c, promptCtx, req)
	})
}

func (a *app) promptGitAskpass(c *ui.Context, ctx context.Context, req gitview.AskpassRequest) (string, bool) {
	if ctx.Err() != nil {
		return "", false
	}
	p := newGitAskpassPrompt(req)
	c.Post(func() {
		if ctx.Err() != nil {
			p.respond("", false)
			return
		}
		if prev := a.scm.askpass.Peek(); prev != nil {
			prev.respond("", false)
		}
		a.scm.askpass.Set(p)
	})
	select {
	case res := <-p.reply:
		return res.value, res.ok
	case <-ctx.Done():
		c.Post(func() {
			if a.scm.askpass.Peek() == p {
				a.scm.askpass.Set(nil)
			}
		})
		return "", false
	}
}

// syncWithCachedAskpass reuses credentials entered during Pull once for the
// immediately following Push within the same Sync action, without caching
// failed attempts or persisting secrets.
func syncWithCachedAskpass(a *app, c *ui.Context, pull, push gitCommand) gitCommand {
	if a.pref(gitIntegratedAskPass) == "false" {
		return func(ctx context.Context, root string) error {
			if err := pull(ctx, root); err != nil {
				return err
			}
			return push(ctx, root)
		}
	}
	return func(ctx context.Context, root string) error {
		var mu sync.Mutex
		answered := make(map[string]string)
		pullCtx := gitview.WithAskpass(ctx, func(promptCtx context.Context, req gitview.AskpassRequest) (string, bool) {
			val, ok := a.promptGitAskpass(c, promptCtx, req)
			if ok && req.Kind != gitview.AskpassConfirm {
				mu.Lock()
				answered[req.Prompt] = val
				mu.Unlock()
			}
			return val, ok
		})
		if err := pull(pullCtx, root); err != nil {
			return err
		}
		pushCtx := gitview.WithAskpass(ctx, func(promptCtx context.Context, req gitview.AskpassRequest) (string, bool) {
			if req.Kind != gitview.AskpassConfirm {
				mu.Lock()
				val, hit := answered[req.Prompt]
				if hit {
					delete(answered, req.Prompt)
				}
				mu.Unlock()
				if hit {
					return val, true
				}
			}
			return a.promptGitAskpass(c, promptCtx, req)
		})
		return push(pushCtx, root)
	}
}

func askpassHeading(req gitview.AskpassRequest) (title, detail, placeholder string) {
	switch req.Kind {
	case gitview.AskpassConfirm:
		if req.Host != "" && req.Fingerprint != "" {
			title = loc.GitAskpassHostTitle(req.Host, req.Fingerprint)
			detail = loc.GitAskpassContinueConnecting()
		} else {
			title = loc.GitAskpassTitle()
			detail = req.Prompt
			if detail == "" {
				detail = loc.GitAskpassContinueConnecting()
			}
		}
	case gitview.AskpassSecret:
		if req.KeyPath != "" {
			title = loc.GitAskpassPassphraseFile(req.KeyPath)
			placeholder = loc.GitAskpassPassphrase()
		} else if strings.Contains(strings.ToLower(req.Prompt), "passphrase") {
			title = loc.GitAskpassPassphrase()
			placeholder = loc.GitAskpassPassphrase()
		} else {
			title = loc.GitAskpassTitle()
			placeholder = req.Prompt
		}
		if req.Prompt != "" && req.Prompt != title {
			detail = req.Prompt
		}
	default:
		title = loc.GitAskpassTitle()
		placeholder = req.Prompt
		if req.Prompt != "" && req.Prompt != title {
			detail = req.Prompt
		}
	}
	return title, detail, placeholder
}

func (a *app) gitAskpassDialog() {
	bar := ui.Current().TitleBar()
	ui.DynamicOn(a.scm.askpass.Get, func(p *gitAskpassPrompt) {
		if p == nil {
			return
		}
		finish := func(value string, ok bool) {
			if a.scm.askpass.Peek() == p {
				a.scm.askpass.Set(nil)
			}
			p.respond(value, ok)
		}
		cancel := func() { finish("", false) }

		// Match VS Code's ignoreFocusOut: true so accidental backdrop clicks
		// never abort an in-progress remote Git operation.
		visible := ui.NewSignal(true)
		ui.Watch(visible.Get, func(on, _ bool) {
			if !on && a.scm.askpass.Peek() == p {
				visible.Set(true)
			}
		})

		title, detail, placeholder := askpassHeading(p.req)
		ui.DialogBase(visible, func(back, panel ui.Element) {
			back.Style(s.Justify(s.Start), s.Align(s.Center), s.Padding(0, 12, 10, 12),
				s.PaddingTop(func() float32 { return max(38, bar.Get().Height) + 6 }))
			panel.Role(ui.RoleAlertDialog).Label(title).
				OverlayShortcut(0, ui.KeyEscape, cancel).
				Style(pickPanel)
			ui.Column().Style(s.Width(s.Fill), s.Padding(10, 12), s.Gap(8), s.FontSize(13), s.TextColor(ink)).Children(func() {
				ui.Row().Style(fixedRow, s.Gap(8)).Children(func() {
					ui.Text(title).Style(flex, single, s.FontWeight(s.Semibold), s.TextColor(pickStrong))
					iconButton(confirmCloseIcon, loc.CloseDialog(), cancel).Style(s.Width(22), s.Height(22)).TabStop(false)
				})
				if detail != "" {
					ui.Text(detail).Style(s.Width(s.Fill), s.FontSize(12), s.LineHeight(1.45), s.TextColor(pickMuted))
				}
				if p.req.Kind == gitview.AskpassConfirm {
					renderAskpassConfirm(panel, finish)
					return
				}
				value := ui.NewSignal("")
				input := ui.TextInputBase(value).
					Password(p.req.Kind == gitview.AskpassSecret).
					Placeholder(placeholder).
					OnSubmit(func() { finish(value.Peek(), true) })
				input.Label(title).Style(pickInput).FocusRing(false).Focus()
				ui.Row().Style(fixedRow, s.Gap(8), s.PaddingTop(2)).Children(func() {
					ui.Text(loc.GitAskpassHint()).Style(flex, single, s.FontSize(11), s.TextColor(pickMuted))
					ui.ButtonBase().Label(loc.Cancel()).OnClick(cancel).
						Style(s.Height(25), s.PaddingX(10), s.Radius(4), s.FontSize(12),
							s.Background(themed("#e5e5e5", "#313131")), s.TextColor(ink),
							s.Hover(s.Background(themed("#d6d6d6", "#3d3d3d")))).
						Children(func() { ui.Text(loc.Cancel()).Style(single) })
					ui.ButtonBase().Label(loc.GitOk()).OnClick(func() { finish(value.Peek(), true) }).
						Style(s.Height(25), s.PaddingX(12), s.Radius(4), s.FontSize(12),
							s.Background(blue), s.TextColor(s.Palette.AccentText),
							s.Hover(s.Background(themed("#0258a8", "#026ec1")))).
						Children(func() { ui.Text(loc.GitOk()).Style(single) })
				})
			})
		})
	})
}

func renderAskpassConfirm(panel ui.Element, finish func(string, bool)) {
	type confirmChoice struct {
		id, label string
	}
	choices := []confirmChoice{
		{id: "yes", label: loc.GitYes()},
		{id: "no", label: loc.GitNo()},
	}
	selected := ui.NewSignal(0)
	buttons := make([]ui.Element, len(choices))
	visible := ui.FocusOptions{FocusVisible: true}
	step := func(delta int) {
		next := (selected.Peek() + delta + len(choices)) % len(choices)
		selected.Set(next)
		buttons[next].Focus(visible)
	}
	panel.OnShortcut(0, ui.KeyUp, func() { step(-1) }).
		OnShortcut(0, ui.KeyDown, func() { step(1) })
	ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
		for i, ch := range choices {
			isSelected := func() bool { return selected.Get() == i }
			btn := ui.ButtonBase().Label(ch.label).
				OnFocus(func(focused bool) {
					if focused {
						selected.Set(i)
					}
				}).
				OnClick(func() { finish(ch.id, true) }).
				Style(pickRow, s.Width(s.Fill), s.Height(28), s.Justify(s.Start),
					s.When(isSelected, s.Background(pickSelected), s.TextColor(pickStrong))).
				Children(func() {
					ui.Text(ch.label).Style(single, s.FontSize(13))
					ui.Box().Style(flex)
					ui.Text(ch.id).Style(single, s.FontSize(11), s.TextColor(pickMuted))
				})
			buttons[i] = btn
			if i == 0 {
				btn.Focus(visible)
			}
		}
	})
	ui.Text(loc.GitAskpassHint()).Style(s.Width(s.Fill), s.FontSize(11), s.TextColor(pickMuted))
}
