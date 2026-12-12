package app

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/egoist/mygo/ui"

	"gopaste/internal/locales"
	"gopaste/internal/types"
)

// TestPauseTimer 用虚拟时间验证改期、到期恢复以及永久暂停不会被旧计时器解除
func TestPauseTimer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := NewApp()
		defer a.shutdown()
		a.settings = types.DefaultSettings()
		posted := make(chan func(), 2)
		a.post = func(fn func()) { posted <- fn }
		a.setRecordingPaused(true, 5*time.Minute)
		time.Sleep(5 * time.Minute)
		synctest.Wait()
		if len(posted) != 1 {
			t.Fatal("到期未向主线程提交恢复请求")
		}
		// 第一轮回调已入队，在执行前重新选择时长
		a.setRecordingPaused(true, 30*time.Minute)
		(<-posted)()
		time.Sleep(29 * time.Minute)
		if !a.settings.Paused || len(posted) != 0 {
			t.Fatal("旧回调提前结束了新的暂停")
		}
		time.Sleep(time.Minute)
		synctest.Wait()
		if len(posted) != 1 {
			t.Fatal("改期后计时器未在新期限触发")
		}
		(<-posted)()
		if a.settings.Paused || a.settings.PauseUntil != 0 || a.pauseTimer != nil {
			t.Fatal("到期后未恢复记录或未清理计时器")
		}
		a.setRecordingPaused(true, time.Hour)
		a.setRecordingPaused(true, 0)
		time.Sleep(2 * time.Hour)
		synctest.Wait()
		if !a.settings.Paused || a.settings.PauseUntil != 0 || a.pauseTimer != nil || len(posted) != 0 {
			t.Fatal("永久暂停仍受到原定时器影响")
		}
	})
}

// TestPauseRestart 验证重启沿用原来的期限，唤醒或重启时已到期则立即恢复并写回
func TestPauseRestart(t *testing.T) {
	a := NewApp()
	a.settings = types.DefaultSettings()
	initTestStore(t, a)
	if err := a.setRecordingPaused(true, time.Hour); err != nil {
		t.Fatal(err)
	}
	until := a.settings.PauseUntil
	dir := a.st.Dir()
	a.shutdown()
	st, err := openTestStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	b := NewApp()
	defer b.shutdown()
	b.st = st
	b.reload()
	b.syncPauseTimer()
	if !b.settings.Paused || b.settings.PauseUntil != until || b.pauseTimer == nil {
		t.Fatal("重启后没有按原期限继续暂停")
	}
	b.settings.PauseUntil = time.Now().Add(-time.Second).UnixMilli()
	if err := st.SetSettings(b.settings); err != nil {
		t.Fatal(err)
	}
	b.syncPauseTimer()
	if saved := st.Settings(); saved.Paused || saved.PauseUntil != 0 || b.pauseTimer != nil {
		t.Fatal("到期后没有持久化恢复状态")
	}
}

// TestTrayPauseMenu 验证托盘暂停子菜单的时长顺序和永久暂停后的手动恢复
func TestTrayPauseMenu(t *testing.T) {
	a := NewApp()
	defer a.shutdown()
	a.settings = types.DefaultSettings()
	menu := a.trayPauseMenu()
	want := []string{locales.PauseFiveMinutes(), locales.PauseThirtyMinutes(), locales.PauseOneHour(), locales.Forever()}
	if menu.Label != locales.PauseRecording() || len(menu.Submenu) != len(want) {
		t.Fatal("托盘暂停记录菜单未列出四种时长")
	}
	for i, label := range want {
		if menu.Submenu[i].Label != label {
			t.Fatalf("第 %d 项应为 %s", i+1, label)
		}
	}
	menu.Submenu[3].Click(nil, nil)
	menu = a.trayPauseMenu()
	if !a.settings.Paused || a.pauseTimer != nil || menu.Subtitle != locales.Forever() || menu.Submenu[0].Label != locales.ResumeRecording() {
		t.Fatal("永久暂停未显示当前状态或恢复入口")
	}
	menu.Submenu[0].Click(nil, nil)
	if a.settings.Paused || a.trayPauseMenu().Subtitle != "" {
		t.Fatal("从托盘恢复后仍显示暂停状态")
	}
}

// TestPauseControls 验证中英文面板与通用设置共用暂停菜单并能跨窗口改期和恢复
func TestPauseControls(t *testing.T) {
	for _, tag := range []string{"zh-Hans", "en"} {
		t.Run(tag, func(t *testing.T) {
			t.Setenv("MYGO_LOCALE", tag)
			msg := locales.In(tag)
			a := NewApp()
			defer a.shutdown()
			a.settings = types.DefaultSettings()
			initTestStore(t, a)
			panel := ui.NewTester(a.view, 1180, barHeight)
			defer panel.Close()
			panel.SetLocale(tag)
			settings := ui.NewTester(func() { a.settingsHistory(pal()) }, 560, 450)
			defer settings.Close()
			settings.SetLocale(tag)
			for _, choice := range []pauseOption{
				{msg.PauseFiveMinutes(), 5 * time.Minute},
				{msg.PauseThirtyMinutes(), 30 * time.Minute},
				{msg.PauseOneHour(), time.Hour},
			} {
				if err := panel.Click(msg.Settings()); err != nil {
					t.Fatal(err)
				}
				earliest := time.Now().Add(choice.duration).UnixMilli()
				if err := panel.ChooseMenuItem(msg.PauseRecording(), choice.label); err != nil {
					t.Fatal(err)
				}
				saved := a.st.Settings()
				if !saved.Paused || saved.PauseUntil < earliest || saved.PauseUntil > time.Now().Add(choice.duration).UnixMilli() {
					t.Fatalf("%s 的恢复时刻错误", choice.label)
				}
				settings.Frame()
				deadline := msg.PausedUntil(time.UnixMilli(saved.PauseUntil))
				if !panel.HasText(deadline) || !settings.HasText(deadline) {
					t.Fatalf("面板与设置未同步显示 %s", deadline)
				}
			}
			if err := settings.Click(msg.PausedUntil(time.UnixMilli(a.settings.PauseUntil))); err != nil {
				t.Fatal(err)
			}
			if err := settings.ChooseMenuItem(msg.Forever()); err != nil {
				t.Fatal(err)
			}
			if saved := a.st.Settings(); !saved.Paused || saved.PauseUntil != 0 || a.pauseTimer != nil {
				t.Fatal("改为永久暂停没有清除原期限")
			}
			if err := settings.Click(msg.PauseRecording()); err != nil {
				t.Fatal(err)
			}
			if err := settings.ChooseMenuItem(msg.ResumeRecording()); err != nil {
				t.Fatal(err)
			}
			if err := settings.Click(msg.NotPaused()); err != nil {
				t.Fatal(err)
			}
			if err := settings.ChooseMenuItem(msg.PauseFiveMinutes()); err != nil {
				t.Fatal(err)
			}
			panel.Frame()
			if err := panel.Click(msg.Settings()); err != nil {
				t.Fatal(err)
			}
			if err := panel.ChooseMenuItem(msg.PauseRecording(), msg.ResumeRecording()); err != nil {
				t.Fatal(err)
			}
			if saved := a.st.Settings(); saved.Paused || saved.PauseUntil != 0 || a.pauseTimer != nil {
				t.Fatal("提前恢复未清除暂停及期限")
			}
		})
	}
}
