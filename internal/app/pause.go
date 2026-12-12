package app

import (
	"time"

	"github.com/egoist/mygo/ui"

	"gopaste/internal/locales"
	"gopaste/internal/types"
)

// setRecordingPaused 一次保存暂停状态和恢复时刻，永久暂停或恢复时清除原来的期限
func (a *App) setRecordingPaused(paused bool, duration time.Duration) error {
	return a.setSetting(func(s *types.Settings) {
		s.Paused = paused
		s.PauseUntil = 0
		if paused && duration > 0 {
			s.PauseUntil = time.Now().Add(duration).UnixMilli()
		}
	})
}

// syncPauseTimer 在启动、唤醒和期限变更时按实际剩余时间设置一次性定时器
func (a *App) syncPauseTimer() {
	if a.pauseTimer != nil {
		a.pauseTimer.Stop()
		a.pauseTimer = nil
	}
	if a.ctx.Err() != nil || !a.settings.Paused || a.settings.PauseUntil == 0 {
		return
	}
	remaining := time.Until(time.UnixMilli(a.settings.PauseUntil))
	if remaining <= 0 {
		a.setRecordingPaused(false, 0)
		return
	}
	a.pauseTimer = time.AfterFunc(remaining, func() {
		if a.ctx.Err() == nil {
			// 回到主线程重新核对最新期限，旧回调不能提前结束后来设置的暂停
			a.post(a.syncPauseTimer)
		}
	})
}

// pauseDeadline 显示本地恢复时刻，无需按秒更新倒计时
func (a *App) pauseDeadline() string {
	if !a.settings.Paused || a.settings.PauseUntil == 0 {
		return ""
	}
	return locales.PausedUntil(time.UnixMilli(a.settings.PauseUntil))
}

// pauseSummary 在菜单上显示当前暂停期限，正常记录时不加副标题
func (a *App) pauseSummary() string {
	if a.settings.Paused && a.settings.PauseUntil == 0 {
		return locales.Forever()
	}
	return a.pauseDeadline()
}

// pauseOption 将菜单文字与实际暂停时长配对
type pauseOption struct {
	label    string
	duration time.Duration
}

// pauseDurations 为托盘、面板和通用设置提供相同的本地化时长选项
func pauseDurations() []pauseOption {
	return []pauseOption{
		{locales.PauseFiveMinutes(), 5 * time.Minute},
		{locales.PauseThirtyMinutes(), 30 * time.Minute},
		{locales.PauseOneHour(), time.Hour},
		{locales.Forever(), 0},
	}
}

// pauseMenu 在同一菜单选择暂停时长，暂停期间可直接恢复或改选时长
func (a *App) pauseMenu(m *ui.Menu) {
	if a.settings.Paused {
		m.Item(locales.ResumeRecording()).OnClick(func() { a.setRecordingPaused(false, 0) })
		m.Separator()
	}
	for _, option := range pauseDurations() {
		m.Item(option.label).OnClick(func() { a.setRecordingPaused(true, option.duration) })
	}
}
