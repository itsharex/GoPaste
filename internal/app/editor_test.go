package app

import (
	"fmt"
	"strings"
	"testing"

	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"

	"gopaste/internal/types"
)

// TestEditFullText 验证编辑使用完整正文、未修改时保留原始 HTML、保存后刷新检索与去重
func TestEditFullText(t *testing.T) {
	a := NewApp()
	a.settings = types.DefaultSettings()
	a.settings.LinkPreview = false
	text := strings.Repeat("正文", 600) + "末尾"
	html := "<b style='color:red'>" + text + "</b>"
	initTestStore(t, a, &types.Record{ID: "note", Kind: types.KindText, Text: text, HTML: html})
	a.editText(a.selected())
	d := a.prompt.Peek().draft
	if d.doc.Text().PlainText() != text || !d.doc.Text().AttributesAt(0).Bold() {
		t.Fatal("编辑的富文本被摘要截断或缺失样式")
	}
	a.acceptPrompt()
	if got, _ := a.st.Get("note"); got.HTML != html {
		t.Fatal("未修改的内容被重新编码")
	}
	a.query.Set("末尾")
	a.filtered()
	a.editText(a.selected())
	d = a.prompt.Peek().draft
	d.mode.Set(plainMode)
	d.switchMode()
	d.plain.Set("#abc")
	a.acceptPrompt()
	got, _ := a.st.Get("note")
	if len(a.vis.Peek()) != 0 || got.Kind != types.KindColor || got.Color != "#aabbcc" || got.HTML != "" {
		t.Fatal("保存后搜索、颜色识别或格式未更新")
	}
	rec, merged := a.st.Add(&types.Record{Kind: types.KindColor, Text: "#abc", Color: "#aabbcc"})
	if !merged || rec.ID != "note" {
		t.Fatal("再次复制编辑后的文本时未合并原记录")
	}
}

// TestEditFailureKeepsDraft 验证空内容和容量不足时原文与草稿均保留，修改后仍可保存
func TestEditFailureKeepsDraft(t *testing.T) {
	a := NewApp()
	a.settings = types.DefaultSettings()
	a.settings.HistoryLimitMiB = 1
	initTestStore(t, a, &types.Record{ID: "new", Kind: types.KindText, Text: strings.Repeat("a", 300<<10)},
		&types.Record{ID: "old", Kind: types.KindText, Text: "原文"})
	a.editText(a.recordAt(1))
	ps := a.prompt.Peek()
	// 两条记录单独均未超限，合并计量时旧记录会被裁剪
	for _, text := range []string{"", strings.Repeat("b", 300<<10)} {
		ps.draft.plain.Set(text)
		a.acceptPrompt()
		got, ok := a.st.Get("old")
		if !ok || got.Text != "原文" || a.prompt.Peek() != ps || ps.err.Peek() == "" || ps.draft.plain.Peek() != text {
			t.Fatal("保存失败后未保留原文、草稿或错误提示")
		}
	}
	ps.draft.plain.Set("修订")
	a.acceptPrompt()
	if got, ok := a.st.Get("old"); !ok || got.Text != "修订" || a.prompt.Peek() != nil || a.recordAt(1).ID != "old" {
		t.Fatal("修订后未在原位置保存")
	}
}

// TestEditClipboardText 验证两种面板中编辑、切换格式、粘贴、取消与原位保存
func TestEditClipboardText(t *testing.T) {
	for _, form := range []int{formBar, formPanel} {
		for _, theme := range []int{themeClassic, themeGlass} {
			t.Run(fmt.Sprintf("%d-%d", form, theme), func(t *testing.T) {
				a := NewApp()
				a.form.Set(form)
				a.settings = types.DefaultSettings()
				a.settings.Theme = theme
				initTestStore(t, a, &types.Record{ID: "note", Kind: types.KindText, Text: "原文", Source: types.Source{AppName: "Notes"}, ListID: "work"})
				before, _ := a.st.Get("note")
				w, h := panelMinWidth, panelMinHeight
				if form == formBar {
					w, h = 980, barHeight
				}
				tt := ui.NewTester(a.view, float32(w), float32(h))
				defer tt.Close()
				click := func(label string) {
					t.Helper()
					if err := tt.Click(label); err != nil {
						t.Fatal(err)
					}
					tt.Frame()
				}
				if err := tt.RightClick("原文"); err != nil {
					t.Fatal(err)
				}
				if err := tt.ChooseMenuItem("编辑文本"); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
				tt.Key(ui.Cmd, ui.KeyA)
				tt.Type("新内容")
				tt.Key(0, ui.KeyEnter)
				tt.Type("第二行")
				click("富文本")
				tt.Key(ui.Cmd, ui.KeyA)
				click("加粗")
				click("纯文本")
				click("富文本")
				click("保存")
				got, ok := a.st.Get("note")
				if !ok || a.prompt.Peek() != nil || got.Text != "新内容\n第二行" || !richtext.ParseHTML(got.HTML).AttributesAt(0).Bold() {
					t.Fatalf("富文本没有保存：%+v", got)
				}
				if got.Source != before.Source || got.ListID != before.ListID || !got.CreatedAt.Equal(before.CreatedAt) || got.Hash == before.Hash || got.Bytes != int64(len(got.Text)+len(got.HTML)) {
					t.Fatal("编辑后记录元数据不正确")
				}
				if !tt.HasText("新内容") || tt.HasText("原文") {
					t.Fatalf("记录卡片未更新：%v", tt.Texts())
				}
				data, err := a.clipboardData(a.selected(), false)
				if err != nil {
					t.Fatal(err)
				}
				if html, err := data.Read(transfer.HTML); err != nil || string(html) != got.HTML {
					t.Fatal("编辑后的粘贴数据缺少格式")
				}
				a.openPreview()
				// 测试窗口需手动模拟贴底预览向上展开的高度
				if form == formBar {
					tt.Resize(float32(w), float32(h+barPreview))
				}
				tt.Frame()
				click("编辑文本")
				tt.Key(ui.Cmd, ui.KeyA)
				tt.Type("丢弃")
				tt.Key(0, ui.KeyEscape)
				if a.prompt.Peek() != nil || a.detail.Peek().Text != got.Text {
					t.Fatal("取消编辑改变了预览")
				}
				click("编辑文本")
				click("纯文本")
				tt.Key(ui.Cmd, ui.KeyA)
				tt.Type("  纯文本🙂  ")
				tt.Key(ui.Cmd, ui.KeyS)
				if r := a.detail.Peek(); a.prompt.Peek() != nil || r.Text != "  纯文本🙂  " || r.HTML != "" {
					t.Fatalf("纯文本未保留空格或未移除格式：%+v", r)
				}
			})
		}
	}
}
