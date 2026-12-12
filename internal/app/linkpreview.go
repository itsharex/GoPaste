package app

import (
	"context"
	"errors"
	"io/fs"
	"log"
	"sync"
	"time"

	"gopaste/internal/linkprev"
	"gopaste/internal/store"
	"gopaste/internal/types"
)

// previewQueue 合并同一记录的待办链接，按需启动最多两个下载线程
type previewQueue struct {
	mu      sync.Mutex
	pending map[string]string
	// running 按记录和地址区分在途请求，编辑链接后新地址可立即排队
	running map[previewKey]*previewJob
	active  int
	wg      sync.WaitGroup
}

// previewKey 将预览任务绑定到请求时的链接地址
type previewKey struct{ id, url string }

// previewJob 标识单次在途请求，防止过期任务清理重新开启后的任务
type previewJob struct{ cancel context.CancelFunc }

// stopLinkPreviews 丢弃待办任务并中止当前请求，未完成的记录仍保持待抓取状态
func (a *App) stopLinkPreviews() {
	q := &a.previews
	q.mu.Lock()
	defer q.mu.Unlock()
	clear(q.pending)
	for _, job := range q.running {
		job.cancel()
	}
	clear(q.running)
}

// scheduleLinkPreviews 调度尚未获取标题与图片的链接预览
func (a *App) scheduleLinkPreviews() {
	if a.st == nil || !a.st.Settings().LinkPreview {
		return
	}
	records, err := a.st.PendingLinks()
	if err != nil {
		log.Print("reading pending previews: ", err)
		return
	}
	for _, r := range records {
		if r.Kind == types.KindLink && r.PreviewState == "" && r.URL != "" {
			a.queueLinkPreview(r.ID, r.URL)
		}
	}
}

// queueLinkPreview 将链接加入待办集合，已有两个下载线程时由它们继续消费
func (a *App) queueLinkPreview(id, url string) {
	q := &a.previews
	q.mu.Lock()
	defer q.mu.Unlock()
	if a.ctx.Err() != nil || q.running[previewKey{id, url}] != nil {
		return
	}
	q.pending[id] = url
	if q.active < 2 {
		q.active++
		q.wg.Go(a.runLinkPreviews)
	}
}

// runLinkPreviews 在锁内领取任务，队列清空或应用退出时释放线程名额
func (a *App) runLinkPreviews() {
	q := &a.previews
	for {
		q.mu.Lock()
		if len(q.pending) == 0 || a.ctx.Err() != nil {
			q.active--
			q.mu.Unlock()
			return
		}
		var id, url string
		for id, url = range q.pending {
			delete(q.pending, id)
			break
		}
		q.mu.Unlock()
		a.fetchPreview(id, url)
	}
}

// fetchPreview 仅在内存中标记下载中的链接，取消或退出时无需还原数据库
func (a *App) fetchPreview(id, url string) {
	q := &a.previews
	key := previewKey{id, url}
	q.mu.Lock()
	if q.running[key] != nil || a.ctx.Err() != nil {
		q.mu.Unlock()
		return
	}
	task, stop := context.WithCancel(a.ctx)
	job := &previewJob{cancel: stop}
	q.running[key] = job
	q.mu.Unlock()
	defer func() {
		stop()
		q.mu.Lock()
		if q.running[key] == job {
			delete(q.running, key)
		}
		q.mu.Unlock()
	}()
	if !a.st.CanFetchPreview(id) {
		return
	}
	ctx, cancel := context.WithTimeout(task, 12*time.Second)
	defer cancel()
	res, err := linkprev.Fetch(ctx, url)
	if task.Err() != nil {
		return
	}
	if err != nil {
		_, _, err = a.st.CompleteLinkPreview(task, id, url, nil, "", func(r *types.Record) { r.PreviewState = "failed" })
		if err != nil && !errors.Is(err, fs.ErrClosed) {
			log.Print("saving failed preview: ", err)
		}
		return
	}
	var image []byte
	var ext string
	if res.ImageURL != "" && ctx.Err() == nil {
		image, ext, _ = linkprev.DownloadImage(ctx, res.ImageURL)
	}
	if task.Err() != nil {
		return
	}
	apply := func(r *types.Record) {
		if res.Title != "" {
			r.Title = res.Title
		}
		if res.SiteName != "" && r.Source.AppName == "" {
			r.Source.AppName = res.SiteName
		}
		r.PreviewState = "done"
	}
	_, saved, err := a.st.CompleteLinkPreview(task, id, url, image, ext, apply)
	if len(image) > 0 && errors.Is(err, store.ErrHistoryLimit) {
		_, saved, err = a.st.CompleteLinkPreview(task, id, url, nil, "", apply)
	}
	if errors.Is(err, store.ErrHistoryLimit) {
		_, saved, err = a.st.CompleteLinkPreview(task, id, url, nil, "", func(r *types.Record) { r.PreviewState = "failed" })
	}
	if err != nil && !errors.Is(err, fs.ErrClosed) {
		log.Print("saving link preview: ", err)
	}
	if saved {
		a.refresh()
	}
}
