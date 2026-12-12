package app

import (
	"math"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"gopaste/internal/store"
)

// barView 按当前主题显示贴底长条并在预览时向上扩展
func (a *App) barView(p palette) {
	c := ui.Current()
	col := ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Overflow(s.Clip))
	if c.Vibrancy().Peek() {
		col.Style(s.Background(p.bg.Alpha(0.93)))
	} else {
		col.Style(s.Background(p.bg))
	}
	a.themeBackground(col, p)
	col.Children(func() {
		ui.Show(a.preview, func() { a.previewPane(p); hairline(p) })
		a.barBody(p)
	})
}

// barBody 将搜索、卡片和状态栏铺满长条的可用高度
func (a *App) barBody(p palette) {
	ui.Column().Style(s.Grow(1), s.Gap(6)).Children(func() {
		a.barHeader(p)
		a.barStrip(p)
		a.statusRow(p)
	})
}

// barHeader 显示长条的搜索、用户列表、新增入口与设置菜单，切换列表时保留输入焦点
func (a *App) barHeader(p palette) {
	ui.Row().Style(s.Padding(9, 18), s.Gap(8), s.Align(s.Center), s.Background(p.chrome)).Children(func() {
		a.searchBox(p, true)
		ui.Box().Style(s.Width(4))

		scroll := ui.ScrollView().Style(s.Direction(s.Horizontal), s.Overflow(s.ScrollX), s.Grow(1), s.Height(30))
		scroll.Children(func() { a.tabButtons(p, true) })
		a.settingsButton(p)
	})
}

// barCardSize 在事件和卡片构建期间读取当前预览状态，不额外订阅变化
func (a *App) barCardSize(height float32) (width, cardHeight float32) {
	return barCardDimensions(height, a.preview.Peek())
}

// barCardDimensions 扣除预览区后按贴边窗口高度等比缩放卡片
func barCardDimensions(height float32, preview bool) (width, cardHeight float32) {
	if preview {
		height -= barPreview
	}
	cardHeight = max(cardH, height-barHeight+cardH)
	return cardHeight * cardW / cardH, cardHeight
}

// visibleCards 按当前卡片宽度计算横向可见范围并在两侧各预留两张
func visibleCards(offset, width, cardWidth float32, n int) (first, last int) {
	step := cardWidth + cardGap
	first = min(n, max(0, int(offset/step)-2))
	last = min(n, max(first, int(math.Ceil(float64((offset+width)/step)))+2))
	return
}

// scrollStrip 同时更新要显示的卡片范围和下次布局的滚动位置
func (a *App) scrollStrip(x float32) {
	a.stripOffset.Set(x)
	a.strip.ScrollTo(x, 0)
}

// barStrip 按缩放后的卡片宽度构建可见内容并保持完整滚动范围
func (a *App) barStrip(p palette) {
	c := ui.Current()
	selected := ui.NewSelector(a.sel)
	ui.Show(func() bool { return len(a.vis.Get()) > 0 }, func() {
		scroll := ui.ScrollView().Style(s.Direction(s.Horizontal), s.Overflow(s.ScrollX), s.Grow(1), s.Padding(0, 18)).TrackScroll(a.strip)
		// 横向滚动时在同一帧挂载目标卡片并更新容器偏移
		scroll.OnScroll(func(ev ui.ScrollEvent) bool {
			if ev.DX != 0 {
				a.scrollStrip(max(0, min(a.stripOffset.Peek()+ev.DX, a.strip.MaxX())))
				return true
			}
			return false
		})
		ui.Watch(a.strip.X, func(offset, _ float32) { a.stripOffset.Set(offset) })
		scroll.Children(func() {
			cardWidth := ui.NewMemo(func() float32 {
				width, _ := barCardDimensions(c.Size().Get().Height, a.preview.Get())
				return width
			})
			// 按首张卡片的位置换算偏移，避免缩放时扫过无关记录并重复加载图片
			ui.Watch(cardWidth.Get, func(width, previous float32) {
				x := a.stripOffset.Peek()
				if previous == 0 || x == 0 {
					return
				}
				step := width + cardGap
				end := max(0, float32(len(a.vis.Peek()))*step-cardGap-(c.Size().Peek().Width-36))
				// 已经滚到末尾时保持最后一张卡片完整可见
				if x == a.strip.MaxX() {
					a.scrollStrip(end)
				} else {
					a.scrollStrip(min(end, x/(previous+cardGap)*step))
				}
			})
			ui.DynamicOn(cardWidth.Get, func(width float32) {
				step := width + cardGap
				// 仅在可见区越过卡片边界时更新行，保留仍在范围内的卡片
				type span struct{ first, last int }
				visible := ui.NewMemo(func() span {
					first, last := visibleCards(a.stripOffset.Get(), c.Size().Get().Width-36, width, len(a.vis.Get()))
					return span{first, last}
				})
				ui.Row().Style(s.Width(func() float32 { return float32(len(a.vis.Get()))*step - cardGap }), s.Gap(cardGap), s.Align(s.Center)).Children(func() {
					ui.Show(func() bool { return visible.Get().first > 0 }, func() {
						ui.Box().Style(s.Width(func() float32 { return float32(visible.Get().first)*step - cardGap }), s.NoShrink(true))
					})
					type item struct {
						index  int
						record store.RecordRef
					}
					ui.For(func() []item {
						rows, area := a.vis.Get(), visible.Get()
						items := make([]item, 0, area.last-area.first)
						for i := area.first; i < area.last; i++ {
							items = append(items, item{i, rows[i]})
						}
						return items
					}, func(it item) string { return it.record.ID }, func(it item) { a.barCard(a.recordAt(it.index), it.index, selected) })
				})
			})
		})
	}, func() { ui.Show(func() bool { return !a.searching.Get() }, func() { a.emptyState(p) }) })
}
