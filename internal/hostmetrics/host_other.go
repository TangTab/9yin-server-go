//go:build !windows

package hostmetrics

import (
	"runtime"
	"sync"
)

// 非 Windows：只有主机名 / Go 版本 / 逻辑处理器数；资源项报不可用
//（CPU% = -1、内存 0、磁盘空、进程缺席），面板对应格子显示「-」。

var (
	staticOnce sync.Once
	staticVal  hostStatic
)

func staticHost() hostStatic {
	staticOnce.Do(func() {
		staticVal.hostname = hostnameOrUnknown()
		staticVal.osName = runtime.GOOS + "/" + runtime.GOARCH
		staticVal.osFull = staticVal.osName
		staticVal.cores = runtime.NumCPU()
	})
	return staticVal
}

func readMemory() (total, avail uint64, ok bool) { return 0, 0, false }
func readDisks() []Disk                          { return nil }
func readSysTimes() (idle, kernel, user uint64, ok bool) {
	return 0, 0, 0, false
}
func readProc(pid int) (cpu100ns, workingSet uint64, startTime int64, ok bool) {
	return 0, 0, 0, false
}
func threadCounts() map[uint32]int { return nil }

// ListeningPorts 未实现平台回空表。
func ListeningPorts() map[uint16]uint32 { return map[uint16]uint32{} }
