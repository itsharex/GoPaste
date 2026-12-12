package app

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"gopaste/internal/locales"
	"gopaste/internal/types"
)

// promptState 保存列表表单或文本草稿及其校验结果
type promptState struct {
	title  func() string
	label  func() string
	value  string
	okText func() string
	err    *ui.Signal[string]
	tab    *types.Tab
	draft  *textDraft
}

// promptOverlay 在两种面板和主题中显示编辑表单，取消时丢弃草稿
func (a *App) promptOverlay(p palette) {
	c := ui.Current()
	ui.DynamicOn(a.prompt.Get, func(ps *promptState) {
		if ps == nil {
			return
		}
		ui.Overlay(func() {
			back := ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Background(s.RGBA(0, 0, 0, 0.12))).Focusable().OverlayShortcut(0, ui.KeyEscape, func() { a.prompt.Set(nil) })
			back.Children(func() {
				card := ui.Column().Key(ps).Style(s.Width(func() float32 { return min(420, c.Size().Get().Width-24) }), s.MaxHeight(func() float32 { return c.Size().Get().Height - 16 }), s.Padding(16), s.Gap(11), s.Radius(12), s.Background(p.surface), s.BorderWidth(1), s.BorderColor(p.border))
				card.Style(s.Shadow(s.BoxShadow{Y: 12, Blur: 34, Color: p.shadow}))
				a.themeSurface(card, p.surface)
				if a.settings.Theme == themeGlass {
					card.Style(s.BorderColor(s.Transparent))
				}
				if ps.draft != nil {
					card.Style(s.Width(func() float32 { return min(640, c.Size().Get().Width-24) }), s.Height(func() float32 { return min(460, c.Size().Get().Height-16) }))
					card.OverlayShortcut(ui.Cmd, ui.KeyS, a.acceptPrompt)
				}
				card.Children(func() {
					if ps.draft != nil {
						a.textEditor(p, ps.draft)
					} else {
						a.tabForm(p, ps)
					}
					ui.Show(func() bool { return ps.err.Get() != "" }, func() {
						ui.Text(ps.err).Style(s.FontSize(11), s.TextColor(p.danger))
					})
					ui.Row().Style(s.Gap(7), s.Justify(s.End), s.Align(s.Center)).Children(func() {
						if ps.draft != nil {
							ps.draft.formatButtons(p)
							ui.Spacer()
						}
						a.themeButton(locales.Cancel()).OnClick(func() {
							a.prompt.Set(nil)
						})
						ui.PrimaryButton(ps.okText()).OnClick(func() {
							a.acceptPrompt()
						})
					})
				})
			})
		})
	})
}

// tabForm 显示可滚动的列表名称与智能规则表单
func (a *App) tabForm(p palette, ps *promptState) {
	c := ui.Current()
	ui.Text(ps.title()).Style(s.FontSize(13), s.FontWeight(s.Bold), s.TextColor(p.text))
	ui.ScrollView().Style(s.Shrink(1), s.MaxHeight(func() float32 { return c.Size().Get().Height - 126 })).Children(func() {
		ui.Column().Style(s.Gap(8)).Children(func() {
			ui.Text(ps.label()).Style(s.FontSize(11), s.TextColor(p.muted))
			name := ui.NewSignal(ps.value)
			a.themeTextInput(name).OnChange(func() { ps.value = name.Peek() }).OnSubmit(a.acceptPrompt).Label(locales.InputLabel(ps.label())).AutoFocus()
			if ps.tab.Smart {
				a.listRules(ps)
			}
		})
	})
}

// acceptPrompt 校验并保存表单内容，校验失败时保留表单
func (a *App) acceptPrompt() {
	ps := a.prompt.Peek()
	if ps == nil {
		return
	}
	var err error
	if ps.draft != nil {
		err = a.saveText(ps.draft)
	} else {
		err = a.saveTab(*ps.tab, ps.value)
	}
	if err != nil {
		ps.err.Set(err.Error())
		return
	}
	a.prompt.Set(nil)
}
