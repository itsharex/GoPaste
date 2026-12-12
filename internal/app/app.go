package app

import (
	"context"
	"errors"
	"fmt"
	"image"
	"log"
	"slices"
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
	st        *store.Store
	watch     *clip.Watcher
	win       *mygo.Window
	setWin    *mygo.Window
	tray      *mygo.Tray

	settings types.Settings

	query *ui.Signal[string]
	tab   *ui.Signal[int]
	sel   *ui.Signal[int]

	preview *ui.Signal[bool]
	detail  *ui.Signal[*types.Record]

	form *ui.Signal[int]
	// placing 标记程序正在设置窗口位置与尺寸
	placing bool

	// search 和 list 只引用当前挂载的搜索框与虚拟列表
	search            ui.Element
	list              *ui.ListElement[*types.Record, string]
	strip, listScroll *ui.ScrollState
	// stripOffset 在键盘跳转时提前挂载目标卡片，滚动后与实际位置同步
	stripOffset *ui.Signal[float32]
	// pasteAnchor 只跟随当前选中项或预览的屏幕位置
	pasteAnchor ui.Element
	// hidden 在收起时卸载面板，避免保留图片和记录
	hidden *ui.Signal[bool]
	// preferences 通知依赖偏好的视图重新读取持久化设置
	preferences *ui.Signal[int]
	// updatesChanged 通知设置页刷新更新状态
	updatesChanged *ui.Signal[int]

	hotkey string

	images       bitmapCache
	previewImage cachedBitmap
	// legacyPNGs 按资源名保存本次运行中已校验的旧版 PNG
	legacyPNGs map[string]bool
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
	vis       *ui.Signal[[]*types.Record]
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
	lastReload          time.Time
}

// NewApp 创建应用状态并初始化后台任务上下文和链接预览队列
func NewApp() *App {
	ctx, cancel := context.WithCancel(context.Background())
	return &App{
		ctx:                  ctx,
		cancel:               cancel,
		imageScale:           1,
		legacyPNGs:           make(map[string]bool),
		previews:             previewQueue{pending: make(map[string]string), running: make(map[string]*previewJob)},
		settingsPage:         ui.NewSignal("general"),
		sel:                  ui.NewSignal(0),
		query:                ui.NewSignal(""),
		tab:                  ui.NewSignal(0),
		form:                 ui.NewSignal(formBar),
		preview:              ui.NewSignal(false),
		detail:               ui.NewSignal[*types.Record](nil),
		vis:                  ui.NewSignalFunc[[]*types.Record](nil, nil),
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
	a.reload()
	setUpdateMirror(a.settings.UpdateMirror)
	if a.settings.Form == formPanel {
		a.form.Set(formPanel)
	}
	shellReady = true

	a.hidden.Set(true)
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
	a.cancel()
	a.releaseImages()
	if a.tray != nil {
		a.tray.Destroy()
	}
	if a.st != nil {
		_ = a.st.Close()
	}
}

// refresh 将后台更新发往主线程并跳过退出后才送达的刷新
func (a *App) refresh() {
	if a.win == nil {
		return
	}
	a.win.Update(func() {
		if a.ctx.Err() == nil {
			a.reload()
		}
	})
}

// reload 在主线程刷新设置、当前筛选结果与正在预览的记录
func (a *App) reload() {
	if a.st == nil {
		return
	}
	a.lastReload = time.Now()
	a.settings = a.st.Settings()
	// 同一筛选条件下后台新增或重排记录时，保持用户选中的记录不变
	var selected string
	if i := a.sel.Peek(); i >= 0 && i < len(a.vis.Peek()) && a.filterTab == a.tab.Peek() && a.filterQuery == a.query.Peek() {
		selected = a.vis.Peek()[i].ID
	}
	a.filterValid = false
	rows := a.filtered()
	if selected != "" {
		if i := slices.IndexFunc(rows, func(r *types.Record) bool { return r.ID == selected }); i >= 0 {
			a.sel.Set(i)
		}
	}
	a.clampSel()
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

// ---- tabs and filtering ----

// filtered 在记录、列表或搜索词变化时筛选记录并复用未变化的结果
func (a *App) filtered() []*types.Record {
	if a.filterValid && a.filterQuery == a.query.Peek() && a.filterTab == a.tab.Peek() {
		return a.vis.Peek()
	}
	out, err := a.st.IDs(a.currentTab(), a.query.Peek())
	if err != nil {
		a.storageError(err)
	}
	a.pages = make(map[int][]*types.Record)
	a.pageOrder = nil
	a.filterValid, a.filterQuery, a.filterTab = true, a.query.Peek(), a.tab.Peek()
	a.vis.Set(out)
	return out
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
		return a.vis.Peek()[i]
	}
	byID := make(map[string]*types.Record, len(records))
	for _, r := range records {
		byID[r.ID] = r
	}
	ordered := make([]*types.Record, len(ids))
	for j, id := range ids {
		ordered[j] = byID[id]
		if ordered[j] == nil {
			ordered[j] = a.vis.Peek()[start+j]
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

// fullRecord 在预览、复制或拖出摘要时读取原始内容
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

// resize 保存用户调整后的尺寸并保持长条底部贴合屏幕工作区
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
		if h != a.settings.BarHeight {
			a.setSetting(func(s *types.Settings) { s.BarHeight = h })
		}
	} else if bounds.Width != a.settings.PanelWidth || bounds.Height != a.settings.PanelHeight {
		a.setSetting(func(s *types.Settings) {
			s.PanelWidth, s.PanelHeight = bounds.Width, bounds.Height
		})
	}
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
	a.reload()
	a.preview.Set(false)
	a.detail.Set(nil)
	a.releasePreview()
	a.sel.Set(0)
	a.place(!a.win.IsVisible())
	a.imageScale = mygo.Screen.DisplayMatching(a.win.Bounds()).ScaleFactor
	a.hidden.Set(false)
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
	a.hidden.Set(true)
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
	a.preview.Set(false)
	a.form.Set(form)
	a.detail.Set(nil)
	a.releasePreview()
	a.setSetting(func(s *types.Settings) { s.Form = form })
	if a.win != nil {
		a.place(true)
	}
	a.refreshTray()
}

// ---- settings ----

// setSetting 保存偏好并应用快捷键、启动项与记录行为
func (a *App) setSetting(fn func(*types.Settings)) {
	prev := a.settings
	next := prev
	fn(&next)
	if next.MaxRecords <= 0 {
		next.MaxRecords = 600
	}
	if next.Hotkey == "" {
		next.Hotkey = types.DefaultHotkey
	}
	if next.Hotkey != prev.Hotkey {
		if err := a.registerHotkey(next.Hotkey); err != nil {
			a.shortcutError.Set(err.Error())
			return
		}
	}
	a.settings = next
	a.filterValid = false
	if a.st != nil {
		err := a.st.SetSettings(next)
		a.settings = a.st.Settings()
		if a.settings.MaxRecords != prev.MaxRecords || a.settings.RetentionDays != prev.RetentionDays || a.settings.HistoryLimitMiB != prev.HistoryLimitMiB {
			a.reload()
		}
		if err != nil {
			a.storageError(err)
			return
		}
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
	if next.Paused != prev.Paused || next.Hotkey != prev.Hotkey {
		a.refreshTray()
	}
	a.preferences.Set(a.preferences.Peek() + 1)
}

// applyHotkey 注册设置中的全局呼出快捷键
func (a *App) applyHotkey() error {
	return a.registerHotkey(a.hotkeyAccel())
}

// registerHotkey 注册新的呼出快捷键，成功后再释放原有按键
func (a *App) registerHotkey(acc string) error {
	if acc == a.hotkey && mygo.GlobalShortcut.IsRegistered(acc) {
		return nil
	}
	if err := mygo.GlobalShortcut.Register(acc, a.toggle); err != nil {
		return fmt.Errorf("%s", locales.ShortcutOccupied(prettyHotkey(acc)))
	}
	if a.hotkey != "" && a.hotkey != acc {
		mygo.GlobalShortcut.Unregister(a.hotkey)
	}
	a.hotkey = acc
	return nil
}

// ---- small helpers used by the views ----

// storageError 显示历史容量或文件保存失败的必要提示
func (a *App) storageError(err error) {
	if errors.Is(err, store.ErrHistoryLimit) {
		a.toast(locales.HistoryStorageLimitReached())
		return
	}
	a.toast(locales.SaveHistoryFailed(err.Error()))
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
