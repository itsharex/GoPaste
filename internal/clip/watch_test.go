package clip

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"testing"
	"time"

	"github.com/egoist/mygo/transfer"

	"gopaste/internal/native"
	"gopaste/internal/types"
)

// TestWatcherCancellation 验证重复启动共用一次轮询且取消后能收到结束信号
func TestWatcherCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	w := New(nil, nil, nil)
	done := w.Start(ctx)
	w.SetPaused(true)
	w.SetPaused(false)
	if w.Start(ctx) != done {
		t.Fatal("重复启动创建了新的采集线程")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("取消后采集线程未结束")
	}
}

// TestCapturePNG 验证采集拒绝截断图片并持久保存有效 PNG 的校验状态与原始字节
func TestCapturePNG(t *testing.T) {
	st, err := openTestStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	w := New(st, nil, nil)
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 5, 3))); err != nil {
		t.Fatal(err)
	}
	raw := buf.Bytes()
	bad := transfer.New(transfer.NewItem(transfer.Bytes(transfer.PNG, raw[:len(raw)-12])))
	if r, err := w.capture(bad, native.App{}); err == nil || r != nil || st.Count() != 0 {
		t.Fatal("缺少结束块的 PNG 被采集")
	}
	data := transfer.New(transfer.NewItem(transfer.Bytes(transfer.PNG, raw)))
	r, err := w.capture(data, native.App{})
	if err != nil || r == nil {
		t.Fatalf("有效 PNG 采集失败：%v", err)
	}
	saved, ok := st.Get(r.ID)
	if !ok || !saved.PNGValidated || saved.ImageW != 5 || saved.ImageH != 3 || saved.ImageFormat != "png" {
		t.Fatal("图片尺寸、格式或校验状态未保存")
	}
	got, err := st.ReadBlob(saved.Image)
	if err != nil || !bytes.Equal(got, raw) {
		t.Fatalf("采集改变了 PNG 原始字节：%v", err)
	}
}

// TestBuildPreservesText 验证分类保留原始文本与 HTML 且不为域名或邮箱补全协议
func TestBuildPreservesText(t *testing.T) {
	w := &Watcher{}
	for _, tc := range []struct {
		text string
		html string
		kind types.Kind
	}{
		{text: "user@example.com", kind: types.KindText},
		{text: "example.com", kind: types.KindText},
		{text: "www.example.com/path", kind: types.KindText},
		{text: "localhost:5173", kind: types.KindText},
		{text: " \t原始文本\r\n", html: "<b>原始文本</b>", kind: types.KindText},
		{text: " \tHTTPS://Example.COM/路径?q=你好%2f\r\n", html: "<a href='https://example.com'>链接</a>", kind: types.KindLink},
		{text: " \t#aBc\r\n", html: "<span>#aBc</span>", kind: types.KindColor},
		{text: "rgb(255, 0, 0)", kind: types.KindColor},
	} {
		data := transfer.New(transfer.NewItem(
			transfer.Bytes(transfer.Text, []byte(tc.text)),
			transfer.Bytes(transfer.HTML, []byte(tc.html)),
		))
		rec, _, err := w.build(data)
		if err != nil || rec == nil {
			t.Fatalf("采集 %q 失败：%v", tc.text, err)
		}
		if rec.Kind != tc.kind || rec.Text != tc.text || rec.HTML != tc.html {
			t.Fatalf("分类改写了原始内容 %q：%+v", tc.text, rec)
		}
		if tc.kind == types.KindText && rec.URL != "" {
			t.Fatalf("为普通文本 %q 补全了链接：%q", tc.text, rec.URL)
		}
	}
}

// TestBuildMarkdown 验证纯 Markdown 采集与多格式时的纯文本优先级
func TestBuildMarkdown(t *testing.T) {
	w := &Watcher{}
	md := transfer.Bytes(transfer.Markdown, []byte("# 标题"))
	for _, tc := range []struct {
		item transfer.Item
		want string
	}{
		{transfer.NewItem(md), "# 标题"},
		{transfer.NewItem(md, transfer.Bytes(transfer.Text, []byte("标题"))), "标题"},
	} {
		r, _, err := w.build(transfer.New(tc.item))
		if err != nil || r == nil || r.Text != tc.want {
			t.Fatalf("Markdown 采集异常 %v %v", r, err)
		}
	}
}

// TestExcludedContent 验证空白内容过滤、图片上限边界与关闭限制后的记录行为
func TestExcludedContent(t *testing.T) {
	settings := types.DefaultSettings()
	for _, tc := range []struct {
		name string
		rec  types.Record
		want bool
	}{
		{"空格与制表符", types.Record{Kind: types.KindText, Text: " \t\u3000"}, true},
		{"空白行", types.Record{Kind: types.KindText, Text: "\r\n \n\t\r\n"}, true},
		{"空白富文本", types.Record{Kind: types.KindText, HTML: "<p>&nbsp;</p><br>"}, true},
		{"正常文本中的空白", types.Record{Kind: types.KindText, Text: "  第一行\n\n第二行  "}, false},
		{"正常富文本", types.Record{Kind: types.KindText, HTML: "<p>内容</p>"}, false},
		{"图片达到上限", types.Record{Kind: types.KindImage, Bytes: 5 << 20}, false},
		{"图片超过上限", types.Record{Kind: types.KindImage, Bytes: (5 << 20) + 1}, true},
		{"文件不受图片上限影响", types.Record{Kind: types.KindFile, Bytes: 10 << 20}, false},
	} {
		if got := excludedContent(&tc.rec, settings); got != tc.want {
			t.Errorf("%s：排除状态为 %v，期望 %v", tc.name, got, tc.want)
		}
	}
	settings.ExcludeWhitespace = false
	if excludedContent(&types.Record{Kind: types.KindText, Text: " \n\t"}, settings) {
		t.Fatal("关闭空白规则后仍排除空白文本")
	}
	settings.ImageLimitMiB = 2
	if !excludedContent(&types.Record{Kind: types.KindImage, Bytes: 3 << 20}, settings) {
		t.Fatal("修改图片上限后未应用新限制")
	}
	settings.ImageLimitMiB = 0
	if excludedContent(&types.Record{Kind: types.KindImage, Bytes: 10 << 20}, settings) {
		t.Fatal("图片大小设为 0 后仍按大小排除图片")
	}
}

// TestConfidentialContent 验证机密标记识别并保留普通内容与其他标记的记录行为
func TestConfidentialContent(t *testing.T) {
	for _, format := range []transfer.Format{"org.nspasteboard.ConcealedType", "ExcludeClipboardContentFromMonitorProcessing"} {
		if !confidentialContent([]transfer.Format{transfer.Text, format}) {
			t.Errorf("未识别机密内容标记 %s", format)
		}
	}
	for _, formats := range [][]transfer.Format{
		nil,
		{transfer.Text, transfer.HTML, transfer.PNG},
		{"org.nspasteboard.TransientType"},
		{"org.nspasteboard.AutoGeneratedType"},
	} {
		if confidentialContent(formats) {
			t.Errorf("非机密标记被识别为机密内容：%v", formats)
		}
	}
}

// TestExcludedApp 验证默认项与自定义项均仅按当前排除列表生效
func TestExcludedApp(t *testing.T) {
	for _, app := range types.DefaultExcludedApps() {
		if !excludedApp(app.ID, []types.ExcludedApp{app}) {
			t.Errorf("默认排除项 %s 未生效", app.Name)
		}
		if excludedApp(app.ID, nil) {
			t.Errorf("移除默认项后仍排除 %s", app.Name)
		}
	}
	apps := []types.ExcludedApp{{ID: "com.example.Private", Name: "自定义应用"}, {ID: "Private.exe", Name: "Windows 应用"}}
	for _, appID := range []string{"com.example.private", "PRIVATE.EXE"} {
		if !excludedApp(appID, apps) {
			t.Errorf("未排除自定义应用 %s", appID)
		}
		if excludedApp(appID, nil) {
			t.Errorf("移除规则后仍排除 %s", appID)
		}
	}
	for _, appID := range []string{"com.example.PrivateOther", "other-private.exe", "", "com.google.Chrome"} {
		if excludedApp(appID, apps) {
			t.Errorf("应用规则误排除 %q", appID)
		}
	}
}

// TestIconCacheBudget 验证来源图标按数量和字节分别淘汰，过大的单个图标不占用缓存
func TestIconCacheBudget(t *testing.T) {
	w := New(nil, nil, nil)
	for i := range 129 {
		w.cacheIcon(string(rune(i+65)), []byte{1})
	}
	if len(w.icons) != 128 || w.icons["A"] != nil || w.iconBytes != 128 {
		t.Fatal("图标数量未受限制")
	}
	w.cacheIcon("large", make([]byte, 2<<20))
	w.cacheIcon("oversized", make([]byte, (2<<20)+1))
	if len(w.icons) != 1 || w.iconBytes != 2<<20 || w.icons["large"] == nil {
		t.Fatal("图标字节预算不正确")
	}
}
