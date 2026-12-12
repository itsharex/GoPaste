package app

import (
	"image"
	"strings"

	"github.com/egoist/mygo/ui"
)

// fileThumbnailPrefix 区分原文件路径与内容寻址的加密资源名
const fileThumbnailPrefix = "thumbnail:"

// thumbnailQueue 由主线程管理请求和缓存，后台一次只解码一张图
type thumbnailQueue struct {
	// mounted 记录仍挂载同一来源的卡片数，缓存命中和异步加载都要计入
	mounted map[string]int
	pending map[bitmapKey]*thumbnailRequest
	active  bool
	order   uint64
}

// thumbnailRequest 同一资源与尺寸共享一次解码，最后一个卡片卸载时移除
type thumbnailRequest struct {
	order  uint64
	users  int
	done   *ui.Signal[bool]
	bitmap *ui.Bitmap
}

// cardBitmap 先构建卡片，图片就绪后只更新对应的图片区域
func (a *App) cardBitmap(name string, size float32, draw func(*ui.Bitmap)) {
	if name == "" || a.post == nil {
		draw(a.thumb(name, size))
		return
	}
	q := &a.thumbs
	if q.mounted == nil {
		q.mounted = make(map[string]int)
	}
	q.mounted[name]++
	ui.OnCleanup(func() {
		q.mounted[name]--
		if q.mounted[name] == 0 {
			delete(q.mounted, name)
		}
	})
	key := bitmapKey{name: name, side: bitmapSide(a.imagePixels(size), thumbnailMaxSide)}
	if b, ok := a.images.get(key); ok {
		draw(b)
		return
	}
	if q.pending == nil {
		q.pending = make(map[bitmapKey]*thumbnailRequest)
	}
	req := q.pending[key]
	if req == nil {
		q.order++
		req = &thumbnailRequest{order: q.order, done: ui.NewSignal(false)}
		q.pending[key] = req
	}
	req.users++
	ui.OnCleanup(func() {
		req.users--
		if req.users == 0 && q.pending[key] == req {
			delete(q.pending, key)
		}
	})
	ui.DynamicOn(req.done.Get, func(bool) { draw(req.bitmap) })
	a.loadNextThumbnail()
}

// reusableThumbnail 只借用本次插入必定淘汰的同尺寸位图，旧键由缓存写入时统一移除
func (a *App) reusableThumbnail(key bitmapKey, size image.Point) *ui.Bitmap {
	cache := &a.images
	e := cache.order.Back()
	if e == nil || cache.items[key.name] != nil {
		return nil
	}
	old := e.Value.(cachedBitmap)
	// 已挂载的卡片和独立窗口引用的图标不能原地改写
	if old.image == nil || a.thumbs.mounted[old.key.name] != 0 || strings.HasPrefix(old.key.name, fileIconPrefix) {
		return nil
	}
	w, h := old.image.Size()
	if w != size.X || h != size.Y || cache.bytes+old.bytes <= thumbnailBudget {
		return nil
	}
	return old.image
}

// cacheThumbnail 在主线程先完成缓存替换，再用新像素更新复用的纹理
func (a *App) cacheThumbnail(key bitmapKey, img *image.RGBA) *ui.Bitmap {
	if b := a.reusableThumbnail(key, img.Rect.Size()); b != nil {
		a.images.put(key, b)
		b.Update(img)
		return b
	}
	return a.images.put(key, ui.NewBitmap(img))
}

// loadNextThumbnail 只从仍可见的卡片领取任务，完成时校验请求身份再更新主线程缓存
func (a *App) loadNextThumbnail() {
	q := &a.thumbs
	if q.active || a.hidden.Peek() || a.ctx.Err() != nil {
		return
	}
	var key bitmapKey
	var req *thumbnailRequest
	for k, r := range q.pending {
		if req == nil || r.order < req.order {
			key, req = k, r
		}
	}
	if req == nil {
		return
	}
	q.active = true
	go func() {
		img, err := a.blobThumbnail(key.name, key.side)
		if a.ctx.Err() != nil {
			return
		}
		a.post(func() {
			q.active = false
			if a.ctx.Err() != nil || a.hidden.Peek() {
				return
			}
			if q.pending[key] == req {
				delete(q.pending, key)
				if cached, ok := a.images.get(key); ok {
					req.bitmap = cached
				} else if err != nil {
					a.images.put(key, nil)
				} else {
					req.bitmap = a.cacheThumbnail(key, img)
				}
				req.done.Set(true)
			}
			a.loadNextThumbnail()
		})
	}()
}
