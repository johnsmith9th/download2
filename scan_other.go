//go:build !windows

package main

import (
	"download2/internal/apperr"
)

// Scan 的非 Windows 退路：抓屏那一套是 Win32 GDI，别处没有对应物，
// 与其造一个永远解不出码的假实现，不如把话说清楚。
// 本工具只发 Windows，这份存在的意义是让包在非 Windows 上编译得过（口径同 single_instance_other.go）。
func (u *UI) Scan() Result {
	return errResult(apperr.New(apperr.EScanFailed, "扫一扫只支持 Windows。"))
}
