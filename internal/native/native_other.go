//go:build !darwin && !windows

package native

import "errors"

// PlayCopySound 当前平台不播放复制提示音
func PlayCopySound() {}

// ChangeCount is not implemented on this platform.
func ChangeCount() int64 { return 0 }

// ClipboardSource 返回当前平台的空变化计数与默认来源
func ClipboardSource() (int64, App) { return 0, App{Name: "Desktop"} }

// AppIdentifier 报告当前平台不支持读取应用标识
func AppIdentifier(path string) (string, error) {
	return "", errors.New("application identifiers are not supported on this platform")
}

// AccessibilityTrusted is always true where synthetic input is unrestricted.
func AccessibilityTrusted() bool { return true }

// PromptAccessibility does nothing here.
func PromptAccessibility() {}

// PasteTarget 当前平台没有可用的自动粘贴目标
func PasteTarget() uintptr { return 0 }

// PasteKeystroke is not implemented on this platform.
func PasteKeystroke() error { return errors.New("automatic paste is not supported on this platform") }
