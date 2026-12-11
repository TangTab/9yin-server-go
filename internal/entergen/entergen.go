// Package entergen 进场/就绪数据原生生成器（2433 方言）。
//
// 移植自 b-line cmd/protocol-probe 生成器族（官方 7074 线抓包逐字节
// 定版的帧布局），按当前仓架构参数化：playerObjectID/playerOwnerID
// 等会话身份由调用方注入，数据值取 internal/rolestate（建号落库的
// role_state_json 同源）。帧清单与处置台账见
// docs/official/透传数据清单.md。
//
// 方言锚点（全部经 clientdata 按 2433 表名解析）：
//   - 0x0B 进场：idx178 Name / idx1468 MaxVisuals=20000 / idx1447 ConfigID /
//     idx1448 Resource（b-line scene_transition.go 定版）
//   - 0x10 属性：[10][mode@1][obj@2][own@6][u16 n@10]
//   - 0x11 记录加行：行编码按官方 schema 列型（b-line serverRecordAddCells）
//   - 0x14 记录挂载：[14][sub][obj@2][own@6][rec u16@10]（初始账号方言定版）
//   - 0x15/0x17/0x18 视图族 / 0x1F 位置 / 0x1E TVarList 自定义消息
//   - 0x28 化身：mode=0x46 明文（fork 客户端实证接受；0x47 全字面量备用）
//   - 0x29 批量：0x47 全字面量包装（零池依赖，wrapAs47Literal）
package entergen

import (
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
	"github.com/lizhanyin/9yin-server-go/internal/taskdata"
)

// Identity 会话身份（每次进场由调用方注入，见 fssoloworld/ident.go）。
// 官服抓包实证（四抓包，2026-11-24；详见 docs/fork-era/id-system-analysis.md
// 文首「官服规则」）：
//
//	ObjectID / OwnerID  玩家本次进场的 PERSISTID{ident, serial}——每进一个
//	                   场景换一套，由 0x0B 的 [5:9]/[9:13] 宣告：
//	                     ident = sceneID<<24 | 场景内序号（高 8 位=场景 ID
//	                             低字节，玩家与同场景 NPC 共用）
//	                     serial = 场景内序列号（单调递增）
//	Sequence            登录会话 serial——0x0B 的 [1:5]，等于 0x04 的
//	                   serial@0x21，整个会话不变（不是进场流水号）
type Identity struct {
	ObjectID uint32 // 玩家 wire objectID（PERSISTID.ident）
	OwnerID  uint32 // 玩家 wire ownerID（PERSISTID.serial）
	Sequence uint32 // 0x0B [1:5] 登录会话 serial（= 0x04 serial@0x21）
}

// Session 登录会话信息（m366/m623/m655/m607/m52/m586 数据源）。
type Session struct {
	ClientIP   string // 客户端公网 IP 回显（m366）
	ServerID   int32  // 服务器 ID（m655）
	ServerName string // 服务器名（m655）
	Account    string // 账号（m655/m607）
	AccountID  int64  // 平台账号 ID（m655）
}

// RideInfo 骑乘态的 0x0D 覆盖（fssoloworld/mount.go 从坐骑目录与会话态合成）。
type RideInfo struct {
	Mount        string // 模型路径（itemartstatic MaleModel/FemaleModel）
	NewRideID    int32  // 当前坐骑号
	CurRiderType int32  // new_ride.ini MountType
	Speed        float32
	Jump         float32
	Swim         float32
	Fall         float32
}

// Context 一次进场生成的全部输入。
type Context struct {
	Identity   Identity
	Session    Session
	RoleName   string // 角色名（m607 宽串）
	State      rolestate.RoleState
	Keybind    string   // 存档键位串（0x28 档案 ShortcutKey；空=省略）
	NPCFrames  [][]byte // 场景 NPC 物化帧族（npcfeed 预生成；0x28 官方言默认）
	SceneIndex int      // 客户端 scenes.ini 全局段号（开图位图/迷雾行；-1=表缺席降级）
	// Tasks 任务目录（Task_Accepted / Task_Record 行的任务主表列来源）；
	// nil＝没有任务目录，已接行除任务号外各列为空、不下发目标行。
	Tasks *taskdata.Catalog
	// Stamp 任务目标行 stamp 列的计时戳（0＝当前时间；测试面注入定值）。
	Stamp int64
	// SP 本次进场下发的当前怒气（SP 属性）：会话值——world 传战斗会话态的
	// 当前怒气，没进过战斗 = 0。不取存档 State.SP：怒气每次登录从 0 起
	//（2026-11-26 定案；此前下发建号初值 80，而服务端战斗态从 0 起，两端
	// 对不上）。上限另走 RageCap（ragecap.go）。
	SP int

	// GuideStep 引导阶段（黑幕窗「初出茅庐/再战江湖」的 SwitchManager
	// 主步）。0＝不进场面簇（从未进过引导流的角色）。已定＝存档 GameStep；
	// 待选＝性别默认（官服两抓包：女号 4/男号 5——黑幕窗默认焦点，2026-11-26
	// 建号.pcapng 男号 book2 实证首登 m414 [5,5]）。**必须在 0x0B 之前的
	// 进场簇下发**（官服位 m655 后、0x0B 前）——迟到客户端已入正常场景，
	// 黑幕窗不再弹（真机实证）。
	GuideStep int
	// BuffInfo4 装备内功 buff 的 BufferInfo4 槽串（"staticHex,obj,own,
	// level,0,0"；空＝无 buff/缺 StaticData）。fssoloworld 按 CurNeiGong
	// 书与 neigongdata 目录合成（215 换书运行时同源，neigonguse.go）。
	BuffInfo4 string
	// BuffSlots 身上 buff 的 BufferInfo 槽串（槽号 3..24 → "staticHex,obj,own,
	// level,到期,0"；设计书 §4.3 槽管理器：槽 1/2 写死、4 给运行内功 buff，其余
	// 取当时的第一个空槽）。0x0D 与人物数据批的 BufferInfo3/5..24 从这里取，
	// 没有的槽发空串。
	BuffSlots map[int]string
	// Ride 骑乘中的坐骑覆盖（0x0D 属性区带 Mount / NewRideID / CurRiderType /
	// 四个 Mount*Speed，且 MoveSpeed / JumpSpeed / DropHeightPub 用坐骑值——
	// 官服切图重入 0x0D 形态，资料\初始账号登陆-任务-入门 489.247）。nil＝不在
	// 骑乘（登录恒不上马）。骑乘 buff 的槽串走 BuffSlots。
	Ride *RideInfo
	// RiderType CurRiderType 的持久值（上次下发的骑乘类型，下马不清零；没骑乘时也带）。
	// 只有旁观者建档用（bystander.go）：官服玩家建档 1,592 帧里 747 帧没有 Mount 却带
	// CurRiderType（群战包 §9.2）。0＝没有。自己的 0x0D 不从这里取。
	RiderType int32
	// NeiGongWuXing 运行内功五行（wuxuebaseinfo nWuXing：内功 5=太极/
	// 6=阴柔/7=阳刚；0＝缺目录/未收录——客户端 ≤0 退回缺省文案）。按
	// CurNeiGong 动态取（旧版写死 5=ng_wd_001 土，换书重登被两仪护心功
	// 覆盖的病灶之一）。fssoloworld 从 neigongdata 目录合成。
	NeiGongWuXing int32
	// NeiGongPoints 三才等级（属性表 251 YinLevel / 252 YangLevel / 253
	// TaijiLevel，int32）：分阵营内功点数，按内功 nWuXing 归阵、江湖内功按
	// 开关翻倍（跷脉 / 隐脉经脉公式 1218/1219 的输入）。fssoloworld 从
	// neigongdata 目录合成；没有内功目录全 0（官服对无内功的号不发这三项，
	// 本服照发零值——待真机确认客户端对零值的容忍）。
	NeiGongPoints NeiGongPoints
	// PowerLevel 实力点数与称号（属性表 210 PowerLevel int32 / 803 LevelTitle
	// string）：已学内功单门点数的最高值＋facultylevel.ini 称号键（2433 线
	// derivePowerLevel 口径；官服 0x0D 重进形态带 PowerLevel、登录形态带
	// LevelTitle）。fssoloworld 从 neigongdata 目录合成；0x0D 属性区必带——
	// 客户端人物面板的实力称号只读 LevelTitle。
	PowerLevel PowerLevelInfo
	// CurHP/CurMP 本次进场下发的当前血/蓝（≤0＝满值——官方登录恒满血
	// 口径的缺省；超上限钳制）。上限由 State.HP/MP+运行书 Add 推导，
	// fssoloworld 从战斗会话态（切图重入）或存档 CurHP/CurMP（重登）取。
	CurHP int
	CurMP int
	// GuideChoicePending 待选态（GameStep 未定且身在新手副本——guideEntryStep
	// 同判据的无锁形）：进场簇在引导阶段帧之前补发黑幕窗门控属性
	// FinishFreshmanRecStr 初值。已定档（GameStep≠0）不发——该属性值随
	// 引导进度变化、官方按存档下发，本服只复现新号初值。
	GuideChoicePending bool
	// HelpStep 新手帮助步骤链（freshmanhelp.ini 节名：待选态按出生地属地
	// 链——官服男号 book2 实证 idx129="yanyuzhuang_00"；已入链用存档值）。
	// 空＝不发。
	HelpStep string
	// SwitchSyncIDs 进场下发的功能开关表（m414 ["sync", 开关号×N]，0x0B 之后、
	// 玩家 0x0D 之前——switchsync.go）。nil＝不发；缺省取官服全表
	// OfficialSwitchIDs，fssoloworld 按 NINEYIN_SWITCH_SYNC 关停/替换。
	SwitchSyncIDs []int32
	// SkillParams View40 技能行上有加成的参数当前值（<系>DamageMul / <系>DamageAdd：
	// 宝物招式行的掷值、已穿装备的 skillpack 行；fssoloworld skillparam.go 按穿戴现算）。
	// 就绪簇在视图行集之后、玩家对象属性帧之前逐参数发单属性帧（官服 A-登陆
	// #1835..#1843）。nil＝没有加成零帧。
	SkillParams []SkillParam
	// SceneTime 就绪簇的 m496 子令 2（游戏历对齐，logininfo.go SceneTime；fssoloworld
	// weather.go 按场景此刻的时段给）。nil＝不发（官服：新建角色第一次进场不发）。
	SceneTime *SceneTime
	// Shadow 离线化身覆盖（offline_util.is_offline 判据：LogicState=106 打工 /
	// 110 离线修炼＋OfflineJobStep=2＋OfflineJobId）。nil＝普通玩家（LogicState
	// 恒 0）。WorkCloth＝工作服按性别选好的部位覆盖（Cloth/Hat/Pants/Shoes →
	// 模型；空值不覆盖）。只影响 0x28/0x2D 外观与建档属性，不影响记录行。
	Shadow *ShadowInfo
}

// ShadowInfo 离线化身的进场覆盖（bystander / 0x0D 同源）。
type ShadowInfo struct {
	LogicState   int32  // 106 打工 / 110 离线修炼
	JobID        string // LX_001_001（空＝离线修炼态不发打工号）
	JobStep      int32  // 恒 2
	OffLineState int32  // 21 打工 / 23 修炼
	TrusteeTime  int32  // 离线修炼剩余分钟（打工态 0）
	IsAbducted   int32  // 被绑架 / 卖身（0＝常态不发）
	WorkCloth    map[string]string
}
