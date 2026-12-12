package app

import (
	"fmt"
	"image"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gopaste/internal/linkprev"
	"gopaste/internal/types"
)

// TestLinkPreviewStorageLimit 验证超限的预览图或标题不会影响原链接或留下加载状态
func TestLinkPreviewStorageLimit(t *testing.T) {
	// 生成能通过图片头校验但超过测试库容量的有效 PNG，确保命中存储拒绝分支
	img := image.NewNRGBA(image.Rect(0, 0, 640, 480))
	rng := rand.NewChaCha8([32]byte{1})
	if _, err := rng.Read(img.Pix); err != nil {
		t.Fatal(err)
	}
	large := encodePNG(img)
	if len(large) <= 1<<20 || len(large) > 4<<20 {
		t.Fatal("测试图片大小不符合容量条件")
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/image":
			w.Header().Set("Content-Type", "image/png")
			w.Write(large)
		case "/with-image":
			fmt.Fprint(w, `<title>网页标题</title><meta property="og:image" content="/image">`)
		case "/long-title":
			fmt.Fprintf(w, "<title>%s</title>", strings.Repeat("a", 512<<10))
		}
	}))
	defer server.Close()
	st, err := openTestStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	settings := st.Settings()
	settings.HistoryLimitMiB = 1
	if err := st.SetSettings(settings); err != nil {
		t.Fatal(err)
	}
	a := NewApp()
	a.st = st
	for _, tc := range []struct{ path, title, state string }{
		{"/with-image", "网页标题", "done"},
		{"/long-title", "", "failed"},
	} {
		url := server.URL + tc.path
		rec, _, err := st.Capture(&types.Record{Kind: types.KindLink, URL: url}, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		a.fetchPreview(rec.ID, url)
		got, ok := st.Get(rec.ID)
		if !ok || got.URL != url || got.Title != tc.title || got.PreviewState != tc.state || got.PreviewImage != "" {
			t.Fatalf("链接 %s 的超限预览保存结果不正确", tc.path)
		}
	}
}

// TestLinkPreviewConcurrency 验证链接标题与图片请求共用两个并发名额
func TestLinkPreviewConcurrency(t *testing.T) {
	thumbnail := encodePNG(image.NewRGBA(image.Rect(0, 0, 2, 2)))
	var active, peak atomic.Int32
	entered := make(chan struct{}, 16)
	gate := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := active.Add(1)
		defer active.Add(-1)
		for old := peak.Load(); n > old && !peak.CompareAndSwap(old, n); old = peak.Load() {
		}
		entered <- struct{}{}
		<-gate
		if r.URL.Path == "/image" {
			w.Header().Set("Content-Type", "image/png")
			w.Write(thumbnail)
			return
		}
		fmt.Fprint(w, `<title>Example</title><meta property="og:image" content="/image">`)
	}))
	defer server.Close()
	st, err := openTestStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	a := NewApp()
	a.st = st
	for i := range 6 {
		rec, _ := st.Add(&types.Record{Kind: types.KindLink, URL: fmt.Sprintf("%s/%d", server.URL, i), Hash: fmt.Sprint(i)})
		a.queueLinkPreview(rec.ID, rec.URL)
	}
	for range 2 {
		select {
		case <-entered:
		case <-time.After(3 * time.Second):
			close(gate)
			t.Fatal("链接预览任务未开始")
		}
	}
	select {
	case <-entered:
		close(gate)
		t.Fatal("同时开始了超过两个请求")
	case <-time.After(100 * time.Millisecond):
	}
	close(gate)
	a.previews.wg.Wait()
	if peak.Load() != 2 {
		t.Fatalf("链接请求峰值异常：%d", peak.Load())
	}
	for _, rec := range st.List() {
		if rec.PreviewState != "done" || rec.PreviewImage == "" {
			t.Fatal("链接预览未完成")
		}
	}
}

// TestLinkPreviewShutdown 验证退出取消在途请求并在重启后恢复在途和排队的链接
func TestLinkPreviewShutdown(t *testing.T) {
	started := make(chan struct{}, 3)
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started <- struct{}{}
		select {
		case <-r.Context().Done():
		case <-release:
		}
	}))
	defer server.Close()
	defer close(release)
	dir := t.TempDir()
	st, err := openTestStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	a := NewApp()
	a.st = st
	defer a.cancel()
	defer st.Close()
	for i := range 3 {
		url := fmt.Sprintf("%s/%d", server.URL, i)
		if _, _, err := st.Capture(&types.Record{Kind: types.KindLink, URL: url}, nil, nil); err != nil {
			t.Fatal(err)
		}
	}
	a.scheduleLinkPreviews()
	for range 2 {
		select {
		case <-started:
		case <-time.After(3 * time.Second):
			t.Fatal("链接预览未开始")
		}
	}
	a.shutdown()
	done := make(chan struct{})
	go func() {
		a.previews.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("退出后仍在等待链接预览请求")
	}
	if len(started) != 0 {
		t.Fatal("退出后启动了排队中的请求")
	}
	reopened, err := openTestStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	if pending, err := reopened.PendingLinks(); err != nil || len(pending) != 3 {
		t.Fatalf("重启后待处理链接未完整恢复：%d %v", len(pending), err)
	}
}

// TestLinkPreviewDiscardedResults 验证重复任务不发请求且编辑、删除或关闭后不提交旧预览
func TestLinkPreviewDiscardedResults(t *testing.T) {
	for _, action := range []string{"edit", "change-url", "delete", "close"} {
		t.Run(action, func(t *testing.T) {
			var pages, images atomic.Int32
			entered := make(chan struct{})
			gate := make(chan struct{})
			done := make(chan struct{})
			var release sync.Once
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/revised" {
					// 让旧请求先返回，验证它不会抢先写入新地址的预览
					<-done
					fmt.Fprint(w, "<title>Revised</title>")
					return
				}
				if r.URL.Path == "/image" {
					if images.Add(1) == 1 {
						close(entered)
					}
					<-gate
					w.Header().Set("Content-Type", "image/png")
					w.Write([]byte("discarded image"))
					return
				}
				pages.Add(1)
				fmt.Fprint(w, `<title>Example</title><meta property="og:image" content="/image">`)
			}))
			defer server.Close()
			defer release.Do(func() { close(gate) })
			st, err := openTestStore(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			defer st.Close()
			a := NewApp()
			a.st = st
			r, _ := st.Add(&types.Record{Kind: types.KindLink, URL: server.URL})
			go func() {
				a.fetchPreview(r.ID, r.URL)
				close(done)
			}()
			select {
			case <-entered:
			case <-time.After(3 * time.Second):
				t.Fatal("预览图片请求未开始")
			}
			a.fetchPreview(r.ID, r.URL)
			switch action {
			case "edit", "change-url":
				a.editText(r)
				text := "普通文本"
				if action == "change-url" {
					text = server.URL + "/revised"
				}
				a.prompt.Peek().draft.plain.Set(text)
				a.acceptPrompt()
			case "delete":
				if !st.Delete(r.ID) {
					t.Fatal("删除记录失败")
				}
			case "close":
				if err := st.Close(); err != nil {
					t.Fatal(err)
				}
			}
			release.Do(func() { close(gate) })
			select {
			case <-done:
			case <-time.After(3 * time.Second):
				t.Fatal("预览任务未结束")
			}
			if action == "change-url" {
				a.previews.wg.Wait()
				got, ok := st.Get(r.ID)
				if !ok || got.URL != server.URL+"/revised" || got.Title != "Revised" || got.PreviewState != "done" {
					t.Fatalf("新地址的预览丢失或被旧请求覆盖：%+v", got)
				}
			} else if action == "edit" {
				got, ok := st.Get(r.ID)
				if !ok || got.Kind != types.KindText || got.URL != "" || got.Title != "" || got.PreviewState != "" || got.PreviewImage != "" {
					t.Fatalf("过期预览覆盖了编辑后的文本：%+v", got)
				}
			}
			entries, err := os.ReadDir(st.BlobDir())
			if err != nil || len(entries) != 0 || pages.Load() != 1 || images.Load() != 1 {
				t.Fatalf("产生重复请求或孤立图片：pages=%d images=%d files=%d err=%v", pages.Load(), images.Load(), len(entries), err)
			}
		})
	}
}

// TestDisableLinkPreview 验证关闭开关取消在途请求，重新开启后能再次获取同一条记录
func TestDisableLinkPreview(t *testing.T) {
	entered := make(chan struct{})
	var calls, images atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/image" {
			images.Add(1)
			return
		}
		if calls.Add(1) == 1 {
			close(entered)
			<-r.Context().Done()
		}
		fmt.Fprint(w, `<title>example</title><meta property="og:image" content="/image">`)
	}))
	defer server.Close()
	a := NewApp()
	defer a.cancel()
	a.settings = types.DefaultSettings()
	initTestStore(t, a, &types.Record{ID: "one", Kind: types.KindLink, URL: server.URL})
	a.scheduleLinkPreviews()
	select {
	case <-entered:
	case <-time.After(3 * time.Second):
		t.Fatal("请求未开始")
	}
	a.setSetting(func(s *types.Settings) { s.LinkPreview = false })
	a.previews.wg.Wait()
	r, ok := a.st.Get("one")
	if !ok || r.PreviewState != "" || r.Title != "" || images.Load() != 0 {
		t.Fatal("关闭预览后仍有图片请求或更新")
	}
	a.setSetting(func(s *types.Settings) { s.LinkPreview = true })
	a.previews.wg.Wait()
	r, ok = a.st.Get("one")
	if !ok || r.PreviewState != "done" || r.Title != "example" || images.Load() != 1 {
		t.Fatal("重新开启后未恢复任务")
	}
}

// TestInvalidPreviewImage 验证超长与伪造图片响应均不会作为图片返回
func TestInvalidPreviewImage(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		if r.URL.Path == "/large" {
			w.Write(encodePNG(image.NewRGBA(image.Rect(0, 0, 2, 2))))
			w.Write(make([]byte, 4<<20))
			return
		}
		fmt.Fprint(w, "invalid")
	}))
	defer server.Close()
	for _, path := range []string{"/large", "/invalid"} {
		if data, _, err := linkprev.DownloadImage(t.Context(), server.URL+path); err == nil || len(data) != 0 {
			t.Fatal("无效预览被接受", path)
		}
	}
}
