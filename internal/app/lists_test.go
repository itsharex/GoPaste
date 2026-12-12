package app

import (
	"fmt"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"gopaste/internal/types"
)

// TestListClickKeepsKeyboardNavigation 验证点击列表名称后保留焦点且方向键与空格仍操作当前记录
func TestListClickKeepsKeyboardNavigation(t *testing.T) {
	for _, form := range []int{formPanel, formBar} {
		for _, theme := range []int{themeClassic, themeGlass} {
			t.Run(fmt.Sprintf("form-%d-theme-%d", form, theme), func(t *testing.T) {
				a := NewApp()
				a.form.Set(form)
				a.settings = types.DefaultSettings()
				a.settings.Theme = theme
				a.settings.CustomTabs = []types.Tab{{ID: "work", Name: "工作"}}
				var records []*types.Record
				for i := range 3 {
					records = append(records, &types.Record{ID: fmt.Sprint(i), Kind: types.KindText, Text: fmt.Sprintf("记录 %d", i), ListID: "work"})
				}
				initTestStore(t, a, records...)
				width, height, next, previous := panelWidth, panelHeight, ui.KeyDown, ui.KeyUp
				if form == formBar {
					width, height, next, previous = 1180, barHeight, ui.KeyRight, ui.KeyLeft
				}
				tt := ui.NewTester(a.view, float32(width), float32(height))
				for _, name := range []string{"全部", "工作", "全部"} {
					searchFocused := tt.Focused("搜索记录")
					if err := tt.Click(name); err != nil {
						t.Fatal(err)
					}
					if a.currentTab().Name != name {
						t.Fatal("鼠标未切换到指定列表")
					}
					for _, key := range []ui.Key{next, next, previous} {
						tt.Key(0, key)
					}
					if a.sel.Peek() != 1 {
						t.Fatalf("切换列表后方向键未选中第二条记录：%d", a.sel.Peek())
					}
					if tt.Focused("搜索记录") != searchFocused {
						t.Error("点击列表名称改变了原有输入焦点")
					}
					if searchFocused {
						tt.Type(" ")
					} else {
						tt.Key(0, ui.KeySpace)
					}
					if !a.preview.Peek() || a.detail.Peek() == nil || a.detail.Peek().ID != records[1].ID || a.sel.Peek() != 1 || a.query.Peek() != "" {
						t.Fatalf("空格未预览当前记录：预览 %v，选择 %d，搜索 %q", a.preview.Peek(), a.sel.Peek(), a.query.Peek())
					}
					tt.Key(0, ui.KeyEscape)
					if form == formPanel {
						if err := tt.Click("记录 0"); err != nil {
							t.Fatal(err)
						}
					}
				}
			})
		}
	}
}

// TestManualLists 验证两种面板中的列表创建、记录移动、编辑删除与持久化
func TestManualLists(t *testing.T) {
	for _, form := range []int{formBar, formPanel} {
		t.Run(fmt.Sprint(form), func(t *testing.T) {
			st, err := openTestStore(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = st.Close() })
			st.Add(&types.Record{ID: "one", Kind: types.KindText, Text: "合同草稿"})
			st.Add(&types.Record{ID: "two", Kind: types.KindText, Text: "其他内容"})
			a := NewApp()
			a.st = st
			a.form.Set(form)
			a.reload()
			w, h := panelWidth, panelHeight
			if form == formBar {
				w, h = 1180, barHeight
			}
			tt := ui.NewTester(a.view, float32(w), float32(h))
			if len(a.tabs()) != 1 || a.tabs()[0].Name != "全部" {
				t.Fatal("默认列表未缩减为全部")
			}
			// click 点击界面控件并完成重绘
			click := func(label string) {
				t.Helper()
				if err := tt.Click(label); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
			}
			// choose 执行记录或列表的右键菜单操作
			choose := func(label string, path ...string) {
				t.Helper()
				if err := tt.RightClick(label); err != nil {
					t.Fatal(err)
				}
				if err := tt.ChooseMenuItem(path...); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
			}
			for _, name := range []string{"工作", "归档"} {
				click("添加列表")
				if err := tt.ChooseMenuItem("普通列表"); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
				tt.Type(name)
				click("创建")
				if a.currentTab().Name != name || len(a.vis.Peek()) != 0 {
					t.Fatal("普通列表创建失败或自动收录了记录")
				}
			}
			click("全部")
			choose("合同草稿", "移动到", "工作")
			click("工作")
			if len(a.vis.Peek()) != 1 || !tt.HasText("1 条") {
				t.Fatal("移动后列表内容或数量不正确")
			}
			choose("合同草稿", "移动到", "归档")
			if len(a.vis.Peek()) != 0 {
				t.Fatal("跨列表移动后原列表仍包含记录")
			}
			click("归档")
			choose("归档", "编辑列表")
			tt.Key(ui.Cmd, ui.KeyA)
			tt.Type("已归档")
			click("保存")
			if a.currentTab().Name != "已归档" || len(a.vis.Peek()) != 1 {
				t.Fatal("列表改名后丢失记录")
			}
			choose("合同草稿", "移动到", "全部")
			if len(a.vis.Peek()) != 0 || len(st.List()) != 2 {
				t.Fatal("移出列表未保留全部历史")
			}
			click("全部")
			choose("合同草稿", "移动到", "已归档")
			click("已归档")
			choose("已归档", "删除列表")
			if a.currentTab().ID != "all" || len(a.vis.Peek()) != 2 {
				t.Fatal("删除列表后未返回全部记录")
			}
			a.deleteTab(a.tabs()[0])
			if len(a.tabs()) != 2 {
				t.Fatal("全部入口被删除")
			}
			reopened, err := openTestStore(st.Dir())
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = reopened.Close() })
			r, _ := reopened.Get("one")
			if r.ListID != "" || len(reopened.Settings().CustomTabs) != 1 || len(reopened.List()) != 2 {
				t.Fatal("列表删除或记录归属未正确保存")
			}
		})
	}
}

// TestReorderTabs 验证普通和智能列表双向拖动、全部固定、选择保持及排序持久化
func TestReorderTabs(t *testing.T) {
	for _, form := range []int{formBar, formPanel} {
		t.Run(fmt.Sprint(form), func(t *testing.T) {
			a := NewApp()
			a.form.Set(form)
			a.settings = types.DefaultSettings()
			a.settings.CustomTabs = []types.Tab{
				{ID: "work", Name: "工作"},
				{ID: "archive", Name: "归档"},
				{ID: "smart", Name: "智能", Smart: true, Rules: []types.ListRule{{Field: types.RuleKind, Value: "text"}}},
			}
			initTestStore(t, a, &types.Record{ID: "one", Kind: types.KindText, Text: "草稿一", ListID: "work"},
				&types.Record{ID: "two", Kind: types.KindText, Text: "草稿二", ListID: "work"})
			tt := ui.NewTester(a.view, 960, panelHeight)
			defer tt.Close()
			if err := tt.Click("工作"); err != nil {
				t.Fatal(err)
			}
			tt.Type("草稿")
			a.sel.Set(1)
			// 启用异步筛选，分别检查拖动时和查询完成后的选择
			posted := make(chan func(), 1)
			a.post = func(fn func()) { posted <- fn }
			center := func(label string) ui.Point {
				t.Helper()
				r, ok := tt.Find(label)
				if !ok {
					t.Fatalf("找不到列表 %s", label)
				}
				return ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2}
			}
			for _, tc := range []struct{ source, target, order string }{
				{"智能", "工作", "智能工作归档"},
				{"工作", "归档", "智能归档工作"},
				{"工作", "全部", "智能归档工作"},
				{"全部", "归档", "智能归档工作"},
			} {
				tt.Drag(center(tc.source), center(tc.target))
				tabs := a.tabs()
				if tabs[0].ID != "all" || tabs[1].Name+tabs[2].Name+tabs[3].Name != tc.order {
					t.Fatalf("从 %s 拖到 %s 后顺序错误：%v", tc.source, tc.target, tabs)
				}
				if a.searching.Peek() {
					if a.sel.Peek() != 1 {
						t.Fatal("异步筛选清空了选中记录")
					}
					select {
					case apply := <-posted:
						apply()
					case <-time.After(3 * time.Second):
						t.Fatal("等待列表排序后的筛选超时")
					}
				}
				if a.currentTab().ID != "work" || a.query.Peek() != "草稿" || a.selected() == nil || a.selected().ID != "two" {
					t.Fatal("排序改变了选中列表、搜索或记录")
				}
			}
			reopened, err := openTestStore(a.st.Dir())
			if err != nil {
				t.Fatal(err)
			}
			defer reopened.Close()
			tabs := reopened.Settings().CustomTabs
			if len(tabs) != 3 || !tabs[0].Smart || tabs[0].Rules[0].Value != "text" || tabs[1].ID != "archive" || tabs[2].ID != "work" {
				t.Fatalf("重启后列表顺序或规则错误：%v", tabs)
			}
		})
	}
}

// TestDragToManualLists 验证两种主题和面板中的拖入移动、跨列表移动与智能列表拒收
func TestDragToManualLists(t *testing.T) {
	for _, form := range []int{formBar, formPanel} {
		for _, theme := range []int{themeClassic, themeGlass} {
			t.Run(fmt.Sprintf("form-%d-theme-%d", form, theme), func(t *testing.T) {
				st, err := openTestStore(t.TempDir())
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = st.Close() })
				settings := st.Settings()
				settings.Theme = theme
				settings.CustomTabs = []types.Tab{
					{ID: "work", Name: "工作"},
					{ID: "archive", Name: "归档"},
					{ID: "smart", Name: "智能", Smart: true, Rules: []types.ListRule{{Field: types.RuleKind, Value: "image"}}},
				}
				if err := st.SetSettings(settings); err != nil {
					t.Fatal(err)
				}
				record, _ := st.Add(&types.Record{ID: "one", Kind: types.KindText, Text: "拖动内容"})
				a := NewApp()
				a.st = st
				a.form.Set(form)
				a.reload()
				w, h := panelWidth, panelHeight
				if form == formBar {
					w, h = 1180, barHeight
				}
				tt := ui.NewTester(func() {
					a.view()
					ui.Box().Style(s.Position(s.Absolute), s.Bottom(3), s.Left(3), s.Width(20), s.Height(20)).Label("拖动记录").Drag(record)
				}, float32(w), float32(h))
				for _, target := range []struct{ name, id string }{
					{"工作", "work"}, {"归档", "archive"}, {"智能", "archive"}, {"全部", "archive"},
				} {
					from, ok := tt.Find("拖动记录")
					if !ok {
						t.Fatal("拖拽来源未显示")
					}
					to, ok := tt.Find(target.name)
					if !ok {
						t.Fatalf("目标列表 %s 未显示", target.name)
					}
					tt.Press(ui.Point{X: from.X + 10, Y: from.Y + 10}, 0)
					tt.MoveTo(ui.Point{X: from.X + 16, Y: from.Y + 10})
					tt.MoveTo(ui.Point{X: to.X + to.W/2, Y: to.Y + to.H/2})
					if current, ok := tt.Find(target.name); !ok || current != to {
						t.Fatal("拖入高亮改变了标签布局")
					}
					tt.Release(ui.Point{X: to.X + to.W/2, Y: to.Y + to.H/2})
					saved, ok := st.Get(record.ID)
					if !ok || saved.ListID != target.id || len(st.List()) != 1 {
						t.Fatalf("拖到 %s 后归属不正确或重复创建了记录", target.name)
					}
					record = saved
					if target.id == "work" {
						if err := tt.Click("工作"); err != nil {
							t.Fatal(err)
						}
					} else if len(a.vis.Peek()) != 0 {
						t.Fatal("跨列表移动后原列表仍显示该记录")
					}
				}
				reopened, err := openTestStore(st.Dir())
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = reopened.Close() })
				if saved, ok := reopened.Get(record.ID); !ok || saved.ListID != "archive" {
					t.Fatal("拖拽移动后的列表归属未保存")
				}
			})
		}
	}
}

// TestSmartLists 验证两种主题中智能列表的规则编辑、取消与持久化
func TestSmartLists(t *testing.T) {
	for _, theme := range []int{themeClassic, themeGlass} {
		t.Run(fmt.Sprintf("theme-%d", theme), func(t *testing.T) { testSmartLists(t, theme) })
	}
}

// testSmartLists 验证指定主题中的智能列表表单与匹配结果
func testSmartLists(t *testing.T, theme int) {
	st, err := openTestStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	for _, r := range []*types.Record{
		{ID: "contract", Kind: types.KindFile, Files: []types.FileRef{{Name: "合同.PDF"}}},
		{ID: "budget", Kind: types.KindFile, Files: []types.FileRef{{Name: "预算.pdf"}}},
		{ID: "document", Kind: types.KindFile, Files: []types.FileRef{{Name: "合同.docx"}}},
	} {
		st.Add(r)
	}
	a := NewApp()
	a.st = st
	a.form.Set(formPanel)
	a.reload()
	a.settings.Theme = theme
	tt := ui.NewTester(a.view, panelWidth, panelHeight)
	// click 点击规则表单中的控件
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	click("添加列表")
	if err := tt.ChooseMenuItem("智能列表"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	click("创建")
	if a.prompt.Peek() == nil || !tt.HasText("请输入列表名称") {
		t.Fatal("未拦截空列表名称")
	}
	click("列表名称输入框")
	tt.Type("合同 PDF")
	click("规则类型1")
	click("文件类型")
	click("规则内容1")
	tt.Type(".PDF")
	click("添加规则")
	click("创建")
	if a.prompt.Peek() == nil || !tt.HasText("请填写完整的规则") {
		t.Fatal("未拦截空规则")
	}
	click("规则内容2")
	tt.Type("合同")
	click("创建")
	if a.prompt.Peek() != nil || len(a.vis.Peek()) != 1 || a.vis.Peek()[0].ID != "contract" {
		t.Fatalf("智能列表未按全部规则匹配：表单 %v，结果 %v", a.prompt.Peek(), a.vis.Peek())
	}
	tab := a.currentTab()
	a.editTab(tab)
	tt.Frame()
	click("规则内容2")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("预算")
	click("任意满足")
	click("取消")
	if a.currentTab().Rules[1].Value != "合同" || a.currentTab().MatchAny || len(a.vis.Peek()) != 1 {
		t.Fatal("取消编辑改变了已保存规则")
	}
	a.editTab(tab)
	tt.Frame()
	click("规则内容2")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("预算")
	click("保存")
	if len(a.vis.Peek()) != 1 || a.vis.Peek()[0].ID != "budget" {
		t.Fatal("规则编辑后未重新匹配历史记录")
	}
	st.Add(&types.Record{ID: "new", Kind: types.KindFile, Files: []types.FileRef{{Name: "新预算.pdf"}}})
	a.reload()
	tt.Frame()
	if len(a.vis.Peek()) != 2 {
		t.Fatal("新复制记录未自动进入智能列表")
	}
	a.editTab(a.currentTab())
	tt.Frame()
	click("任意满足")
	click("保存")
	if !a.currentTab().MatchAny || len(a.vis.Peek()) != 3 {
		t.Fatal("任意满足未收录仅符合一条规则的记录")
	}
	reopened, err := openTestStore(st.Dir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = reopened.Close() })
	saved := reopened.Settings().CustomTabs[0]
	if !saved.Smart || !saved.MatchAny || len(saved.Rules) != 2 || saved.Rules[1].Value != "预算" {
		t.Fatal("智能列表规则未保存")
	}
}

// TestBarAddListPosition 验证两种主题的新增入口紧随最后一个列表
func TestBarAddListPosition(t *testing.T) {
	for _, theme := range []int{themeClassic, themeGlass} {
		for _, tabs := range [][]types.Tab{nil, {{ID: "work", Name: "工作"}, {ID: "archive", Name: "归档"}}} {
			a := NewApp()
			a.settings = types.DefaultSettings()
			a.settings.Theme, a.settings.CustomTabs = theme, tabs
			initTestStore(t, a)
			tt := ui.NewTester(a.view, 1180, barHeight)
			last := "全部"
			if len(tabs) > 0 {
				last = tabs[len(tabs)-1].Name
			}
			label, ok := tt.Find(last)
			if !ok {
				t.Fatal("未显示最后一个列表")
			}
			add, ok := tt.Find("添加列表")
			if gap := add.X - label.X - label.W; !ok || gap < 0 || gap > 20 {
				t.Fatalf("新增入口未紧随列表：列表 %+v，入口 %+v", label, add)
			}
		}
	}
}

// TestBarAddListVisible 验证列表溢出后可滚动至新增入口并创建普通或智能列表
func TestBarAddListVisible(t *testing.T) {
	a := NewApp()
	a.settings = types.DefaultSettings()
	for i := range 20 {
		a.settings.CustomTabs = append(a.settings.CustomTabs, types.Tab{ID: fmt.Sprint(i), Name: "较长的列表名称"})
	}
	initTestStore(t, a)
	tt := ui.NewTester(a.view, 760, barHeight)
	for _, choice := range []string{"普通列表", "智能列表"} {
		tt.Scroll(ui.Point{X: 500, Y: 24}, 10000, 0)
		if err := tt.Click("添加列表"); err != nil {
			t.Fatal(err)
		}
		if err := tt.ChooseMenuItem(choice); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if a.prompt.Peek() == nil {
			t.Fatal("长条新增列表入口未打开")
		}
		if a.prompt.Peek().tab.Smart {
			tt.Scroll(ui.Point{X: 380, Y: 118}, 0, 300)
			if err := tt.Click("添加规则"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			tt.Scroll(ui.Point{X: 380, Y: 118}, 0, 300)
			if err := tt.Click("删除规则2"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if len(a.prompt.Peek().tab.Rules) != 1 {
				t.Fatal("贴底面板无法增删智能规则")
			}
		}
		if err := tt.Click("取消"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
}
