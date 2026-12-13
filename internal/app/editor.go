package app

import (
	"errors"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"gopaste/internal/clip"
	"gopaste/internal/locales"
	"gopaste/internal/types"
)

// textDraft 将纯文本草稿与原记录分开，取消时不改动原文和格式
type textDraft struct {
	record *types.Record
	plain  *ui.Signal[string]
}

// editableText 允许编辑文本及由文本识别出的链接和颜色
func editableText(r *types.Record) bool {
	return r.Kind == types.KindText || r.Kind == types.KindLink || r.Kind == types.KindColor
}

// editText 按需读取完整正文，用来源应用提供的纯文本初始化草稿
func (a *App) editText(r *types.Record) {
	r = a.fullRecord(r)
	if r == nil {
		a.toast(locales.RecordMissing())
		return
	}
	d := &textDraft{record: r, plain: ui.NewSignal(r.Text)}
	a.prompt.Set(&promptState{draft: d, okText: locales.Save, err: ui.NewSignal("")})
}

// textEditor 显示多行纯文本输入框并自动聚焦
func (a *App) textEditor(p palette, d *textDraft) {
	ui.Text(locales.EditText()).Style(s.FontSize(13), s.FontWeight(s.Bold), s.TextColor(p.text))
	editor := ui.TextArea(d.plain).Label(locales.EditText())
	a.themeControl(editor).Style(s.Grow(1), s.Shrink(1), s.MinHeight(44)).AutoFocus()
}

// saveText 仅在正文改变后按纯文本原位保存，避免粘贴时使用旧 HTML
func (a *App) saveText(d *textDraft) error {
	text := d.plain.Peek()
	if text == d.record.Text {
		return nil
	}
	if text == "" {
		return errors.New(locales.TextRequired())
	}
	updated, ok, err := a.st.UpdatePreview(d.record.ID, nil, "", func(r *types.Record) {
		clip.SetText(r, text, "")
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
