package app

import (
	"fmt"
	"math"
	"reflect"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"gopaste/internal/types"
)

// TestPointerPanelAvoidsCursor 验证浮动面板在屏幕边缘和大尺寸下避开鼠标并保留已保存尺寸
func TestPointerPanelAvoidsCursor(t *testing.T) {
	area := mygo.Rectangle{X: -1440, Y: 24, Width: 1440, Height: 876}
	for _, tc := range []struct {
		name     string
		point    mygo.Point
		area     mygo.Rectangle
		settings types.Settings
	}{
		{name: "屏幕中央", point: mygo.Point{X: -720, Y: 462}, area: area},
		{name: "屏幕左侧", point: mygo.Point{X: -1430, Y: 462}, area: area},
		{name: "屏幕右侧", point: mygo.Point{X: -10, Y: 462}, area: area},
		{name: "屏幕顶部", point: mygo.Point{X: -720, Y: 34}, area: area},
		{name: "屏幕底部", point: mygo.Point{X: -720, Y: 890}, area: area},
		{name: "大尺寸面板", point: mygo.Point{X: -720, Y: 462}, area: area, settings: types.Settings{PanelWidth: 2000, PanelHeight: 1200}},
		{name: "小屏幕", point: mygo.Point{X: 320, Y: 240}, area: mygo.Rectangle{Width: 640, Height: 480}},
		{name: "上方屏幕", point: mygo.Point{X: -720, Y: -462}, area: mygo.Rectangle{X: -1440, Y: -900, Width: 1440, Height: 876}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := NewApp()
			a.form.Set(formPanel)
			a.settings = tc.settings
			bounds := a.windowBounds(tc.point, tc.area, nil)
			if tc.point.X > bounds.X-18 && tc.point.X < bounds.X+bounds.Width+18 &&
				tc.point.Y > bounds.Y-18 && tc.point.Y < bounds.Y+bounds.Height+18 {
				t.Fatalf("面板未避开鼠标：鼠标 %+v，窗口 %+v", tc.point, bounds)
			}
			if bounds.Width <= 0 || bounds.Height <= 0 || bounds.X < tc.area.X+10 || bounds.Y < tc.area.Y+10 ||
				bounds.X+bounds.Width > tc.area.X+tc.area.Width-10 || bounds.Y+bounds.Height > tc.area.Y+tc.area.Height-10 {
				t.Fatalf("面板超出工作区：窗口 %+v，工作区 %+v", bounds, tc.area)
			}
			if !reflect.DeepEqual(a.settings, tc.settings) {
				t.Fatal("自动避让鼠标覆盖了已保存尺寸")
			}
		})
	}
}

// TestWindowBounds 验证两种形态的尺寸恢复、预览扩展和多屏工作区限制
func TestWindowBounds(t *testing.T) {
	area := mygo.Rectangle{X: -1440, Y: 24, Width: 1440, Height: 876}
	pt := mygo.Point{X: -40, Y: 850}
	for _, tc := range []struct {
		name     string
		form     int
		preview  bool
		settings types.Settings
		want     mygo.Rectangle
	}{
		{name: "长条默认尺寸", want: mygo.Rectangle{X: -1440, Y: 662, Width: 1440, Height: 238}},
		{name: "长条恢复高度", settings: types.Settings{BarHeight: 400}, want: mygo.Rectangle{X: -1440, Y: 500, Width: 1440, Height: 400}},
		{name: "预览追加高度", preview: true, settings: types.Settings{BarHeight: 400}, want: mygo.Rectangle{X: -1440, Y: 194, Width: 1440, Height: 706}},
		{name: "预览不超出屏幕", preview: true, settings: types.Settings{BarHeight: 800}, want: area},
		{name: "面板默认尺寸", form: formPanel, want: mygo.Rectangle{X: -442, Y: 236, Width: 432, Height: 596}},
		{name: "面板恢复缩小尺寸", form: formPanel, settings: types.Settings{PanelWidth: 380, PanelHeight: 400}, want: mygo.Rectangle{X: -390, Y: 432, Width: 380, Height: 400}},
		{name: "面板限制最小尺寸", form: formPanel, settings: types.Settings{PanelWidth: 100, PanelHeight: 100}, want: mygo.Rectangle{X: -370, Y: 512, Width: 360, Height: 320}},
		{name: "面板限制最大尺寸", form: formPanel, settings: types.Settings{PanelWidth: 2000, PanelHeight: 1200}, want: mygo.Rectangle{X: -1430, Y: 34, Width: 1372, Height: 856}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := NewApp()
			a.form.Set(tc.form)
			a.preview.Set(tc.preview)
			a.settings = tc.settings
			if got := a.windowBounds(pt, area, nil); got != tc.want {
				t.Fatalf("窗口位置与尺寸：得到 %+v，期望 %+v", got, tc.want)
			}
			if !reflect.DeepEqual(a.settings, tc.settings) {
				t.Fatal("屏幕限制不应覆盖已保存的尺寸")
			}
		})
	}
}

// TestPreviewKeepsWindowBounds 验证移动鼠标后预览保留浮动面板边界且长条仍在原屏幕展开与收起
func TestPreviewKeepsWindowBounds(t *testing.T) {
	area := mygo.Rectangle{X: -1440, Y: 24, Width: 1440, Height: 876}
	for _, tc := range []struct {
		name    string
		form    int
		current mygo.Rectangle
		expand  mygo.Rectangle
	}{
		{"浮动面板", formPanel, mygo.Rectangle{X: -900, Y: 180, Width: 400, Height: 500}, mygo.Rectangle{X: -900, Y: 180, Width: 400, Height: 500}},
		{"贴底长条", formBar, mygo.Rectangle{X: -1440, Y: 662, Width: 1440, Height: 238}, mygo.Rectangle{X: -1440, Y: 356, Width: 1440, Height: 544}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := NewApp()
			a.form.Set(tc.form)
			for _, pt := range []mygo.Point{{X: -1200, Y: 50}, {X: -40, Y: 850}, {X: 1600, Y: 600}} {
				a.preview.Set(true)
				expanded := a.windowBounds(pt, area, &tc.current)
				if expanded != tc.expand {
					t.Fatalf("移动鼠标后打开预览改变了位置：得到 %+v，期望 %+v", expanded, tc.expand)
				}
				a.preview.Set(false)
				if got := a.windowBounds(pt, area, &expanded); got != tc.current {
					t.Fatalf("关闭预览未恢复原边界：得到 %+v，期望 %+v", got, tc.current)
				}
			}
		})
	}
}

// TestBarResizeLayout 验证贴边卡片随高度等比变宽且状态栏保持在底部
func TestBarResizeLayout(t *testing.T) {
	a := NewApp()
	records := []*types.Record{
		{ID: "first", Kind: types.KindText, Text: "resize-check"},
		{ID: "second", Kind: types.KindText, Text: "resize-next"},
	}
	initTestStore(t, a, records...)
	tt := ui.NewTester(func() { a.barView(pal()) }, 1180, barHeight)
	for _, height := range []int{barHeight, 400, barHeight, barHeight + barPreview} {
		a.preview.Set(height == barHeight+barPreview)
		a.detail.Set(&types.Record{Kind: types.KindText, Text: "preview-detail"})
		tt.Resize(1180, float32(height))
		tt.Frame()
		r, ok := tt.Find("2 条")
		if !ok || r.Y < float32(height-30) || r.Y+r.H > float32(height) {
			t.Fatalf("窗口高度 %d 的状态栏位置不正确：%+v", height, r)
		}
		first, ok := tt.Find("resize-check")
		next, nextOK := tt.Find("resize-next")
		cardHeight := height - barHeight + cardH
		if a.preview.Peek() {
			cardHeight -= barPreview
		}
		wantWidth := float32(cardHeight) * cardW / cardH
		if !ok || !nextOK || math.Abs(float64(next.X-first.X-cardGap-wantWidth)) > 0.1 {
			t.Fatalf("窗口高度 %d 的卡片宽度未等比调整：得到 %v，预期 %v", height, next.X-first.X-cardGap, wantWidth)
		}
	}
}

// TestBarResizeScrollAnchor 验证连续缩放保持中间记录的相对位置和末屏的右边界
func TestBarResizeScrollAnchor(t *testing.T) {
	a := NewApp()
	defer a.cancel()
	var records []*types.Record
	for i := range 120 {
		id := fmt.Sprintf("item-%03d", i)
		records = append(records, &types.Record{ID: id, Kind: types.KindText, Text: id})
	}
	initTestStore(t, a, records...)
	tt := ui.NewTester(func() { a.barStrip(pal()) }, 1180, barHeight)
	defer tt.Close()
	for _, atEnd := range []bool{false, true} {
		const index = 67.25
		x := float32(index * (cardW + cardGap))
		if atEnd {
			x = a.strip.MaxX()
		}
		a.scrollStrip(x)
		tt.Frame()
		for _, h := range []float32{244, 280, 364, 418, 340, 256, barHeight} {
			tt.Resize(1180, h)
			tt.Frame()
			got := a.strip.X()
			if atEnd {
				if got != a.strip.MaxX() || !tt.HasText("item-119") {
					t.Fatalf("高度 %v 时末条离开视口，位置 %v，上限 %v", h, got, a.strip.MaxX())
				}
				continue
			}
			width, _ := a.barCardSize(h)
			if math.Abs(float64(got-index*(width+cardGap))) > 0.1 || !tt.HasText("item-067") {
				t.Fatalf("高度 %v 时记录位置漂移到 %v", h, got/(width+cardGap))
			}
		}
	}
}

// TestPasteAsAnchor 验证粘贴格式菜单锚点跟随选中记录、滚动、窗口尺寸及预览区域
func TestPasteAsAnchor(t *testing.T) {
	for _, form := range []int{formBar, formPanel} {
		for _, theme := range []int{themeClassic, themeGlass} {
			a := NewApp()
			a.form.Set(form)
			a.settings = types.DefaultSettings()
			a.settings.Theme = theme
			var records []*types.Record
			for i := range 20 {
				text := fmt.Sprintf("anchor-record-%02d", i)
				records = append(records, &types.Record{ID: text, Kind: types.KindText, Text: text})
			}
			initTestStore(t, a, records...)
			tt := ui.NewTester(a.view, 1180, panelHeight)
			previous := a.pasteAnchor.Bounds()
			next := ui.KeyDown
			if form == formBar {
				next = ui.KeyRight
			}
			for i := 1; i <= 17; i++ {
				tt.Key(0, next)
				anchor := a.pasteAnchor.Bounds()
				text, ok := tt.Find(a.selected().Text)
				if a.sel.Peek() != i || !ok || anchor.W <= 0 || anchor.H <= 0 ||
					text.X < anchor.X || text.Y < anchor.Y || text.X+text.W > anchor.X+anchor.W+1 || text.Y+text.H > anchor.Y+anchor.H+1 {
					t.Fatalf("形态 %d 主题 %d 第 %d 项锚点未跟随记录：锚点 %+v，文本 %+v", form, theme, i, anchor, text)
				}
				if i == 1 && anchor == previous {
					t.Fatal("切换记录后菜单锚点仍停留在原位置")
				}
				if anchor.X < 0 || anchor.Y < 0 || anchor.X+anchor.W > 1181 || anchor.Y+anchor.H > panelHeight+1 {
					t.Fatalf("滚动后菜单锚点未使用可见记录的位置：%+v", anchor)
				}
			}
			tt.Resize(1280, panelHeight+40)
			anchor := a.pasteAnchor.Bounds()
			text, ok := tt.Find(a.selected().Text)
			if !ok || text.X < anchor.X || text.Y < anchor.Y || text.X > anchor.X+anchor.W || text.Y > anchor.Y+anchor.H {
				t.Fatalf("窗口缩放后锚点未跟随选中记录：%+v，%+v", anchor, text)
			}
			a.openPreview()
			tt.Frame()
			preview := a.pasteAnchor.Bounds()
			if preview == anchor || preview.W <= 0 || preview.H <= 0 || form == formBar && preview.H != barPreview {
				t.Fatalf("预览菜单仍使用卡片位置：%+v", preview)
			}
			a.closePreview()
			tt.Frame()
			if a.pasteAnchor.Bounds() == preview {
				t.Fatal("关闭预览后未恢复记录的菜单锚点")
			}
		}
	}
}
