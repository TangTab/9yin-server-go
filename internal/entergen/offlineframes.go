// offlineframes.go 离线江湖三张记录表的行帧（docs/combat/离线系统模型设计书
// §五；官表 447：OffLineJob 331、OffLineJob_Log 332 十六列、
// OffLineInteract_Log 333 五列——线型与客户端 offline_define.lua 的读法逐列
// 对得上）。
//
//	331 [str 打工号, u16 场景号, str 工作服, u16 巡逻方式, u16 所需分钟]
//	333 [f64 日期, str 序号, str 文案键, wstr 对方名, str 参数表]
//
// 332 十六列见 offlineLogCells。日期列是客户端 format_date_time 吃的
// double——按 TDateTime（Delphi，1899-12-30 起天数＋当日小数；裁决 A14，
// 真机校正）。客户端找行按「日期落在 DATE_START..DATE_END」——只推当前
// 周期一行时日期值不参与找行（全表一行回落第 0 行）。
package entergen

import (
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// 离线三表的官方下标（按名取，缺名 panic 于编码期）。
var (
	RecordOffLineJob         = clientdata.MustRecordIndexByName("OffLineJob")
	RecordOffLineJobLog      = clientdata.MustRecordIndexByName("OffLineJob_Log")
	RecordOffLineInteractLog = clientdata.MustRecordIndexByName("OffLineInteract_Log")
)

// delphiEpoch TDateTime 纪元（1899-12-30 00:00，按本机时区取墙上钟）。
var delphiEpoch = time.Date(1899, 12, 30, 0, 0, 0, 0, time.Local)

// DateDouble 时刻 → TDateTime double（裁决 A14：天数为整、当日为小数；
// 真机显示对不上时只改这里）。
func DateDouble(t time.Time) float64 {
	return float64(t.Sub(delphiEpoch)) / float64(24*time.Hour)
}

// OfflineJobRowFrame 331 追加一行当前打工（空打工号＝不推，空表即可）。
func OfflineJobRowFrame(objectID, ownerID uint32, jobID string, sceneID int, workCloth string, patrolMode, needMinutes uint32) ([]byte, error) {
	if jobID == "" {
		return nil, nil
	}
	return RecordAddRowFrame(objectID, ownerID, RecordOffLineJob, 0, []RecordCell{
		RecordString(jobID),
		RecordInt(uint32(sceneID)),
		RecordString(workCloth),
		RecordInt(patrolMode),
		RecordInt(needMinutes),
	})
}

// OfflineJobClearFrames 331 清表（rows＝客户端当前行数）。
func OfflineJobClearFrames(objectID, ownerID uint32, rows int) [][]byte {
	return RecordClearFrames(objectID, ownerID, RecordOffLineJob, rows)
}

// offlineLogCells 332 一行的十六列（官表线型序）。
func offlineLogCells(off *rolestate.OfflineState, now time.Time) []RecordCell {
	dailyPrize := ""
	if off.DailyPrize > 0 && !off.DailyClaimed {
		dailyPrize = itoa64(off.DailyPrize) // 客户端判非空且非 "0"
	}
	dailyDate := off.DailyDateUnix
	if dailyDate == 0 {
		dailyDate = off.CycleStartUnix
	}
	return []RecordCell{
		RecordString(off.JobID), // 0 ID
		RecordDouble(DateDouble(unixLocal(off.CycleStartUnix, now))), // 1 DATE_START
		RecordDouble(DateDouble(unixLocal(off.CycleEndUnix, now))),   // 2 DATE_END
		RecordInt(uint32(clampI64(off.Douceur, 0, 65535))),           // 3 TOTAL_DOUCEUR（u16 线型）
		RecordString(""),               // 4 TASK_COVERT（被卖文案键；绑票 M9 写）
		RecordDouble(0),                // 5 TASK_COVERT_DATE
		RecordNullString(),             // 6 TASK_CONVERT_PLAYER（宽串列空）
		RecordString(""),               // 7 NEW_JOB_ID
		RecordString(off.AdventureKey), // 8 ADVENTURE
		RecordDouble(DateDouble(unixLocal(off.AdventureDate, now))), // 9 ADVENTURE_DATE
		RecordString(off.AdventurePrize),                            // 10 ADVENTURE_PRIZE
		RecordDouble(DateDouble(unixLocal(dailyDate, now))),         // 11 DAILY_PRIZE_DATE
		RecordString(dailyPrize),                                    // 12 DAILY_PRIZE（str 线型）
		RecordString(""),                                            // 13 DESC_CHANGE_SCENE
		RecordString(""),                                            // 14 DESC_CHANGE
		RecordString(off.DailyDesc),                                 // 15 DESC_DESC_DAILY
	}
}

// OfflineLogRowFrame 332 第 row 行（0 基）。
func OfflineLogRowFrame(objectID, ownerID uint32, row int, off *rolestate.OfflineState, now time.Time) ([]byte, error) {
	return RecordAddRowFrame(objectID, ownerID, RecordOffLineJobLog, uint16(row), offlineLogCells(off, now))
}

// OfflineLogRebuildFrames 332 重建为当前一行（登录整推：先清客户端已有行
// 再推一行；官服行序对客户端无语义）。空周期（没进过离线江湖）清成零行。
func OfflineLogRebuildFrames(objectID, ownerID uint32, oldRows int, off *rolestate.OfflineState, now time.Time) [][]byte {
	frames := RecordClearFrames(objectID, ownerID, RecordOffLineJobLog, oldRows)
	if off == nil || off.CycleStartUnix == 0 {
		return frames
	}
	if frame, err := OfflineLogRowFrame(objectID, ownerID, 0, off, now); err == nil {
		frames = append(frames, frame)
	}
	return frames
}

// OfflineInteractRowFrame 333 第 row 行（0 基）。
func OfflineInteractRowFrame(objectID, ownerID uint32, row int, e rolestate.OfflineInteract, now time.Time) ([]byte, error) {
	name := e.Name // 宽串列由 schema 列型自动编码（appendRecordCell）
	return RecordAddRowFrame(objectID, ownerID, RecordOffLineInteractLog, uint16(row), []RecordCell{
		RecordDouble(DateDouble(unixLocal(e.DateUnix, now))),
		RecordString(e.ID),
		RecordString(e.Text),
		RecordString(name),
		RecordString(e.Para),
	})
}

// OfflineInteractRebuildFrames 333 重建（最近 30 条＝客户端日志页的显示量；
// 新的在客户端列表顶部，行序＝下发序，取尾部 30 条倒序推——最后一行最旧？）
// 官方语义：客户端从尾行往头行渲染（for i = rows-1, 0, -1），所以行序保持
// 时间正序（旧行在前），显示自然是新的在上。
func OfflineInteractRebuildFrames(objectID, ownerID uint32, oldRows int, log []rolestate.OfflineInteract, now time.Time) [][]byte {
	frames := RecordClearFrames(objectID, ownerID, RecordOffLineInteractLog, oldRows)
	start := 0
	if n := len(log) - 30; n > start {
		start = n
	}
	for i, e := range log[start:] {
		if frame, err := OfflineInteractRowFrame(objectID, ownerID, i, e, now); err == nil {
			frames = append(frames, frame)
		}
	}
	return frames
}

// unixLocal unix 秒 → 本机墙上钟（0 落在 now 当天的零点，日期列仍给出当日）。
func unixLocal(unix int64, now time.Time) time.Time {
	if unix == 0 {
		y, m, d := now.Date()
		return time.Date(y, m, d, 0, 0, 0, 0, time.Local)
	}
	return time.Unix(unix, 0)
}

func itoa64(v int64) string {
	if v == 0 {
		return "0"
	}
	neg := v < 0
	var b [21]byte
	i := len(b)
	u := v
	if neg {
		u = -v
	}
	for u > 0 {
		i--
		b[i] = byte('0' + u%10)
		u /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}

func clampI64(v, lo, hi int64) int64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
