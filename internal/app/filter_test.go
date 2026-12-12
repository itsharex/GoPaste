package app

import (
	"testing"
	"time"

	"gopaste/internal/types"
)

// TestAsyncFilter 验证即使旧结果已经排到主线程，也不能覆盖新条件、变更后的历史或隐藏状态
func TestAsyncFilter(t *testing.T) {
	a := NewApp()
	defer a.cancel()
	a.settings = types.DefaultSettings()
	initTestStore(t, a, &types.Record{ID: "a", Kind: types.KindText, Text: "Alpha"}, &types.Record{ID: "b", Kind: types.KindText, Text: "Beta"})
	posted := make(chan func(), 8)
	a.post = func(fn func()) { posted <- fn }
	receive := func() func() {
		t.Helper()
		select {
		case fn := <-posted:
			return fn
		case <-time.After(3 * time.Second):
			t.Fatal("等待后台筛选超时")
			return nil
		}
	}
	a.query.Set("alpha")
	a.filtered()
	old := receive()
	a.query.Set("beta")
	a.filtered()
	old()
	if !a.searching.Peek() || a.selected() != nil {
		t.Fatal("旧搜索结果仍可被操作")
	}
	apply := receive()
	a.st.Add(&types.Record{ID: "c", Kind: types.KindText, Text: "Beta new"})
	apply()
	receive()()
	if a.searching.Peek() || len(a.vis.Peek()) != 2 || a.selected().ID != "c" {
		t.Fatal("未按最新数据版本更新搜索结果")
	}
	a.query.Set("alpha")
	a.filtered()
	apply = receive()
	a.hide()
	apply()
	if a.searching.Peek() || len(a.vis.Peek()) != 0 {
		t.Fatal("隐藏后仍安装了搜索结果")
	}
	for range 100 {
		a.refresh()
	}
	if len(posted) != 1 {
		t.Fatal("未合并后台刷新")
	}
	receive()()
	if a.historyCount.Peek() != 3 || a.searchCancel != nil || len(a.vis.Peek()) != 0 || a.filterValid {
		t.Fatal("隐藏时未独立更新计数或执行了筛选")
	}
}
