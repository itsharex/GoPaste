package app

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/gif"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"gopaste/internal/types"
)

// TestImageBudget 验证缓存按字节和条目数淘汰且保留最近访问项
func TestImageBudget(t *testing.T) {
	var cache bitmapCache
	first := bitmapKey{name: "first"}
	cache.put(first, ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 512, 512))))
	for i := range 16 {
		cache.get(first)
		cache.put(bitmapKey{name: fmt.Sprint(i)}, ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 512, 512))))
		if cache.bytes > thumbnailBudget {
			t.Fatalf("缓存超出预算：%d", cache.bytes)
		}
	}
	if _, ok := cache.get(first); !ok {
		t.Fatal("最近访问的图片被淘汰")
	}
	if _, ok := cache.get(bitmapKey{name: "0"}); ok {
		t.Fatal("最早未使用的图片没有被淘汰")
	}
	for i := range thumbnailMaxItems + 1 {
		cache.get(first)
		cache.put(bitmapKey{name: fmt.Sprintf("missing-%d", i)}, nil)
	}
	if len(cache.items) != thumbnailMaxItems || cache.order.Len() != thumbnailMaxItems {
		t.Fatal("加载失败的图片绕过了缓存条目上限")
	}
	if _, ok := cache.get(first); !ok {
		t.Fatal("条目淘汰时丢失了最近访问的图片")
	}
	cache.trim(0)
	if cache.bytes != 0 || len(cache.items) != 0 {
		t.Fatal("清理后仍保留图片缓存")
	}
}

// TestThumbnailTextureReuse 验证只有即将淘汰且全部卡片都已卸载的同尺寸图片可复用
func TestThumbnailTextureReuse(t *testing.T) {
	a := NewApp()
	defer a.cancel()
	a.post = func(func()) { t.Fatal("缓存命中时不应重新解码") }
	size := image.Pt(512, 512)
	base := bitmapKey{name: "shared", side: size.X}
	next := bitmapKey{name: "next", side: size.X}
	old := a.images.put(base, ui.NewBitmap(image.NewRGBA(image.Rectangle{Max: size})))
	if a.reusableThumbnail(next, size) != nil {
		t.Fatal("预算充足时不应覆盖旧图")
	}
	visible := ui.NewSignal(2)
	tt := ui.NewTester(func() {
		for i := range 2 {
			ui.Show(func() bool { return i < visible.Get() }, func() {
				a.cardBitmap(base.name, 512, func(b *ui.Bitmap) { ui.Image(b) })
			})
		}
	}, 180, 120)
	defer tt.Close()
	// 填满现有预算，让共享图和文件图标依次成为最久未使用项
	icon := bitmapKey{name: fileIconPrefix + "sample"}
	a.images.put(icon, ui.NewBitmap(image.NewRGBA(image.Rectangle{Max: size})))
	for i := 2; i < thumbnailBudget/bitmapBytes(old); i++ {
		a.images.put(bitmapKey{name: fmt.Sprint(i)}, ui.NewBitmap(image.NewRGBA(image.Rectangle{Max: size})))
	}
	visible.Set(1)
	tt.Frame()
	if a.reusableThumbnail(next, size) != nil {
		t.Fatal("仍有一张卡片显示旧图时不能复用纹理")
	}
	visible.Set(0)
	tt.Frame()
	if len(a.thumbs.mounted) != 0 || a.reusableThumbnail(next, image.Pt(512, 511)) != nil || a.reusableThumbnail(base, size) != nil {
		t.Fatal("卸载未清理引用，或错误复用了不同尺寸和原键替换的纹理")
	}
	img := image.NewRGBA(image.Rectangle{Max: size})
	red := color.RGBA{R: 255, A: 255}
	draw.Draw(img, img.Bounds(), image.NewUniform(red), image.Point{}, draw.Src)
	if b := a.cacheThumbnail(next, img); b != old || a.images.items[base.name] != nil || a.images.bytes > thumbnailBudget {
		t.Fatal("同尺寸离屏纹理未正确移交给新缓存项")
	}
	rendered := ui.Render(func() { ui.Image(old) }, 16, 16, 1)
	if got := color.RGBAModel.Convert(rendered.At(8, 8)); got != red {
		t.Fatal("复用后仍显示旧图像素")
	}
	if a.images.order.Back() != a.images.items[icon.name] || a.reusableThumbnail(base, size) != nil {
		t.Fatal("预览或设置引用的文件图标不能被缩略图覆盖")
	}
}

// TestImageSizesAndLifetime 验证屏幕倍率、预览预算及关闭与隐藏后的缓存释放
func TestImageSizesAndLifetime(t *testing.T) {
	st, err := openTestStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	name, err := st.SaveBlob(encodePNG(image.NewRGBA(image.Rect(0, 0, 2400, 1800))), "png")
	if err != nil {
		t.Fatal(err)
	}
	a := NewApp()
	a.st = st
	for _, scale := range []float64{1, 2} {
		a.imageScale = scale
		b := a.thumb(name, 56)
		if b == nil {
			t.Fatal("缩略图解码失败")
		}
		w, _ := b.Size()
		if w < int(56*scale) || w >= int(56*scale)+64 {
			t.Fatalf("屏幕倍率 %v 的图片宽度错误：%d", scale, w)
		}
	}
	b := a.previewBitmap(name, 2000)
	if b == nil || bitmapBytes(b) > 8<<20 {
		t.Fatal("预览未遵守独立预算")
	}
	a.closePreview()
	if a.previewImage.image != nil || a.images.bytes == 0 {
		t.Fatal("关闭预览未单独释放图片")
	}
	a.previewBitmap(name, 2000)
	a.hide()
	if a.previewImage.image != nil || len(a.images.items) != 0 {
		t.Fatal("隐藏面板后仍持有应用图片缓存")
	}
}

// TestImageResizeReuse 验证连续缩放只保留一份缩略图且缩小时复用位图
func TestImageResizeReuse(t *testing.T) {
	st, err := openTestStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	name, err := st.SaveBlob(encodePNG(image.NewRGBA(image.Rect(0, 0, 512, 512))), "png")
	if err != nil {
		t.Fatal(err)
	}
	a := NewApp()
	a.st = st
	for side := 128; side < 158; side++ {
		if a.thumb(name, float32(side)) == nil {
			t.Fatal("连续缩放时图片解码失败")
		}
	}
	large := a.thumb(name, 157)
	if len(a.images.items) != 1 || a.images.order.Len() != 1 || a.images.bytes != bitmapBytes(large) {
		t.Fatal("同一图片保留了多份尺寸缓存或重复累计预算")
	}
	if a.thumb(name, 80) != large {
		t.Fatal("缩小图片时未复用已有位图")
	}
	preview := a.previewBitmap(name, 300)
	if preview == nil || a.previewBitmap(name, 280) != preview || a.previewBitmap(name, 180) != preview {
		t.Fatal("预览在同一档位或缩小时重复解码")
	}
}

// TestAnimatedPreview 验证 GIF 与 WebP 的播放、播放器复用及预览资源释放
func TestAnimatedPreview(t *testing.T) {
	red := color.RGBA{R: 255, A: 255}
	blue := color.RGBA{B: 255, A: 255}
	palette := color.Palette{red, blue}
	first := image.NewPaletted(image.Rect(0, 0, 8, 8), palette)
	second := image.NewPaletted(first.Rect, palette)
	for i := range second.Pix {
		second.Pix[i] = 1
	}
	var data bytes.Buffer
	if err := gif.EncodeAll(&data, &gif.GIF{Image: []*image.Paletted{first, second}, Delay: []int{10, 10}}); err != nil {
		t.Fatal(err)
	}
	webp, err := os.ReadFile("testdata/preview.webp")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		format string
		data   []byte
	}{{"gif", data.Bytes()}, {"webp", webp}} {
		t.Run(tc.format, func(t *testing.T) { testAnimatedPreview(t, tc.data, tc.format) })
	}
}

// testAnimatedPreview 验证图片记录、原始文件及扩展名不符文件的动画预览
func testAnimatedPreview(t *testing.T, data []byte, format string) {
	st, err := openTestStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	name, err := st.SaveBlob(data, format)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "preview."+strings.ToUpper(format))
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	still, err := st.SaveBlob(encodePNG(image.NewRGBA(image.Rect(0, 0, 8, 8))), "png")
	if err != nil {
		t.Fatal(err)
	}
	records := []*types.Record{
		{Kind: types.KindImage, Image: name, ImageFormat: format, Animated: true},
		{Kind: types.KindFile, Files: []types.FileRef{{Path: path}}},
	}
	if format == "webp" {
		path := filepath.Join(t.TempDir(), "actual-webp.gif")
		if err := os.WriteFile(path, data, 0o644); err != nil {
			t.Fatal(err)
		}
		records = append(records, &types.Record{Kind: types.KindFile, Files: []types.FileRef{{Path: path}}})
	}
	red, blue := color.RGBA{R: 255, A: 255}, color.RGBA{B: 255, A: 255}
	for _, record := range records {
		t.Run(string(record.Kind), func(t *testing.T) {
			a := NewApp()
			a.st = st
			a.preview.Set(true)
			t.Cleanup(a.releaseImages)
			a.detail.Set(record)
			tt := ui.NewTester(func() {
				ui.DynamicOn(a.detail.Get, func(r *types.Record) {
					if r != nil {
						a.previewBody(pal(), r)
					}
				})
			}, 200, 180)
			player := a.previewVideo
			if player == nil || !player.Loop() || tt.Image().RGBAAt(100, 90) != red {
				t.Fatal("动图预览未显示首帧或启用循环播放")
			}
			tt.Advance(110 * time.Millisecond)
			deadline := time.Now().Add(time.Second)
			for tt.Image().RGBAAt(100, 90) != blue {
				if time.Now().After(deadline) {
					t.Fatal("动图预览未播放下一帧")
				}
				time.Sleep(time.Millisecond)
				tt.Frame()
			}
			if a.previewVideo != player {
				t.Fatal("动图重绘时重复创建了播放器")
			}
			a.detail.Set(&types.Record{Kind: types.KindImage, Image: still})
			tt.Frame()
			if a.previewVideo != nil || player.Playing() {
				t.Fatal("切换静态图片后动图播放器未释放")
			}
			for _, close := range []func(){a.closePreview, a.hide} {
				a.detail.Set(record)
				a.preview.Set(true)
				tt.Frame()
				player = a.previewVideo
				close()
				if a.previewVideo != nil || a.previewMediaPath != "" || player.Playing() {
					t.Fatal("关闭或隐藏预览后动图播放器未释放")
				}
			}
		})
	}
}

// TestGIFFileActualFormat 验证扩展名为 GIF 的静态图片按实际格式预览并复用位图
func TestGIFFileActualFormat(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	want := color.RGBA{R: 255, A: 255}
	for i := 0; i < len(img.Pix); i += 4 {
		copy(img.Pix[i:i+4], []byte{want.R, want.G, want.B, want.A})
	}
	path := filepath.Join(t.TempDir(), "actual-png.gif")
	if err := os.WriteFile(path, encodePNG(img), 0o644); err != nil {
		t.Fatal(err)
	}
	a := NewApp()
	t.Cleanup(a.releaseImages)
	record := &types.Record{Kind: types.KindFile, Files: []types.FileRef{{Path: path}}}
	tt := ui.NewTester(func() { a.previewBody(pal(), record) }, 200, 180)
	bitmap := a.previewImage.image
	if bitmap == nil || a.previewVideo != nil || tt.Image().RGBAAt(100, 90) != want {
		t.Fatalf("扩展名为 GIF 的 PNG 未按静态图片显示，位图 %v，中心像素 %v", bitmap != nil, tt.Image().RGBAAt(100, 90))
	}
	tt.Frame()
	if a.previewImage.image != bitmap {
		t.Fatal("静态图片重绘时重复解码")
	}
}

// TestPNGFilePreview 验证两种卡片和详情显示原文件内容且粘贴仍使用文件路径
func TestPNGFilePreview(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 64, 32))
	want := color.RGBA{R: 17, G: 152, B: 87, A: 255}
	draw.Draw(img, img.Bounds(), image.NewUniform(want), image.Point{}, draw.Src)
	path := filepath.Join(t.TempDir(), "图片.PNG")
	if err := os.WriteFile(path, encodePNG(img), 0600); err != nil {
		t.Fatal(err)
	}
	rec := &types.Record{Kind: types.KindFile, Files: []types.FileRef{{Path: path, Name: filepath.Base(path)}}}
	a := NewApp()
	for _, render := range []func(){
		func() { a.panelRow(rec, 0, ui.NewSelector(a.sel)) },
		func() { a.barCard(rec, 0, ui.NewSelector(a.sel)) },
		func() { a.previewBody(pal(), rec) },
	} {
		tt := ui.NewTester(render, panelWidth, barHeight)
		if !tt.HasText(filepath.Base(path)) || !bytes.Contains(tt.Image().Pix, []byte{want.R, want.G, want.B, want.A}) {
			t.Fatal("文件名或 PNG 缩略图未显示")
		}
	}
	data, err := a.clipboardData(rec, false)
	if err != nil {
		t.Fatal(err)
	}
	if paths, err := data.Files(); err != nil || len(paths) != 1 || paths[0] != path {
		t.Fatalf("预览后的粘贴文件错误：%v，%v", paths, err)
	}
}

// TestLazyImageDrag 验证图片只在拖拽目标请求时读取且使用原始文件
func TestLazyImageDrag(t *testing.T) {
	st, err := openTestStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	name, err := st.SaveBlob([]byte("before"), "png")
	if err != nil {
		t.Fatal(err)
	}
	a := NewApp()
	a.st = st
	data := a.dragData(&types.Record{Kind: types.KindImage, Image: name})
	if err := os.Remove(st.BlobPath(name)); err != nil {
		t.Fatal(err)
	}
	if _, err := data.Read(transfer.PNG); err == nil {
		t.Fatal("拖拽提前缓存了已删除图片")
	}

}

// TestCompactDragPreview 验证两种面板仅在开始拖拽时生成固定小尺寸预览
func TestCompactDragPreview(t *testing.T) {
	for _, form := range []int{formBar, formPanel} {
		for _, dark := range []bool{false, true} {
			t.Run(fmt.Sprintf("form-%d-dark-%v", form, dark), func(t *testing.T) {
				a := NewApp()
				a.form.Set(form)
				a.settings = types.DefaultSettings()
				records := []*types.Record{{ID: "drag", Kind: types.KindText, Text: "拖拽预览内容"}}
				initTestStore(t, a, records...)
				w, h := panelWidth, panelHeight
				if form == formBar {
					w, h = 1180, barHeight
				}
				tt := ui.NewTester(a.view, float32(w), float32(h))
				tt.SetDark(dark)
				before := bytes.Clone(a.dragImage.Pix)
				if !bytes.Equal(before, make([]byte, len(before))) {
					t.Fatal("尚未拖拽就生成了预览")
				}
				from, ok := tt.Find("拖拽预览内容")
				if !ok {
					t.Fatal("拖拽来源未显示")
				}
				x, y := from.X+from.W/2, from.Y+from.H/2
				tt.Press(ui.Point{X: x, Y: y}, 0)
				tt.MoveTo(ui.Point{X: x + 8, Y: y})
				if a.dragImage.Bounds().Dx() > 96 || a.dragImage.Bounds().Dy() > 32 || bytes.Equal(before, a.dragImage.Pix) {
					t.Fatal("拖拽预览未生成或尺寸过大")
				}
				if os.Getenv("SHOTS") != "" {
					writePNG(t, fmt.Sprintf("../../.mygo/shots/drag-preview-%d-%v.png", form, dark), a.dragImage)
				}
				tt.Key(0, ui.KeyEscape)
				tt.Release(ui.Point{X: x + 8, Y: y})
			})
		}
	}
}

// TestBarVisibleImages 验证屏幕外卡片不会解码且滚动范围保持完整
func TestBarVisibleImages(t *testing.T) {
	st, err := openTestStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	a := NewApp()
	a.st = st
	var first, last string
	for i := range 112 {
		img := image.NewRGBA(image.Rect(0, 0, 8, 8))
		img.SetRGBA(0, 0, color.RGBA{R: uint8(i), A: 255})
		name, err := st.SaveBlob(encodePNG(img), "png")
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			first = name
		}
		last = name
		if _, _, err := st.Capture(&types.Record{ID: fmt.Sprint(i), Kind: types.KindImage, Image: name}, nil, nil); err != nil {
			t.Fatal(err)
		}
	}
	a.reload()
	tt := ui.NewTester(func() { a.barStrip(pal()) }, 900, 180)
	if len(a.images.items) > 8 {
		t.Fatalf("屏幕外图片被解码：%d 张", len(a.images.items))
	}
	maxX := a.strip.MaxX()
	if want := float32(len(a.vis.Peek()))*(cardW+cardGap) - cardGap - (900 - 36); maxX != want {
		t.Fatalf("未保留完整滚动范围：%v", maxX)
	}
	a.releaseImages()
	a.strip.ScrollTo(50*(cardW+cardGap), 0)
	tt.Frame()
	if len(a.images.items) > 10 || a.strip.MaxX() != maxX {
		t.Fatalf("滚动后的构建数量或范围异常：%d 张，%v / %v", len(a.images.items), a.strip.MaxX(), maxX)
	}
	for key := range a.images.items {
		if key == first || key == last {
			t.Fatal("远离可见区域的图片被解码")
		}
	}
}

// TestQueuedThumbnails 验证同一张图只解码一次，旧窗口和已卸载的卡片不能写回缓存
func TestQueuedThumbnails(t *testing.T) {
	st, err := openTestStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	a := NewApp()
	defer a.cancel()
	a.st = st
	name, err := st.SaveBlob(encodePNG(image.NewRGBA(image.Rect(0, 0, 32, 32))), "png")
	if err != nil {
		t.Fatal(err)
	}
	posted := make(chan func(), 4)
	a.post = func(fn func()) { posted <- fn }
	receive := func() func() {
		t.Helper()
		select {
		case fn := <-posted:
			return fn
		case <-time.After(3 * time.Second):
			t.Fatal("缩略图任务未结束")
			return nil
		}
	}
	visible := ui.NewSignal(true)
	rendered := 0
	tt := ui.NewTester(func() {
		ui.Show(visible, func() {
			for range 2 {
				a.cardBitmap(name, 56, func(b *ui.Bitmap) {
					if b != nil {
						rendered++
						ui.Image(b)
					}
				})
			}
		})
	}, 200, 180)
	defer tt.Close()
	if rendered != 0 || len(a.thumbs.pending) != 1 || !a.thumbs.active {
		t.Fatal("没有合并首帧异步解码请求")
	}
	stale := receive()
	visible.Set(false)
	tt.Frame()
	if len(a.thumbs.pending) != 0 || len(a.thumbs.mounted) != 0 {
		t.Fatal("已离开视口的卡片仍保留请求或引用")
	}
	visible.Set(true)
	tt.Frame()
	stale()
	if len(a.images.items) != 0 {
		t.Fatal("已卸载的任务仍写入缓存")
	}
	receive()()
	tt.Frame()
	if len(a.images.items) != 1 || rendered != 2 || a.thumbs.active || a.thumbs.mounted[name] != 2 {
		t.Fatalf("没有同时更新两张卡片 %d", rendered)
	}
	a.releaseImages()
	visible.Set(false)
	tt.Frame()
	visible.Set(true)
	tt.Frame()
	stale = receive()
	a.hide()
	stale()
	if len(a.images.items) != 0 || len(a.thumbs.pending) != 0 {
		t.Fatal("迟到的解码结果在隐藏后写入缓存")
	}
}
