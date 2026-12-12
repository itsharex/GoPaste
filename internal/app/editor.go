package app

import (
	"errors"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"

	"gopaste/internal/clip"
	"gopaste/internal/locales"
	"gopaste/internal/types"
)

const (
	// plainMode 使用多行输入框，保存时移除富文本格式
	plainMode = iota
	// richMode 使用带格式的文档，同时生成纯文本及 HTML
	richMode
)

// textDraft 将编辑内容与历史记录分开，保留原始富文本以识别未修改或已撤销的编辑
type textDraft struct {
	record   *types.Record
	mode     *ui.Signal[int]
	plain    *ui.Signal[string]
	doc      *richtext.Document
	original richtext.Text
	// synced 记录切到纯文本时的内容，切回时只在文字改变后重建文档
	synced string
}

// editableText 允许编辑文本及由文本识别出的链接和颜色
func editableText(r *types.Record) bool {
	return r.Kind == types.KindText || r.Kind == types.KindLink || r.Kind == types.KindColor
}

// editText 按需读取完整正文，直接进入来源应用提供的文本格式
func (a *App) editText(r *types.Record) {
	r = a.fullRecord(r)
	if r == nil {
		a.toast(locales.RecordMissing())
		return
	}
	d := &textDraft{record: r, plain: ui.NewSignal(r.Text), mode: ui.NewSignal(plainMode)}
	if r.HTML != "" {
		d.original = richtext.ParseHTML(r.HTML)
		d.doc = richtext.NewDocument(d.original)
		d.mode.Set(richMode)
	}
	a.prompt.Set(&promptState{draft: d, okText: locales.Save, err: ui.NewSignal("")})
}

// switchMode 保留未修改的原始纯文本和富文本，编辑后从当前草稿转换
func (d *textDraft) switchMode() {
	if d.mode.Peek() == plainMode {
		t := d.doc.Text()
		if d.record.HTML != "" && t.Equal(d.original) {
			d.synced = d.record.Text
		} else {
			d.synced = t.PlainText()
		}
		d.plain.Set(d.synced)
	} else if d.doc == nil || d.plain.Peek() != d.synced {
		d.doc = richtext.NewDocument(richtext.NewText(d.plain.Peek()))
	}
}

// textEditor 在同一表单切换多行纯文本和可视化富文本输入
func (a *App) textEditor(p palette, d *textDraft) {
	ui.Row().Style(s.Align(s.Center)).Children(func() {
		ui.Text(locales.EditText()).Style(s.FontSize(13), s.FontWeight(s.Bold), s.TextColor(p.text))
		ui.Spacer()
		a.themeSegmented(d.mode, locales.PlainText(), locales.RichText()).OnChange(d.switchMode)
	})
	ui.DynamicOn(d.mode.Get, func(mode int) {
		var editor ui.Element
		if mode == richMode {
			editor = richtext.Editor(d.doc, richtext.EditorOptions{Label: locales.EditText(), NoMarkdown: true})
		} else {
			editor = ui.TextArea(d.plain).Label(locales.EditText())
		}
		a.themeControl(editor).Style(s.Grow(1), s.Shrink(1), s.MinHeight(44)).AutoFocus()
	})
}

// formatButtons 跟随选区显示格式，并让鼠标操作保留编辑焦点
func (d *textDraft) formatButtons(p palette) {
	ui.Show(func() bool { return d.mode.Get() == richMode }, func() {
		doc := d.doc
		format := ui.NewMemo(doc.Formatting)
		button := func(letter, label string, attr s.Attr, active func() bool, toggle func()) {
			ui.ButtonBase().Label(label).Tooltip(label).KeepFocus().OnClick(toggle).
				Style(s.Size(26, 26), s.Radius(5), s.Hover(s.Background(p.hover)), s.When(active, s.Background(p.accentSoft))).
				Children(func() {
					ui.Text(letter).Style(attr, s.TextColor(p.text), s.When(active, s.TextColor(p.accent)))
				})
		}
		button("B", locales.Bold(), s.FontWeight(s.Bold), func() bool { return format.Get().Bold == richtext.FormatOn }, doc.ToggleBold)
		button("I", locales.Italic(), s.Italic(true), func() bool { return format.Get().Italic == richtext.FormatOn }, doc.ToggleItalic)
		button("U", locales.Underline(), s.Underline(true), func() bool { return format.Get().Underline == richtext.FormatOn }, doc.ToggleUnderline)
		button("S", locales.Strikethrough(), s.Strikethrough(true), func() bool { return format.Get().Strikethrough == richtext.FormatOn }, doc.ToggleStrikethrough)
	})
}

// saveText 原位保存正文与格式，保留来源、复制时间和列表归属
func (a *App) saveText(d *textDraft) error {
	text, html := d.plain.Peek(), ""
	if d.mode.Peek() == richMode {
		t := d.doc.Text()
		// 未编辑时跳过 HTML 重新编码，保留来源应用的完整样式
		if d.record.HTML != "" && t.Equal(d.original) {
			return nil
		}
		text, html = t.PlainText(), t.HTML()
	}
	if text == "" {
		return errors.New(locales.TextRequired())
	}
	if text == d.record.Text && html == d.record.HTML {
		return nil
	}
	updated, ok, err := a.st.UpdatePreview(d.record.ID, nil, "", func(r *types.Record) {
		clip.SetText(r, text, html)
	})
	if err != nil {
		return errors.New(storageErrorMessage(err))
	}
	if !ok {
		return errors.New(locales.RecordMissing())
	}
	a.reload()
	if a.settings.LinkPreview && updated.URL != "" && updated.URL != d.record.URL {
		a.queueLinkPreview(updated.ID, updated.URL)
	}
	return nil
}
