package app

import (
	"context"
	"errors"
	"fmt"
	"image"
	"log"
	"slices"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"gopaste/internal/clip"
	"gopaste/internal/locales"
	"gopaste/internal/native"
	"gopaste/internal/store"
	"gopaste/internal/types"
)

// The panel has two forms: a strip along the bottom of the screen, as
// Paste's, and a panel beside the pointer.
const (
	formBar   = 0
	formPanel = 1
)

const (
	barHeight  = 238
	barPreview = 306
	cardW      = 164
	cardH      = 140
	cardGap    = 10

	panelWidth  = 432
	panelHeight = 596
	// panelRowHeight 设置浮动面板记录行的高度
	panelRowHeight = 58
	// panelRowGap 设置浮动面板记录行的间距
	panelRowGap = 3
	// panelListPadding 设置浮动面板记录列表的纵向内边距
	panelListPadding = 6
	// statusHeight 设置面板底部状态栏的高度
	statusHeight = 30
	// panelMinWidth 限制浮动面板的最小宽度
	panelMinWidth = 360
	// panelMinHeight 限制浮动面板的最小高度
	panelMinHeight = 320
)

// shellReady says the app's loop runs, so that the desktop APIs about
// files, icons and folders may be asked: before that, as in a test, they
// would wait for a main loop that is not there.
var shellReady bool

// App 管理应用状态、窗口和交互，界面状态通过主线程更新
type App struct {
	// ctx 随应用退出而取消剪贴板采集和链接预览
	ctx    context.Context
	cancel context.CancelFunc
	// watchDone 在采集线程结束后关闭
	watchDone <-chan struct{}
	// pauseTimer 只在限时暂停期间等待恢复，手动暂停无需计时
	pauseTimer *time.Timer
	st         *store.Store
	watch      *clip.Watcher
	win        *mygo.Window
	setWin     *mygo.Window
	tray       *mygo.Tray

	settings types.Settings

	query *ui.Signal[string]
	tab   *ui.Signal[int]
	sel   *ui.Signal[int]

	preview *ui.Signal[bool]
	detail  *ui.Signal[*types.Record]

	form *ui.Signal[int]
	// placing 标记程序正在设置窗口位置与尺寸
	placing bool
	// pendingResize 合并连续的窗口尺寸变化，隐藏或退出前保存最后一次
	pendingResize *windowResize

	// search 和 list 只引用当前挂载的搜索框与虚拟列表
	search            ui.Element
	list              *ui.ListElement[store.RecordRef, string]
	strip, listScroll *ui.ScrollState
	// stripOffset 在键盘跳转时提前挂载目标卡片，滚动后与实际位置同步
	stripOffset *ui.Signal[float32]
	// pasteAnchor 只跟随当前选中项或预览的屏幕位置
	pasteAnchor ui.Element
	// pasteTarget 在呼出面板前记录原应用，重新呼出时取消尚未发送的粘贴
	pasteTarget  uintptr
	pendingPaste *pasteRequest
	// hidden 在收起时卸载面板，避免保留图片和记录
	hidden *ui.Signal[bool]
	// preferences 通知依赖偏好的视图重新读取持久化设置
	preferences *ui.Signal[int]
	// updatesChanged 通知设置页刷新更新状态
	updatesChanged *ui.Signal[int]

	hotkey string

	images bitmapCache
	// thumbs 只保留可见卡片仍需要的缩略图请求
	thumbs       thumbnailQueue
	previewImage cachedBitmap
	// legacyPNGs 按加入顺序保存最近校验的旧版 PNG 资源名
	legacyPNGs []string
	// previewVideo 保存当前动图预览播放器
	previewVideo *ui.VideoPlayer
	// previewMediaPath 标识当前文件预览对应的原始图片
	previewMediaPath string
	imageScale       float64
	previews         previewQueue
	// dragImage 复用当前拖拽的紧凑预览像素缓冲
	dragImage *image.RGBA

	// pages 最多保留两个分页摘要，避免滚动后积累完整历史
	pages     map[int][]*types.Record
	pageOrder []int
	vis       *ui.Signal[[]store.RecordRef]
	// historyCount 独立通知设置页更新总数，隐藏时不依赖面板筛选
	historyCount *ui.Signal[int]
	// refreshPending 合并已投递但尚未执行的后台刷新
	refreshPending atomic.Bool
	// post 在窗口建立后将后台任务结果送回主线程
	post func(func())
	// searchCancel 取消上一次未结束的筛选
	searchCancel context.CancelFunc
	searching    *ui.Signal[bool]
	// filterValid 标记筛选结果是否仍对应当前记录与列表规则
	filterValid bool
	// filterQuery 保存最近一次筛选使用的搜索词
	filterQuery string
	// filterTab 保存最近一次筛选使用的列表位置
	filterTab int

	// later 将原生菜单与系统操作延后到当前事件结束后执行
	later func(func())

	prompt         *ui.Signal[*promptState]
	recording      *ui.Signal[string]
	shortcutError  *ui.Signal[string]
	updatesEnabled bool
	// updateMirrorInput 保存镜像地址输入框中尚未应用的内容
	updateMirrorInput *ui.Signal[string]
	// updateMirrorError 显示镜像地址的校验错误
	updateMirrorError *ui.Signal[string]
	// settingsPage 保存设置窗口当前选中的分类
	settingsPage *ui.Signal[string]
	// installedApps 缓存设置窗口打开时的本机应用列表
	installedApps *ui.Signal[[]mygo.InstalledApp]
	// choosingExcludedApps 标记应用选择器正在打开以避免重复弹窗
	choosingExcludedApps *ui.Signal[bool]
	hintFlash            *ui.Signal[string]
	hintUntil            *ui.Signal[time.Time]
	// hintOpen 标记完整操作反馈是否正在显示
	hintOpen *ui.Signal[bool]
	// fileAuthorization 保存待授权文件夹与原粘贴操作
	fileAuthorization *fileAuthorization
	// choosingPasteFolder 标记授权选择器正在打开以保持面板
	choosingPasteFolder *ui.Signal[bool]
}

// NewApp 创建应用状态并初始化后台任务上下文和链接预览队列
func NewApp() *App {
	ctx, cancel := context.WithCancel(context.Background())
	return &App{
		ctx:                  ctx,
		cancel:               cancel,
		imageScale:           1,
		previews:             previewQueue{pending: make(map[string]string), running: make(map[previewKey]*previewJob)},
		settingsPage:         ui.NewSignal("general"),
		sel:                  ui.NewSignal(0),
		query:                ui.NewSignal(""),
		tab:                  ui.NewSignal(0),
		form:                 ui.NewSignal(formBar),
		preview:              ui.NewSignal(false),
		detail:               ui.NewSignal[*types.Record](nil),
		vis:                  ui.NewSignalFunc[[]store.RecordRef](nil, nil),
		historyCount:         ui.NewSignal(0),
		searching:            ui.NewSignal(false),
		hidden:               ui.NewSignal(false),
		preferences:          ui.NewSignal(0),
		installedApps:        ui.NewSignalFunc[[]mygo.InstalledApp](nil, nil),
		choosingExcludedApps: ui.NewSignal(false),
		choosingPasteFolder:  ui.NewSignal(false),
		updateMirrorInput:    ui.NewSignal(""),
		updatesChanged:       ui.NewSignal(0),
		prompt:               ui.NewSignal[*promptState](nil),
		recording:            ui.NewSignal(""),
		shortcutError:        ui.NewSignal(""),
		updateMirrorError:    ui.NewSignal(""),
		hintFlash:            ui.NewSignal(""),
		hintUntil:            ui.NewSignal(time.Time{}),
		hintOpen:             ui.NewSignal(false),
		listScroll:           ui.NewScrollState(),
		strip:                ui.NewScrollState(),
		stripOffset:          ui.NewSignal(float32(0)),
		later:                func(fn func()) { ui.Current().Post(fn) },
	}
}

// ready 初始化应用资源、启动剪贴板记录并在手动启动时显示面板
func (a *App) ready() {
	a.updatesEnabled = mygo.Updater.Enabled()
	dir, err := mygo.App.Path(mygo.PathUserData)
	if err != nil {
		mygo.Dialog.Error(locales.CreateDataFailed(), err.Error())
		return
	}
	st, err := store.Open(dir)
	if err != nil {
		mygo.Dialog.Error(locales.ReadHistoryFailed(), err.Error())
		mygo.App.Quit()
		return
	}
	a.st = st
	a.hidden.Set(true)
	a.reload()
	setUpdateMirror(a.settings.UpdateMirror)
	if a.settings.Form == formPanel {
		a.form.Set(formPanel)
	}
	shellReady = true

	a.win = mygo.NewWindow(mygo.WindowOptions{
		Title:             "GoPaste",
		Width:             panelWidth,
		Height:            panelHeight,
		Frameless:         !isWindows,
		TitleBarStyle:     mygo.TitleBarHidden,
		HideWindowButtons: true,
		Transparent:       true,
		Vibrancy:          mygo.VibrancyPopover,
		Panel:             true,
		AlwaysOnTop:       true,
		SkipTaskbar:       true,
		Hidden:            true,
		DisableMinimize:   true,
		DisableMaximize:   true,
		DisableFullScreen: true,
		DisableShadow:     false,
		Content:           ui.View(a.view),
	})
	a.post = a.win.Update
	offClose := a.win.OnClose(func(e *mygo.CloseEvent) {
		e.PreventDefault()
		a.hide()
	})
	mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) { offClose() })
	a.win.OnBlur(func() {
		a.hide()
	})
	a.win.OnResize(a.resize)
	a.place(true)
	// 先处理关机期间已到期的暂停，再按最新状态启动剪贴板监听
	a.syncPauseTimer()
	mygo.Power.OnResume(a.syncPauseTimer)
	a.setUpTray()

	a.watch = clip.New(st, func(rec *types.Record) {
		settings := st.Settings()
		if settings.CopySound {
			mygo.RunOnMain(func() {
				if a.ctx.Err() == nil {
					native.PlayCopySound()
				}
			})
		}
		if settings.LinkPreview && rec != nil && rec.Kind == types.KindLink && rec.URL != "" && rec.PreviewState == "" {
			a.queueLinkPreview(rec.ID, rec.URL)
		}
		a.refresh()
	}, func(err error) {
		a.win.Update(func() {
			if a.ctx.Err() == nil {
				a.storageError(err)
			}
		})
	})
	a.watchDone = a.watch.Start(a.ctx)

	a.scheduleLinkPreviews()
	a.applyHotkey()

	if !mygo.App.WasOpenedAtLogin() {
		a.show()
	}
}

// shutdown 通知后台任务退出并释放窗口与存储资源
func (a *App) shutdown() {
	a.flushResize()
	a.cancel()
	if a.pauseTimer != nil {
		a.pauseTimer.Stop()
	}
	a.releaseImages()
	if a.tray != nil {
		a.tray.Destroy()
	}
	if a.st != nil {
		_ = a.st.Close()
	}
}

// refresh 将连续的后台变更合并到下一次主线程更新
func (a *App) refresh() {
	if a.post == nil || !a.refreshPending.CompareAndSwap(false, true) {
		return
	}
	a.post(func() {
		a.refreshPending.Store(false)
		if a.ctx.Err() == nil {
			a.refreshHistory()
		}
	})
}

// reload 隐藏期间仅同步设置和计数，显示时按最后一次筛选条件加载
func (a *App) reload() {
	if a.st == nil {
		return
	}
	a.settings = a.st.Settings()
	a.refreshHistory()
}

// refreshHistory 让采集与预览共享同一次历史刷新，避免复制未改变的偏好
func (a *App) refreshHistory() {
	a.historyCount.Set(a.st.Count())
	a.filterValid = false
	if a.hidden.Peek() {
		if len(a.vis.Peek()) > 0 {
			a.vis.Set(nil)
		}
		a.pages, a.pageOrder = nil, nil
		return
	}
	a.filtered()
	if detail := a.detail.Peek(); detail != nil {
		if r, ok := a.st.Get(detail.ID); ok {
			a.detail.Set(r)
		} else {
			a.detail.Set(nil)
			a.preview.Set(false)
			a.releasePreview()
		}
	}
}

func (a *App) clampSel() {
	if len(a.vis.Peek()) == 0 {
		a.sel.Set(0)
		return
	}
	if a.sel.Peek() >= len(a.vis.Peek()) {
		a.sel.Set(len(a.vis.Peek()) - 1)
	}
	if a.sel.Peek() < 0 {
		a.sel.Set(0)
	}
}

// selected 返回正在预览的完整记录或列表中选中的卡片摘要
func (a *App) selected() *types.Record {
	if a.preview.Peek() {
		return a.detail.Peek()
	}
	if a.sel.Peek() >= 0 && a.sel.Peek() < len(a.vis.Peek()) {
		return a.recordAt(a.sel.Peek())
	}
	return nil
}

// recordAt 按五十条一页读取卡片摘要并淘汰较早访问的分页
func (a *App) recordAt(i int) *types.Record {
	// pageSize 设置每页摘要数量
	const pageSize = 50
	page := i / pageSize
	if records, ok := a.pages[page]; ok {
		a.pageOrder = append(slices.DeleteFunc(a.pageOrder, func(p int) bool { return p == page }), page)
		return records[i%pageSize]
	}
	start, end := page*pageSize, min((page+1)*pageSize, len(a.vis.Peek()))
	ids := make([]string, end-start)
	for j := range ids {
		ids[j] = a.vis.Peek()[start+j].ID
	}
	records, err := a.st.Summaries(ids)
	if err != nil {
		a.storageError(err)
		return &types.Record{ID: a.vis.Peek()[i].ID, Summary: true}
	}
	byID := make(map[string]*types.Record, len(records))
	for _, r := range records {
		byID[r.ID] = r
	}
	ordered := make([]*types.Record, len(ids))
	for j, id := range ids {
		ordered[j] = byID[id]
		if ordered[j] == nil {
			ordered[j] = &types.Record{ID: id, Summary: true}
		}
	}
	if a.pages == nil {
		a.pages = make(map[int][]*types.Record)
	}
	a.pages[page] = ordered
	a.pageOrder = append(a.pageOrder, page)
	if len(a.pageOrder) > 2 {
		delete(a.pages, a.pageOrder[0])
		a.pageOrder = a.pageOrder[1:]
	}
	return ordered[i%pageSize]
}

// fullRecord 在预览、编辑、复制或拖出摘要时读取原始内容
func (a *App) fullRecord(r *types.Record) *types.Record {
	if r == nil || !r.Summary {
		return r
	}
	full, _ := a.st.Get(r.ID)
	return full
}

// ---- window geometry ----

// place 按需跟随鼠标定位或在当前屏幕保留位置调整预览尺寸
func (a *App) place(reposition bool) {
	if a.win == nil {
		return
	}
	var pt mygo.Point
	var d mygo.Display
	var current *mygo.Rectangle
	if reposition {
		pt = mygo.Screen.CursorScreenPoint()
		d = mygo.Screen.DisplayNearestPoint(pt)
	} else {
		bounds := a.win.Bounds()
		current = &bounds
		d = mygo.Screen.DisplayMatching(bounds)
	}
	area := d.WorkArea
	if area.Width <= 0 {
		area = mygo.Screen.PrimaryDisplay().WorkArea
	}
	if area.Width <= 0 {
		return
	}
	a.placing = true
	defer func() { a.placing = false }()
	bounds := a.windowBounds(pt, area, current)
	if a.form.Peek() == formBar {
		minHeight := barHeight
		if a.preview.Peek() {
			minHeight += barPreview
		}
		a.win.SetMinimumSize(area.Width, min(minHeight, area.Height))
		a.win.SetMaximumSize(area.Width, area.Height)
	} else {
		a.win.SetMinimumSize(min(panelMinWidth, bounds.Width), min(panelMinHeight, area.Height-20))
		a.win.SetMaximumSize(area.Width-20, area.Height-20)
	}
	a.win.SetBounds(bounds)
}

// windowBounds 保留浮动面板的当前边界或计算首次定位与贴底长条尺寸
func (a *App) windowBounds(pt mygo.Point, area mygo.Rectangle, current *mygo.Rectangle) mygo.Rectangle {
	if a.form.Peek() == formPanel && current != nil {
		return *current
	}
	if a.form.Peek() == formBar {
		h := max(a.settings.BarHeight, barHeight)
		if a.preview.Peek() {
			h += barPreview
		}
		h = min(h, area.Height)
		return mygo.Rectangle{X: area.X, Y: area.Y + area.Height - h, Width: area.Width, Height: h}
	}
	w, h := a.settings.PanelWidth, a.settings.PanelHeight
	if w == 0 {
		w = panelWidth
	}
	if h == 0 {
		h = panelHeight
	}
	w = clampInt(w, min(panelMinWidth, area.Width-20), area.Width-20)
	h = clampInt(h, min(panelMinHeight, area.Height-20), area.Height-20)
	x := pt.X - w/2
	y := pt.Y + 18
	if y+h > area.Y+area.Height-12 {
		y = pt.Y - h - 18
	}
	y = clampInt(y, area.Y+10, area.Y+area.Height-h-10)
	if pt.Y > y-18 && pt.Y < y+h+18 {
		left := pt.X - 18 - (area.X + 10)
		right := area.X + area.Width - 10 - (pt.X + 18)
		if right >= w || right >= left {
			w = min(w, right)
			x = pt.X + 18
		} else {
			w = min(w, left)
			x = pt.X - w - 18
		}
	}
	x = clampInt(x, area.X+10, area.X+area.Width-w-10)
	return mygo.Rectangle{X: x, Y: y, Width: w, Height: h}
}

// windowResize 保存一次尚未写入的用户缩放结果
type windowResize struct {
	timer               *time.Timer
	form, width, height int
}

// resize 即时保持长条底部贴合工作区，静止后统一保存尺寸
func (a *App) resize() {
	if a.placing {
		return
	}
	bounds := a.win.Bounds()
	if a.form.Peek() == formBar {
		area := mygo.Screen.DisplayMatching(bounds).WorkArea
		y := area.Y + area.Height - bounds.Height
		if bounds.Y != y {
			a.win.SetPosition(bounds.X, y)
		}
		h := bounds.Height
		if a.preview.Peek() {
			h -= barPreview
		}
		a.queueResize(formBar, 0, h)
	} else {
		a.queueResize(formPanel, bounds.Width, bounds.Height)
	}
}

// queueResize 取消前一次定时保存，拖回原始尺寸时无需写库
func (a *App) queueResize(form, width, height int) {
	if prev := a.pendingResize; prev != nil {
		prev.timer.Stop()
		a.pendingResize = nil
	}
	if form == formBar && height == a.settings.BarHeight || form == formPanel && width == a.settings.PanelWidth && height == a.settings.PanelHeight {
		return
	}
	size := &windowResize{form: form, width: width, height: height}
	a.pendingResize = size
	size.timer = time.AfterFunc(180*time.Millisecond, func() {
		if a.ctx.Err() != nil {
			return
		}
		a.post(func() {
			if a.ctx.Err() == nil && a.pendingResize == size {
				a.flushResize()
			}
		})
	})
}

// flushResize 在主线程使用最新偏好提交尺寸，避免覆盖拖动期间修改的设置
func (a *App) flushResize() {
	size := a.pendingResize
	if size == nil {
		return
	}
	size.timer.Stop()
	a.pendingResize = nil
	a.setSetting(func(s *types.Settings) {
		if size.form == formBar {
			s.BarHeight = size.height
		} else {
			s.PanelWidth, s.PanelHeight = size.width, size.height
		}
	})
}

// clampInt 将整数限制在指定范围内
func clampInt(v, lo, hi int) int {
	return max(lo, min(v, hi))
}

// ---- showing and hiding ----

func (a *App) toggle() {
	if a.win == nil {
		return
	}
	if a.win.IsVisible() {
		a.hide()
		return
	}
	a.show()
}

// show 保留搜索内容并展示刷新后的剪贴板面板
func (a *App) show() {
	if a.win == nil {
		return
	}
	if a.win.IsVisible() && a.win.IsFocused() {
		a.hide()
		return
	}
	a.pendingPaste = nil
	a.pasteTarget = native.PasteTarget()
	a.hidden.Set(false)
	a.reload()
	a.preview.Set(false)
	a.detail.Set(nil)
	a.releasePreview()
	a.sel.Set(0)
	a.place(!a.win.IsVisible())
	a.imageScale = mygo.Screen.DisplayMatching(a.win.Bounds()).ScaleFactor
	a.win.Show()
	a.win.Focus()
	a.search.Focus()
	a.listScroll.ScrollTo(0, 0)
	a.scrollStrip(0)
}

// hide 在未选择授权文件夹时隐藏剪贴板面板并释放图片缓存
func (a *App) hide() {
	if a.choosingPasteFolder.Peek() {
		return
	}
	a.flushResize()
	a.hidden.Set(true)
	a.stopSearch()
	a.hintOpen.Set(false)
	a.preview.Set(false)
	a.detail.Set(nil)
	a.releaseImages()
	if a.win != nil {
		a.win.Hide()
	}
}

// openPanel brings the panel up for the menu bar, without closing it when
// it is already there.
func (a *App) openPanel() {
	if a.win == nil {
		return
	}
	if a.win.IsVisible() {
		a.reload()
		a.place(false)
		a.win.Focus()
		a.search.Focus()
		return
	}
	a.show()
}

// setForm 保存面板形态并重置预览与窗口布局
func (a *App) setForm(form int) {
	if form == a.form.Peek() {
		return
	}
	a.flushResize()
	if err := a.setSetting(func(s *types.Settings) { s.Form = form }); err != nil {
		return
	}
	a.preview.Set(false)
	a.form.Set(form)
	a.detail.Set(nil)
	a.releasePreview()
	if a.win != nil {
		a.place(true)
	}
	a.refreshTray()
}

// ---- settings ----

// setSetting 保存偏好并应用快捷键、启动项与记录行为
func (a *App) setSetting(fn func(*types.Settings)) error {
	prev := a.settings
	next := prev
	fn(&next)
	if next.MaxRecords <= 0 {
		next.MaxRecords = 600
	}
	if next.Hotkey == "" {
		next.Hotkey = types.DefaultHotkey
	}
	// 保存成功前保留旧快捷键，写入失败时只撤销本次注册
	changed := next.Hotkey != prev.Hotkey
	if changed {
		if err := a.registerHotkey(next.Hotkey); err != nil {
			a.shortcutError.Set(err.Error())
			return err
		}
	}
	if a.st != nil {
		if err := a.st.SetSettings(next); err != nil {
			if changed && next.Hotkey != a.hotkey {
				mygo.GlobalShortcut.Unregister(next.Hotkey)
			}
			a.storageError(err)
			return err
		}
		next = a.st.Settings()
	}
	if changed {
		if a.hotkey != "" && a.hotkey != next.Hotkey {
			mygo.GlobalShortcut.Unregister(a.hotkey)
		}
		a.hotkey = next.Hotkey
	}
	a.settings = next
	a.filterValid = false
	if a.st != nil && (next.MaxRecords != prev.MaxRecords || next.RetentionDays != prev.RetentionDays || next.HistoryLimitMiB != prev.HistoryLimitMiB) {
		a.refreshHistory()
	}
	if next.LaunchAtLogin != prev.LaunchAtLogin {
		if err := mygo.App.SetOpenAtLogin(next.LaunchAtLogin); err != nil {
			log.Print("login item: ", err)
		}
	}
	if prev.LinkPreview && !next.LinkPreview {
		a.stopLinkPreviews()
	} else if next.LinkPreview && !prev.LinkPreview {
		a.scheduleLinkPreviews()
	}
	if next.Paused != prev.Paused && a.watch != nil {
		a.watch.SetPaused(next.Paused)
	}
	if next.PauseUntil != prev.PauseUntil {
		a.syncPauseTimer()
	}
	if next.Paused != prev.Paused || next.PauseUntil != prev.PauseUntil || next.Hotkey != prev.Hotkey {
		a.refreshTray()
	}
	a.preferences.Set(a.preferences.Peek() + 1)
	return nil
}

// applyHotkey 注册设置中的全局呼出快捷键
func (a *App) applyHotkey() error {
	acc := a.hotkeyAccel()
	if err := a.registerHotkey(acc); err != nil {
		return err
	}
	a.hotkey = acc
	return nil
}

// registerHotkey 尝试注册新的呼出快捷键，原有按键留待保存成功后释放
func (a *App) registerHotkey(acc string) error {
	if acc == a.hotkey && mygo.GlobalShortcut.IsRegistered(acc) {
		return nil
	}
	if err := mygo.GlobalShortcut.Register(acc, a.toggle); err != nil {
		return fmt.Errorf("%s", locales.ShortcutOccupied(prettyHotkey(acc)))
	}
	return nil
}

// ---- small helpers used by the views ----

// storageError 显示历史容量或文件保存失败的必要提示
func (a *App) storageError(err error) {
	a.toast(storageErrorMessage(err))
}

// storageErrorMessage 为状态栏和编辑表单提供相同的存储错误提示
func storageErrorMessage(err error) string {
	if errors.Is(err, store.ErrHistoryLimit) {
		return locales.HistoryStorageLimitReached()
	}
	return locales.SaveHistoryFailed(err.Error())
}

// toast 显示持续保留的错误与权限提示
func (a *App) toast(msg string) {
	a.hintFlash.Set(msg)
	a.hintUntil.Set(time.Time{})
	a.hintOpen.Set(false)
	a.fileAuthorization = nil
}

// notify 显示三秒后自动消失的操作提示
func (a *App) notify(msg string) {
	a.toast(msg)
	a.hintUntil.Set(time.Now().Add(3 * time.Second))
}

// openSettings 显示设置窗口并在关闭后结束快捷键录制
func (a *App) openSettings() {
	if a.setWin == nil {
		a.updateMirrorInput.Set(a.settings.UpdateMirror)
		a.updateMirrorError.Set("")
		a.setWin = mygo.NewWindow(mygo.WindowOptions{
			Title:           locales.SettingsTitle(),
			Width:           780,
			Height:          600,
			MinWidth:        720,
			MinHeight:       520,
			TitleBarStyle:   mygo.TitleBarHidden,
			Vibrancy:        mygo.VibrancyPopover,
			Content:         ui.View(a.settingsView),
			BackgroundColor: "",
		})
		a.setWin.OnClosed(func() {
			a.setWin = nil
			a.recording.Set("")
		})
	}
	a.setWin.Show()
	a.setWin.Focus()
	a.loadInstalledApps()
}

// hotkeyAccel 返回已注册、已保存或默认的全局呼出快捷键
func (a *App) hotkeyAccel() string {
	if a.hotkey != "" {
		return a.hotkey
	}
	if a.settings.Hotkey != "" {
		return a.settings.Hotkey
	}
	return types.DefaultHotkey
}
