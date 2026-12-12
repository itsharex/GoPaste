package app

import (
	"context"
	"slices"
	"strings"

	"gopaste/internal/store"
)

// stopSearch 取消在途查询，窗口隐藏后不再接收结果
func (a *App) stopSearch() {
	if a.searchCancel != nil {
		a.searchCancel()
		a.searchCancel = nil
		a.searching.Set(false)
		a.filterValid = false
	}
}

// filtered 复用已完成或正在进行的相同筛选，只有需要扫描数据库时才异步执行
func (a *App) filtered() []store.RecordRef {
	query, index := a.query.Peek(), a.tab.Peek()
	same := a.filterQuery == query && a.filterTab == index
	if same && a.filterValid {
		return a.vis.Peek()
	}
	a.stopSearch()
	a.filterValid, a.filterQuery, a.filterTab = true, query, index
	tab := a.currentTab()
	if a.post == nil || !tab.Smart && strings.TrimSpace(query) == "" {
		refs, err := a.st.IDs(tab, query)
		a.applyFilter(refs, err, same)
		return a.vis.Peek()
	}
	// 切换条件时清除旧目标，防止回车或删除误操作上次的结果
	if !same {
		a.pages, a.pageOrder = nil, nil
		a.vis.Set(nil)
		a.sel.Set(0)
	}
	ctx, cancel := context.WithCancel(a.ctx)
	a.searchCancel = cancel
	a.searching.Set(true)
	version := a.st.Revision()
	go func() {
		refs, err := a.st.QueryIDs(ctx, tab, query)
		if ctx.Err() != nil {
			return
		}
		a.post(func() {
			if ctx.Err() != nil {
				return
			}
			cancel()
			a.searchCancel = nil
			a.searching.Set(false)
			if query != a.query.Peek() || index != a.tab.Peek() || a.hidden.Peek() {
				a.filterValid = false
				return
			}
			if version != a.st.Revision() {
				a.filterValid = false
				a.filtered()
				return
			}
			a.applyFilter(refs, err, same)
		})
	}()
	return a.vis.Peek()
}

// applyFilter 仅在交付新结果时替换摘要页，后台刷新按记录标识保留当前选择
func (a *App) applyFilter(refs []store.RecordRef, err error, keepSelection bool) {
	if err != nil {
		a.filterValid = false
		a.storageError(err)
		return
	}
	if i := a.sel.Peek(); keepSelection && i >= 0 && i < len(a.vis.Peek()) {
		selected := a.vis.Peek()[i].ID
		if j := slices.IndexFunc(refs, func(r store.RecordRef) bool { return r.ID == selected }); j >= 0 {
			a.sel.Set(j)
		}
	}
	a.pages, a.pageOrder = nil, nil
	a.vis.Set(refs)
	a.clampSel()
}
