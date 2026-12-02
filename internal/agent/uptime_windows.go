//go:build windows

package agent

import "syscall"

var (
	kernel32         = syscall.NewLazyDLL("kernel32.dll")
	procGetTickCount = kernel32.NewProc("GetTickCount64")
)

// uptimeSeconds 返回系统运行秒数（Windows）。
func uptimeSeconds() int64 {
	ms, _, _ := procGetTickCount.Call()
	return int64(ms / 1000)
}
