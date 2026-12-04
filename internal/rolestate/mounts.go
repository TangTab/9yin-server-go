package rolestate

// mounts.go 新坐骑域（NewRideRec 行的存档事实源；设计书 §五）。
//
// 行语义（官服抓包定版）：[坐骑号 i32, 剩余整天数 i32, 激活日 f64, 勾选 byte]。
// 激活时 (ValidTime, 0.0)；首次骑上才写激活日（当天）并把天数收成 ValidTime-1；
// -99＝永久。时效结算（日切 / 过期删行）的帧侧在 fssoloworld/mount.go。

import (
	"math"
	"time"
)

// MountDaysPermanent 永久坐骑的天数约定值（与 mountdata.Permanent 同源；
// rolestate 不依赖数据包，常量各放一份，值由单测钉对）。
const MountDaysPermanent int32 = -99

// OwnedMount 已激活的一头新坐骑（NewRideRec 一行）。
type OwnedMount struct {
	ArtPack int32 `json:"artPack"`
	// DaysLeft 剩余整天数；激活时＝道具 ValidTime；首次骑上收成 ValidTime-1；
	// MountDaysPermanent＝永久。
	DaysLeft int32 `json:"daysLeft,omitempty"`
	// ActivatedDay 激活日（OLE 天数，1899-12-30 起；0＝还没骑过——首次骑上
	// 才写，写完客户端坐骑页显示「今日激活」）。
	ActivatedDay float64 `json:"activatedDay,omitempty"`
	// Selected 坐骑页勾选（多个可同时勾选；上马取勾选且有时效的行序最前一个）。
	Selected bool `json:"selected,omitempty"`
}

// MountIndexOf 坐骑号在 Mounts 里的行下标；没有 -1。
func MountIndexOf(st *RoleState, artPack int32) int {
	for i := range st.Mounts {
		if st.Mounts[i].ArtPack == artPack {
			return i
		}
	}
	return -1
}

// MountInsertOwned 按坐骑号升序插入一行（NewRideRec 行序＝切片序的稳定口径）；
// 已有同号行原样返回 false。
func MountInsertOwned(st *RoleState, entry OwnedMount) bool {
	at := len(st.Mounts)
	for i := range st.Mounts {
		if st.Mounts[i].ArtPack == entry.ArtPack {
			return false
		}
		if st.Mounts[i].ArtPack > entry.ArtPack {
			at = i
			break
		}
	}
	st.Mounts = append(st.Mounts, OwnedMount{})
	copy(st.Mounts[at+1:], st.Mounts[at:])
	st.Mounts[at] = entry
	return true
}

// ExpiredMount 时效结算删掉的一行（Row＝删除前的行号，升序；ArtPack 供骑乘
// 侧判「正骑着的坐骑过期」）。
type ExpiredMount struct {
	Row     int
	ArtPack int32
}

// SettleMountDays 时效结算（A1 建议面）：激活过的限时件按日切收天数
//（elapsed 天 → DaysLeft−elapsed、激活日推到今天）；DaysLeft<0 过期删行。
// 永久件（MountDaysPermanent）与没骑过的（ActivatedDay=0）不动。调用方负责
// 过期行的帧（0x12＋后续行重发）。
func SettleMountDays(st *RoleState, today float64) []ExpiredMount {
	var expired []ExpiredMount
	kept := st.Mounts[:0]
	todayWhole := math.Floor(today)
	for i := range st.Mounts {
		entry := st.Mounts[i] // 值拷贝：压缩写回不污染读
		if entry.ActivatedDay > 0 && entry.DaysLeft != MountDaysPermanent {
			if elapsed := int64(todayWhole) - int64(math.Floor(entry.ActivatedDay)); elapsed > 0 {
				entry.DaysLeft -= int32(elapsed)
				entry.ActivatedDay = todayWhole
			}
		}
		if entry.ActivatedDay > 0 && entry.DaysLeft != MountDaysPermanent && entry.DaysLeft < 0 {
			expired = append(expired, ExpiredMount{Row: i, ArtPack: entry.ArtPack})
			continue
		}
		kept = append(kept, entry)
	}
	st.Mounts = kept
	return expired
}

// OLEDayOf 当天 OLE 天数（1899-12-30 起、整天；NewRideRec 激活日与官服 m294
// 服务端时间的同一口径——46350＝2026-12 上旬抓包日）。
func OLEDayOf(t time.Time) float64 {
	return math.Floor(float64(t.Unix())/86400 + 25569)
}
