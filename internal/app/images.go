package app

import (
	"container/list"
	"image"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"gopaste/internal/detect"
	"gopaste/internal/native"
	"gopaste/internal/types"
)

const (
	// thumbnailBudget 限制缩略图与图标及其缩小层级的解码缓存
	thumbnailBudget = 12 << 20
	// thumbnailMaxItems 限制小图与加载失败条目占用的索引空间
	thumbnailMaxItems = 256
	// thumbnailMaxSide 限制列表单张缩略图的最长像素边
	thumbnailMaxSide = 512
	// previewMaxSide 限制静态预览及其缩小层级合计不超过 8 MiB
	previewMaxSide = 1200
)

// bitmapKey 区分图片来源与目标像素尺寸
type bitmapKey struct {
	name string
	side int
}

// cachedBitmap 保存位图与包含缩小层级的解码字节预算
type cachedBitmap struct {
	key   bitmapKey
	image *ui.Bitmap
	bytes int
}

// bitmapCache 按来源复用位图并以最近使用顺序限制解码字节数
type bitmapCache struct {
	items map[string]*list.Element
	order list.List
	bytes int
}

// get 复用满足目标尺寸的缓存并更新最近使用顺序
func (b *bitmapCache) get(key bitmapKey) (*ui.Bitmap, bool) {
	e, ok := b.items[key.name]
	if !ok || e.Value.(cachedBitmap).key.side < key.side {
		return nil, false
	}
	b.order.MoveToFront(e)
	return e.Value.(cachedBitmap).image, true
}

// put 替换同一来源的位图并淘汰超出预算的最久未使用项
func (b *bitmapCache) put(key bitmapKey, img *ui.Bitmap) *ui.Bitmap {
	if b.items == nil {
		b.items = make(map[string]*list.Element)
	}
	entry := cachedBitmap{key: key, image: img, bytes: bitmapBytes(img)}
	if e, ok := b.items[key.name]; ok {
		b.bytes -= e.Value.(cachedBitmap).bytes
		e.Value = entry
		b.order.MoveToFront(e)
	} else {
		b.items[key.name] = b.order.PushFront(entry)
	}
	b.bytes += entry.bytes
	b.trim(thumbnailBudget)
	return img
}

// trim 按最近使用顺序同时限制解码字节和条目数，零预算时清空缓存
func (b *bitmapCache) trim(budget int) {
	for b.order.Len() > 0 && (b.bytes > budget || b.order.Len() > thumbnailMaxItems || budget == 0) {
		e := b.order.Back()
		entry := e.Value.(cachedBitmap)
		delete(b.items, entry.key.name)
		b.bytes -= entry.bytes
		b.order.Remove(e)
	}
}

// bitmapBytes 计算 RGBA 位图及全部缩小层级的像素字节数
func bitmapBytes(img *ui.Bitmap) int {
	if img == nil {
		return 0
	}
	w, h := img.Size()
	n := 4 * w * h
	for w > 1 || h > 1 {
		w, h = max(1, (w+1)/2), max(1, (h+1)/2)
		n += 4 * w * h
	}
	return n
}

// imagePixels 将展示尺寸换算为当前屏幕的目标像素尺寸
func (a *App) imagePixels(size float32) int {
	return max(1, int(math.Ceil(float64(size)*max(a.imageScale, 1))))
}

// bitmapSide 将目标像素尺寸向上对齐到六十四像素档位并限制最长边
func bitmapSide(side, limit int) int {
	return min(limit, (side+63)/64*64)
}

// thumb 按屏幕倍率与尺寸档位读取缩略图并在缩小时复用已有位图
func (a *App) thumb(name string, size float32) *ui.Bitmap {
	if name == "" {
		return nil
	}
	key := bitmapKey{name: name, side: bitmapSide(a.imagePixels(size), thumbnailMaxSide)}
	if b, ok := a.images.get(key); ok {
		return b
	}
	img, err := a.blobThumbnail(name, key.side)
	if err != nil {
		return a.images.put(key, nil)
	}
	return a.images.put(key, ui.NewBitmap(img))
}

// blobThumbnail 解密资源并按目标尺寸生成缩略图
func (a *App) blobThumbnail(name string, side int) (*image.RGBA, error) {
	data, err := a.st.ReadBlob(name)
	if err != nil {
		return nil, err
	}
	return native.Thumbnail(data, side)
}

// previewBitmap 按尺寸档位降采样当前预览并在缩小时复用已有位图
func (a *App) previewBitmap(name string, size float32) *ui.Bitmap {
	if name == "" {
		return nil
	}
	key := bitmapKey{name: name, side: bitmapSide(a.imagePixels(size), previewMaxSide)}
	if a.previewImage.key.name != key.name || a.previewImage.key.side < key.side {
		a.previewImage = cachedBitmap{key: key}
		if img, err := a.blobThumbnail(name, key.side); err == nil {
			a.previewImage.image = ui.NewBitmap(img)
			a.previewImage.bytes = bitmapBytes(a.previewImage.image)
		}
	}
	return a.previewImage.image
}

// previewableFile 判断原文件是否使用支持预览的图片扩展名
func previewableFile(f types.FileRef) bool {
	if f.Dir || f.Missing {
		return false
	}
	switch strings.ToLower(filepath.Ext(f.Path)) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".bmp":
		return true
	}
	return false
}

// readPreviewFile 按打开后的实际大小读取普通文件，避免超大文件占满预览内存
func readPreviewFile(path string) ([]byte, error) {
	const maxPreviewBytes = 64 << 20
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > maxPreviewBytes {
		return nil, os.ErrInvalid
	}
	data := make([]byte, info.Size())
	_, err = io.ReadFull(f, data)
	return data, err
}

// fileThumbnail 从原文件按显示尺寸生成缩略图并复用内存缓存
func (a *App) fileThumbnail(f types.FileRef, size float32) *ui.Bitmap {
	if !previewableFile(f) {
		return nil
	}
	key := bitmapKey{name: "thumbnail:" + f.Path, side: bitmapSide(a.imagePixels(size), thumbnailMaxSide)}
	if b, ok := a.images.get(key); ok {
		return b
	}
	data, err := readPreviewFile(f.Path)
	if err == nil {
		if img, err := native.Thumbnail(data, key.side); err == nil {
			return a.images.put(key, ui.NewBitmap(img))
		}
	}
	return a.images.put(key, nil)
}

// fileIcon 读取并缓存受统一字节预算限制的文件图标
func (a *App) fileIcon(path string) *ui.Bitmap {
	if path == "" || !shellReady {
		return nil
	}
	key := bitmapKey{name: "file:" + path, side: a.imagePixels(40)}
	if b, ok := a.images.get(key); ok {
		return b
	}
	var b *ui.Bitmap
	if data, err := mygo.Shell.FileIcon(path, key.side); err == nil {
		b, _ = ui.DecodeBitmap(data)
	}
	return a.images.put(key, b)
}

// previewImageFile 按文件实际格式复用 GIF 或 WebP 播放器或降采样静态预览
func (a *App) previewImageFile(path string, size float32, read func(string) ([]byte, error)) (*ui.VideoPlayer, *ui.Bitmap) {
	key := bitmapKey{name: path, side: bitmapSide(a.imagePixels(size), previewMaxSide)}
	if a.previewMediaPath != path || a.previewImage.image != nil && a.previewImage.key.side < key.side {
		a.releasePreview()
		a.previewMediaPath = path
		data, err := read(path)
		if err != nil {
			return nil, nil
		}
		_, format, err := detect.ImageConfig(data)
		if err != nil {
			return nil, nil
		}
		var decoder ui.VideoDecoder
		switch {
		case format == "gif":
			decoder, err = ui.NewGIFDecoder(data)
		case format == "webp" && len(data) >= 30 && string(data[12:16]) == "VP8X" && data[20]&2 != 0:
			decoder, err = newWebPDecoder(data)
		default:
			img, err := native.Thumbnail(data, key.side)
			if err != nil {
				return nil, nil
			}
			bitmap := ui.NewBitmap(img)
			a.previewImage = cachedBitmap{key: key, image: bitmap, bytes: bitmapBytes(bitmap)}
			return nil, bitmap
		}
		if err != nil {
			return nil, nil
		}
		player, err := ui.NewVideoPlayer(decoder)
		if err != nil {
			return nil, nil
		}
		a.previewVideo = player.SetLoop(true)
	}
	return a.previewVideo, a.previewImage.image
}

// releasePreview 释放当前静态图片与动图播放器
func (a *App) releasePreview() {
	a.previewImage = cachedBitmap{}
	if a.previewVideo != nil {
		a.previewVideo.Close()
	}
	a.previewVideo, a.previewMediaPath = nil, ""
}

// releaseImages 释放应用持有的列表缓存与当前预览
func (a *App) releaseImages() {
	a.releasePreview()
	a.images.trim(0)
}
