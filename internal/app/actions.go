package app

import (
	"context"
	"os"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/permissionflow"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"gopaste/internal/clip"
	"gopaste/internal/locales"
	"gopaste/internal/native"
	"gopaste/internal/types"
)

// keyboard 按当前快捷键配置注册窗口操作，输入框优先处理编辑按键
func (a *App) keyboard() {
	c := ui.Current()
	ui.DynamicOn(a.preferences.Get, func(_ int) {
		bind := func(mods ui.Modifiers, key ui.Key, run func()) {
			ui.Shortcut(mods, key, func() {
				if a.recording.Peek() == "" && a.prompt.Peek() == nil && !a.hintOpen.Peek() && !a.choosingPasteFolder.Peek() {
					run()
				}
			})
		}
		action := func(id string, run func()) {
			mods, key := a.shortcutKeys(id)
			bind(mods, key, run)
		}
		bind(0, ui.KeyEscape, a.escape)
		action("delete", func() {
			if !a.search.Focused() || a.query.Peek() == "" {
				if r := a.selected(); r != nil {
					a.remove(r)
				}
			}
		})
		action("pasteAs", a.openPasteAs)
		action("paste", func() { a.pasteSelected(false) })
		for i, key := range quickPasteKeys {
			bind(ui.Cmd, key, func() { a.quickPaste(i) })
		}
		ui.Show(func() bool { return !a.preview.Get() }, func() {
			action("previousList", func() { a.moveTab(-1) })
			action("nextList", func() { a.moveTab(1) })
			ui.DynamicOn(a.form.Get, func(form int) {
				previous, next := ui.KeyUp, ui.KeyDown
				if form == formBar {
					previous, next = ui.KeyLeft, ui.KeyRight
				}
				for key, delta := range map[ui.Key]int{previous: -1, next: 1} {
					bind(0, key, func() {
						size := c.Size().Get()
						a.moveSel(delta, size.Width, size.Height)
					})
				}
			})
			focus := func() { a.search.Focus() }
			action("search", focus)
			action("settings", a.openSettings)
			if a.settings.Shortcuts["search"] == "" {
				bind(ui.Cmd, ui.KeyK, focus)
			}
			if a.settings.Shortcuts["preview"] == "" {
				bind(ui.Cmd, ui.KeyY, a.openPreview)
			}
			action("preview", func() {
				if mods, _ := a.shortcutKeys("preview"); !a.search.Focused() || mods != 0 {
					a.openPreview()
				}
			})
		})
	})
}

// escape 按预览、搜索、列表、面板的顺序退出当前状态
func (a *App) escape() {
	if a.preview.Peek() {
		a.closePreview()
		return
	}
	if a.query.Peek() != "" {
		a.query.Set("")
		a.filtered()
		a.sel.Set(0)
		a.search.Focus()
		return
	}
	if a.tab.Peek() != 0 {
		a.tab.Set(0)
		a.filtered()
		a.sel.Set(0)
		return
	}
	a.hide()
}

// moveSel 按当前窗口与卡片尺寸移动选择并滚动至选中记录
func (a *App) moveSel(d int, width, height float32) {
	if len(a.vis.Peek()) == 0 {
		return
	}
	i := clampInt(a.sel.Peek()+d, 0, len(a.vis.Peek())-1)
	if i == a.sel.Peek() {
		return
	}
	a.sel.Set(i)
	if a.form.Peek() == formPanel && a.list != nil {
		if a.settings.Theme == themeGlass {
			a.list.ScrollTo(i, s.Center)
		} else {
			a.list.ScrollTo(i, 0)
		}
	}
	if a.form.Peek() == formBar {
		cardWidth, _ := a.barCardSize(height)
		step := cardWidth + cardGap
		viewW := width - 36
		target := float32(i)*step - (viewW-cardWidth)/2
		if target < 0 {
			target = 0
		}
		if a.strip.MaxX() > 0 && target > a.strip.MaxX() {
			target = a.strip.MaxX()
		}
		a.scrollStrip(target)
	}
}

func (a *App) pasteSelected(plain bool) {
	rec := a.selected()
	if rec == nil {
		return
	}
	a.paste(rec, plain)
}

// paste 按纯文本偏好粘贴所选记录并在文件权限不足时提供授权重试
func (a *App) paste(rec *types.Record, plain bool) {
	if rec == nil {
		return
	}
	plain = plain || a.settings.PastePlain
	data, err := a.clipboardData(rec, plain)
	if err != nil {
		a.pasteError(rec, err, func() { a.paste(rec, plain) })
		return
	}
	a.pasteData(rec.ID, data)
}

// pasteRequest 绑定本次系统剪贴板写入与呼出面板前的目标
type pasteRequest struct {
	target uintptr
	change int64
}

// pasteReady 拒绝过期操作、剪贴板被覆盖或目标已改变的粘贴
func (a *App) pasteReady(req *pasteRequest, target uintptr, change int64) bool {
	return a.ctx.Err() == nil && a.pendingPaste == req && a.hidden.Peek() && req.target != 0 && req.target == target && req.change == change
}

// pasteData 写入剪贴板并在主线程之外等待原应用恢复焦点
func (a *App) pasteData(recordID string, data transfer.Data) {
	if err := clip.Write(a.win, data); err != nil {
		a.toast(err.Error())
		return
	}
	if !accessTrusted() {
		a.toast(locales.CopiedNeedAccess())
		native.PromptAccessibility()
		return
	}
	req := &pasteRequest{target: a.pasteTarget, change: native.ChangeCount()}
	a.pendingPaste = req
	a.hide()
	time.AfterFunc(70*time.Millisecond, func() {
		if a.ctx.Err() != nil {
			return
		}
		a.post(func() {
			if a.ctx.Err() != nil || a.pendingPaste != req {
				return
			}
			ready := a.pasteReady(req, native.PasteTarget(), native.ChangeCount())
			a.pendingPaste = nil
			if !ready {
				a.toast(locales.AutoPasteFailed())
				return
			}
			a.finishPaste(recordID)
		})
	})
}

// finishPaste 仅在成功发送按键后重置搜索和调整历史顺序
func (a *App) finishPaste(recordID string) {
	if err := native.PasteKeystroke(); err != nil {
		a.toast(locales.AutoPasteFailed())
		return
	}
	if a.settings.ResetPanelAfterPaste {
		a.query.Set("")
	}
	if a.settings.MoveToFrontOnPaste {
		if err := a.st.MoveToFront(recordID); err != nil {
			a.storageError(err)
		}
	}
}

func (a *App) remove(rec *types.Record) {
	if a.st == nil {
		return
	}
	a.st.Delete(rec.ID)
	if detail := a.detail.Peek(); detail != nil && detail.ID == rec.ID {
		a.closePreview()
	}
	a.reload()
}

// exportImage 将图片记录保存到用户选择的文件并返回导出路径
func (a *App) exportImage(rec *types.Record) string {
	data, err := a.st.ReadBlob(rec.Image)
	if err != nil {
		a.toast(locales.ImageFileMissing())
		return ""
	}
	ext := rec.ImageFormat
	if ext == "" {
		ext = "png"
	}
	name := "GoPaste-" + rec.CreatedAt.Format("20060102-150405") + "." + ext
	dest, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
		DefaultPath: name,
		Filters:     []mygo.FileFilter{{Name: locales.ImageFilter(strings.ToUpper(ext)), Extensions: []string{ext}}},
	})
	if err != nil || dest == "" {
		return ""
	}
	if err := os.WriteFile(dest, data, 0o644); err != nil {
		a.toast(err.Error())
		return ""
	}
	a.notify(locales.Exported())
	return dest
}

// openPreview 按需读取完整记录并打开预览
func (a *App) openPreview() {
	rec := a.fullRecord(a.selected())
	if rec == nil {
		return
	}
	a.detail.Set(rec)
	a.preview.Set(true)
	a.place(false)
}

// closePreview 关闭预览并释放当前图片与动图播放器
func (a *App) closePreview() {
	a.preview.Set(false)
	a.detail.Set(nil)
	a.releasePreview()
	a.place(false)
}

// requestAccess 打开辅助功能授权引导并在授权后刷新面板和设置
func (a *App) requestAccess() {
	if !a.needsAccess() {
		return
	}
	go func() {
		status, err := permissionflow.Guide(context.Background(), permissionflow.Accessibility, permissionflow.GuideOptions{})
		if err != nil {
			mygo.Dialog.Error(locales.AccessPermission(), err.Error())
			return
		}
		if status != permissionflow.Granted {
			return
		}
		mygo.RunOnMain(func() {
			if a.hintFlash.Peek() == locales.CopiedNeedAccess() {
				a.toast("")
			}
			a.preferences.Set(a.preferences.Peek() + 1)
		})
	}()
}
