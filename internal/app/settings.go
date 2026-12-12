package app

import (
	"os"
	"path/filepath"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/glass"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"gopaste/internal/locales"
	"gopaste/internal/types"
)

// settingsView 按当前主题显示固定分类菜单与独立滚动的设置明细
func (a *App) settingsView() {
	a.applyTheme()
	ui.DynamicOn(a.appearance(), func(_ appearance) {
		p := pal()
		root := ui.Column().Style(style.Background(p.bg), style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
			ui.DynamicOn(ui.Current().TitleBar().Get, func(bar ui.TitleBar) { a.settingsHeader(p, bar) })
			hairline(p)
			ui.Row().Style(style.Grow(1), style.MinHeight(0), style.Align(style.Stretch)).Children(func() {
				pages := []struct{ id, title string }{
					{"general", locales.General()},
					{"shortcuts", locales.Shortcuts()},
					{"privacy", locales.Privacy()},
					{"advanced", locales.Advanced()},
					{"about", locales.About()},
				}
				menu := ui.Sidebar(a.settingsPage, func() {
					for _, page := range pages {
						item := ui.SidebarItem(page.id, nil, page.title)
						item.Style(style.When(func() bool { return page.id == a.settingsPage.Get() }, style.Background(p.accentSoft), style.TextColor(p.accent)))
					}
				}).Style(style.Width(160), style.Background(p.chrome))
				if a.settings.Theme == themeGlass {
					menu.Material(glass.Glass{Tint: p.chrome.Alpha(0.6)})
				}
				menu.OnChange(func() { a.recording.Set("") })
				ui.Box().Style(style.Width(1), style.Background(p.hair))
				ui.DynamicOn(a.settingsPage.Get, func(id string) {
					for _, page := range pages {
						if id == page.id {
							a.settingsContent(p, page.title)
							break
						}
					}
				})
			})
		})
		a.themeBackground(root, p)
	})
}

// settingsHeader 按当前主题绘制可拖动标题栏并避让系统窗口按钮
func (a *App) settingsHeader(p palette, bar ui.TitleBar) ui.Element {
	head := ui.Row().Style(style.Height(max(bar.Height, 46)), style.Padding(0, bar.Right+14, 0, bar.Left+16), style.Gap(10), style.Align(style.Center)).DragWindow()
	if a.settings.Theme == themeGlass {
		head.Material(glass.Glass{Tint: p.chrome.Alpha(0.6)})
	} else {
		head.Style(style.Background(p.chrome))
	}
	head.Children(func() {
		ui.Text(locales.Settings()).Style(style.FontSize(13.5), style.FontWeight(style.Bold), style.TextColor(p.text))
	})
	return head
}

// settingsContent 显示当前分类的标题与独立滚动的设置项
func (a *App) settingsContent(p palette, title string) {
	ui.ScrollView().Key(a.settingsPage.Peek()).Style(style.Grow(1), style.MinWidth(0), style.Padding(20, 22)).Children(func() {
		ui.Column().Style(style.Gap(20)).Children(func() {
			ui.Text(title).Style(style.FontSize(20), style.FontWeight(style.Bold), style.TextColor(p.text))
			switch a.settingsPage.Peek() {
			case "general":
				a.settingsAppearance(p)
				a.settingsHistory(p)
			case "shortcuts":
				a.settingsShortcuts(p)
			case "privacy":
				a.settingsPrivacy(p)
			case "advanced":
				a.settingsPaste(p)
				a.settingsData(p)
			case "about":
				a.settingsUpdates(p)
				ui.Link(locales.Feedback(), "https://github.com/viewhang/GoPaste/issues")
			}
		})
	})
}

func sectionTitle(p palette, text string) {
	ui.Text(text).Style(style.FontSize(10.5), style.FontWeight(style.Bold), style.TextColor(p.faint), style.LetterSpacing(0.6))
}

func settingRow(p palette, title, desc string, control func()) {
	ui.Row().Style(style.Gap(16), style.Align(style.Center)).Children(func() {
		ui.Column().Style(style.Grow(1), style.Gap(2)).Children(func() {
			ui.Text(title).Style(style.FontSize(12.5), style.TextColor(p.text))
			if desc != "" {
				ui.Text(desc).Style(style.FontSize(11), style.TextColor(p.muted))
			}
		})
		ui.Row().Children(control)
	})
}

// card 按主题绘制设置分组的容器背景与弱描边
func (a *App) card(p palette) ui.Element {
	e := ui.Column().Style(style.Padding(14, 16), style.Gap(13), style.Radius(11), style.Background(p.surface))
	if a.settings.Theme != themeGlass {
		e.Style(style.BorderWidth(1), style.BorderColor(p.hair))
	}
	return e
}

// settingsAppearance 显示语言、主题与面板形态设置
func (a *App) settingsAppearance(p palette) {
	ui.Column().Style(style.Gap(8)).Children(func() {
		sectionTitle(p, locales.Appearance())
		box := a.card(p)
		box.Children(func() {
			a.settingsLanguage(p)
			ui.Divider()
			settingRow(p, locales.Theme(), locales.ThemeSystemHint(), func() {
				theme := ui.NewSignal(a.settings.Theme)
				a.themeSegmented(theme, locales.ClassicTheme(), locales.TransparentTheme()).Label(locales.Theme()).OnChange(func() {
					a.setSetting(func(s *types.Settings) { s.Theme = theme.Peek() })
				})
			})
			ui.Divider()
			settingRow(p, locales.PanelForm(), "", func() {
				form := ui.NewSignal(a.form.Peek())
				ui.Watch(a.form.Get, func(v, _ int) { form.Set(v) })
				a.themeSegmented(form, locales.BottomBar(), locales.FollowPointer()).Label(locales.PanelForm()).OnChange(func() { a.setForm(form.Peek()) })
			})
		})
	})
}

// settingSwitch 将设置开关的用户操作写回存储，并同步托盘等入口的修改
func (a *App) settingSwitch(p palette, title, desc string, field func(*types.Settings) *bool) {
	settingRow(p, title, desc, func() {
		on := ui.NewSignal(*field(&a.settings))
		ui.Watch(func() bool { a.preferences.Get(); return *field(&a.settings) }, func(v, _ bool) { on.Set(v) })
		a.themeSwitch(on).Label(title).OnChange(func() {
			if err := a.setSetting(func(s *types.Settings) { *field(s) = on.Peek() }); err != nil {
				on.Set(*field(&a.settings))
			}
		})
	})
}

// settingsPaste 显示粘贴方式、粘贴后排序与搜索重置及链接预览设置
func (a *App) settingsPaste(p palette) {
	ui.Column().Style(style.Gap(8)).Children(func() {
		sectionTitle(p, locales.Paste())
		box := a.card(p)
		box.Children(func() {
			a.settingSwitch(p, locales.PastePlainDefault(), locales.PastePlainHint(), func(s *types.Settings) *bool { return &s.PastePlain })
			ui.Divider()
			a.settingSwitch(p, locales.MoveToFrontOnPaste(), "", func(s *types.Settings) *bool { return &s.MoveToFrontOnPaste })
			ui.Divider()
			a.settingSwitch(p, locales.ResetPanelAfterPaste(), "", func(s *types.Settings) *bool { return &s.ResetPanelAfterPaste })
			ui.Divider()
			a.settingSwitch(p, locales.LinkPreview(), locales.LinkPreviewHint(), func(s *types.Settings) *bool { return &s.LinkPreview })
		})
	})
}

// settingsHistory 显示历史限制、启动、复制提示音与暂停记录设置
func (a *App) settingsHistory(p palette) {
	ui.Column().Style(style.Gap(8)).Children(func() {
		sectionTitle(p, locales.HistoryStartup())
		box := a.card(p)
		box.Children(func() {
			settingRow(p, locales.MaxRecords(), locales.MaxRecordsHint(), func() {
				maxRecords := ui.NewSignal(float64(a.settings.MaxRecords))
				a.themeNumberInput(maxRecords, 50, 5000, 50, locales.MaxRecords()).OnChange(func() { a.setSetting(func(s *types.Settings) { s.MaxRecords = int(maxRecords.Peek()) }) })
			})
			ui.Divider()
			settingRow(p, locales.HistoryStorageLimit(), locales.HistoryStorageHint(), func() {
				limit := ui.NewSignal(float64(a.settings.HistoryLimitMiB))
				a.themeNumberInput(limit, 1, 65536, 64, locales.HistoryStorageLimit()).OnChange(func() { a.setSetting(func(s *types.Settings) { s.HistoryLimitMiB = int(limit.Peek()) }) })
				ui.Text("MiB").Style(style.MarginStart(6), style.TextColor(p.muted))
			})
			ui.Divider()
			days := a.settings.RetentionDays
			settingRow(p, locales.Retention(), "", func() {
				opts := []string{locales.Forever(), locales.RetentionDays(30), locales.RetentionDays(14), locales.RetentionDays(7), locales.RetentionDays(1)}
				values := []int{0, 30, 14, 7, 1}
				cur := locales.Forever()
				for i, v := range values {
					if v == days {
						cur = opts[i]
					}
				}
				chosen := ui.NewSignal(cur)
				a.themeSelect(chosen, opts).Label(locales.Retention()).OnChange(func() {
					for i, o := range opts {
						if o == chosen.Peek() {
							v := values[i]
							a.setSetting(func(s *types.Settings) { s.RetentionDays = v })
						}
					}
				})
			})
			ui.Divider()
			a.settingSwitch(p, locales.LaunchAtLogin(), "", func(s *types.Settings) *bool { return &s.LaunchAtLogin })
			ui.Divider()
			a.settingSwitch(p, locales.CopySound(), "", func(s *types.Settings) *bool { return &s.CopySound })
			ui.Divider()
			settingRow(p, locales.PauseRecording(), "", func() {
				paused := ui.NewSignal(a.settings.Paused)
				ui.Watch(func() bool { a.preferences.Get(); return a.settings.Paused }, func(v, _ bool) { paused.Set(v) })
				a.themeSwitch(paused).Label(locales.PauseRecording()).OnChange(func() {
					if err := a.setSetting(func(s *types.Settings) { s.Paused = paused.Peek() }); err != nil {
						paused.Set(a.settings.Paused)
					}
				})
			})
		})
	})
}

// settingsData 显示数据位置、历史清理与辅助功能权限设置
func (a *App) settingsData(p palette) {
	ui.Column().Style(style.Gap(8)).Children(func() {
		sectionTitle(p, locales.Data())
		box := a.card(p)
		box.Children(func() {
			settingRow(p, locales.RecordLocation(), a.dataDir(), func() {
				a.themeButton(locales.ShowInFolder()).OnClick(func() {
					mygo.Shell.ShowItemInFolder(a.dataDir())
				})
			})
			ui.Divider()
			ui.DynamicOn(a.historyCount.Get, func(count int) {
				settingRow(p, locales.ClearHistory(), locales.RecordsPresent(count), func() {
					a.themeButton(locales.ClearAction()).Style(style.TextColor(p.danger)).OnClick(func() {
						res, err := mygo.Dialog.Message(mygo.MessageOptions{
							Type:          mygo.MessageWarning,
							Title:         locales.ClearHistoryTitle(),
							Message:       locales.ClearHistoryMessage(),
							Buttons:       []string{locales.ClearAction(), locales.Cancel()},
							DefaultButton: 1,
							CancelButton:  1,
						})
						if err == nil && res.Button == 0 && a.st != nil {
							if err := a.st.Clear(); err != nil {
								a.storageError(err)
								return
							}
							a.reload()
						}
					})
				})
			})
			if isDarwin {
				ui.Divider()
				ui.DynamicOn(func() bool { a.preferences.Get(); return accessTrusted() }, func(trusted bool) {
					desc := locales.AccessNeeded()
					if trusted {
						desc = ""
					}
					settingRow(p, locales.AccessPermission(), desc, func() {
						if trusted {
							ui.Text(locales.Enabled()).Style(style.FontSize(11.5), style.TextColor(p.muted))
						} else {
							a.themePrimaryButton(locales.EnableAccess()).OnClick(a.requestAccess)
						}
					})
				})
			}
		})
	})
}

func (a *App) dataDir() string {
	if a.st != nil {
		return a.st.Dir()
	}
	return filepath.Join(os.Getenv("HOME"), "Library", "Application Support", "GoPaste")
}
