package entergen

// cloneentry.go 副本客户端入口的帧编码（设计书 §3.2/§3.5/§7.1/§7.5；M4；
// 2026-12-08 按官服「江湖禁地-暮色」抓包定版修订——读条 / 0x0B·0x0F 场景
// 副本属性 / 362 单推 / 三张表帧族，见 docs\official\暮色之村禁地进本与通关
// 抓包定版.md §三–§六）。路由号取当前 CN 2026 客户端引擎分发表
// （docs\verified\s2c-custommsg-handler-table-cn2026.tsv，A16 已核）：
//
//	214 custom_show_clone_menu   入口 NPC 菜单（obj, 配置串, cnt/fun×4）
//	215 custom_close_clone_menu  关菜单（零参；112 菜单路径切图前先关——窗体
//	                            每秒 GetSceneObj(npcid) 校验，场景先拆会拿
//	                            陈旧 PERSISTID 空转，参考仓教训；官服 84 列表
//	                            路径全程不发 215）
//	25/26 custom_begin/end_curse 进本读条 [3000,'flow_prepare','transclone_flow']
//	                            / []（官服约 3.04 秒后自发自切，客户端无确认）
//	250 show_time_limit_form     倒计时窗刷新（零参；阶段计时行的加 / 删后各
//	                            一次——官服 362 行 0 进场单推不配 250）
//	251 close_time_limit_form    倒计时窗关闭（零参；官服进本收尾簇、0x0C 前）
//	252 show_count_limit_form    计数窗刷新（零参；计数行加与每次 0x13 c2 后）
//	254 close_count_limit_form   计数窗关闭（零参；官服进本收尾簇、0x0C 前）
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
//	6 1（官服行 0 与阶段行同值）                 7 组号 -1（全组可见）
//
// 行 0＝整本时限（进场单推、不配 250、全程不撤——官服抓包定版）；行 1＝
// 阶段计时（官服 Yeloukai001 700 秒 / Zhaoziji001 300 秒，加 / 删后各发 250，
// 到点删行）。

import (
	"crypto/md5"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"strconv"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// 副本入口路由号（客户端分发表下标）。
const (
	ServerCustomCloneMenu       int32 = 214 // custom_show_clone_menu
	ServerCustomCloneMenuClose  int32 = 215 // custom_close_clone_menu
	ServerCustomBeginCurse      int32 = 25  // custom_begin_curse（进本读条）
	ServerCustomEndCurse        int32 = 26  // custom_end_curse
	ServerCustomShowTimeLimit   int32 = 250 // show_time_limit_form
	ServerCustomCloseTimeLimit  int32 = 251 // close_time_limit_form
	ServerCustomShowCountLimit  int32 = 252 // show_count_limit_form
	ServerCustomCloseCountLimit int32 = 254 // close_count_limit_form
)

var recordCloneTimeLimit = clientdata.MustRecordIndexByName("Time_Limit_Form_Rec")

// 全局域三张表的官方下标（暮色抓包 §五：362/363/365；target=2、obj/own=0）。
var (
	recordCloneCountForm  = clientdata.MustRecordIndexByName("Count_Limit_Form_Rec")
	recordClonePrepShow   = clientdata.MustRecordIndexByName("prep_show_npc_rec")
	recordCloneChallenge  = clientdata.MustRecordIndexByName("clone_challenge_success_rec")
	recordClonePassLevels = clientdata.MustRecordIndexByName("clone_success_level_rec")
)

// recordCloneSave 存档检查点表（官方下标 147，7 列 [3 3 7 4 3 7 3]；参考仓
// 用私服下标 33）。
var recordCloneSave = clientdata.MustRecordIndexByName("clone_rec_save")

// CloneRecExpire 检查点过期时长（A5：参考仓常数 7 天，官服未知——先按 7 天）。
const CloneRecExpire = 7 * 24 * time.Hour

// CloneRecRowCells 检查点一行 7 列（官服列口径，暮色抓包 §五：c0＝SourceID
// （206，与 0x0B 同源）、c1＝ID（2050＝实例序）、c2＝32 位十六进制键、
// c3＝EnterAt 的 FILETIME 毫秒（建行定格，存档不刷新）、c4＝0、c5＝空、
// c6＝难度。键＝md5(账号|配置|难度)）。
func CloneRecRowCells(rec rolestate.CloneRec, account string) []RecordCell {
	digest := md5.Sum([]byte(account + "|" + rec.Config + "|" + strconv.Itoa(rec.Level)))
	return []RecordCell{
		RecordInt(uint32(rec.Source)),
		RecordInt(uint32(rec.InstID)),
		RecordString(hex.EncodeToString(digest[:])),
		RecordInt64(rec.EnterAt*1000 + fileTimeEpochOffsetMs),
		RecordInt(0),
		RecordString(""),
		RecordInt(uint32(rec.Level)),
	}
}

// CloneRecRowFrame 检查点行 0x11（玩家域，行号＝存档切片序）。
func CloneRecRowFrame(objectID, ownerID uint32, row uint16, rec rolestate.CloneRec, account string) ([]byte, error) {
	return RecordAddRowFrame(objectID, ownerID, recordCloneSave, row,
		CloneRecRowCells(rec, account))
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
// 进本时刻 + Timer 秒；第 6 列官服＝1）。
func CloneTimeLimitRowCells(section string, title, seconds, tag int, deadline time.Time) []RecordCell {
	return []RecordCell{
		RecordString(section),
		RecordString(itoa(title)),
		RecordInt(uint32(seconds)),
		RecordInt64(deadline.UnixMilli() + fileTimeEpochOffsetMs),
		RecordInt(uint32(tag)),
		RecordString(""),
		RecordInt(1),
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

// CloneStageTimerRowFrame 阶段计时行 0x11（全局域 target=2、行 1；官服
// 「惊动叶楼凯」700 秒 /「赵子亟狂暴」300 秒同形）。
func CloneStageTimerRowFrame(section string, title, seconds, tag int, deadline time.Time) ([]byte, error) {
	return RecordAddRowTargetFrame(2, 0, 0, recordCloneTimeLimit, 1,
		CloneTimeLimitRowCells(section, title, seconds, tag, deadline))
}

// CloneStageTimerRowDelFrame 撤阶段计时行 0x12（全局域 target=2、行 1）。
func CloneStageTimerRowDelFrame() []byte {
	return RecordDelRowTargetFrame(2, 0, 0, recordCloneTimeLimit, 1)
}

// TimeLimitCloseFrame 251 倒计时窗关闭（零参；进本收尾簇 / 0x0C 前）。
func TimeLimitCloseFrame() ([]byte, error) {
	return CustomMessageFrame(ServerCustomCloseTimeLimit)
}

// CountLimitShowFrame 252 计数窗刷新（零参；计数行加与每次 0x13 c2 后）。
func CountLimitShowFrame() ([]byte, error) {
	return CustomMessageFrame(ServerCustomShowCountLimit)
}

// CountLimitCloseFrame 254 计数窗关闭（零参；进本收尾簇 / 0x0C 前）。
func CountLimitCloseFrame() ([]byte, error) {
	return CustomMessageFrame(ServerCustomCloseCountLimit)
}

// ---- 363 Count_Limit_Form_Rec 计数行（[7 7 3 2 7 1 3]） ----

// CloneCountRowCells 计数行 7 格：键名 / 文案号（串） / 当前 / 上限 / 条件
// （空）/ 1 / 组号 -1。官服样本 ['Person_count','16103',0,1,”,1,-1]。
func CloneCountRowCells(key, title string, cur, max int) []RecordCell {
	return []RecordCell{
		RecordString(key),
		RecordString(title),
		RecordInt(uint32(cur)),
		RecordInt(uint32(max)),
		RecordString(""),
		RecordInt(1),
		RecordInt(^uint32(0)),
	}
}

// CloneCountRowFrame 计数行 0x11（全局域 target=2、行号＝实例内追加序）。
func CloneCountRowFrame(row uint16, key, title string, cur, max int) ([]byte, error) {
	return RecordAddRowTargetFrame(2, 0, 0, recordCloneCountForm, row,
		CloneCountRowCells(key, title, cur, max))
}

// CloneCountRowDelFrame 撤计数行 0x12（全局域 target=2）。
func CloneCountRowDelFrame(row uint16) []byte {
	return RecordDelRowTargetFrame(2, 0, 0, recordCloneCountForm, row)
}

// CloneCountGridFrame 计数＋1 的 0x13（全局域 target=2、列 2＝当前值）。
func CloneCountGridFrame(row uint16, cur int) ([]byte, error) {
	return RecordGridTargetFrame(2, 0, 0, recordCloneCountForm, row, GridInt(2, uint32(cur)))
}

// ---- 365 prep_show_npc_rec 预显示行（[7 7 5 5 5 5 5 5 5]） ----

// PrepShowRowCells 预显示行 9 格：第 0 列＝「<obj 十进制>-<own 十进制>」、
// 第 1 列＝模板 ID、2–5＝x/y/z/朝向、6–8＝缩放（官服加行时先写 1.0，再逐格
// 0x13 c6/c7/c8 补真实缩放——照抄）。
func PrepShowRowCells(objectID, ownerID uint32, configID string, x, y, z, orient float32) []RecordCell {
	return []RecordCell{
		RecordString(strconv.FormatUint(uint64(objectID), 10) + "-" + strconv.FormatUint(uint64(ownerID), 10)),
		RecordString(configID),
		RecordFloat32(x),
		RecordFloat32(y),
		RecordFloat32(z),
		RecordFloat32(orient),
		RecordFloat32(1),
		RecordFloat32(1),
		RecordFloat32(1),
	}
}

// PrepShowRowFrame 预显示行 0x11（全局域 target=2、行号＝摆放序）。
func PrepShowRowFrame(row uint16, objectID, ownerID uint32, configID string, x, y, z, orient float32) ([]byte, error) {
	return RecordAddRowTargetFrame(2, 0, 0, recordClonePrepShow, row,
		PrepShowRowCells(objectID, ownerID, configID, x, y, z, orient))
}

// PrepShowRowDelFrame 撤预显示行 0x12（全局域 target=2；官服开闸恒删首行）。
func PrepShowRowDelFrame(row uint16) []byte {
	return RecordDelRowTargetFrame(2, 0, 0, recordClonePrepShow, row)
}

// PrepShowScaleFrame 预显示行缩放逐格 0x13（列 6/7/8＝sx/sy/sz）。
func PrepShowScaleFrame(row uint16, column int, scale float32) ([]byte, error) {
	return RecordGridTargetFrame(2, 0, 0, recordClonePrepShow, row, GridDouble(column, float64(scale)))
}

// ---- 0x0B / 0x0F 场景副本属性（暮色抓包 §四） ----

// CloneSceneInfo 0x0B / 0x0F 的副本三值：ID＝实例序（官服 2050，无数据源，
// 定 2000+实例号）、SourceID＝scenes.ini 变体节号（难度 N → 第 N 个变体节，
// 客户端 form_die_clone 按它查 sencerelive.ini 复活点）、Level＝难度。
type CloneSceneInfo struct {
	Name     string // 0x0B Name（cloneinfo Desc＝禁地名）
	Config   string
	Resource string
	ID       int32
	SourceID uint16
	Level    byte
}

// cloneMaxVisuals 副本场景可视容量（官服 0x0B MaxVisuals=100；世界场景仍
// 10000——见 maxVisualsValue 注）。
const cloneMaxVisuals uint16 = 100

// CloneEntrySceneFrame 0x0B 副本进场帧（七属性官服形：Name 真名宽串 /
// MaxVisuals=100 / ConfigID / Resource / ID(i32) / SourceID(u16) / Level(u8)）。
func CloneEntrySceneFrame(id Identity, info CloneSceneInfo) ([]byte, error) {
	nameEntry := clientdata.MustSceneProperty("Name")
	maxVisuals := clientdata.MustSceneProperty("MaxVisuals")
	configEntry := clientdata.MustSceneProperty("ConfigID")
	resourceEntry := clientdata.MustSceneProperty("Resource")
	idEntry := clientdata.MustSceneProperty("ID")
	sourceEntry := clientdata.MustSceneProperty("SourceID")
	levelEntry := clientdata.MustSceneProperty("Level")
	entry := make([]byte, 15, 128)
	entry[0] = 0x0B
	binary.LittleEndian.PutUint32(entry[1:], id.Sequence)
	binary.LittleEndian.PutUint32(entry[5:], id.ObjectID)
	binary.LittleEndian.PutUint32(entry[9:], id.OwnerID)
	binary.LittleEndian.PutUint16(entry[13:], 7)
	entry = appendProperty(entry, IndexedProperty{Index: nameEntry.Index, Name: "Name", Value: WideValue(info.Name)})
	entry = appendProperty(entry, IndexedProperty{Index: maxVisuals.Index, Name: "MaxVisuals", Value: WordValue(cloneMaxVisuals)})
	entry = appendProperty(entry, IndexedProperty{Index: configEntry.Index, Name: "ConfigID", Value: StringValue(info.Config)})
	entry = appendProperty(entry, IndexedProperty{Index: resourceEntry.Index, Name: "Resource", Value: StringValue(info.Resource)})
	entry = appendProperty(entry, IndexedProperty{Index: idEntry.Index, Name: "ID", Value: Int32Value(info.ID)})
	entry = appendProperty(entry, IndexedProperty{Index: sourceEntry.Index, Name: "SourceID", Value: WordValue(info.SourceID)})
	entry = appendProperty(entry, IndexedProperty{Index: levelEntry.Index, Name: "Level", Value: ByteValue(info.Level)})
	return entry, nil
}

// CloneScenePropFrame 0x0F 场景对象属性增量（[0F][n u16]{下标 u16, 值}；写
// 的是 0x0B 里宣告的那对 obj——帧不带身份，跟场景走）。
func CloneScenePropFrame(props []IndexedProperty) ([]byte, error) {
	if len(props) == 0 || len(props) > 0xffff {
		return nil, fmt.Errorf("clone scene prop count %d invalid", len(props))
	}
	msg := make([]byte, 3, 3+len(props)*12)
	msg[0] = 0x0F
	binary.LittleEndian.PutUint16(msg[1:], uint16(len(props)))
	for _, prop := range props {
		msg = appendProperty(msg, prop)
	}
	return msg, nil
}

// CloneSceneInfoProps 0x0F 五属性重推（官服 0x0B 后 +0.16 秒：MaxVisuals /
// ConfigID / SourceID / ID / Level——Name 不重推）。
func CloneSceneInfoProps(info CloneSceneInfo) []IndexedProperty {
	maxVisuals := clientdata.MustSceneProperty("MaxVisuals")
	configEntry := clientdata.MustSceneProperty("ConfigID")
	sourceEntry := clientdata.MustSceneProperty("SourceID")
	idEntry := clientdata.MustSceneProperty("ID")
	levelEntry := clientdata.MustSceneProperty("Level")
	return []IndexedProperty{
		{Index: maxVisuals.Index, Name: "MaxVisuals", Value: WordValue(cloneMaxVisuals)},
		{Index: configEntry.Index, Name: "ConfigID", Value: StringValue(info.Config)},
		{Index: sourceEntry.Index, Name: "SourceID", Value: WordValue(info.SourceID)},
		{Index: idEntry.Index, Name: "ID", Value: Int32Value(info.ID)},
		{Index: levelEntry.Index, Name: "Level", Value: ByteValue(info.Level)},
	}
}

// CloneSceneUseTimeFrame 0x0F CloneUseTime（i64 秒；官服每 120 秒一条，
// 值 120、240…累进）。
func CloneSceneUseTimeFrame(seconds int64) ([]byte, error) {
	prop := clientdata.MustSceneProperty("CloneUseTime")
	return CloneScenePropFrame([]IndexedProperty{{Index: prop.Index, Name: "CloneUseTime", Value: Int64Value(seconds)}})
}

// CloneSceneProgressFrame 0x0F Progress（i32；官服存档点发，值＝已通关关数）。
func CloneSceneProgressFrame(progress int32) ([]byte, error) {
	prop := clientdata.MustSceneProperty("Progress")
	return CloneScenePropFrame([]IndexedProperty{{Index: prop.Index, Name: "Progress", Value: Int32Value(progress)}})
}

// ---- 148 / 149 战绩行（玩家域 t=0，通关 0x13 递增） ----

// CloneChallengeRecordIndex / ClonePassLevelsRecordIndex 战绩两表官方下标
// （fssoloworld 通关补行用；148/149，暮色抓包 §五）。
func CloneChallengeRecordIndex() uint16  { return recordCloneChallenge }
func ClonePassLevelsRecordIndex() uint16 { return recordClonePassLevels }

// CloneChallengeRowCells 148 clone_challenge_success_rec 一行 3 列
// [7 3 3]：配置串 / 成功次数 / 附加值（官服 215→216 / 9501——附加值语义
// 未知，存档值原样回放）。
func CloneChallengeRowCells(config string, count, aux int) []RecordCell {
	return []RecordCell{RecordString(config), RecordInt(uint32(count)), RecordInt(uint32(aux))}
}

// CloneChallengeRowsFrame 148 整表一张 0x11 多行帧（玩家域，官服 nrows=19
// 同形；空表零帧）。
func CloneChallengeRowsFrame(objectID, ownerID uint32, challenges []rolestate.CloneChallenge) ([]byte, error) {
	if len(challenges) == 0 {
		return nil, nil
	}
	rows := make([][]RecordCell, len(challenges))
	for i, ch := range challenges {
		rows[i] = CloneChallengeRowCells(ch.Config, ch.Count, ch.Aux)
	}
	return RecordAddCellsRowsFrame(objectID, ownerID, recordCloneChallenge, 0, rows)
}

// ClonePassLevelsRowCells 149 clone_success_level_rec 一行 5 列
// [7 3 3 3 3]：配置串 / 各难度成功次数（难度 N＝第 N 列；官服难度 3 → c3）。
func ClonePassLevelsRowCells(config string, levels [4]int) []RecordCell {
	return []RecordCell{
		RecordString(config),
		RecordInt(uint32(levels[0])),
		RecordInt(uint32(levels[1])),
		RecordInt(uint32(levels[2])),
		RecordInt(uint32(levels[3])),
	}
}

// ClonePassLevelsRowsFrame 149 整表一张 0x11 多行帧（玩家域；空表零帧）。
func ClonePassLevelsRowsFrame(objectID, ownerID uint32, passes []rolestate.CloneSuccessLevel) ([]byte, error) {
	if len(passes) == 0 {
		return nil, nil
	}
	rows := make([][]RecordCell, len(passes))
	for i, p := range passes {
		rows[i] = ClonePassLevelsRowCells(p.Config, p.Levels)
	}
	return RecordAddCellsRowsFrame(objectID, ownerID, recordClonePassLevels, 0, rows)
}

// CloneChallengeGridFrame 通关递增的 0x13（玩家域 t=0、148 行、列 1）。
func CloneChallengeGridFrame(objectID, ownerID uint32, row uint16, count int) ([]byte, error) {
	return RecordGridTargetFrame(0, objectID, ownerID, recordCloneChallenge, row, GridInt(1, uint32(count)))
}

// ClonePassLevelsGridFrame 通关递增的 0x13（玩家域 t=0、149 行、难度列
// 1..4）。
func ClonePassLevelsGridFrame(objectID, ownerID uint32, row uint16, level, count int) ([]byte, error) {
	return RecordGridTargetFrame(0, objectID, ownerID, recordClonePassLevels, row, GridInt(level, uint32(count)))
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
