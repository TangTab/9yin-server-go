package entergen

// cloneentry.go 副本客户端入口的帧编码（设计书 §3.2/§3.5/§7.1/§7.5；M4）。
// 路由号取当前 CN 2026 客户端引擎分发表（docs\verified\s2c-custommsg-
// handler-table-cn2026.tsv，A16 已核）：
//
//	214 custom_show_clone_menu   入口 NPC 菜单（obj, 配置串, cnt/fun×4）
//	215 custom_close_clone_menu  关菜单（零参；切图前先关——窗体每秒
//	                            GetSceneObj(npcid) 校验，场景先拆会拿陈旧
//	                            PERSISTID 空转，参考仓教训）
//	250 show_time_limit_form     倒计时窗刷新（零参；行推之后发一次让窗体重读）
//	m2  custom_asyn_time         服务器时间同步（i64 FILETIME 毫秒；官服在
//	                            就绪信息簇 m24 后 m607 前，倒计时第 4 格与
//	                            它同基准——本仓原先不发，A13 补）
//
// Time_Limit_Form_Rec 倒计时行（场景记录，全局域 target=2 obj/own=0，
// 官方下标 362，8 列 [7 7 2 4 2 7 1 3]）：
//
//	0 节名（timelimit.ini 的 <基名>_timelimit）  1 Dest_Title 文案号（串）
//	2 Timer 秒数                                 3 截止时刻（FILETIME 毫秒）
//	4 Tag                                        5 Condition（空）
//	6 0                                          7 组号 -1（全组可见）

import (
	"fmt"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// 副本入口路由号（客户端分发表下标）。
const (
	ServerCustomCloneMenu      int32 = 214 // custom_show_clone_menu
	ServerCustomCloneMenuClose int32 = 215 // custom_close_clone_menu
	ServerCustomShowTimeLimit  int32 = 250 // show_time_limit_form
)

var recordCloneTimeLimit = clientdata.MustRecordIndexByName("Time_Limit_Form_Rec")

// recordCloneSave 存档检查点表（官方下标 147，7 列 [3 3 7 4 3 7 3]；参考仓
// 用私服下标 33）。
var recordCloneSave = clientdata.MustRecordIndexByName("clone_rec_save")

// CloneRecExpire 检查点过期时长（A5：参考仓常数 7 天，官服未知——先按 7 天）。
const CloneRecExpire = 7 * 24 * time.Hour

// CloneRecRowCells 检查点一行 7 列（§6.4；唯一号＝<账号>:<配置>:<难度>，
// 剩余「天,小时,分」推行时现算）。
func CloneRecRowCells(rec rolestate.CloneRec, account string, now time.Time) []RecordCell {
	left := rec.EnterAt + int64(CloneRecExpire/time.Second) - now.Unix()
	if left < 0 {
		left = 0
	}
	days := left / 86400
	hours := (left % 86400) / 3600
	mins := (left % 3600) / 60
	return []RecordCell{
		RecordInt(uint32(rec.SceneID)),
		RecordInt(uint32(rec.Progress)),
		RecordString(fmt.Sprintf("%s:%s:%d", account, rec.Config, rec.Level)),
		RecordInt64(rec.EnterAt),
		RecordInt(0),
		RecordString(fmt.Sprintf("%d,%d,%d", days, hours, mins)),
		RecordInt(uint32(rec.Level)),
	}
}

// CloneRecRowFrame 检查点行 0x11（玩家域，行号＝存档切片序）。
func CloneRecRowFrame(objectID, ownerID uint32, row uint16, rec rolestate.CloneRec, account string, now time.Time) ([]byte, error) {
	return RecordAddRowFrame(objectID, ownerID, recordCloneSave, row,
		CloneRecRowCells(rec, account, now))
}

// CloneRecRowDelFrame 检查点行删除 0x12（玩家域）。
func CloneRecRowDelFrame(objectID, ownerID uint32, row uint16) []byte {
	return RecordDelRowFrame(objectID, ownerID, recordCloneSave, row)
}

// CloneMenuFrame 214 入口菜单：npcid 必须是玩家点的那只 NPC 的 PERSISTID
// （窗体每秒 GetSceneObj(npcid) 校验距离，超 15 米自动关窗）；cnt≤0 的档
// 不显示（A7：cnt＝clonescenedesc MaxPlayers，人数口径）；fun＝难度 1..4。
func CloneMenuFrame(npcObj, npcOwn uint32, config string, cntFun [8]int32) ([]byte, error) {
	return CustomMessageFrame(ServerCustomCloneMenu,
		CustomObject(npcObj, npcOwn), CustomString(config),
		CustomInt(cntFun[0]), CustomInt(cntFun[1]),
		CustomInt(cntFun[2]), CustomInt(cntFun[3]),
		CustomInt(cntFun[4]), CustomInt(cntFun[5]),
		CustomInt(cntFun[6]), CustomInt(cntFun[7]))
}

// CloneMenuCloseFrame 215 关菜单（零参）。
func CloneMenuCloseFrame() ([]byte, error) {
	return CustomMessageFrame(ServerCustomCloneMenuClose)
}

// TimeLimitShowFrame 250 倒计时窗刷新（零参；行推 / 撤行之后各发一次）。
func TimeLimitShowFrame() ([]byte, error) {
	return CustomMessageFrame(ServerCustomShowTimeLimit)
}

// ServerAsynTimeFrame m2 custom_asyn_time(i64 FILETIME 毫秒)：客户端存进
// game_client.server_asyn_time，倒计时窗拿它与第 4 格比。官服样本
// 「大号登陆」7071 线 t=35.641 值 13440597266401 同形。
func ServerAsynTimeFrame(now time.Time) ([]byte, error) {
	return CustomMessageFrame(MsgServerAsynTime, CustomInt64(now.UnixMilli()+fileTimeEpochOffsetMs))
}

// CloneTimeLimitRowCells 倒计时行 8 格（列值来源见文件头；deadline＝
// 进本时刻 + Timer 秒）。
func CloneTimeLimitRowCells(section string, title, seconds, tag int, deadline time.Time) []RecordCell {
	return []RecordCell{
		RecordString(section),
		RecordString(itoa(title)),
		RecordInt(uint32(seconds)),
		RecordInt64(deadline.UnixMilli() + fileTimeEpochOffsetMs),
		RecordInt(uint32(tag)),
		RecordString(""),
		RecordInt(0),
		RecordInt(^uint32(0)), // 组号 -1（全组可见）
	}
}

// CloneTimeLimitRowFrame 倒计时行 0x11（全局域 target=2、行 0）。
func CloneTimeLimitRowFrame(section string, title, seconds, tag int, deadline time.Time) ([]byte, error) {
	return RecordAddCellsTargetFrame(2, 0, 0, recordCloneTimeLimit,
		CloneTimeLimitRowCells(section, title, seconds, tag, deadline))
}

// CloneTimeLimitRowDelFrame 撤倒计时行 0x12（全局域 target=2、行 0）。
func CloneTimeLimitRowDelFrame() []byte {
	return RecordDelRowTargetFrame(2, 0, 0, recordCloneTimeLimit, 0)
}

// itoa 简整转串（标题文案号按串列写）。
func itoa(v int) string {
	if v == 0 {
		return "0"
	}
	neg := v < 0
	if neg {
		v = -v
	}
	var buf [12]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}
