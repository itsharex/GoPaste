package app

import (
	"errors"
	"slices"
	"strings"
	"unicode"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"gopaste/internal/locales"
	"gopaste/internal/store"
	"gopaste/internal/types"
)

// tabs 返回全部记录入口与用户创建的列表
func (a *App) tabs() []types.Tab {
	return append([]types.Tab{{ID: "all", Name: locales.All()}}, a.settings.CustomTabs...)
}

// currentTab 返回当前选中的列表
func (a *App) currentTab() types.Tab {
	tabs := a.tabs()
	if a.tab.Peek() >= 0 && a.tab.Peek() < len(tabs) {
		return tabs[a.tab.Peek()]
	}
	return tabs[0]
}

// moveTab 切换相邻列表并重置记录选择与滚动位置，到达首尾时停止
func (a *App) moveTab(delta int) {
	tab := clampInt(a.tab.Peek()+delta, 0, len(a.settings.CustomTabs))
	if tab == a.tab.Peek() {
		return
	}
	a.tab.Set(tab)
	a.resetSelection()
}

// resetSelection 将两种面板的选择与滚动位置一并移回首条
func (a *App) resetSelection() {
	a.sel.Set(0)
	a.listScroll.ScrollTo(0, 0)
	a.scrollStrip(0)
}

// ruleExtensions 解析由逗号或空白分隔的文件扩展名
func ruleExtensions(value string) []string {
	var extensions []string
	for _, ext := range strings.FieldsFunc(strings.ToLower(value), func(r rune) bool {
		return r == ',' || r == '，' || unicode.IsSpace(r)
	}) {
		if ext = strings.TrimPrefix(ext, "."); ext != "" {
			extensions = append(extensions, ext)
		}
	}
	return extensions
}

// newTab 打开普通列表或智能列表的创建表单
func (a *App) newTab(smart bool) {
	a.editTab(types.Tab{Smart: smart})
}

// editTab 编辑列表名称与智能规则并保留取消前的原始设置
func (a *App) editTab(tab types.Tab) {
	tab.Rules = slices.Clone(tab.Rules)
	title := locales.EditManualList
	if tab.Smart {
		title = locales.EditSmartList
	}
	okText := locales.Save
	if tab.ID == "" {
		title = locales.NewManualList
		if tab.Smart {
			title = locales.NewSmartList
			tab.Rules = []types.ListRule{{Field: types.RuleKind, Value: string(types.KindFile)}}
		}
		okText = locales.Create
	}
	a.prompt.Set(&promptState{title: title, label: locales.ListName, value: tab.Name, okText: okText, tab: &tab, err: ui.NewSignal("")})
}

// saveTab 校验并保存列表名称与规则，新列表保存后自动选中
func (a *App) saveTab(tab types.Tab, name string) error {
	tab.Name = strings.TrimSpace(name)
	if tab.Name == "" {
		return errors.New(locales.ListNameRequired())
	}
	if tab.Smart {
		if len(tab.Rules) == 0 {
			return errors.New(locales.ListRuleRequired())
		}
		for i := range tab.Rules {
			rule := &tab.Rules[i]
			rule.Value = strings.TrimSpace(rule.Value)
			if rule.Value == "" || rule.Field == types.RuleExtension && len(ruleExtensions(rule.Value)) == 0 {
				return errors.New(locales.ListRuleIncomplete())
			}
		}
	} else {
		tab.Rules = nil
	}
	creating := tab.ID == ""
	if creating {
		tab.ID = store.NewID()
	}
	a.setSetting(func(s *types.Settings) {
		s.CustomTabs = slices.Clone(s.CustomTabs)
		if creating {
			s.CustomTabs = append(s.CustomTabs, tab)
		} else {
			for i := range s.CustomTabs {
				if s.CustomTabs[i].ID == tab.ID {
					s.CustomTabs[i] = tab
					break
				}
			}
		}
	})
	if creating {
		a.tab.Set(len(a.tabs()) - 1)
		a.query.Set("")
	}
	a.resetSelection()
	a.filtered()
	return nil
}

// deleteTab 删除列表入口并将普通列表中的记录保留在全部记录中
func (a *App) deleteTab(tab types.Tab) {
	if tab.ID == "all" {
		return
	}
	selected := a.currentTab().ID
	a.setSetting(func(s *types.Settings) {
		s.CustomTabs = slices.DeleteFunc(slices.Clone(s.CustomTabs), func(t types.Tab) bool { return t.ID == tab.ID })
	})
	if a.st != nil {
		records, err := a.st.IDs(types.Tab{ID: tab.ID}, "")
		if err != nil {
			a.storageError(err)
			return
		}
		for _, r := range records {
			a.st.Update(r.ID, func(r *types.Record) { r.ListID = "" })
		}
		a.reload()
	}
	a.tab.Set(0)
	for i, remaining := range a.tabs() {
		if remaining.ID == selected {
			a.tab.Set(i)
			break
		}
	}
	a.resetSelection()
	a.filtered()
}

// tabMenu 提供用户列表的编辑与删除操作
func (a *App) tabMenu(m *ui.Menu, tab types.Tab) {
	m.Item(locales.EditList()).OnClick(func() {
		a.later(func() { a.editTab(tab) })
	})
	m.Item(locales.DeleteList()).OnClick(func() {
		a.later(func() { a.deleteTab(tab) })
	})
}

// reorderTab 将来源列表移至目标位置，按标识保留当前列表和记录选择
func (a *App) reorderTab(source, target string) {
	tabs := a.settings.CustomTabs
	from := slices.IndexFunc(tabs, func(t types.Tab) bool { return t.ID == source })
	to := slices.IndexFunc(tabs, func(t types.Tab) bool { return t.ID == target })
	if from < 0 || to < 0 || from == to {
		return
	}
	selected := a.currentTab().ID
	a.setSetting(func(s *types.Settings) {
		ordered := slices.Delete(slices.Clone(tabs), from, from+1)
		s.CustomTabs = slices.Insert(ordered, to, tabs[from])
	})
	a.tab.Set(slices.IndexFunc(a.tabs(), func(t types.Tab) bool { return t.ID == selected }))
}

// listDropTarget 支持自定义列表间拖动排序，仅普通列表接收拖入的记录
func (a *App) listDropTarget(chip ui.Element, p palette, tab types.Tab) {
	if tab.ID == "all" {
		return
	}
	over := ui.NewSignal(false)
	chip.Style(style.When(over, style.Background(p.accentSoft), style.Shadow(style.BoxShadow{Spread: 2, Color: p.accentLine, Inset: true})))
	chip.Drag(tab)
	chip.OnDragOver(func(src types.Tab, inside bool) { over.Set(inside && src.ID != tab.ID) })
	chip.OnDrop(func(src types.Tab, _ ui.Point) { a.reorderTab(src.ID, tab.ID) })
	if tab.Smart {
		return
	}
	chip.OnDragOver(func(r *types.Record, inside bool) { over.Set(inside && r.ListID != tab.ID) })
	chip.OnDrop(func(r *types.Record, _ ui.Point) {
		if r.ListID != tab.ID {
			a.moveToList(r, tab)
		}
	})
}

// moveToList 将记录移入指定普通列表或从普通列表移出
func (a *App) moveToList(r *types.Record, tab types.Tab) {
	if a.st == nil {
		return
	}
	id := tab.ID
	if id == "all" {
		id = ""
	}
	if _, ok, err := a.st.UpdatePreview(r.ID, nil, "", func(r *types.Record) { r.ListID = id }); err != nil {
		a.storageError(err)
		return
	} else if !ok {
		return
	}
	a.reload()
	a.filtered()
	a.clampSel()
	a.notify(locales.MovedToList(tab.Name))
}

// listRules 使用统一底色的表单控件显示智能列表的匹配方式、规则编辑与增删入口
func (a *App) listRules(ps *promptState) {
	mode := 0
	if ps.tab.MatchAny {
		mode = 1
	}
	match := ui.NewSignal(mode)
	a.themeControl(ui.Segmented(match, locales.MatchAll(), locales.MatchAny()).Element).Label(locales.MatchMode()).OnChange(func() { ps.tab.MatchAny = match.Peek() == 1 })
	// 仅在规则结构改变时重建表单，输入文字时保留焦点与光标
	revision := ui.NewSignal(0)
	refresh := func() { revision.Set(revision.Peek() + 1) }
	ui.DynamicOn(revision.Get, func(_ int) {
		for i := range ps.tab.Rules {
			rule := &ps.tab.Rules[i]
			ui.Row().Key(i).Style(style.Gap(6), style.Align(style.Center)).Children(func() {
				fields := []types.RuleField{types.RuleKind, types.RuleExtension, types.RuleKeyword}
				labels := []string{locales.RuleKind(), locales.RuleExtension(), locales.RuleKeyword()}
				choice := ui.NewSignal(labels[slices.Index(fields, rule.Field)])
				a.themeControl(ui.Select(choice, labels)).Style(style.Width(112)).Label(locales.RuleTypeLabel(i + 1)).OnChange(func() {
					rule.Field, rule.Value = fields[slices.Index(labels, choice.Peek())], ""
					if rule.Field == types.RuleKind {
						rule.Value = string(types.KindText)
					}
					refresh()
				})
				if rule.Field == types.RuleKind {
					kinds := []types.Kind{types.KindText, types.KindImage, types.KindLink, types.KindColor, types.KindFile}
					labels := []string{locales.TextKind(), locales.ImageKind(), locales.LinkKind(), locales.ColorKind(), locales.FileKind()}
					kind := ui.NewSignal(labels[slices.Index(kinds, types.Kind(rule.Value))])
					a.themeControl(ui.Select(kind, labels)).Style(style.Grow(1)).Label(locales.RuleValueLabel(i + 1)).OnChange(func() {
						rule.Value = string(kinds[slices.Index(labels, kind.Peek())])
					})
				} else {
					placeholder := locales.Keyword()
					if rule.Field == types.RuleExtension {
						placeholder = locales.ExtensionExample()
					}
					value := ui.NewSignal(rule.Value)
					a.themeTextInput(value).Placeholder(placeholder).OnChange(func() { rule.Value = value.Peek() }).Style(style.Grow(1)).Label(locales.RuleValueLabel(i + 1))
				}
				a.themeButton("×").Label(locales.RemoveRuleLabel(i + 1)).OnClick(func() {
					ps.tab.Rules = slices.Delete(ps.tab.Rules, i, i+1)
					refresh()
				})
			})
		}
	})
	a.themeButton(locales.AddRule()).OnClick(func() {
		ps.tab.Rules = append(ps.tab.Rules, types.ListRule{Field: types.RuleKeyword})
		refresh()
	})
}
