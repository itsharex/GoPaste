// Package clip watches the system clipboard and turns what the user copies
// into records.
package clip

import (
	"bytes"
	"context"
	"errors"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"

	"gopaste/internal/detect"
	"gopaste/internal/native"
	"gopaste/internal/store"
	"gopaste/internal/types"
)

// pollInterval 控制剪贴板变化的检测间隔
const pollInterval = 300 * time.Millisecond

// Watcher 轮询剪贴板变化并保存通过排除规则的新内容
type Watcher struct {
	st       *store.Store
	onChange func(*types.Record)
	onError  func(error)
	isPaused func() bool

	mu    sync.Mutex
	last  int64
	icons map[string][]byte
	// done 在轮询退出后关闭，同一采集器只启动一次
	done chan struct{}
}

// New 创建剪贴板采集器并在轮询线程回调记录变化或保存错误
func New(st *store.Store, onChange func(*types.Record), isPaused func() bool, onError func(error)) *Watcher {
	return &Watcher{st: st, onChange: onChange, isPaused: isPaused, onError: onError, icons: map[string][]byte{}}
}

// Start 在主线程初始化来源跟踪，返回取消后轮询结束的信号
func (w *Watcher) Start(ctx context.Context) <-chan struct{} {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.done != nil {
		return w.done
	}
	w.done = make(chan struct{})
	w.last, _ = native.ClipboardSource()

	go func() {
		defer close(w.done)
		t := time.NewTicker(pollInterval)
		defer t.Stop()
		for ctx.Err() == nil {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				w.poll(ctx)
			}
		}
	}()
	return w.done
}

// Resync 将当前剪贴板变化计数设为采集基线
func (w *Watcher) Resync() {
	w.mu.Lock()
	w.last = native.ChangeCount()
	w.mu.Unlock()
}

// poll 检测剪贴板变化并回调采集结果或保存错误
func (w *Watcher) poll(ctx context.Context) {
	if w.isPaused != nil && w.isPaused() {
		w.Resync()
		return
	}
	change := native.ChangeCount()
	w.mu.Lock()
	same := change == w.last
	if !same {
		w.last = change
	}
	w.mu.Unlock()
	if same {
		return
	}
	rec, err := w.captureClipboard(ctx, change)
	if ctx.Err() != nil {
		return
	}
	if err != nil {
		if w.onError != nil {
			w.onError(err)
		}
		return
	}
	if rec == nil {
		return
	}
	if w.onChange != nil {
		w.onChange(rec)
	}
}

// captureClipboard 在主线程读取同一次剪贴板变化的来源与内容快照
func (w *Watcher) captureClipboard(ctx context.Context, change int64) (*types.Record, error) {
	var data transfer.Data
	var app native.App
	var err error
	mygo.RunOnMain(func() {
		if ctx.Err() != nil {
			return
		}
		current, source := native.ClipboardSource()
		if current != change {
			return
		}
		app = source
		formats := mygo.Clipboard.Formats()
		if excludedClipboard(formats, app, w.st.Settings()) {
			return
		}
		if containsFormat(formats, transfer.FileList) {
			data, err = mygo.Clipboard.Read(transfer.FileList, transfer.URIList)
		} else {
			data, err = mygo.Clipboard.Read(transfer.URIList, transfer.Text, transfer.HTML, transfer.Markdown, transfer.PNG,
				ownClipboardFormat, "org.nspasteboard.ConcealedType", "ExcludeClipboardContentFromMonitorProcessing")
		}
		if native.ChangeCount() != change {
			data, err = transfer.Data{}, nil
		}
	})
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if errors.Is(err, mygo.ErrClipboardChanged) || errors.Is(err, transfer.ErrFormat) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return w.capture(data, app)
}

// capture 应用排除规则、校验 PNG 并保存原始内容与来源图标
func (w *Watcher) capture(data transfer.Data, app native.App) (*types.Record, error) {
	settings := w.st.Settings()
	if excludedClipboard(data.Formats(), app, settings) {
		return nil, nil
	}
	rec, image, err := w.build(data)
	if err != nil {
		return nil, err
	}
	if rec == nil || excludedContent(rec, settings) {
		return nil, nil
	}
	if len(image) > 0 {
		if _, err := png.Decode(bytes.NewReader(image)); err != nil {
			return nil, err
		}
		rec.PNGValidated = true
	}
	icon := w.fillSource(rec, app)
	saved, _, err := w.st.Capture(rec, image, icon)
	return saved, err
}

// excludedClipboard 判断本次内容是否来自自身写入、排除应用或已启用的机密规则
func excludedClipboard(formats []transfer.Format, app native.App, settings types.Settings) bool {
	return containsFormat(formats, ownClipboardFormat) || excludedApp(app.ID, settings.ExcludedApps) ||
		settings.ExcludeConfidential && confidentialContent(formats)
}

// excludedContent 按空白文本规则与已启用的图片大小上限判断是否跳过记录
func excludedContent(rec *types.Record, settings types.Settings) bool {
	switch rec.Kind {
	case types.KindImage:
		return settings.ImageLimitMiB > 0 && rec.Bytes > int64(settings.ImageLimitMiB)<<20
	case types.KindText:
		return settings.ExcludeWhitespace && strings.TrimSpace(rec.Text) == "" && detect.HTMLText(rec.HTML) == ""
	}
	return false
}

// confidentialContent 判断剪贴板是否包含 macOS 或 Windows 的机密内容标记
func confidentialContent(formats []transfer.Format) bool {
	return containsFormat(formats, "org.nspasteboard.ConcealedType") ||
		containsFormat(formats, "ExcludeClipboardContentFromMonitorProcessing")
}

// excludedApp 按应用标识判断来源是否位于用户的排除列表
func excludedApp(appID string, apps []types.ExcludedApp) bool {
	for _, app := range apps {
		if strings.EqualFold(appID, app.ID) {
			return true
		}
	}
	return false
}

// build 从内容快照生成记录并保留原始文本、HTML 与图片字节
func (w *Watcher) build(data transfer.Data) (*types.Record, []byte, error) {
	// Files first: copying files in Finder or Explorer also offers their
	// names as text, and an image preview on some sources.
	if paths, err := data.Files(); err == nil && len(paths) > 0 {
		return w.buildFiles(paths), nil, nil
	}

	formats := data.Formats()
	hasPNG := containsFormat(formats, transfer.PNG)
	hasHTML := containsFormat(formats, transfer.HTML)
	hasText := containsFormat(formats, transfer.Text) || containsFormat(formats, transfer.Markdown)

	if !hasPNG && !hasHTML && !hasText {
		return nil, nil, nil
	}

	var htmlStr, text string
	if hasHTML {
		if b, err := data.Read(transfer.HTML); err == nil {
			htmlStr = string(b)
		}
	}
	if hasText {
		if b, err := data.Read(transfer.Text); err == nil {
			text = string(b)
		}
	}
	if text == "" && htmlStr != "" {
		text = detect.HTMLText(htmlStr)
	}

	// An image wins only when the payload is not real formatted text: a
	// spreadsheet range or a rich document also offers a bitmap.
	if hasPNG {
		png, err := data.Read(transfer.PNG)
		if err == nil && len(png) > 0 && !detect.HTMLHasText(htmlStr) && len([]rune(strings.TrimSpace(text))) < 200 {
			rec := &types.Record{Kind: types.KindImage, Text: ""}
			format, wpx, hpx, animated := detect.ImageInfo(png)
			rec.ImageFormat = format
			rec.ImageW, rec.ImageH = wpx, hpx
			rec.Animated = animated
			rec.Bytes = int64(len(png))
			return rec, png, nil
		}
	}

	if text == "" && htmlStr == "" {
		return nil, nil, nil
	}
	rec := &types.Record{}
	SetText(rec, text, htmlStr)
	return rec, nil, nil
}

// SetText 在采集和编辑时按相同规则识别文本，链接地址变化时清除旧预览
func SetText(rec *types.Record, text, html string) {
	oldURL := rec.URL
	rec.Text, rec.HTML, rec.Bytes = text, html, int64(len(text)+len(html))
	rec.Kind, rec.URL, rec.Color = types.KindText, "", ""
	trimmed := strings.TrimSpace(text)
	if len([]rune(trimmed)) <= 4096 && !strings.ContainsAny(trimmed, "\n\t") {
		if u, ok := detect.URL(trimmed); ok {
			rec.Kind, rec.URL = types.KindLink, u
		} else if c, ok := detect.Color(trimmed); ok {
			rec.Kind, rec.Color = types.KindColor, c
		}
	}
	if rec.URL != oldURL {
		rec.Title, rec.PreviewImage, rec.PreviewState = "", "", ""
	}
}

// buildFiles 读取文件元数据并保留原始路径引用
func (w *Watcher) buildFiles(paths []string) *types.Record {
	rec := &types.Record{Kind: types.KindFile}
	var total int64
	for _, p := range paths {
		ref := types.FileRef{Path: p, Name: filepath.Base(p)}
		if info, err := os.Stat(p); err == nil {
			ref.Dir = info.IsDir()
			ref.Size = info.Size()
			total += info.Size()
		} else {
			ref.Missing = true
		}
		ext := strings.ToLower(filepath.Ext(p))
		if ext == ".gif" {
			rec.Animated = true
		}
		rec.Files = append(rec.Files, ref)
	}
	rec.Bytes = total
	return rec
}

// fillSource 填写来源信息并缓存可随记录重新落盘的原始图标
func (w *Watcher) fillSource(rec *types.Record, app native.App) []byte {
	rec.Source = types.Source{AppName: app.Name, AppID: app.ID}
	if app.Self {
		rec.Source.AppName = "GoPaste"
	}
	if app.ID == "" {
		return nil
	}
	w.mu.Lock()
	icon := w.icons[app.ID]
	w.mu.Unlock()
	if len(icon) > 0 || app.Path == "" {
		return icon
	}
	png, err := mygo.Shell.FileIcon(app.Path, 64)
	if err != nil || len(png) == 0 {
		return nil
	}
	w.mu.Lock()
	w.icons[app.ID] = png
	w.mu.Unlock()
	return png
}

func containsFormat(list []transfer.Format, f transfer.Format) bool {
	for _, g := range list {
		if g == f {
			return true
		}
	}
	return false
}
