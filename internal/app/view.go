package app

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// appearance 只在主题或窗口材质变化时重建使用固定色值的控件
type appearance struct {
	theme         int
	dark, vibrant bool
}

// appearance 跟随系统外观、窗口材质和用户选择的主题
func (a *App) appearance() func() appearance {
	c := ui.Current()
	return func() appearance {
		a.preferences.Get()
		return appearance{a.settings.Theme, c.Theme().Dark, c.Vibrancy().Get()}
	}
}

// view 挂载面板，搜索词和列表切换只刷新数据，隐藏时释放整棵内容树
func (a *App) view() {
	c := ui.Current()
	a.applyTheme()
	c.Root().Style(s.Background(func() s.Color {
		if c.Vibrancy().Get() || a.hidden.Get() {
			return s.Transparent
		}
		return paletteFor(c.Theme().Dark).bg
	}))
	ui.Show(func() bool { return !a.hidden.Get() }, func() {
		type filter struct {
			query string
			tab   int
		}
		ui.Watch(func() filter {
			return filter{a.query.Get(), a.tab.Get()}
		}, func(_, _ filter) {
			a.filtered()
		})
		a.keyboard()
		ui.DynamicOn(a.appearance(), func(_ appearance) {
			p := pal()
			ui.DynamicOn(a.form.Get, func(form int) {
				if form == formBar {
					a.barView(p)
				} else {
					a.panelView(p)
				}
			})
			a.promptOverlay(p)
			a.hintDetails(p)
		})
	})
}
