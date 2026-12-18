package app

import (
	"strings"
	"time"

	"github.com/egoist/mygo/plugins/glass"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"gopaste/internal/locales"
	"gopaste/internal/store"
)

// panelView 按主题显示记录面板并让整块玻璃顶栏悬浮于滚动列表上方
func (a *App) panelView(p palette) {
	c := ui.Current()
	bg := p.bg
	radius := float32(14)
	if a.settings.Theme == themeGlass {
		radius = 20
		if c.Vibrancy().Peek() {
			bg = p.bg.Alpha(0.92)
		}
	} else if c.Vibrancy().Peek() {
		bg = p.bg.Alpha(0.9)
	}
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Radius(radius), style.Overflow(style.Clip), style.Background(bg)).Children(func() {
		ui.DynamicOn(a.preview.Get, func(preview bool) {
			if a.settings.Theme == themeGlass && !preview {
				ui.Box().Style(style.Grow(1)).Children(func() {
					a.listPane(p)
					ui.Box().Style(style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Height(glassHeaderHeight+10)).PassThrough(true).Material(glass.ScrollEdge{Background: p.bg})
					ui.Column().Style(style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0)).PassThrough(true).Children(func() { a.panelHeader(p) })
				})
				return
			}
			a.panelHeader(p)
			if preview {
				a.previewPane(p)
			} else {
				a.listPane(p)
			}
		})
		a.statusRow(p)
	})
}

// panelHeader 按主题将搜索与列表分组绘制为普通或中性玻璃顶栏
func (a *App) panelHeader(p palette) {
	header := ui.Column()
	if a.settings.Theme == themeGlass {
		header.Style(style.Height(glassHeaderHeight)).PassThrough(true).Material(glass.Glass{})
	} else {
		header.Style(style.Background(p.chrome))
	}
	header.Children(func() {
		a.headerRow(p, false)
		a.tabsRow(p)
		if a.settings.Theme != themeGlass {
			hairline(p)
		}
	})
}

// headerRow 显示搜索框与设置菜单并让顶部留白支持保留键盘焦点的窗口拖动
func (a *App) headerRow(p palette, compact bool) {
	row := ui.Row().Style(style.Padding(11, 12), style.Gap(7), style.Align(style.Center))
	if a.settings.Theme == themeGlass {
		row.PassThrough(true)
		if !compact {
			row.Style(style.Padding(14, 14, 10))
		}
	}
	row.Children(func() {
		ui.Box().Style(style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Height(10)).DragWindow().KeepFocus()
		a.searchBox(p, compact)
		a.settingsButton(p)
	})
}

// settingsButton 为两种主题和布局提供设置分类、形态切换与暂停记录菜单
func (a *App) settingsButton(p palette) {
	button := ui.ButtonBase().Style(style.Width(30), style.Height(30), style.Radius(8), style.Cursor(style.CursorPointer)).
		Label(locales.Settings()).Tooltip(locales.Settings())
	button.Style(style.Hover(style.Background(p.hover)))
	button.Children(func() {
		ui.Icon(icoGear).Style(style.Width(18), style.Height(18), style.TextColor(p.muted))
	})
	button.Menu(func(m *ui.Menu) {
		for _, page := range []struct{ id, title string }{
			{"general", locales.Appearance()},
			{"shortcuts", locales.Shortcuts()},
			{"about", locales.About()},
		} {
			m.Item(page.title).OnClick(func() {
				a.settingsPage.Set(page.id)
				a.later(a.openSettings)
			})
		}
		m.Separator()
		form, label := formBar, locales.SwitchToBar()
		if a.form.Peek() == formBar {
			form, label = formPanel, locales.SwitchToPointer()
		}
		m.Item(label).OnClick(func() {
			a.later(func() { a.setForm(form) })
		})
		m.Submenu(locales.PauseRecording(), a.pauseMenu).Subtitle(a.pauseSummary())
	})
}

// searchBox 绘制自动聚焦且保持中性边框的搜索框并处理搜索、删除、预览、粘贴与长条导航
func (a *App) searchBox(p palette, compact bool) {
	c := ui.Current()
	box := ui.Row().Style(style.Gap(6), style.Align(style.Center), style.Radius(8), style.Padding(0, 8), style.Background(p.surface))
	box.Style(style.BorderWidth(1), style.BorderColor(p.border))
	if compact {
		box.Style(style.Size(240, 30))
	} else {
		box.Style(style.Grow(1), style.Height(32))
	}
	if a.settings.Theme == themeGlass {
		box.Style(style.Radius(10), style.Background(p.control), style.BorderColor(p.hair))
		if !compact {
			box.Style(style.Height(38))
		}
	}
	box.Children(func() {
		ui.Icon(icoSearch).Style(style.Width(13), style.Height(13), style.TextColor(p.faint))
		field := ui.TextInputBase(a.query).Placeholder(locales.SearchClipboard())
		field.OnTextKey(func(k ui.TextKey) bool {
			if a.recording.Peek() != "" || a.prompt.Peek() != nil {
				return false
			}
			// 输入法确认与文本编辑由输入框处理，只接管已配置的提交组合键
			if k.Key == ui.KeyEnter {
				if mods, key := a.shortcutKeys("pasteAs"); key == k.Key && mods == k.Mods {
					a.openPasteAs()
					return true
				}
				if mods, key := a.shortcutKeys("paste"); key == k.Key && mods == k.Mods {
					a.pasteSelected(false)
					return true
				}
			}
			if k.Text() != "" {
				return false
			}
			if mods, key := a.shortcutKeys("delete"); k.Key == key && k.Mods == mods {
				if rec := a.selected(); rec != nil {
					a.later(func() { a.remove(rec) })
				}
				return true
			}
			if !compact || k.Mods != 0 || a.preview.Peek() {
				return false
			}
			size := c.Size().Get()
			switch k.Key {
			case ui.KeyLeft:
				a.moveSel(-1, size.Width, size.Height)
			case ui.KeyRight:
				a.moveSel(1, size.Width, size.Height)
			default:
				return false
			}
			return true
		})
		field.OnChange(func() {
			mods, key := a.shortcutKeys("preview")
			if a.query.Peek() == " " && mods == 0 && key == ui.KeySpace && c.Modifiers() == 0 {
				a.query.Set("")
				a.openPreview()
				return
			}
			a.resetSelection()
		})
		field.Style(style.Grow(1), style.FontSize(12.5)).Ref(&a.search).AutoFocus().Label(locales.SearchClipboard())
		ui.Show(func() bool { return a.query.Get() != "" }, func() {
			clear := ui.Row().Style(style.Size(16, 16), style.Radius(8), style.Cursor(style.CursorPointer), style.Align(style.Center), style.Justify(style.Center), style.Hover(style.Background(p.border))).Focusable()
			clear.Tooltip(locales.Clear())
			clear.Children(func() { ui.Icon(icoClose).Style(style.Size(9, 9), style.TextColor(p.muted)) })
			clear.OnClick(func() { a.query.Set(""); a.resetSelection(); a.search.Focus() })
		})
	})
}

// tabsRow 显示列表分组与新增入口，切换分组时保留输入焦点与滚动区域外的对称留白
func (a *App) tabsRow(p palette) {
	scroll := ui.ScrollView().Style(style.Direction(style.Horizontal), style.Overflow(style.ScrollX), style.Height(32), style.Margin(0, 8), style.Gap(4))
	if a.settings.Theme == themeGlass {
		scroll.Style(style.Height(40), style.Margin(0, 14), style.Padding(0, 0, 10))
	}
	scroll.Children(func() { a.tabButtons(p, false) })
}

// tabButtons 在两种面板共用列表操作和选中反馈，切换时保留搜索焦点
func (a *App) tabButtons(p palette, compact bool) {
	gap, size := float32(4), float32(11.5)
	if compact {
		gap, size = 3, 11
	}
	ui.Row().Style(style.Gap(gap), style.Align(style.Center)).Children(func() {
		ui.DynamicOn(a.preferences.Get, func(_ int) {
			for i, tab := range a.tabs() {
				chip := ui.Row().Key(tab.ID).Focusable().KeepFocus()
				if compact {
					chip.Style(style.Padding(3, 8), style.Radius(6))
				} else if a.settings.Theme == themeGlass {
					chip.Style(style.Height(28), style.Padding(4, 11), style.Radius(8), style.Gap(5))
				} else {
					chip.Style(style.Padding(4, 9), style.Radius(7), style.Gap(5))
				}
				active := func() bool { return i == a.tab.Get() }
				chip.Style(style.Cursor(style.CursorPointer), style.Dynamic(func() style.Attr {
					if active() {
						return style.Background(p.accentSoft)
					}
					return style.Hover(style.Background(p.hover))
				}))
				chip.Children(func() {
					ui.Text(tab.Name).Style(style.FontSize(size), style.TextColor(p.muted), style.When(active, style.TextColor(p.accent), style.FontWeight(style.Bold)))
				})
				chip.OnClick(func() { a.tab.Set(i); a.resetSelection() })
				a.listDropTarget(chip, p, tab)
				if tab.ID != "all" {
					chip.ContextMenu(func(m *ui.Menu) { a.tabMenu(m, tab) })
				}
			}
		})
		a.addTabButton(p)
	})
}

// addTabButton 显示两种面板共用的普通列表与智能列表创建入口
func (a *App) addTabButton(p palette) {
	plus := ui.Row().Style(style.Padding(4, 7), style.Radius(7), style.Cursor(style.CursorPointer)).Focusable()
	plus.Label(locales.AddList()).Tooltip(locales.AddList())
	plus.Style(style.Hover(style.Background(p.hover)))
	plus.Children(func() {
		ui.Icon(icoPlus).Style(style.Width(12), style.Height(12), style.TextColor(p.faint))
	})
	plus.Menu(func(m *ui.Menu) {
		m.Item(locales.ManualList()).OnClick(func() {
			a.later(func() { a.newTab(false) })
		})
		m.Item(locales.SmartList()).OnClick(func() {
			a.later(func() { a.newTab(true) })
		})
	})
}

// listPane 保持滚动偏移展示虚拟记录列表，独立布局空状态并避开悬浮玻璃顶栏
func (a *App) listPane(p palette) {
	ui.Column().Style(style.Grow(1), style.MinHeight(0)).Children(func() {
		selected := ui.NewSelector(a.sel)
		list := ui.List(a.vis, func(item store.RecordRef) string { return item.ID }, func(_ store.RecordRef, row ui.ListRow) {
			// 记录保留原有标识但位置改变时，重新绑定索引和选择事件
			ui.DynamicOn(row.Index, func(i int) { a.panelRow(a.recordAt(i), i, selected) })
		}).RowHeight(a.panelRowHeight()).KeepOffset(true).Style(style.Grow(1), style.Padding(panelListPadding, 7), style.Gap(panelRowGap))
		a.list = list
		ui.OnCleanup(func() {
			if a.list == list {
				a.list = nil
			}
		})
		list.TrackScroll(a.listScroll)
		var top float32
		if a.settings.Theme == themeGlass {
			top = glassHeaderHeight
			list.Style(style.Padding(glassHeaderHeight+panelListPadding, 10, panelListPadding)).ScrollbarInsets(style.Pad(glassHeaderHeight, 0, 0))
		}
		// 异步搜索结束时由普通容器重新布局提示，避免虚拟列表的空状态子节点尺寸未更新
		ui.Show(func() bool { return len(a.vis.Get()) == 0 && !a.searching.Get() }, func() {
			ui.Box().Style(style.Position(style.Absolute), style.Top(top), style.Left(0), style.Right(0), style.Bottom(0)).
				PassThrough(true).Children(func() { a.emptyState(p) })
		})
	})
}

// emptyState 显示当前列表或搜索结果为空时的提示
func (a *App) emptyState(p palette) {
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Center), style.Justify(style.Center), style.Gap(8), style.Padding(24)).Children(func() {
		ui.Icon(icoClipboard).Style(style.Width(26), style.Height(26), style.TextColor(p.faint))
		ui.Text(func() string { a.query.Get(); a.tab.Get(); return a.emptyTitle() }).Style(style.FontSize(12.5), style.TextColor(p.muted))
		ui.Show(func() bool { return a.query.Get() != "" }, func() {
			ui.Text(locales.EmptySearchHint()).Style(style.FontSize(11), style.TextColor(p.faint))
		}, func() {
			ui.Show(func() bool { return a.tab.Get() == 0 }, func() { ui.Text(locales.EmptyHistoryHint()).Style(style.FontSize(11), style.TextColor(p.faint)) })
		})
	})
}

// emptyTitle 按当前搜索条件返回空状态标题
func (a *App) emptyTitle() string {
	if a.query.Peek() != "" {
		return locales.SearchNotFound(a.query.Peek())
	}
	return locales.EmptyHistory()
}

// statusRow 显示列表数量、操作反馈与权限状态
func (a *App) statusRow(p palette) {
	c := ui.Current()
	ui.Watch(a.hintUntil.Get, func(until, _ time.Time) {
		if !until.IsZero() {
			ui.OnCleanup(c.After(time.Until(until), func() { a.hintFlash.Set(""); a.hintUntil.Set(time.Time{}) }))
		}
	})
	row := ui.Row().Style(style.Height(statusHeight), style.Padding(0, 12), style.Gap(10), style.Align(style.Center), style.BorderWidth(1, 0, 0, 0), style.BorderColor(p.hair))
	row.Children(func() {
		ui.Text(func() string { return locales.RecordsCount(len(a.vis.Get())) }).Style(style.FontSize(10.5), style.TextColor(p.faint), style.SingleLine(true), style.NoShrink(true))
		ui.DynamicOn(a.hintFlash.Get, func(msg string) {
			if msg == "" {
				return
			}
			ui.Text("·").Style(style.FontSize(10.5), style.TextColor(p.faint))
			summary, _, _ := strings.Cut(msg, "\n")
			ui.Text(summary).Style(style.FontSize(10.5), style.TextColor(p.muted), style.SingleLine(true), style.Shrink(1), style.Cursor(style.CursorPointer)).Focusable().KeepFocus().Tooltip(locales.ViewDetails()).OnClick(func() { a.hintOpen.Set(true) })
		})
		ui.Spacer()
		ui.Show(func() bool { a.preferences.Get(); return a.settings.Paused }, func() {
			ui.Text(func() string {
				a.preferences.Get()
				if deadline := a.pauseDeadline(); deadline != "" {
					return deadline
				}
				return locales.RecordingPaused()
			}).Style(style.FontSize(10.5), style.TextColor(p.muted))
		})
		ui.Show(func() bool { a.preferences.Get(); return a.needsAccess() }, func() {
			warn := ui.Row().Style(style.Gap(4), style.Align(style.Center), style.Cursor(style.CursorPointer)).Focusable()
			warn.Children(func() {
				ui.Icon(icoShield).Style(style.Width(11), style.Height(11), style.TextColor(p.warning))
				ui.Text(locales.EnableAutoPaste()).Style(style.FontSize(10.5), style.TextColor(p.warning))
			})
			warn.Tooltip(locales.OpenSystemSettingsHint())
			warn.OnClick(func() {
				a.later(a.requestAccess)
			})
		})
	})
}

// ---- small shared widgets ----

func hairline(p palette) {
	ui.Box().Style(style.Height(1), style.Background(p.hair))
}

// iconButton 返回支持语义着色的轻量图标按钮并显示悬停反馈
func (a *App) iconButton(p palette, svg *ui.SVG, tip string, onClick func()) ui.Element {
	b := ui.ButtonBase().Style(style.Width(28), style.Height(28), style.Padding(0), style.Radius(8), style.TextColor(p.muted)).Label(tip)
	b.Style(style.Cursor(style.CursorPointer))
	b.Style(style.Hover(style.Background(p.hover)))
	b.Tooltip(tip)
	b.Children(func() {
		ui.Icon(svg).Style(style.Width(14), style.Height(14))
	})
	b.OnClick(func() {
		onClick()
	})
	return b
}

func (a *App) needsAccess() bool {
	if !isDarwin {
		return false
	}
	return !accessTrusted()
}
