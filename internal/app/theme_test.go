package app

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"os"
	"path/filepath"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"gopaste/internal/locales"
	"gopaste/internal/types"
)

// TestThemedControls 验证两种主题明暗外观中的按钮禁用、文本编辑、数字范围与选择控件键盘操作
func TestThemedControls(t *testing.T) {
	for _, theme := range []int{themeClassic, themeGlass} {
		for _, dark := range []bool{false, true} {
			t.Run(fmt.Sprintf("theme-%d-dark-%v", theme, dark), func(t *testing.T) {
				a := NewApp()
				a.settings.Theme = theme
				text, choice := ui.NewSignal(""), ui.NewSignal("甲")
				number, segment, clicks, disabled := ui.NewSignal(float64(2)), ui.NewSignal(0), 0, false
				tt := ui.NewTester(func() {
					c := ui.Current()
					a.applyTheme()
					c.Root().Style(s.Background(s.Palette.Background))
					ui.Column().Style(s.Padding(12), s.Gap(8)).Children(func() {
						ui.Row().Style(s.Gap(8)).Children(func() {
							a.themeButton("执行操作").OnClick(func() {
								clicks++
							})
							a.themePrimaryButton("不可用操作").Disabled(true).OnClick(func() {
								disabled = true
							})
						})
						a.themeTextInput(text).Label("输入框")
						a.themeNumberInput(number, 1, 4, 1, "数量").Style(s.AlignSelf(s.Start))
						a.themeSegmented(segment, "第一项", "第二项")
						a.themeSelect(choice, []string{"甲", "乙"}).Label("选择框")
					})
				}, 360, 320)
				tt.SetDark(dark)
				// click 点击指定控件并检查其可访问入口
				click := func(label string) {
					t.Helper()
					if err := tt.Click(label); err != nil {
						t.Fatal(err)
					}
				}
				click("执行操作")
				tt.Key(0, ui.KeySpace)
				click("不可用操作")
				if clicks != 2 || disabled {
					t.Fatal("按钮点击、键盘或禁用行为不正确")
				}
				click("输入框")
				tt.Type("测试输入")
				if text.Peek() != "测试输入" {
					t.Fatal("输入框未保留编辑内容")
				}
				click("数量")
				tt.Key(ui.Cmd, ui.KeyA)
				tt.Type("3")
				tt.Key(0, ui.KeyUp)
				tt.Key(0, ui.KeyUp)
				if number.Peek() != 4 {
					t.Fatalf("数字编辑或步进范围不正确：%v", number.Peek())
				}
				click("Decrease")
				click("Increase")
				click("Increase")
				if number.Peek() != 4 {
					t.Fatalf("上下步进按钮或边界禁用不正确：%v", number.Peek())
				}
				click("第二项")
				if segment.Peek() != 1 {
					t.Fatal("分段点击未切换选项")
				}
				tt.Key(0, ui.KeyLeft)
				if segment.Peek() != 0 {
					t.Fatal("分段方向键未切换选项")
				}
				click("选择框")
				tt.Key(0, ui.KeyDown)
				tt.Key(0, ui.KeyEnter)
				if choice.Peek() != "乙" {
					t.Fatal("下拉框方向键与确认未选择选项")
				}
				click("选择框")
				if os.Getenv("SHOTS") != "" {
					out := filepath.Join("..", "..", ".mygo", "shots")
					if err := os.MkdirAll(out, 0o755); err != nil {
						t.Fatal(err)
					}
					writePNG(t, filepath.Join(out, fmt.Sprintf("controls-theme-%d-dark-%v.png", theme, dark)), tt.Image())
				}
				tt.Key(0, ui.KeyEscape)
				if choice.Peek() != "乙" || tt.HasText("甲") {
					t.Fatal("关闭下拉浮层后选择丢失或选项未隐藏")
				}
			})
		}
	}
}

// TestGlassSegmentedAnimation 验证不同宽度选项的滑块过渡、控件独立性与减少动态效果设置
func TestGlassSegmentedAnimation(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(fmt.Sprintf("dark-%v", dark), func(t *testing.T) {
			a := NewApp()
			a.settings.Theme = themeGlass
			first, second := ui.NewSignal(0), ui.NewSignal(0)
			tt := ui.NewTester(func() {
				c := ui.Current()
				a.applyTheme()
				c.Root().Style(s.Background(s.Palette.Background))
				ui.Column().Style(s.Padding(12), s.Gap(12)).Children(func() {
					a.themeSegmented(first, "短", "较长的选项", "末项").Label("第一组")
					a.themeSegmented(second, "独立选项", "第二组末项").Label("第二组")
				})
			}, 360, 120)
			tt.SetDark(dark)
			// snapshot 提取指定分段控件的像素以比较滑块位置
			snapshot := func(label string) []byte {
				t.Helper()
				r, ok := tt.Find(label)
				if !ok {
					t.Fatalf("未显示分段控件 %s", label)
				}
				crop := image.NewRGBA(image.Rect(0, 0, int(r.W), int(r.H)))
				draw.Draw(crop, crop.Bounds(), tt.Image(), image.Pt(int(r.X), int(r.Y)), draw.Src)
				return crop.Pix
			}
			initial, independent := snapshot("第一组"), snapshot("第二组")
			first.Set(1)
			tt.Frame()
			tt.Advance(70 * time.Millisecond)
			middle := snapshot("第一组")
			tt.Advance(140 * time.Millisecond)
			end := snapshot("第一组")
			if bytes.Equal(initial, middle) || bytes.Equal(middle, end) || bytes.Equal(initial, end) {
				t.Fatal("滑块未经过中间位置移动至不同宽度的选项")
			}
			if !bytes.Equal(independent, snapshot("第二组")) {
				t.Fatal("第一组的动画影响了独立分段控件")
			}
			tt.SetPreferences(ui.Preferences{ReduceMotion: true})
			first.Set(0)
			tt.Frame()
			if !bytes.Equal(initial, snapshot("第一组")) {
				t.Fatal("减少动态效果时滑块未立即回到首项")
			}
		})
	}
}

// TestThemeSwitchInteraction 验证两种主题开关的点击、聚焦、键盘切换与禁用行为
func TestThemeSwitchInteraction(t *testing.T) {
	for _, theme := range []int{themeClassic, themeGlass} {
		t.Run(fmt.Sprintf("theme-%d", theme), func(t *testing.T) {
			a := NewApp()
			a.settings.Theme = theme
			on, disabled := ui.NewSignal(false), ui.NewSignal(false)
			tt := ui.NewTester(func() {
				a.applyTheme()
				a.themeSwitch(on).Label("测试开关").Disabled(disabled)
			}, 80, 40)
			if err := tt.Click("测试开关"); err != nil || !on.Peek() || !tt.Focused("测试开关") {
				t.Fatalf("点击开关未启用或未聚焦：%v", err)
			}
			tt.Key(0, ui.KeySpace)
			if on.Peek() {
				t.Fatal("空格未关闭开关")
			}
			disabled.Set(true)
			tt.Frame()
			tt.ClickAt(ui.Point{X: 18, Y: 10})
			tt.Key(0, ui.KeySpace)
			if on.Peek() {
				t.Fatal("禁用开关仍响应点击或空格")
			}
		})
	}
}

// TestGlassSwitchFeedback 验证明暗外观中的静止白色滑块、交互玻璃与减少动态效果及透明度设置
func TestGlassSwitchFeedback(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(fmt.Sprintf("dark-%v", dark), func(t *testing.T) {
			a := NewApp()
			a.settings.Theme = themeGlass
			on := ui.NewSignal(false)
			tt := ui.NewTester(func() {
				c := ui.Current()
				a.applyTheme()
				c.Root().Style(s.Background(s.Palette.Surface))
				ui.Box().Style(s.Padding(16)).Children(func() {
					a.themeSwitch(on).Label("玻璃开关")
				})
			}, 100, 60)
			tt.SetScale(2)
			tt.SetDark(dark)
			r, ok := tt.Find("玻璃开关")
			if !ok {
				t.Fatal("未显示玻璃开关")
			}
			x, y := r.X+r.W/2, r.Y+r.H/2
			out := ""
			if os.Getenv("SHOTS") != "" {
				out = filepath.Join("..", "..", ".mygo", "shots")
				if err := os.MkdirAll(out, 0o755); err != nil {
					t.Fatal(err)
				}
			}
			// capture 保存开关状态供外观比对
			capture := func(state string) {
				if out != "" {
					writePNG(t, filepath.Join(out, fmt.Sprintf("glass-switch-%s-dark-%v.png", state, dark)), tt.Image())
				}
			}
			// whiteKnob 验证静止滑块中心保持白色
			whiteKnob := func(at float32) {
				t.Helper()
				pixel := tt.Image().RGBAAt(int((r.X+r.W*at)*2), int(y*2))
				if pixel.R < 245 || pixel.G < 245 || pixel.B < 245 {
					t.Fatalf("静止滑块不是白色：%v", pixel)
				}
			}
			whiteKnob(1.0 / 3)
			capture("off")
			tt.Press(ui.Point{X: x, Y: y}, 0)
			start := bytes.Clone(tt.Image().Pix)
			tt.Advance(75 * time.Millisecond)
			middle := bytes.Clone(tt.Image().Pix)
			tt.Advance(150 * time.Millisecond)
			if bytes.Equal(start, middle) || bytes.Equal(middle, tt.Image().Pix) {
				t.Fatal("按压未经过中间形态完成玻璃变形")
			}
			tt.Release(ui.Point{X: x, Y: y})
			if !on.Peek() {
				t.Fatal("释放玻璃开关后未启用")
			}
			tt.Advance(200 * time.Millisecond)
			whiteKnob(2.0 / 3)
			capture("on")
			tt.SetPreferences(ui.Preferences{ReduceMotion: true})
			tt.Press(ui.Point{X: x, Y: y}, 0)
			tt.MoveTo(ui.Point{X: x + 4, Y: y})
			capture("drag")
			instant := bytes.Clone(tt.Image().Pix)
			tt.Advance(200 * time.Millisecond)
			if !bytes.Equal(instant, tt.Image().Pix) {
				t.Fatal("减少动态效果时按压变形未立即完成")
			}
			tt.Release(ui.Point{X: x, Y: y})
			tt.SetPreferences(ui.Preferences{ReduceMotion: true, ReduceTransparency: true})
			tt.Press(ui.Point{X: x, Y: y}, 0)
			whiteKnob(0.5)
			tt.CancelPress()
		})
	}
}

// TestGlassSwitchDrag 验证拖动跟手、松手取值、取消、禁用与从右到左的开关交互
func TestGlassSwitchDrag(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, direction := range []ui.Direction{ui.LeftToRight, ui.RightToLeft} {
			for _, test := range []struct {
				name                       string
				on, want, cancel, disabled bool
				dx                         float32
			}{
				{name: "开启", dx: 10, want: true},
				{name: "关闭", on: true, dx: -10},
				{name: "保留关闭", dx: 3},
				{name: "保留开启", on: true, dx: -3, want: true},
				{name: "越界松手", dx: 40, want: true},
				{name: "取消拖动", dx: 10, cancel: true},
				{name: "禁用拖动", dx: 10, disabled: true},
			} {
				t.Run(fmt.Sprintf("%s-dark-%v-direction-%v", test.name, dark, direction), func(t *testing.T) {
					a := NewApp()
					a.settings.Theme = themeGlass
					saved := test.on
					tt := ui.NewTester(func() {
						c := ui.Current()
						a.applyTheme()
						c.Root().Style(s.Background(s.Palette.Surface))
						ui.Box().Style(s.Padding(16)).Children(func() {
							on := ui.NewSignal(saved)
							a.themeSwitch(on).Label("拖动开关").Disabled(test.disabled).OnChange(func() { saved = on.Peek() })
						})
					}, 100, 60)
					tt.SetDark(dark)
					tt.SetDirection(direction)
					tt.SetPreferences(ui.Preferences{ReduceMotion: true})
					r, ok := tt.Find("拖动开关")
					if !ok {
						t.Fatal("未显示拖动开关")
					}
					x, y, dx := r.X+r.W/3, r.Y+r.H/2, test.dx
					if test.on {
						x = r.X + r.W*2/3
					}
					if direction == ui.RightToLeft {
						x, dx = r.X+r.W-(x-r.X), -dx
					}
					tt.Press(ui.Point{X: x, Y: y}, 0)
					pressed := bytes.Clone(tt.Image().Pix)
					tt.MoveTo(ui.Point{X: x + dx, Y: y})
					if !test.disabled && bytes.Equal(pressed, tt.Image().Pix) {
						t.Fatal("拖动时滑块未跟随指针移动")
					}
					if saved != test.on {
						t.Fatal("松手前提交了开关状态")
					}
					if test.cancel {
						tt.CancelPress()
					} else {
						tt.Release(ui.Point{X: x + dx, Y: y})
					}
					if saved != test.want {
						t.Fatalf("松手后的开关状态为 %v，期望 %v", saved, test.want)
					}
				})
			}
		}
	}
}

// TestThemeSwitchAndPersistence 验证设置中切换主题会改变面板绘制并保存选择
func TestThemeSwitchAndPersistence(t *testing.T) {
	st, err := openTestStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	a := NewApp()
	a.st, a.settings = st, st.Settings()
	st.Add(&types.Record{ID: "preview", Kind: types.KindText, Text: "主题预览"})
	panel := ui.NewTester(a.view, 1180, barHeight)
	panel.Frame()
	classic := bytes.Clone(panel.Image().Pix)
	settings := ui.NewTester(func() { a.settingsAppearance(pal()) }, 560, 240)
	for _, choice := range []struct {
		label string
		theme int
	}{
		{label: "透明", theme: themeGlass},
		{label: "经典", theme: themeClassic},
		{label: "透明", theme: themeGlass},
	} {
		if err := settings.Click(choice.label); err != nil {
			t.Fatal(err)
		}
		if a.settings.Theme != choice.theme {
			t.Fatalf("主题未切换为 %s", choice.label)
		}
		panel.Frame()
		if same := bytes.Equal(classic, panel.Image().Pix); same != (choice.theme == themeClassic) {
			t.Fatalf("主题 %s 的面板绘制未正确切换", choice.label)
		}
	}
	reopened, err := openTestStore(st.Dir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = reopened.Close() })
	if reopened.Settings().Theme != themeGlass {
		t.Fatal("重新读取设置后主题选择丢失")
	}
}

// TestPanelSettingsMenu 验证两种主题与布局共用设置菜单且底栏不显示快捷键提示
func TestPanelSettingsMenu(t *testing.T) {
	for _, theme := range []int{themeClassic, themeGlass} {
		for _, form := range []int{formPanel, formBar} {
			t.Run(fmt.Sprintf("theme-%d-form-%d", theme, form), func(t *testing.T) {
				a := NewApp()
				a.form.Set(form)
				a.settings = types.DefaultSettings()
				a.settings.Theme = theme
				initTestStore(t, a)
				width, height := panelWidth, panelHeight
				if form == formBar {
					width, height = 1180, barHeight
				}
				tt := ui.NewTester(a.view, float32(width), float32(height))
				hint := locales.PanelHint(prettyHotkey(a.shortcutAccel("paste")), prettyHotkey(a.shortcutAccel("preview")))
				if tt.HasText(hint) {
					t.Fatal("底栏仍显示快捷键提示")
				}
				for _, paused := range []bool{true, false} {
					if err := tt.Click(locales.Settings()); err != nil {
						t.Fatal(err)
					}
					action := locales.Forever()
					if !paused {
						action = locales.ResumeRecording()
					}
					if err := tt.ChooseMenuItem(locales.PauseRecording(), action); err != nil {
						t.Fatal(err)
					}
					if a.settings.Paused != paused || a.st.Settings().Paused != paused {
						t.Fatal("设置菜单未保存暂停记录状态")
					}
				}
				if err := tt.Click(locales.Settings()); err != nil {
					t.Fatal(err)
				}
				target, label := formBar, locales.SwitchToBar()
				if form == formBar {
					target, label = formPanel, locales.SwitchToPointer()
				}
				if err := tt.ChooseMenuItem(label); err != nil || a.form.Peek() != target {
					t.Fatalf("设置菜单无法切换面板形态：%v", err)
				}
			})
		}
	}
}

// TestTabsScrollbarDrag 验证两种主题的横向滚动条保持悬停显示并支持拖动
func TestTabsScrollbarDrag(t *testing.T) {
	for _, theme := range []int{themeClassic, themeGlass} {
		t.Run(fmt.Sprintf("theme-%d", theme), func(t *testing.T) {
			a := NewApp()
			a.form.Set(formPanel)
			a.settings = types.DefaultSettings()
			a.settings.Theme = theme
			for i := range 12 {
				a.settings.CustomTabs = append(a.settings.CustomTabs, types.Tab{ID: fmt.Sprint(i), Name: fmt.Sprintf("工作列表%02d", i)})
			}
			tt := ui.NewTester(func() {
				c := ui.Current()
				a.applyTheme()
				p := pal()
				c.Root().Style(s.Background(p.bg))
				a.tabsRow(p)
			}, panelMinWidth, 40)
			before, ok := tt.Find(locales.All())
			if !ok {
				t.Fatal("列表分组未显示")
			}
			tt.MoveTo(ui.Point{X: before.X + before.W/2, Y: before.Y + before.H/2})
			y := float32(26)
			if theme == themeGlass {
				y = 34
			}
			thumb := tt.Image().RGBAAt(32, int(y))
			tt.MoveTo(ui.Point{X: 32, Y: y})
			if tt.Image().RGBAAt(32, int(y)) != thumb {
				t.Fatal("鼠标移入滚动条后滚动条消失")
			}
			tt.Press(ui.Point{X: 32, Y: y}, 0)
			tt.MoveTo(ui.Point{X: 192, Y: y})
			tt.Release(ui.Point{X: 192, Y: y})
			if after, ok := tt.Find(locales.All()); ok && after == before {
				t.Fatal("拖动滚动条未改变分组位置")
			}
		})
	}
}

// TestGlassFloatingHeader 验证整块玻璃顶栏保持固定且搜索、滚动与键盘选择正常
func TestGlassFloatingHeader(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, size := range []struct{ w, h int }{{panelWidth, panelHeight}, {panelMinWidth, panelMinHeight}} {
			t.Run(fmt.Sprintf("dark-%v-size-%dx%d", dark, size.w, size.h), func(t *testing.T) {
				st, err := openTestStore(t.TempDir())
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { st.Close() })
				photo, err := st.SaveBlob(samplePNG(400, 200, color.NRGBA{230, 50, 90, 255}, color.NRGBA{20, 180, 220, 255}), "png")
				if err != nil {
					t.Fatal(err)
				}
				a := NewApp()
				a.st = st
				a.settings = st.Settings()
				a.form.Set(formPanel)
				a.settings.Theme = themeGlass
				var records []*types.Record
				for i := range 30 {
					records = append(records, &types.Record{ID: fmt.Sprint(i), Kind: types.KindLink, PreviewImage: photo, URL: fmt.Sprintf("https://example.test/%d", i), Title: fmt.Sprintf("悬浮测试记录 %02d", i)})
				}
				for i := len(records) - 1; i >= 0; i-- {
					st.Add(records[i])
				}
				tt := ui.NewTester(a.view, float32(size.w), float32(size.h))
				tt.SetDark(dark)
				tt.Frame()
				search, ok := tt.Find("搜索记录")
				if !ok || !tt.Focused("搜索记录") {
					t.Fatal("悬浮搜索框未显示或自动聚焦")
				}
				first, ok := tt.Find(recordTitle(records[0]))
				if !ok || first.Y < glassHeaderHeight {
					t.Fatal("初始记录被悬浮控制区遮挡")
				}
				region := image.Rect(0, 0, size.w, glassHeaderHeight)
				crop := image.NewRGBA(region)
				draw.Draw(crop, region, tt.Image(), region.Min, draw.Src)
				before := bytes.Clone(crop.Pix)
				tt.Scroll(ui.Point{X: float32(size.w - 3), Y: 75}, 0, 120)
				if current, ok := tt.Find("搜索记录"); !ok || current != search {
					t.Fatal("滚动改变了悬浮搜索框的位置")
				}
				under, ok := tt.Find(recordTitle(records[1]))
				if !ok || under.Y >= glassHeaderHeight {
					t.Fatal("覆盖层拦截滚动或列表未经过玻璃下方")
				}
				draw.Draw(crop, region, tt.Image(), region.Min, draw.Src)
				if bytes.Equal(before, crop.Pix) {
					t.Fatal("顶栏玻璃未采样滚动内容")
				}
				if os.Getenv("SHOTS") != "" {
					out := filepath.Join("..", "..", ".mygo", "shots")
					if err := os.MkdirAll(out, 0o755); err != nil {
						t.Fatal(err)
					}
					writePNG(t, filepath.Join(out, fmt.Sprintf("glass-floating-%v-%d.png", dark, size.w)), tt.Image())
				}
				a.sel.Set(14)
				a.list.ScrollTo(14, s.Center)
				tt.Frame()
				for range 10 {
					tt.Key(0, ui.KeyUp)
					r, ok := tt.Find(recordTitle(records[a.sel.Peek()]))
					if !ok || r.Y < glassHeaderHeight || r.Y+r.H > float32(size.h-30) {
						t.Fatalf("键盘选择的记录被悬浮控制区遮挡：索引 %d，位置 %+v", a.sel.Peek(), r)
					}
				}
				tt.Type("悬浮测试记录 00")
				if len(a.vis.Peek()) != 1 || a.vis.Peek()[0].ID != records[0].ID {
					t.Fatal("悬浮搜索框未更新筛选结果")
				}
				tt.Key(ui.Cmd, ui.KeyA)
				tt.Key(0, ui.KeyBackspace)
				tt.Type(" ")
				if !a.preview.Peek() {
					t.Fatal("悬浮搜索框中无法通过空格预览")
				}
				tt.Key(0, ui.KeyEscape)
				if a.preview.Peek() || !tt.Focused("搜索记录") {
					t.Fatal("关闭预览后未恢复悬浮搜索框")
				}
				if err := tt.Click("添加列表"); err != nil {
					t.Fatal(err)
				}
				if err := tt.ChooseMenuItem("智能列表"); err != nil || a.prompt.Peek() == nil || !a.prompt.Peek().tab.Smart {
					t.Fatalf("悬浮新增入口无法创建智能列表：%v", err)
				}
			})
		}
	}
}

// TestNewRecordScrollPosition 验证新增记录在列表顶部完整显示并保留用户主动滚动的偏移
func TestNewRecordScrollPosition(t *testing.T) {
	for _, theme := range []int{themeClassic, themeGlass} {
		for _, scroll := range []float32{0, 120} {
			t.Run(fmt.Sprintf("theme-%d-scroll-%.0f", theme, scroll), func(t *testing.T) {
				a := NewApp()
				a.form.Set(formPanel)
				a.settings = types.DefaultSettings()
				a.settings.Theme = theme
				var records []*types.Record
				for i := range 30 {
					records = append(records, &types.Record{ID: fmt.Sprint(i), Kind: types.KindText, Text: fmt.Sprintf("记录 %02d", i)})
				}
				initTestStore(t, a, records...)
				tt := ui.NewTester(a.view, panelWidth, panelHeight)
				tt.Frame()
				first, ok := tt.Find("记录 00")
				if !ok {
					t.Fatal("初始记录未显示")
				}
				if scroll > 0 {
					tt.Scroll(ui.Point{X: panelWidth - 3, Y: 200}, 0, scroll)
					if a.listScroll.Y() <= 0 {
						t.Fatal("列表未滚动")
					}
				}
				offset := a.listScroll.Y()
				if _, _, err := a.st.Capture(&types.Record{ID: "latest", Kind: types.KindText, Text: "最新记录"}, nil, nil); err != nil {
					t.Fatal(err)
				}
				a.reload()
				tt.Frame()
				if a.listScroll.Y() != offset {
					t.Fatalf("新增记录改变了滚动偏移：%v → %v", offset, a.listScroll.Y())
				}
				if scroll == 0 {
					if latest, ok := tt.Find("最新记录"); !ok || latest.Y != first.Y {
						t.Fatalf("最新记录被顶部控制区遮挡：%+v，原位置 %+v", latest, first)
					}
				}
			})
		}
	}
}

// TestSettingsSidebarSelection 验证点击后鼠标仍停在选中项时，文字和底色都实际绘制出来
func TestSettingsSidebarSelection(t *testing.T) {
	for _, theme := range []int{themeClassic, themeGlass} {
		for _, dark := range []bool{false, true} {
			t.Run(fmt.Sprintf("theme-%d-dark-%v", theme, dark), func(t *testing.T) {
				a := NewApp()
				defer a.cancel()
				a.settings = types.DefaultSettings()
				a.settings.Theme = theme
				tt := ui.NewTester(a.settingsView, 720, 520)
				defer tt.Close()
				tt.SetDark(dark)
				tt.SetScale(2)
				label := locales.Shortcuts()
				if err := tt.Click(label); err != nil {
					t.Fatal(err)
				}
				r, ok := tt.Find(label)
				if !ok || r.X >= 160 {
					t.Fatal("未找到侧栏中的快捷键标签")
				}
				// 检查标签区域的像素，避免仅凭控件存在就判定文字可见
				img, p := tt.Image(), paletteFor(dark)
				text, background := false, false
				for y := int(r.Y * 2); y < int((r.Y+r.H)*2); y++ {
					for x := int(r.X * 2); x < int((r.X+r.W)*2); x++ {
						pixel := img.RGBAAt(x, y)
						text = text || pixel == (color.RGBA{p.accent.R, p.accent.G, p.accent.B, 255})
						background = background || pixel == (color.RGBA{p.accentSoft.R, p.accentSoft.G, p.accentSoft.B, 255})
					}
				}
				if !text || !background {
					t.Fatalf("悬停选中项缺少文字色或底色：文字 %v，底色 %v", text, background)
				}
			})
		}
	}
}

// TestGlassSettingsHeader 验证设置标题栏与菜单固定、窗口按钮避让及主题切换
func TestGlassSettingsHeader(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, size := range []struct {
			w, h int
			bar  ui.TitleBar
		}{
			{780, 600, ui.TitleBar{Height: 28, Left: 72}},
			{720, 520, ui.TitleBar{Height: 48, Right: 138}},
		} {
			t.Run(fmt.Sprintf("dark-%v-size-%dx%d", dark, size.w, size.h), func(t *testing.T) {
				st, err := openTestStore(t.TempDir())
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { st.Close() })
				a := NewApp()
				a.st, a.settings = st, st.Settings()
				a.settings.Theme = themeGlass
				tt := ui.NewTester(a.settingsView, float32(size.w), float32(size.h))
				tt.SetDark(dark)
				tt.SetTitleBar(size.bar)
				height := max(size.bar.Height, 46)
				title, ok := tt.Find("设置")
				if !ok || title.X < size.bar.Left+16 {
					t.Fatal("设置标题未避让系统窗口按钮")
				}
				if _, ok := tt.Find("完成"); ok {
					t.Fatal("设置窗口仍显示完成按钮")
				}
				menu, ok := tt.Find("通用")
				if !ok || menu.X >= 160 || menu.Y < height {
					t.Fatal("分类菜单未显示在标题栏下方的左侧区域")
				}
				appearance, ok := tt.Find("外观与形态")
				if !ok || appearance.Y < height+20 {
					t.Fatal("初始设置分组被标题栏遮挡")
				}
				tt.Scroll(ui.Point{X: float32(size.w) / 2, Y: height + 20}, 0, 160)
				if current, ok := tt.Find("设置"); !ok || current != title {
					t.Fatal("滚动改变了设置标题的位置")
				}
				if current, ok := tt.Find("通用"); !ok || current != menu {
					t.Fatal("滚动改变了分类菜单的位置")
				}
				if current, ok := tt.Find("外观与形态"); !ok || current.Y >= appearance.Y {
					t.Fatal("分类明细未独立滚动")
				}
				tt.Scroll(ui.Point{X: float32(size.w) / 2, Y: height + 20}, 0, -160)
				if err := tt.Click("经典"); err != nil || a.settings.Theme != themeClassic {
					t.Fatalf("设置页无法切回经典主题：%v", err)
				}
				if err := tt.Click("透明"); err != nil || a.settings.Theme != themeGlass {
					t.Fatalf("设置页无法切回透明主题：%v", err)
				}
			})
		}
	}
}
