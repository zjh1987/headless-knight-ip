//go:build !windows && !linux

package agent

// uptimeSeconds 在未适配平台返回 0。
func uptimeSeconds() int64 { return 0 }
