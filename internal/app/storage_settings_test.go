package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"gopaste/internal/types"
)

// TestHistoryStorageSetting 验证容量输入可见、可编辑并持久化设置
func TestHistoryStorageSetting(t *testing.T) {
	st, err := openTestStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	a := NewApp()
	a.st, a.settings = st, st.Settings()
	tt := ui.NewTester(func() { a.settingsHistory(pal()) }, 560, 400)
	unit, ok := tt.Find("MiB")
	if !ok || unit.Y < 0 || unit.Y+unit.H > 400 {
		t.Fatal("历史容量控件未显示")
	}
	if os.Getenv("SHOTS") != "" {
		out := filepath.Join("..", "..", ".mygo", "shots")
		if err := os.MkdirAll(out, 0o755); err != nil {
			t.Fatal(err)
		}
		writePNG(t, filepath.Join(out, "history-storage.png"), tt.Image())
	}
	// 输入框位于容量单位左侧，避开右侧的步进按钮
	tt.ClickAt(ui.Point{X: unit.X - 110, Y: unit.Y + unit.H/2})
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("512")
	if a.settings.HistoryLimitMiB != 512 || st.Settings().HistoryLimitMiB != 512 {
		t.Fatalf("容量修改未保存：%+v", a.settings)
	}
	a.setSetting(func(s *types.Settings) { s.Theme = themeGlass })
	if st.Settings().HistoryLimitMiB != 512 {
		t.Fatal("切换主题丢失容量设置")
	}
}

// TestResizeSave 验证连续缩放合并写入，退出前同步保存且不覆盖其他设置
func TestResizeSave(t *testing.T) {
	a := NewApp()
	defer a.cancel()
	a.settings = types.DefaultSettings()
	initTestStore(t, a)
	posted := make(chan func(), 4)
	a.post = func(fn func()) { posted <- fn }
	for i := range 50 {
		a.queueResize(formPanel, 500+i, 700+i)
	}
	if a.st.Settings().PanelHeight != 0 {
		t.Fatal("拖动中反复写入了尺寸")
	}
	a.setSetting(func(s *types.Settings) { s.Theme = themeGlass })
	a.hide()
	saved := a.st.Settings()
	if saved.PanelHeight != 749 || saved.PanelWidth != 549 || saved.Theme != themeGlass || a.pendingResize != nil {
		t.Fatal("隐藏前未保存最新尺寸和偏好")
	}
	a.queueResize(formBar, 0, 300)
	a.queueResize(formBar, 0, saved.BarHeight)
	if a.pendingResize != nil {
		t.Fatal("回到原尺寸仍有待保存任务")
	}
}

// TestSaveTabFailure 验证写入失败时保留原列表、搜索条件与当前表单
func TestSaveTabFailure(t *testing.T) {
	a := NewApp()
	defer a.cancel()
	a.settings = types.DefaultSettings()
	initTestStore(t, a)
	a.query.Set("未完成")
	a.newTab(false)
	ps := a.prompt.Peek()
	ps.value = "暂存"
	if err := a.st.Close(); err != nil {
		t.Fatal(err)
	}
	a.acceptPrompt()
	if a.prompt.Peek() != ps || ps.err.Peek() == "" || a.query.Peek() != "未完成" || len(a.settings.CustomTabs) != 0 {
		t.Fatal("写入失败仍提交了列表表单")
	}
}
