package app

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"gopaste/internal/locales"
	"gopaste/internal/types"
)

// TestEmptySearchLayout 验证两种面板的无结果提示居中显示，清空搜索后恢复记录
func TestEmptySearchLayout(t *testing.T) {
	t.Setenv("MYGO_LOCALE", "zh-Hans")
	for _, theme := range []int{themeClassic, themeGlass} {
		for _, form := range []int{formPanel, formBar} {
			t.Run(fmt.Sprintf("theme-%d-form-%d", theme, form), func(t *testing.T) {
				a := NewApp()
				defer a.cancel()
				a.settings = types.DefaultSettings()
				a.settings.Theme = theme
				a.settings.CustomTabs = []types.Tab{{ID: "notes", Name: "备忘"}}
				a.form.Set(form)
				initTestStore(t, a, &types.Record{ID: "note", Kind: types.KindText, Text: "备忘内容", ListID: "notes"})
				width, height := float32(panelWidth), float32(panelHeight)
				if form == formBar {
					width, height = 980, barHeight
				}
				tt := ui.NewTester(a.view, width, height)
				defer tt.Close()
				tt.SetLocale("zh-Hans")
				if err := tt.Click("备忘"); err != nil {
					t.Fatal(err)
				}
				posted := make(chan func(), 8)
				a.post = func(fn func()) { posted <- fn }
				tt.Type("lo")
				if !a.searching.Peek() || tt.HasText(locales.EmptySearchHint()) {
					t.Fatal("查询期间提前显示了无结果提示")
				}
				timeout := time.NewTimer(3 * time.Second)
				defer timeout.Stop()
				for a.searching.Peek() {
					select {
					case apply := <-posted:
						apply()
						tt.Frame()
					case <-timeout.C:
						t.Fatal("等待搜索超时")
					}
				}
				if len(a.vis.Peek()) != 0 {
					t.Fatal("搜索应没有结果")
				}
				// 检查提示的实际尺寸以及在列表内容区内的位置
				checkLayout := func() {
					t.Helper()
					tab, ok := tt.Find("备忘")
					if !ok {
						t.Fatal("未找到分类标签")
					}
					for _, label := range []string{locales.SearchNotFound("lo"), locales.EmptySearchHint()} {
						bounds, ok := tt.Find(label)
						offset := bounds.X + bounds.W/2 - width/2
						if !ok || bounds.W < 50 || bounds.H <= 0 || bounds.H > 32 || max(offset, -offset) > 2 || bounds.Y <= tab.Y+tab.H || bounds.Y+bounds.H >= height-statusHeight {
							t.Fatalf("无结果提示 %q 未完整居中显示：%+v", label, bounds)
						}
					}
				}
				checkLayout()
				if form == formPanel {
					width, height = panelMinWidth, panelMinHeight
					tt.Resize(width, height)
					checkLayout()
				}
				tt.Key(0, ui.KeyEscape)
				if len(a.vis.Peek()) != 1 || !tt.HasText("备忘内容") || tt.HasText(locales.EmptySearchHint()) {
					t.Fatal("清空搜索后未恢复列表")
				}
			})
		}
	}
}
