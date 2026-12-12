package app

import (
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"gopaste/internal/locales"
	"gopaste/internal/types"
)

// appIcon 读取记录保存的来源应用图标
func (a *App) appIcon(r *types.Record) *ui.Bitmap {
	if r.Source.Icon == "" {
		return nil
	}
	return a.thumb(r.Source.Icon, 40)
}

// recordThumb 读取图片、链接与文件的缩略图或系统图标
func (a *App) recordThumb(r *types.Record) *ui.Bitmap {
	switch r.Kind {
	case types.KindImage:
		return a.thumb(r.Image, 56)
	case types.KindLink:
		return a.thumb(r.PreviewImage, 56)
	case types.KindFile:
		if recordFileCount(r) > 0 {
			f := r.Files[0]
			if b := a.fileThumbnail(f, 56); b != nil {
				return b
			}
			return a.fileIcon(f.Path)
		}
	}
	return nil
}

// ---- shared pieces ----

// cardTime 显示相对复制时间并在悬停时提供完整时间
func cardTime(r *types.Record, size float32) ui.Element {
	p := pal()
	return ui.Text(relTime(r.CreatedAt)).Style(style.FontSize(size), style.TextColor(p.faint)).
		Tooltip(fullTime(r.CreatedAt))
}

// thumbTile 显示原始图片或中性底色的内容类型图标
func thumbTile(b *ui.Bitmap, r *types.Record, size float32) ui.Element {
	p := pal()
	box := ui.Box().Style(style.Width(size), style.Height(size), style.Radius(size*0.26), style.Overflow(style.Clip))
	if b != nil {
		box.Children(func() {
			ui.Image(b).Fit(ui.Cover).Style(style.Width(style.Fill), style.Height(style.Fill))
		})
		return box
	}
	kc := p.muted
	box.Style(style.Background(tint(kc, p.surface, 0.14)))
	box.Children(func() {
		a := ui.Row().Style(style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Center), style.Justify(style.Center))
		a.Children(func() {
			ui.Icon(kindIcon(r.Kind)).Style(style.Width(size*0.42), style.Height(size*0.42), style.TextColor(kc))
		})
	})
	return box
}

func swatchTile(color string, size float32) ui.Element {
	col := style.Hex(color)
	box := ui.Box().Style(style.Width(size), style.Height(size), style.Radius(size*0.26), style.Background(col))
	box.Style(style.Shadow(style.BoxShadow{Spread: 1, Color: style.RGBA(0, 0, 0, 0.16), Inset: true}))
	return box
}

// ---- panel rows ----

// panelRow 按主题展示记录、支持拖拽并将点击后的键盘焦点交给列表
func (a *App) panelRow(r *types.Record, i int, selected *ui.Selector[int]) {
	p := pal()
	background, border, hoverBorder := p.surface, p.hair, p.border
	iconSize, titleSize, timeSize := float32(40), float32(12.5), float32(10)
	row := ui.Row().Style(style.Height(a.panelRowHeight()), style.Padding(9, 10), style.Gap(10), style.Radius(10), style.Align(style.Center), style.Cursor(style.CursorPointer), style.BorderWidth(1)).Focusable()
	if a.settings.Theme == themeGlass {
		background, border, hoverBorder = style.Transparent, style.Transparent, style.Transparent
		iconSize, titleSize, timeSize = 30, 13, 11
		row.Style(style.Radius(11), style.Gap(11))
	}
	row.Style(style.Dynamic(func() style.Attr {
		if selected.Is(i) {
			return style.Of(style.Background(p.accentSoft), style.BorderColor(style.Transparent))
		}
		return style.Of(style.Background(background), style.BorderColor(border), style.Hover(style.Background(p.raised), style.BorderColor(hoverBorder)))
	}))
	a.followSelection(row, selected, i)
	row.ContextMenu(func(m *ui.Menu) { a.cardMenu(m, r) })
	a.recordDrag(row, r)
	row.Children(func() {
		thumbTile(a.appIcon(r), r, iconSize).Tooltip(r.Source.AppName).Label(locales.SourceApp(r.Source.AppName))
		if r.Kind == types.KindColor {
			swatchTile(r.Color, 40)
		} else if b := a.recordThumb(r); b != nil {
			ui.Image(b).Fit(ui.Contain).Style(style.Width(56), style.Height(40))
		}
		ui.Column().Style(style.Grow(1), style.Gap(2)).Children(func() {
			ui.Text(recordTitle(r)).Style(style.FontSize(titleSize), style.SingleLine(true), style.TextColor(p.text))
		})
		ui.Column().Style(style.Gap(3), style.Align(style.End)).Children(func() {
			cardTime(r, timeSize).Style(style.TextColor(p.faint))
			a.quickPasteLabel(i, style.TextColor(p.text))
		})
	})
	clicks := 0
	row.OnPointer(func(event ui.PointerEvent) {
		if event.Kind == ui.PointerPress {
			clicks = event.Clicks
		}
	})
	row.OnClick(func() {
		a.sel.Set(i)
		a.list.Focus()
		if clicks == 2 {
			a.later(func() { a.paste(r, false) })
		}
	})
}

// followSelection 只在当前记录被选中且预览关闭时绑定粘贴菜单锚点
func (a *App) followSelection(el ui.Element, selected *ui.Selector[int], i int) {
	ui.Effect(func() {
		if selected.Is(i) && !a.preview.Get() {
			a.pasteAnchor = el
		}
	})
}

// quickPasteLabel 只在按住修饰键且记录完全可见时挂载编号
func (a *App) quickPasteLabel(i int, attrs ...style.Attr) {
	c := ui.Current()
	ui.DynamicOn(func() string { return a.quickPasteHint(c, i) }, func(hint string) {
		if hint != "" {
			ui.Text(hint).Style(style.FontSize(11)).Style(attrs...).PassThrough(true)
		}
	})
}

// ---- bar cards ----

// barCard 按主题显示等比缩放的卡片和快速粘贴编号并支持拖拽
func (a *App) barCard(r *types.Record, i int, selected *ui.Selector[int]) {
	p := pal()
	kc := p.muted
	width, cardHeight := a.barCardSize(ui.Current().Size().Peek().Height)
	card := ui.Column().Style(style.Width(width), style.Height(cardHeight), style.Radius(12), style.Overflow(style.Clip), style.Cursor(style.CursorPointer), style.NoShrink(true)).Focusable()
	a.followSelection(card, selected, i)
	border := float32(2)
	if a.settings.Theme == themeGlass {
		border = 1
	}
	card.Style(style.BorderWidth(border), style.Dynamic(func() style.Attr {
		if selected.Is(i) {
			return style.Of(style.Background(p.accentSoft), style.BorderColor(style.Transparent))
		}
		return style.Of(style.Background(p.surface), style.BorderColor(p.hair), style.Hover(style.Background(p.raised)))
	}))
	card.ContextMenu(func(m *ui.Menu) { a.cardMenu(m, r) })
	a.recordDrag(card, r)
	card.Children(func() {
		ui.Column().Style(style.Padding(8, 9), style.Gap(5), style.Grow(1)).Children(func() {
			ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
				ui.Column().Style(style.Grow(1), style.Gap(2)).Children(func() {
					ui.Text(kindLabel(r.Kind)).Style(style.FontSize(11), style.FontWeight(style.Bold), style.TextColor(kc))
					cardTime(r, 9.5)
				})
				thumbTile(a.appIcon(r), r, 32).Tooltip(r.Source.AppName).Label(locales.SourceApp(r.Source.AppName))
			})
			barBody(a, r, p)
		})
		a.quickPasteLabel(i, style.Position(style.Absolute), style.Right(7), style.Bottom(6), style.Padding(2, 4), style.Radius(4), style.TextColor(p.text), style.Background(func() style.Color {
			if selected.Is(i) {
				return p.accentSoft
			}
			return p.surface
		}))
	})
	card.OnPress(func(down bool) {
		if down {
			a.sel.Set(i)
		}
	})
	card.OnClick(func() { a.paste(r, false) })
}

// barBody 显示卡片对应的文本、图片、链接、颜色或文件内容
func barBody(a *App, r *types.Record, p palette) {
	c := ui.Current()
	body := ui.Box().Style(style.Grow(1))
	switch r.Kind {
	case types.KindImage:
		body.Style(style.Radius(7), style.Overflow(style.Clip))
		body.Children(func() {
			height := c.Size().Peek().Height
			width, bodyHeight := a.barCardSize(height)
			width -= 22
			bodyHeight -= 56
			size := max(width, bodyHeight)
			if r.ImageW > 0 && r.ImageH > 0 {
				scale := max(width/float32(r.ImageW), bodyHeight/float32(r.ImageH))
				size = float32(max(r.ImageW, r.ImageH)) * scale
			}
			if b := a.thumb(r.Image, size); b != nil {
				ui.Image(b).Fit(ui.Cover).Style(style.Width(style.Fill), style.Height(style.Fill))
			}
			if r.Animated {
				ui.Badge("GIF").Style(style.Position(style.Absolute), style.Bottom(4), style.Left(4), style.FontSize(9))
			}
		})
	case types.KindLink:
		body.Style(style.Gap(4))
		body.Children(func() {
			ui.Text(recordTitle(r)).Style(style.FontSize(11.5), style.MaxLines(2), style.TextColor(p.text))
			ui.Text(hostOf(r.URL)).Style(style.FontSize(10), style.TextColor(p.faint), style.SingleLine(true))
		})
	case types.KindColor:
		body.Style(style.Radius(7), style.Overflow(style.Clip), style.Background(style.Hex(r.Color)))
		body.Style(style.Shadow(style.BoxShadow{Spread: 1, Color: style.RGBA(0, 0, 0, 0.16), Inset: true}))
		body.Children(func() {
			row := ui.Row().Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(6), style.Align(style.End), style.Justify(style.End))
			row.Children(func() {
				ui.Text(strings.ToUpper(r.Color)).Style(style.FontSize(10), style.FontWeight(style.Bold), style.TextColor(onColor(style.Hex(r.Color))))
			})
		})
	case types.KindFile:
		body.Style(style.Gap(3)).Children(func() {
			if recordFileCount(r) == 1 {
				height := c.Size().Peek().Height
				width, _ := a.barCardSize(height)
				if b := a.fileThumbnail(r.Files[0], width); b != nil {
					ui.Image(b).Fit(ui.Contain).Style(style.Grow(1))
				}
			}
			names := make([]string, 0, 3)
			for i, f := range r.Files {
				if i == 3 {
					break
				}
				names = append(names, f.Name)
			}
			for _, n := range names {
				ui.Row().Style(style.Gap(5), style.Align(style.Center)).Children(func() {
					ui.Icon(icoFile).Style(style.Width(10), style.Height(10), style.TextColor(p.faint))
					ui.Text(n).Style(style.FontSize(10.5), style.TextColor(p.text), style.SingleLine(true))
				})
			}
			if recordFileCount(r) > 3 {
				ui.Text(locales.MoreFiles(recordFileCount(r)-3)).Style(style.FontSize(10), style.TextColor(p.faint))
			}
		})
	default:
		body.Children(func() {
			txt := cardBodyText(r.Text, 260)
			if txt == "" {
				txt = locales.EmptyText()
			}
			ui.Text(txt).Style(style.FontSize(11.5), style.MaxLines(6), style.TextColor(p.text))
		})
	}
}

// ---- menus ----

// cardMenu 显示粘贴、文本编辑、移动到普通列表及各类型专属操作
func (a *App) cardMenu(m *ui.Menu, r *types.Record) {
	m.Item(locales.Paste()).Shortcut(a.shortcutKeys("paste")).OnClick(func() {
		a.later(func() { a.paste(r, false) })
	})
	a.pasteAsMenu(m, r)
	m.Separator()
	if editableText(r) {
		m.Item(locales.EditText()).OnClick(func() {
			a.later(func() { a.editText(r) })
		})
	}
	m.Submenu(locales.MoveTo(), func(s *ui.Menu) {
		s.Item(locales.All()).Checked(r.ListID == "").Disabled(r.ListID == "").OnClick(func() {
			a.later(func() { a.moveToList(r, types.Tab{ID: "all", Name: locales.All()}) })
		})
		for _, tab := range a.settings.CustomTabs {
			if tab.Smart {
				continue
			}
			s.Item(tab.Name).Checked(r.ListID == tab.ID).Disabled(r.ListID == tab.ID).OnClick(func() {
				a.later(func() { a.moveToList(r, tab) })
			})
		}
	})
	switch r.Kind {
	case types.KindLink:
		m.Item(locales.OpenInBrowser()).OnClick(func() {
			a.later(func() {
				if full := a.fullRecord(r); full != nil {
					_ = mygo.Shell.OpenExternal(full.URL)
				}
			})
		})
	case types.KindImage:
		m.Item(locales.ExportImage()).OnClick(func() {
			a.later(func() { a.exportImage(r) })
		})
	case types.KindFile:
		if recordFileCount(r) > 0 {
			m.Item(locales.Open()).OnClick(func() {
				a.later(func() { _ = mygo.Shell.OpenPath(r.Files[0].Path) })
			})
			m.Item(locales.ShowInFolder()).OnClick(func() {
				a.later(func() { mygo.Shell.ShowItemInFolder(r.Files[0].Path) })
			})
		}
	}
	m.Separator()
	m.Item(locales.Delete()).Shortcut(a.shortcutKeys("delete")).OnClick(func() {
		a.later(func() { a.remove(r) })
	})
}
