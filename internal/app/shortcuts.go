package app

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"gopaste/internal/locales"
	"gopaste/internal/types"
)

// shortcutActions 定义可自定义的操作与默认快捷键
var shortcutActions = []struct {
	id    string
	title func() string
	accel string
}{
	{"toggle", locales.ShortcutToggle, types.DefaultHotkey},
	{"paste", locales.Paste, "Enter"},
	{"pasteAs", locales.PasteAs, "Shift+Enter"},
	{"preview", locales.Preview, "Space"},
	{"delete", locales.DeleteRecord, "Backspace"},
	{"search", locales.ShortcutSearch, "CmdOrCtrl+F"},
	{"previousList", locales.ShortcutPreviousList, "CmdOrCtrl+["},
	{"nextList", locales.ShortcutNextList, "CmdOrCtrl+]"},
	{"settings", locales.OpenSettings, "CmdOrCtrl+,"},
}

// shortcutAccel 返回操作的自定义按键或默认按键
func (a *App) shortcutAccel(id string) string {
	if id == "toggle" {
		return a.hotkeyAccel()
	}
	if acc := a.settings.Shortcuts[id]; acc != "" {
		return acc
	}
	for _, action := range shortcutActions {
		if action.id == id {
			return action.accel
		}
	}
	return ""
}

// shortcutKeys 解析操作快捷键供面板与右键菜单使用
func (a *App) shortcutKeys(id string) (ui.Modifiers, ui.Key) {
	return parseShortcut(a.shortcutAccel(id))
}

// parseShortcut 将录制的快捷键与默认按键转换为界面按键
func parseShortcut(acc string) (ui.Modifiers, ui.Key) {
	parts := strings.Split(acc, "+")
	var mods ui.Modifiers
	for _, part := range parts[:len(parts)-1] {
		switch part {
		case "Ctrl":
			mods |= ui.Ctrl
		case "Alt":
			mods |= ui.Alt
		case "Shift":
			mods |= ui.Shift
		case "Super":
			mods |= ui.Super
		case "CmdOrCtrl":
			mods |= ui.Cmd
		}
	}
	for key, name := range keyNames {
		if strings.EqualFold(name, parts[len(parts)-1]) {
			return mods, key
		}
	}
	return mods, ui.KeyUnknown
}

// setShortcut 校验按键冲突并保存操作的自定义快捷键
func (a *App) setShortcut(id, acc string) error {
	mods, key := parseShortcut(acc)
	if id == "toggle" && mods&(ui.Ctrl|ui.Alt|ui.Super) == 0 {
		return errors.New(locales.ShortcutNeedsModifier())
	}
	if mods == 0 && key != ui.KeyEnter && key != ui.KeySpace && !(id == "delete" && key == ui.KeyBackspace) && !(key >= ui.KeyF1 && key <= ui.KeyF12) {
		return errors.New(locales.ShortcutNeedsCombination())
	}
	if mods == ui.Cmd && (key == ui.KeyA || key == ui.KeyX || key == ui.KeyV || key == ui.KeyZ || key == ui.KeyC) {
		return errors.New(locales.ShortcutTextEditing())
	}
	if mods == ui.Cmd && slices.Contains(quickPasteKeys[:], key) {
		return errors.New(locales.ShortcutConflict(locales.QuickPaste()))
	}
	for _, action := range shortcutActions {
		otherMods, otherKey := a.shortcutKeys(action.id)
		if action.id != id && mods == otherMods && key == otherKey {
			return fmt.Errorf("%s", locales.ShortcutConflict(action.title()))
		}
	}
	a.shortcutError.Set("")
	return a.setSetting(func(s *types.Settings) {
		if id == "toggle" {
			s.Hotkey = acc
			return
		}
		s.Shortcuts = maps.Clone(s.Shortcuts)
		if s.Shortcuts == nil {
			s.Shortcuts = make(map[string]string)
		}
		s.Shortcuts[id] = acc
	})
}

// settingsShortcuts 显示快捷键录制、冲突提示与恢复默认入口
func (a *App) settingsShortcuts(p palette) {
	ui.Column().Style(style.Gap(8)).Children(func() {
		a.card(p).Children(func() {
			for i, action := range shortcutActions {
				if i > 0 {
					ui.Divider()
				}
				desc := ""
				if action.id == "toggle" {
					desc = locales.ShortcutScopeHint()
				}
				settingRow(p, action.title(), desc, func() {
					a.shortcutRecorder(p, action.id, action.title())
				})
			}
			ui.Show(func() bool { return a.shortcutError.Get() != "" }, func() {
				ui.Text(a.shortcutError).Style(style.FontSize(11), style.TextColor(p.danger))
			})
			ui.Text(locales.ShortcutRecorderHint()).Style(style.FontSize(11), style.TextColor(p.muted))
			a.themeButton(locales.RestoreShortcuts()).OnClick(func() {
				a.recording.Set("")
				a.shortcutError.Set("")
				a.setSetting(func(s *types.Settings) {
					s.Hotkey, s.Shortcuts = types.DefaultHotkey, nil
				})
			})
		})
	})
}

// shortcutRecorder 录制指定操作的按键并显示校验结果
func (a *App) shortcutRecorder(p palette, id, title string) {
	recording := func() bool { return a.recording.Get() == id }
	rec := ui.Box().Key(id).Style(style.Height(28), style.MinWidth(110), style.Padding(0, 11), style.Radius(7), style.Align(style.Center), style.Justify(style.Center))
	rec.Label(locales.ShortcutLabel(title)).Focusable().Style(style.Cursor(style.CursorPointer), style.BorderWidth(1), style.BorderColor(p.border), style.Background(p.surface), style.Hover(style.Background(p.hover)))
	a.themeControl(rec)
	rec.Style(style.When(recording, style.BorderColor(style.Palette.Focus), style.Background(p.accentSoft)))
	rec.Children(func() {
		ui.Text(func() string {
			if recording() {
				return locales.RecordShortcut()
			}
			a.preferences.Get()
			return prettyHotkey(a.shortcutAccel(id))
		}).Style(style.FontSize(11.5), style.TextColor(p.text))
	})
	rec.OnClick(func() {
		a.shortcutError.Set("")
		if a.recording.Peek() == id {
			a.recording.Set("")
		} else {
			a.recording.Set(id)
			rec.Focus()
		}
	})
	rec.OnKey(func(ev ui.KeyEvent) bool {
		if a.recording.Peek() != id {
			return false
		}
		if ev.Key == ui.KeyEscape {
			a.recording.Set("")
			return true
		}
		if acc, ok := accelFrom(ev.Mods, ev.Key, ev.Physical); ok {
			if err := a.setShortcut(id, acc); err != nil {
				a.shortcutError.Set(err.Error())
			} else {
				a.recording.Set("")
			}
		}
		return true
	})
}

// accelFrom 将键盘事件转换为快捷键字符串
func accelFrom(mods ui.Modifiers, key, physical ui.Key) (string, bool) {
	name := keyName(key)
	if name == "" {
		name = keyName(physical)
	}
	if name == "" {
		return "", false
	}
	var b strings.Builder
	if mods&ui.Ctrl != 0 {
		b.WriteString("Ctrl+")
	}
	if mods&ui.Alt != 0 {
		b.WriteString("Alt+")
	}
	if mods&ui.Shift != 0 {
		b.WriteString("Shift+")
	}
	if mods&ui.Super != 0 {
		b.WriteString("Super+")
	}
	b.WriteString(name)
	return b.String(), true
}

// keyNames 保存快捷键录制与解析共用的按键名称
var keyNames = map[ui.Key]string{
	ui.KeyA: "A", ui.KeyB: "B", ui.KeyC: "C", ui.KeyD: "D", ui.KeyE: "E",
	ui.KeyF: "F", ui.KeyG: "G", ui.KeyH: "H", ui.KeyI: "I", ui.KeyJ: "J",
	ui.KeyK: "K", ui.KeyL: "L", ui.KeyM: "M", ui.KeyN: "N", ui.KeyO: "O",
	ui.KeyP: "P", ui.KeyQ: "Q", ui.KeyR: "R", ui.KeyS: "S", ui.KeyT: "T",
	ui.KeyU: "U", ui.KeyV: "V", ui.KeyW: "W", ui.KeyX: "X", ui.KeyY: "Y",
	ui.KeyZ: "Z",
	ui.Key0: "0", ui.Key1: "1", ui.Key2: "2", ui.Key3: "3", ui.Key4: "4",
	ui.Key5: "5", ui.Key6: "6", ui.Key7: "7", ui.Key8: "8", ui.Key9: "9",
	ui.KeyF1: "F1", ui.KeyF2: "F2", ui.KeyF3: "F3", ui.KeyF4: "F4",
	ui.KeyF5: "F5", ui.KeyF6: "F6", ui.KeyF7: "F7", ui.KeyF8: "F8",
	ui.KeyF9: "F9", ui.KeyF10: "F10", ui.KeyF11: "F11", ui.KeyF12: "F12",
	ui.KeySpace: "Space", ui.KeyEnter: "Enter", ui.KeyTab: "Tab", ui.KeyBackspace: "Backspace",
	ui.KeyLeft: "Left", ui.KeyRight: "Right", ui.KeyUp: "Up", ui.KeyDown: "Down",
	ui.KeyHome: "Home", ui.KeyEnd: "End", ui.KeyPageUp: "PageUp", ui.KeyPageDown: "PageDown",
	ui.KeyMinus: "-", ui.KeyEqual: "=", ui.KeyComma: ",", ui.KeyPeriod: ".",
	ui.KeySlash: "/", ui.KeySemicolon: ";", ui.KeyQuote: "'",
	ui.KeyBracketLeft: "[", ui.KeyBracketRight: "]", ui.KeyBackslash: "\\",
	ui.KeyBackquote: "`",
}

// keyName 返回录制按键的快捷键名称
func keyName(k ui.Key) string {
	return keyNames[k]
}
