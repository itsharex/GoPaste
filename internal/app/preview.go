package app

import (
	"fmt"
	"os"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"gopaste/internal/locales"
	"gopaste/internal/types"
)

// previewPane 显示当前记录的完整内容与预览操作
func (a *App) previewPane(p palette) {
	ui.DynamicOn(a.detail.Get, func(rec *types.Record) {
		box := ui.Column().Ref(&a.pasteAnchor)
		if a.form.Peek() == formBar {
			box.Style(style.Height(barPreview))
		} else {
			box.Style(style.Grow(1))
		}
		if rec == nil {
			a.releasePreview()
			box.Children(func() { a.emptyState(p) })
			return
		}
		box.Children(func() {
			a.previewHead(p, rec)
			hairline(p)
			// 预览图片按最新窗口尺寸重新计算采样档位
			ui.DynamicOn(ui.Current().Size().Get, func(_ ui.Size) { a.previewBody(p, rec) })
			a.previewFoot(p, rec)
		})
	})
}

// previewHead 显示预览记录的类型、摘要与关闭入口
func (a *App) previewHead(p palette, r *types.Record) {
	kc := p.muted
	ui.Row().Style(style.Padding(9, 12), style.Gap(8), style.Align(style.Center)).Children(func() {
		tile := ui.Row().Style(style.Padding(3, 7), style.Radius(6), style.Gap(5), style.Align(style.Center))
		tile.Style(style.Background(tint(kc, p.surface, 0.16)))
		tile.Children(func() {
			ui.Icon(kindIcon(r.Kind)).Style(style.Width(11), style.Height(11), style.TextColor(kc))
			ui.Text(kindLabel(r.Kind)).Style(style.FontSize(10.5), style.TextColor(kc), style.FontWeight(style.Bold))
		})
		meta := previewMeta(r)
		if meta != "" {
			ui.Text(meta).Style(style.FontSize(10.5), style.TextColor(p.faint), style.SingleLine(true))
		}
		ui.Spacer()
		ui.Text(fullTime(r.CreatedAt)).Style(style.FontSize(10), style.TextColor(p.faint))
		a.iconButton(p, icoClose, locales.ClosePreview(), a.closePreview)
	})
}

// previewMeta 按当前语言返回预览记录的摘要
func previewMeta(r *types.Record) string {
	switch r.Kind {
	case types.KindImage:
		parts := []string{}
		if r.ImageW > 0 {
			parts = append(parts, fmt.Sprintf("%d × %d", r.ImageW, r.ImageH))
		}
		if r.ImageFormat != "" {
			parts = append(parts, strings.ToUpper(r.ImageFormat))
		}
		if r.Animated {
			parts = append(parts, locales.AnimatedImage())
		}
		if s := sizeText(r.Bytes); s != "" {
			parts = append(parts, s)
		}
		return strings.Join(parts, " · ")
	case types.KindLink:
		return hostOf(r.URL)
	case types.KindFile:
		return locales.FilePreviewMeta(len(r.Files), sizeText(r.Bytes))
	case types.KindText:
		return locales.CharacterCount(utf8.RuneCountInString(r.Text))
	}
	return ""
}

// previewBody 显示记录对应的文本、静态图片、动图、链接、颜色或文件预览
func (a *App) previewBody(p palette, r *types.Record) {
	c := ui.Current()
	body := ui.Column().Style(style.Grow(1), style.Gap(8))
	size := c.Size().Peek()
	w, h := size.Width, size.Height
	if a.form.Peek() == formBar {
		h = barPreview
	}
	imagePath := ""
	read := os.ReadFile
	if r.Kind == types.KindImage && r.Animated && (r.ImageFormat == "gif" || r.ImageFormat == "webp") {
		imagePath = r.Image
		read = a.st.ReadBlob
	} else if r.Kind == types.KindFile && len(r.Files) == 1 && previewableFile(r.Files[0]) {
		imagePath = r.Files[0].Path
	}
	var filePreview *ui.Bitmap
	if imagePath != "" {
		player, bitmap := a.previewImageFile(imagePath, max(w-24, h-100), read)
		if player != nil || r.Kind == types.KindImage {
			body.Style(style.Padding(12)).Children(func() {
				if player != nil {
					ui.Video(player).Fit(ui.Contain).Style(style.Width(style.Fill), style.Height(style.Fill), style.Radius(8)).Label(recordTitle(r)).
						ContextMenu(func(m *ui.Menu) { a.cardMenu(m, r) })
				} else if bitmap != nil {
					ui.Image(bitmap).Fit(ui.Contain).Style(style.Width(style.Fill), style.Height(style.Fill), style.Radius(8)).Label(recordTitle(r)).
						ContextMenu(func(m *ui.Menu) { a.cardMenu(m, r) })
				} else {
					ui.Text(locales.ImageMissing()).Style(style.FontSize(12), style.TextColor(p.warning), style.Align(style.Center), style.Justify(style.Center))
				}
			})
			return
		}
		filePreview = bitmap
	} else if a.previewMediaPath != "" {
		a.releasePreview()
	}
	switch r.Kind {
	case types.KindImage:
		body.Style(style.Padding(12)).Children(func() {
			box := ui.Box().Style(style.Width(style.Fill), style.Height(style.Fill), style.Radius(8), style.Overflow(style.Clip))
			box.Style(style.Background(tint(p.muted, p.bg, 0.05)))
			box.Children(func() {
				if b := a.previewBitmap(r.Image, max(w-24, h-100)); b != nil {
					ui.Image(b).Fit(ui.Contain).Style(style.Width(style.Fill), style.Height(style.Fill))
				} else {
					ui.Text(locales.ImageMissing()).Style(style.FontSize(12), style.TextColor(p.warning), style.Align(style.Center), style.Justify(style.Center))
				}
			})
		})
	case types.KindLink:
		body.Style(style.Padding(12), style.Gap(10)).Children(func() {
			if b := a.previewBitmap(r.PreviewImage, max(w-24, 150)); b != nil {
				ui.Box().Style(style.Height(150), style.Radius(8), style.Overflow(style.Clip)).Children(func() {
					ui.Image(b).Fit(ui.Cover).Style(style.Width(style.Fill), style.Height(style.Fill))
				})
			}
			ui.Column().Style(style.Gap(4)).Children(func() {
				ui.Text(recordTitle(r)).Style(style.FontSize(15), style.FontWeight(style.Bold), style.MaxLines(2), style.TextColor(p.text))
				ui.Text(r.URL).Style(style.FontSize(11), style.TextColor(p.accent), style.SingleLine(true))
			})
			ui.Row().Style(style.Gap(7)).Children(func() {
				a.themePrimaryButton(locales.OpenInBrowser()).OnClick(func() {
					a.later(func() { _ = mygo.Shell.OpenExternal(r.URL) })
				})
			})
		})
	case types.KindColor:
		body.Style(style.Padding(12), style.Gap(8)).Children(func() {
			ui.Box().Style(style.Grow(1), style.Radius(10), style.Background(style.Hex(r.Color)), style.Shadow(style.BoxShadow{X: 0, Y: 0, Blur: 0, Spread: 1, Color: style.RGBA(0, 0, 0, 0.18), Inset: true}))
			for _, option := range colorPasteFormats {
				val := ColorString(r.Color, strings.ToLower(option.label))
				rowEl := ui.Row().Style(style.Padding(7, 10), style.Radius(7), style.Gap(10), style.Align(style.Center), style.Cursor(style.CursorPointer)).Focusable().Tooltip(locales.PasteAs() + " " + option.label)
				rowEl.Style(style.BorderWidth(1), style.BorderColor(p.border))
				rowEl.Style(style.Hover(style.Background(p.hover)))
				rowEl.Children(func() {
					ui.Text(option.label).Style(style.FontSize(9.5), style.FontWeight(style.Bold), style.TextColor(p.muted), style.Width(30))
					ui.Text(val).Style(style.FontSize(12), style.TextColor(p.text), style.Grow(1), style.SingleLine(true))
					ui.Icon(icoClipboard).Style(style.Width(11), style.Height(11), style.TextColor(p.faint))
				})
				rowEl.OnClick(func() {
					a.later(func() { a.pasteAs(r, option.format) })
				})
			}
		})
	case types.KindFile:
		body.Style(style.Padding(12)).Children(func() {
			if filePreview != nil {
				ui.Image(filePreview).Fit(ui.Contain).Style(style.Width(style.Fill), style.Height(0), style.Grow(1), style.Radius(8)).
					ContextMenu(func(m *ui.Menu) { a.cardMenu(m, r) })
			}
			// 同一文件可以在剪贴板中出现多次，按原始位置区分各行
			indices := make([]int, len(r.Files))
			for i := range indices {
				indices[i] = i
			}
			files := ui.List(indices, func(i int) int { return i }, func(i int, _ ui.ListRow) {
				f := r.Files[i]
				rowEl := ui.Row().Style(style.Padding(6, 8), style.Radius(7), style.Gap(8), style.Align(style.Center), style.Cursor(style.CursorPointer)).Focusable()
				rowEl.Style(style.Hover(style.Background(p.hover)))
				rowEl.ContextMenu(func(m *ui.Menu) {
					m.Item(locales.Open()).OnClick(func() {
						a.later(func() { _ = mygo.Shell.OpenPath(f.Path) })
					})
					m.Item(locales.ShowInFolder()).OnClick(func() {
						a.later(func() { mygo.Shell.ShowItemInFolder(f.Path) })
					})
					a.pasteAsMenu(m, &types.Record{ID: r.ID, Kind: types.KindFile, Files: []types.FileRef{f}})
				})
				rowEl.Children(func() {
					if b := a.fileIcon(f.Path); b != nil {
						ui.Image(b).Fit(ui.Contain).Style(style.Width(20), style.Height(20))
					} else {
						ui.Icon(icoFile).Style(style.Width(14), style.Height(14), style.TextColor(p.faint))
					}
					ui.Column().Style(style.Grow(1), style.Gap(1)).Children(func() {
						ui.Text(f.Name).Style(style.FontSize(12), style.TextColor(p.text), style.SingleLine(true))
						ui.Text(f.Path).Style(style.FontSize(10), style.TextColor(p.faint), style.SingleLine(true))
					})
					if f.Missing {
						ui.Text(locales.FileMoved()).Style(style.FontSize(10), style.TextColor(p.warning))
					} else if s := sizeText(f.Size); s != "" {
						ui.Text(s).Style(style.FontSize(10), style.TextColor(p.faint))
					}
					ui.Icon(icoFolder).Style(style.Width(12), style.Height(12), style.TextColor(p.faint))
				})
				rowEl.OnClick(func() {
					a.later(func() { _ = mygo.Shell.OpenPath(f.Path) })
				})
			}).Key(r.ID).
				Style(style.Width(style.Fill), style.Height(style.Fill), style.Gap(2))
			if filePreview != nil {
				files.Style(style.Height(48))
			}
		})
	default:
		body.Style(style.Padding(12)).Children(func() {
			text, truncated := textPrefix(r.Text, 20000)
			if truncated {
				text += "\n\n" + locales.PreviewTruncated()
			}
			ui.ScrollView().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
				ui.Text(text).Selectable().Style(style.FontSize(12.5), style.TextColor(p.text))
			})
		})
	}
}

// previewFoot 显示预览记录的粘贴、文本编辑与删除入口
func (a *App) previewFoot(p palette, r *types.Record) {
	ui.Row().Style(style.Padding(8, 12), style.Gap(7), style.Align(style.Center), style.BorderColor(p.hair), style.BorderWidth(1, 0, 0, 0)).Children(func() {
		a.themePrimaryButton(locales.Paste()).OnClick(func() {
			a.later(func() { a.paste(r, false) })
		})
		if editableText(r) {
			a.themeButton(locales.EditText()).OnClick(func() { a.editText(r) })
		}
		ui.Spacer()
		a.iconButton(p, icoTrash, locales.DeleteRecord(), func() { a.later(func() { a.remove(r) }) }).Style(style.TextColor(p.danger))
	})
}
