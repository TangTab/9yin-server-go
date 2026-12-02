//go:build windows

package hostmetrics

import (
	"encoding/binary"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

// 平台实现（仅标准库 syscall；结构体布局按 Win64 LLP64 口径手工对齐，
// 字段顺序与宽度对照 Windows SDK 头文件）。
var (
	kernel32 = syscall.NewLazyDLL("kernel32.dll")
	psapi    = syscall.NewLazyDLL("psapi.dll")
	ntdll    = syscall.NewLazyDLL("ntdll.dll")
	iphlpapi = syscall.NewLazyDLL("iphlpapi.dll")

	procGetSystemTimes           = kernel32.NewProc("GetSystemTimes")
	procGlobalMemoryStatusEx     = kernel32.NewProc("GlobalMemoryStatusEx")
	procGetLogicalDrives         = kernel32.NewProc("GetLogicalDrives")
	procGetDriveTypeW            = kernel32.NewProc("GetDriveTypeW")
	procGetDiskFreeSpaceExW      = kernel32.NewProc("GetDiskFreeSpaceExW")
	procRtlGetVersion            = ntdll.NewProc("RtlGetVersion")
	procGetProcessTimes          = kernel32.NewProc("GetProcessTimes")
	procGetProcessMemoryInfo     = psapi.NewProc("GetProcessMemoryInfo")
	procCreateToolhelp32Snapshot = kernel32.NewProc("CreateToolhelp32Snapshot")
	procThread32First            = kernel32.NewProc("Thread32First")
	procThread32Next             = kernel32.NewProc("Thread32Next")
	procGetExtendedTcpTable      = iphlpapi.NewProc("GetExtendedTcpTable")
)

const (
	processQueryLimitedInformation = 0x1000
	th32csSnapThread               = 0x4
	afInet                         = 2
	afInet6                        = 23
	tcpTableOwnerPidListener       = 3 // TCP_TABLE_OWNER_PID_LISTENER（4 是 CONNECTIONS）
	driveRemovable                 = 2
	driveFixed                     = 3
)

type memoryStatusEx struct {
	Length               uint32
	MemoryLoad           uint32
	TotalPhys            uint64
	AvailPhys            uint64
	TotalPageFile        uint64
	AvailPageFile        uint64
	TotalVirtual         uint64
	AvailVirtual         uint64
	AvailExtendedVirtual uint64
}

type rtlOsVersionInfoW struct {
	Size, MajorVersion, MinorVersion, BuildNumber, PlatformID uint32
	CSDVersion                                                [128]uint16
}

type processMemoryCounters struct {
	CB, PageFaultCount                 uint32
	PeakWorkingSetSize, WorkingSetSize uintptr
	QuotaPeakPagedPoolUsage, QuotaPagedPoolUsage,
	QuotaPeakNonPagedPoolUsage, QuotaNonPagedPoolUsage uintptr
	PagefileUsage, PeakPagefileUsage uintptr
}

type threadEntry32 struct {
	Size, Usage, ThreadID, OwnerProcessID uint32
	BasePri, DeltaPri                     int32
	Flags                                 uint32
}

var (
	staticOnce sync.Once
	staticVal  hostStatic
)

func staticHost() hostStatic {
	staticOnce.Do(func() {
		staticVal.hostname = hostnameOrUnknown()
		staticVal.osFull, staticVal.osName, staticVal.osDisp = windowsParts()
		staticVal.cpuModel = regString(`HARDWARE\DESCRIPTION\System\CentralProcessor\0`, "ProcessorNameString")
		staticVal.cores = runtime.NumCPU()
	})
	return staticVal
}

// regString 读 HKLM 下的 REG_SZ（读不到回空串）。
func regString(subkey, name string) string {
	k, err := syscall.UTF16PtrFromString(subkey)
	if err != nil {
		return ""
	}
	var h syscall.Handle
	if err := syscall.RegOpenKeyEx(syscall.HKEY_LOCAL_MACHINE, k, 0, syscall.KEY_READ, &h); err != nil {
		return ""
	}
	defer syscall.RegCloseKey(h)
	n, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return ""
	}
	var typ, size uint32
	if err := syscall.RegQueryValueEx(h, n, nil, &typ, nil, &size); err != nil {
		return ""
	}
	buf := make([]uint16, size/2+1)
	if err := syscall.RegQueryValueEx(h, n, nil, &typ, (*byte)(unsafe.Pointer(&buf[0])), &size); err != nil {
		return ""
	}
	return strings.TrimSpace(syscall.UTF16ToString(buf))
}

// windowsParts 版本三元组：合并串（"Windows 11 Pro 24H2 (build 26300)"）、产品名
// （"Windows 11 Pro"）、显示版本（"24H2"）——RtlGetVersion 的内部版本号 +
// 注册表的 ProductName / DisplayVersion。面板拆开展示（规格条格子窄）。
func windowsParts() (full, name, disp string) {
	var vi rtlOsVersionInfoW
	vi.Size = uint32(unsafe.Sizeof(vi))
	r, _, _ := procRtlGetVersion.Call(uintptr(unsafe.Pointer(&vi)))
	if r != 0 {
		return "Windows", "Windows", ""
	}
	const key = `SOFTWARE\Microsoft\Windows NT\CurrentVersion`
	name, disp = regString(key, "ProductName"), regString(key, "DisplayVersion")
	build := regString(key, "CurrentBuildNumber")
	if build == "" {
		build = itoa(vi.BuildNumber)
	}
	// Win11 的注册表 ProductName 出于兼容仍写 "Windows 10 …"：内部版本号 ≥ 22000
	// 就是 11，按版本号订正（否则面板把 Win11 报成 Win10）。
	if vi.BuildNumber >= 22000 && strings.HasPrefix(name, "Windows 10") {
		name = "Windows 11" + strings.TrimPrefix(name, "Windows 10")
	}
	switch {
	case name != "" && disp != "":
		full = name + " " + disp + " (build " + build + ")"
	case name != "":
		full = name + " (build " + build + ")"
	default:
		full = "Windows " + itoa(vi.MajorVersion) + "." + itoa(vi.MinorVersion) + " (build " + build + ")"
	}
	return full, name, disp
}

func itoa(v uint32) string {
	if v == 0 {
		return "0"
	}
	var b [10]byte
	i := len(b)
	for v > 0 {
		i--
		b[i] = byte('0' + v%10)
		v /= 10
	}
	return string(b[i:])
}

func readMemory() (total, avail uint64, ok bool) {
	var ms memoryStatusEx
	ms.Length = uint32(unsafe.Sizeof(ms))
	r, _, _ := procGlobalMemoryStatusEx.Call(uintptr(unsafe.Pointer(&ms)))
	if r == 0 || ms.TotalPhys == 0 {
		return 0, 0, false
	}
	return ms.TotalPhys, ms.AvailPhys, true
}

// readDisks 固定盘 + 有介质的可移动盘（光驱 / 网络盘 / 无介质的不列）。
func readDisks() []Disk {
	bits, _, _ := procGetLogicalDrives.Call()
	if bits == 0 {
		return nil
	}
	var out []Disk
	for i := 0; i < 26; i++ {
		if bits&(1<<uint(i)) == 0 {
			continue
		}
		root := string(rune('A'+i)) + `:\`
		rp, err := syscall.UTF16PtrFromString(root)
		if err != nil {
			continue
		}
		if t, _, _ := procGetDriveTypeW.Call(uintptr(unsafe.Pointer(rp))); t != driveFixed && t != driveRemovable {
			continue
		}
		var freeAvail, total, totalFree int64
		if r, _, _ := procGetDiskFreeSpaceExW.Call(uintptr(unsafe.Pointer(rp)),
			uintptr(unsafe.Pointer(&freeAvail)), uintptr(unsafe.Pointer(&total)), uintptr(unsafe.Pointer(&totalFree))); r == 0 || total <= 0 {
			continue
		}
		out = append(out, Disk{Drive: root[:2], Total: uint64(total), Free: uint64(freeAvail), Used: uint64(total - freeAvail)})
	}
	return out
}

func readSysTimes() (idle, kernel, user uint64, ok bool) {
	var fi, fk, fu syscall.Filetime
	r, _, _ := procGetSystemTimes.Call(uintptr(unsafe.Pointer(&fi)), uintptr(unsafe.Pointer(&fk)), uintptr(unsafe.Pointer(&fu)))
	if r == 0 {
		return 0, 0, 0, false
	}
	return ft100ns(fi), ft100ns(fk), ft100ns(fu), true
}

// ft100ns FILETIME → 1601 纪元起的 100ns 数。
func ft100ns(ft syscall.Filetime) uint64 {
	return uint64(ft.HighDateTime)<<32 | uint64(ft.LowDateTime)
}

// readProc 进程累计 CPU 时间（内核+用户，100ns）/ 工作集 / 创建时间
// （unix 秒）。打不开（已退出、无权查询）= false。
func readProc(pid int) (cpu100ns, workingSet uint64, startTime int64, ok bool) {
	h, err := syscall.OpenProcess(processQueryLimitedInformation, false, uint32(pid))
	if err != nil {
		return 0, 0, 0, false
	}
	defer syscall.CloseHandle(h)
	var create, exit, kt, ut syscall.Filetime
	r, _, _ := procGetProcessTimes.Call(uintptr(h),
		uintptr(unsafe.Pointer(&create)), uintptr(unsafe.Pointer(&exit)),
		uintptr(unsafe.Pointer(&kt)), uintptr(unsafe.Pointer(&ut)))
	if r == 0 {
		return 0, 0, 0, false
	}
	var pmc processMemoryCounters
	pmc.CB = uint32(unsafe.Sizeof(pmc))
	if r, _, _ := procGetProcessMemoryInfo.Call(uintptr(h), uintptr(unsafe.Pointer(&pmc)), uintptr(pmc.CB)); r != 0 {
		workingSet = uint64(pmc.WorkingSetSize)
	}
	if c := ft100ns(create); c > 116444736000000000 { // 1601→1970 偏移
		startTime = int64((c - 116444736000000000) / 1e7)
	}
	return ft100ns(kt) + ft100ns(ut), workingSet, startTime, true
}

// threadCounts 全系统线程按属主 PID 计数（一次 Toolhelp 快照）。快照可能在
// 线程表变动中途失败（ERROR_BAD_LENGTH），按 MSDN 建议重试几次——否则这一拍
// 所有进程的线程数都是 0。
func threadCounts() map[uint32]int {
	var snap uintptr
	for try := 0; try < 3; try++ {
		snap, _, _ = procCreateToolhelp32Snapshot.Call(th32csSnapThread, 0)
		if snap != uintptr(syscall.InvalidHandle) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if snap == uintptr(syscall.InvalidHandle) {
		return nil
	}
	defer syscall.CloseHandle(syscall.Handle(snap))
	var te threadEntry32
	te.Size = uint32(unsafe.Sizeof(te))
	out := make(map[uint32]int, 256)
	r, _, _ := procThread32First.Call(snap, uintptr(unsafe.Pointer(&te)))
	for r != 0 {
		out[te.OwnerProcessID]++
		r, _, _ = procThread32Next.Call(snap, uintptr(unsafe.Pointer(&te)))
	}
	return out
}

// ListeningPorts 全系统 TCP 监听表：端口 → 属主 PID。IPv4 与 IPv6 同口不同
// 属主时（双栈分别监听）取 IPv4 行：面板的服务都绑 IPv4，而这张表喂的是
// taskkill 的 PID，不能让一个 IPv6 行把要杀的进程换掉。
// 面板用它把「外部进程」的探活口对回 PID，以及列各服务的监听端口。
func ListeningPorts() map[uint16]uint32 {
	out := make(map[uint16]uint32)
	for _, fam := range []uintptr{afInet, afInet6} {
		var size uint32
		// 首调取所需长度（回 ERROR_INSUFFICIENT_BUFFER 属正常）
		procGetExtendedTcpTable.Call(0, uintptr(unsafe.Pointer(&size)), 1, fam, tcpTableOwnerPidListener, 0)
		if size < 4 {
			continue
		}
		buf := make([]byte, size+64)
		r, _, _ := procGetExtendedTcpTable.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)), 0, fam, tcpTableOwnerPidListener, 0)
		if r != 0 {
			continue
		}
		n := binary.LittleEndian.Uint32(buf[0:4])
		rowLen, portOff, pidOff := 24, 8, 20 // MIB_TCPROW_OWNER_PID
		if fam == afInet6 {
			rowLen, portOff, pidOff = 56, 20, 52 // MIB_TCP6ROW_OWNER_PID
		}
		for i := uint32(0); i < n; i++ {
			off := 4 + int(i)*rowLen
			if off+rowLen > len(buf) {
				break
			}
			raw := binary.LittleEndian.Uint32(buf[off+portOff:])
			// 端口在低 16 位、网络字节序（ntohs）
			port := uint16(raw&0xff)<<8 | uint16(raw>>8)&0xff
			if _, v4Already := out[port]; v4Already {
				continue
			}
			out[port] = binary.LittleEndian.Uint32(buf[off+pidOff:])
		}
	}
	return out
}
