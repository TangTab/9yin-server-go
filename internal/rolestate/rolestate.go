package rolestate

// Package rolestate 建号初始状态：类型 + XML 资产 + 构建器。
// nx_roles.role_state_json 的 JSON 投影；fssolostore 持久化与
// entergen 进场生成共用本包单一事实源。
//
// 数据源（2026-11-26 起 res 层数据源，散文件 > 高层 rep > 低层 rep；
// 开发测试用 testdata 散文件直接改，部署入 rep 包）：
//   - ini\CreateRole\RoleBaseProp.xml  官方口径五维/资源初值/NewbieSkill/
//     InitTask（ID = 出生地×10 + 性别；行 Scene=出生地场景——首登一律
//     副本 GuideScene，见 BuildRoleState）
//   - location.ini                     出生点坐标（BornCJ/ChushengCJ/
//     ReliveCJ 全节；副本首登锚=BornCJ000100）
//   - ini\selectbook\books.ini         剧本表（客户端权威抄录：book →
//     BornName 出生地节；建号.pcapng 实证 op05 外观序列携带 book2）
//   - roledata/StarterSet.xml          starter 授予集（b-line 常量提取，
//     tools/gen_starter_set.py 生成：25 武学/18+51 轻功/任务门/204 采集/6 内功；
//     rep 层无对应物，仍 embed）
//
// 数值权威 = 客户端资源 ini（wuxuelevelinfo/neigong/skill_new）；本表为
// 无资源目录时的建号兜底口径（与 b-line newPlayerProgress 同源）。

import (
	"bytes"
	"embed"
	"encoding/base64"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/mpq/res"
)

//go:embed roledata/StarterSet.xml
var roledataFS embed.FS

// RoleState 建号初始状态（JSON 落 nx_roles.role_state_json）。
// Phase 4 进场原生生成（entergen）从本状态取值。
type RoleState struct {
	Sex        int        `json:"sex"`
	Scene      string     `json:"scene"`                // 场景 config（ini\scene\born03_YanYuZhuang）
	Resource   string     `json:"resource"`             // 场景 resource（born03）
	Appearance []string   `json:"appearance,omitempty"` // 建角自定义外观串（save_para1 逗号拆；[1]photo [2]face(捏脸二进制) [4]hair——渲染自定义数据）
	Position   [4]float64 `json:"position"`             // x,y,z,orient（location.ini 方言）
	Str        int        `json:"str"`
	Dex        int        `json:"dex"`
	Ing        int        `json:"ing"`
	Spi        int        `json:"spi"`
	Sta        int        `json:"sta"`
	HP         int        `json:"hp"`
	MP         int        `json:"mp"`
	SP         int        `json:"sp"`
	// CurHP/CurMP 当前血/蓝（fssoloworld 战斗会话态存档写回；0＝未持久化
	// 按满值处理——旧档兼容）。HP/MP 是上限基数（RoleBaseProp 白板），
	// 内功 MaxHPAdd/MaxMPAdd 另行叠加（上限=基数+Add）。
	CurHP              int            `json:"curHP,omitempty"`
	CurMP              int            `json:"curMP,omitempty"`
	Parry              int            `json:"parry"`
	NewbieSkill        uint32         `json:"newbieSkill"`
	InitTask           uint32         `json:"initTask"`
	BaishiTask         uint32         `json:"baishiTask"`
	Skills             []StarterSkill `json:"skills"`
	QingGongCategories []string       `json:"qinggongCategories"`
	QingGongSkills     []string       `json:"qinggongSkills"`
	TaskAccepted       []uint32       `json:"taskAccepted"`
	TaskCompleted      []uint32       `json:"taskCompleted"`
	CollectSkills      []string       `json:"collectSkills"`
	NeiGong            []NeiGongBook  `json:"neigong"`
	CurNeiGong         string         `json:"curNeiGong"`
	// Buffs 身上在效的 buff（属性面板的来源之一，设计书 §4.3；fssoloworld
	// combatbuff.go 维护）。存档里只留 OffLineClear=0 的（跨登录保留，裁决 Q3）。
	Buffs []ActiveBuff `json:"buffs,omitempty"`
	// JingMai 已开通经脉（View45 行；再战江湖建号官服十六脉全集，建号-04
	// 抓包 26.748s 簇逐行定版）。空＝未开（待选态/初出茅庐未到）。
	JingMai []Meridian `json:"jingmai,omitempty"`
	// JingMaiState 经脉系统的玩家状态（修炼位 / 穴位 / 激活 / 真气 / 珍宝记录；
	// 规则在 internal/jingmai）。**开通 ≠ 激活**：只有激活的经脉给属性。
	JingMaiState JingMaiState `json:"jingMaiState,omitempty"`
	FacultySeed  int64        `json:"facultySeed"`
	// 货币三币（0x10 属性按名寻址下发，各一帧 Int64 单属性——2433 线
	// currenciesUpdate 口径）：碎银 CapitalType1（商店购销/任务奖励）、
	// 官银 CapitalType2（任务奖励 prize_base[1]）、黄金 CapitalType0
	//（235 潜能赎回的支付币）。
	Money          int64 `json:"money,omitempty"`          // 碎银（CapitalType1）
	OfficialSilver int64 `json:"officialSilver,omitempty"` // 官银（CapitalType2）
	Gold           int64 `json:"gold,omitempty"`           // 黄金（CapitalType0）
	// LiveGrooves 历练累计（玩家属性 LiveGroove_1..5，下标 1..5；任务完成
	// 奖励 prize_base 的 LiveGroove/LiveGrooveCount 累加进来；内修历练层
	// 100s 步进累积/转化也写这里，槽上限 999000 毫）。0＝无。
	LiveGrooves [6]int32 `json:"liveGrooves"`
	// ---- 修炼/内修域（C2S 1006/235 族；fssoloworld/faculty.go）----
	FacultyName        string    `json:"facultyName,omitempty"`        // 所选修炼武学（内修书或招式；招式见 fssoloworld/facultyskill.go）
	FacultyState       int32     `json:"facultyState,omitempty"`       // 0 空闲 / 2 转换中
	FacultyStyle       int32     `json:"facultyStyle,omitempty"`       // 0 未在修 / 1 普通内修 / 2 演武
	FacultyFillSpeed   int32     `json:"facultyFillSpeed,omitempty"`   // 每分钟修炼度（普通内修进行中＝曲线表速度 ng_* 172；否则 0）
	Faculty            int32     `json:"faculty"`                      // 修为余额（Faculty 属性）
	HoldFaculty        int32     `json:"holdFaculty,omitempty"`        // 潜能修为（235 黄金赎回，支付币=黄金 CapitalType0）
	LiveSpeedPower     int32     `json:"liveSpeedPower,omitempty"`     // 历练转化速度加成 %
	FacultyLastAdvance time.Time `json:"facultyLastAdvance,omitempty"` // 整分钟结算余数
	// CurPlace 风水宝地位号（玩家属性 CurPlaceList 的值：0 无 / 1 山 / 2 水 / 3 洞 / 4 林 / 5 雪 /
	// 6 市；fssoloworld/place.go）。只在普通内修开始、整分钟结算到期、进场满一分钟这三个时点
	// 重算，其余时候带着旧值（官服帧口径）。
	CurPlace      int32     `json:"curPlace,omitempty"`
	LivepointLast time.Time `json:"livepointLast,omitempty"` // 100s 步进余数
	// 演武当日已耗碎银（玩家属性 ActCostSuiYin，文）与所属日期（2006-01-02）：
	// 日期不是今天即清零（facultyact.go；演武窗悬浮提示的「今日可用余额」）。
	ActCostSuiYin int32  `json:"actCostSuiYin,omitempty"`
	ActCostDay    string `json:"actCostDay,omitempty"`
	// Reputes 声望记录（Repute_Record 行：名称、数值；任务完成奖励累加）。
	Reputes []Repute `json:"reputes,omitempty"`
	// ---- 大轻功域（C2S 216/217 族；fssoloworld/qinggong.go）----
	// QingGongLevel 已学实例 → 当前层（缺行＝目录初始层；升级玩法未建，
	// 只下发不升级）。
	QingGongLevel map[string]int32 `json:"qinggongLevel,omitempty"`
	// QingGongFill 已学轻功实例 → 本层已积修炼度（View46 行 CurFillValue；主修炼位
	// 选了轻功时的普通内修 / 丹药灌注写，升层归零——fssoloworld/facultytarget.go）。
	// 缺行 0；层需求按 wuxuelevelinfo 现算，不落档。
	QingGongFill map[string]int32 `json:"qinggongFill,omitempty"`
	// QingGongMaxLevel 已学轻功实例 → 修炼上限（View46 行 MaxLevel；轻功页书逐页抬：
	// 通天步法 01 学会＝上限 1、02 抬到 2…——fssoloworld/itemuse.go）。缺行＝目录静态
	// 满层（老档、GM / 非页书学会的）。
	QingGongMaxLevel map[string]int32 `json:"qinggongMaxLevel,omitempty"`
	// QingGongActive 当前激活的大轻功实例（ActiveQGSkillRec 行 2；空＝未激活）。
	QingGongActive string `json:"qinggongActive,omitempty"`
	// YufengValidUntil 御风神水的按天有效期绝对到期（ms 纪元；0＝未启动）。
	// 首次使用启动；过期后再用 → 扣件拒绝（fssoloworld/yufeng.go）。
	YufengValidUntil int64 `json:"yufengValidUntil,omitempty"`

	// ---- 自定义配置域（fork 客户端本地不落盘，登录全靠服务端回推；
	// 参考端 cmd/protocol-probe custom_config.go/shortcut_records.go 同源
	// 规则，随 0x04 存档链持久化到 role_state_json）----

	// Customizing C2S 107 引擎个性配置整串（S2C 705 回推）。二进制串
	// （字节值即配置项取值，含 ≥0x80）——必须走 BinaryString：普通
	// string 经 encoding/json 会被清洗成合法 UTF-8，高字节全换成 U+FFFD，
	// 回推客户端即画面配置错位（2026-11-23 重登卡顿根因）。
	Customizing BinaryString `json:"customizing,omitempty"`
	// Keybind/1/2 键位主串与方案一/二（C2S 195 scheme 0/1/2 → 属性
	// 198/199/200 type7；0x10 单属性帧带尾空格、705 不涉）。
	Keybind  string `json:"keybind,omitempty"`
	Keybind1 string `json:"keybind1,omitempty"`
	Keybind2 string `json:"keybind2,omitempty"`
	// OperateMode 操作模式（C2S 99 → 属性 223；0=3D WASD/1=2.5D 点击）。
	// Set 区分「从未设置」（不下发，客户端保持本地默认）与显式 0。
	OperateMode    int32 `json:"operateMode,omitempty"`
	OperateModeSet bool  `json:"operateModeSet,omitempty"`
	// NeiGongBind 内功栏绑定串（C2S 199 → 属性 201；25 格 "v;"+尾分号）。
	NeiGongBind string `json:"neiGongBind,omitempty"`
	// Shortcuts 快捷栏基线（C2S 200/201 编辑 → shortcut_rec 0x11 行重放）。
	// 建号时由 StarterSet 的 ShortcutPos 预置（Set=false 的未编辑基线）；
	// Set=true 即玩家已编辑（空表也是基线）。打坐调息条目由再战江湖
	// 跳线追加（guideSkipFrames），不走建号合成。
	Shortcuts    []ShortcutRow `json:"shortcuts,omitempty"`
	ShortcutsSet bool          `json:"shortcutsSet,omitempty"`

	// ---- 进度域（进场下发、随 0x04 存档链持久化的玩家级累积）----

	// OpenMaps 开图位图（24×u32=768 场景位；scenes.ini 全局段号 i*32+j）。
	// nil=无档（首登回落外服基线位图）；进场叠加当前场景位后回写——
	// 2433 线无玩家级开图持久化（基线+当前场景每次重派生），本仓自建。
	OpenMaps []uint32 `json:"openMaps,omitempty"`

	// TaskTracks 流程接取的任务（NPC 任务链接取/步骤推进/提交受理维护）：
	// 接取时刻、追踪标志、当前步序与各步进度。区别于建号种子的
	// TaskAccepted / TaskCompleted 功能门行——那些不代表玩家接过任务。
	// 客户端追踪栏只显示追踪标志为 1 的已接行，目标行（Task_Record）也
	// 只给这些任务下发（官服引导抓包方言；见 tasktrack.go）。
	TaskTracks []TaskTrack `json:"taskTracks,omitempty"`
	// TaskRounds 可重复任务的轮次记录（任务号 → 上次接取时刻、当日次数）；没接过可重复
	// 任务的档没有。见 rolestate/taskround.go。
	TaskRounds map[uint32]TaskRound `json:"taskRounds,omitempty"`

	// GameStep 新手引导阶段（客户端 SwitchManager 主步：官服登录 m414
	// ["gamestep", 主步, 5]，新手副本黑幕「初出茅庐／再战江湖」点选后 C2S
	// m972 回传同一值）：0＝未定；4＝初出茅庐（单机引导）；5＝再战江湖
	// （跳过引导、直接入江湖）。旧档缺省 0——只有身在新手副本且引导链
	// 未开始的角色才处于待选态（fssoloworld/guide.go）。
	GameStep int `json:"gameStep,omitempty"`
	// HelpStepID 新手帮助步骤链（freshmanhelp.ini 节名：客户端 C2S m950 上报
	// 下一步，服务端回写同名属性）。空＝未入链（档案取外服常量）。
	HelpStepID string `json:"helpStepID,omitempty"`
	// OperateGuideShown 操作模式引导（S2C m704：九阴特色／传统 3D 模式提示
	// 窗）已发过——每角色一次。初出茅庐线在开场剧情演出（引导链根接取
	// 影像）结束时发，再战江湖线在落到出生地后的第一次就绪收尾发
	//（fssoloworld/guide.go npcOperateModeGuide）。
	OperateGuideShown bool `json:"operateGuideShown,omitempty"`
	// TriggerFired 已触发过的单发触发器 ID（fssoloworld/trigger.go：once 触发器
	// 每角色一次，行为链全部成功才记；空＝没触发过）。
	TriggerFired []string `json:"triggerFired,omitempty"`
	// RelivePositon 复活点串（"<场景>,<x>,<y>,<z>,<朝向>,<键>"；跳过引导
	// 进江湖时落到鸡鸣驿）。空＝未设（档案取外服常量）。
	RelivePositon string `json:"relivePositon,omitempty"`
	// GuideFinished 新手引导已办结（初出茅庐线引导链尾交掉那一刻置位；
	// fssoloworld/guideexit.go）。之后人还留在新手副本＝收尾影像在播 / 出图
	// 在途 / 断线重登——就绪收尾据此补办出图（按出生地发回家任务与车夫任务、
	// 切进出生地）。建号种子里链尾本来就是完成位，「1346 已交」分不出引导
	// 做没做完，所以单独记。
	GuideFinished bool `json:"guideFinished,omitempty"`

	// ---- 离线江湖域（offline.go；设计书 docs/combat/离线系统模型设计书）----

	// Offline 离线江湖档（离线化身、打工累积、周期行、交互记录、离线修炼、
	// 绑票）。nil＝没进过离线江湖（老档兼容）。
	Offline *OfflineState `json:"offline,omitempty"`

	// ---- 副本域（fssoloworld/clonerecord.go；设计书 §6.4）----

	// CloneRecs 检查点行（clone_rec_save 记录行源；每个（配置, 难度）一行，
	// 通关或 C2S 131 重置删行）。
	CloneRecs []CloneRec `json:"cloneRecs,omitempty"`
	// CloneDailyDay 每日次数的日键（yyyy-mm-dd，05:00 翻日＝cloneaward_reset
	// [Base] ResetTime=5,0）；CloneDailyUsed「配置|难度」→ 当日新开次数
	//（新开＝没有同配置同难度的检查点；上限缺省 3）。续打不扣。
	CloneDailyDay  string         `json:"cloneDailyDay,omitempty"`
	CloneDailyUsed map[string]int `json:"cloneDailyUsed,omitempty"`
	// CloneResetCount 已用重置次数（玩家属性 ResetCount；客户端显示
	// 7-它）。周清零的周界时刻未核——先不做自动清零，GM 可清。
	CloneResetCount int `json:"cloneResetCount,omitempty"`
	// CloneChallenges 148 clone_challenge_success_rec 行源（每配置一行，
	// 通关 Count+1；官服暮色抓包 §五）。
	CloneChallenges []CloneChallenge `json:"cloneChallenges,omitempty"`
	// ClonePassLevels 149 clone_success_level_rec 行源（每配置一行、四个
	// 难度各计成功次数；通关对应档 +1）。
	ClonePassLevels []CloneSuccessLevel `json:"clonePassLevels,omitempty"`

	// ---- 九阴志·武学来历（fssoloworld/wuxuenote.go；note_wuxue_rec 记录行的行源）----

	// WuxueNotes 学会武学时记的来历行，行序＝学会序（客户端行号即下标：登录整块
	// 下发、学会时追加）。官服 2026-12-01 初始账号登陆-任务-入门3 抓包定版。
	WuxueNotes []WuxueNote `json:"wuxueNotes,omitempty"`

	// ---- 建号剧本与出生地（2026-11-26 官服建号.pcapng 定版：建号首登一律
	// 新手副本 GuideScene，引导完成/再战江湖后按剧本落出生地）----

	// Book 建号剧本 key（book1..book8；客户端 ini\selectbook\books.ini →
	// BornName 出生地节）。rolePara f26 下发；空＝旧档（回落 DefaultBook）。
	Book string `json:"book,omitempty"`
	// BirthSection 出生地节名（ChushengCJ000002 等；rolePara f24 官服口径
	// 下发的就是节名——非场景中文名）。空＝旧档（回落烟雨庄节）。
	BirthSection string `json:"birthSection,omitempty"`
	// BirthScene/BirthResource/BirthPosition 出生地落点（引导完成/再战
	// 江湖 transferPlayer 的目的地）。空＝旧档（同上回落）。
	BirthScene    string     `json:"birthScene,omitempty"`
	BirthResource string     `json:"birthResource,omitempty"`
	BirthPosition [4]float64 `json:"birthPosition,omitempty"`

	// ---- 物品域（2433 线 bagRow/equipRow 口径建模；下发帧/C2S 操作链
	// （30 移动穿戴/31 使用/34 丢弃/36 整理）后续接入）----

	BagItems   []BagItem   `json:"bagItems,omitempty"`   // 背包行（分类页 slot 1..90）
	BagAnchors []BagAnchor `json:"bagAnchors,omitempty"` // 背包扩容锚点（扩展页行；script=Bag 扩容包使用/拖入）
	Equips     []EquipItem `json:"equips,omitempty"`     // 装备行（纸娃娃 View1 槽位 1..52）
	// EquipsSeeded 初始布衣种子闸（omitempty 下「功能上线前旧档」与
	//「玩家主动全脱」的 Equips 都缺席——建号/补建置位一次，此后全脱
	// 不再复穿）。
	EquipsSeeded bool `json:"equipsSeeded,omitempty"`
	// RoleUID 角色唯一 ID（存档 meta.UID，建号时记）——物品实例 UID 的前缀
	//（NewItemUID）；旧档没有，从已有物品的 UID 前缀回落。
	RoleUID string `json:"roleUID,omitempty"`

	// ---- 邮件域（2433 线 letterEntry/Java Letter 精简口径；行帧=记录表
	// RecvLetterRec 0x11 行，entergen/mailrecords.go 编码）----

	Letters []Letter `json:"letters,omitempty"` // 收件箱（GM 发信/读信/领附件维护）

	// ---- 头衔域（fssoloworld/title.go：C2S 295 佩戴/卸下；行帧=title_rec
	// 0x11，佩戴位=TitleID 属性 362。目录分类在 internal/titledata）----

	Titles  []TitleRow `json:"titles,omitempty"`  // 已拥有称号（行序=下发行序）
	TitleID int32      `json:"titleID,omitempty"` // 当前佩戴；0=未佩戴

	// ---- 身份（Origin）域（fssoloworld/origin.go：C2S 700/701/702/705/
	// 706/784；位图四表 Origin_Active/Notify/Completed/Prized。数据面在
	// internal/origindata）----

	OriginActivated []int32 `json:"originActivated,omitempty"` // 已激活（激活条件满足；originrule.go）
	OriginGotten    []int32 `json:"originGotten,omitempty"`    // 已领取身份（705）
	OriginPrized    []int32 `json:"originPrized,omitempty"`    // 已领奖（702 去重键）
	OriginShowID    int32   `json:"originShowID,omitempty"`    // 展示中身份（701）
	OriginNotified  []int32 `json:"originNotified,omitempty"`  // 已通知可领取（706；Origin_Notify 位图）

	// ---- 兵录域（fssoloworld/binglu.go：击杀累计 / C2S 943 扩上限；行帧 =
	// binglu_rank_rec 三列 u16，entergen/binglurec.go 编码；规则面在
	// internal/bingludata）----

	// BingLu 兵录行（下标＝兵器类型行号，稠密 0..11；len 不足的行按全零）。
	// nil＝无档——初始号官服帧即 12 行全 0。
	BingLu []BingLuRow `json:"bingLu,omitempty"`

	// TreasureClaims 「火浣台兑换宝物」NPC 带冷却兑换行的下次可领时刻（unix 秒；行键
	// ＝optiontalk 子页 MenuID，如免费领取青铜墨玉璜 24h 一次；fssoloworld/treasureentry.go）。
	TreasureClaims map[string]int64 `json:"treasureClaims,omitempty"`
	// ShowEquipType 人物面板的显示档位（C2S 61 选择）：0 江湖装（真实装备）/ 1 身份装 /
	// 2 时装。0x0D 与外观 0x10 都发；非 0 时物化帧也带（fssoloworld/attire.go）。
	ShowEquipType int32 `json:"showEquipType,omitempty"`
	// PKMode 攻击模式（C2S 291 切换，fssoloworld/pkmode.go；客户端 share__pk_define：1 和平 /
	// 2 江湖——3 阵营 / 4 戕屠是按场景 / 状态自动切的，不收客户端上行）。0＝没设过＝和平；
	// 自己的 0x0D 与旁观者建档都按它发。PKProtect 攻击保护的勾选（C2S 293 [项, 勾]）：第 k 位
	// ＝第 k 项（1 帮会 2 门派 3 阵营 4 好友 5 良民 6 群攻 7 联盟 8 同势 9 中立 10 同服），
	// 只进自己的 0x0D（官服旁观者建档从不带 IsProtect*）。
	PKMode    byte   `json:"pkMode,omitempty"`
	PKProtect uint16 `json:"pkProtect,omitempty"`
	// FreshManSettled 新手保护规则已结算（freshman.go：坐忘功十一层 / 其它内功五层才脱离保护，
	// 保护中切不了江湖）。建号即置；规则上线前的旧档由存储服在取档时打 FreshManBoost 标，世界服
	// 装载时一次性结算（内功抬到达标）后置位。没结算、也没被打标的档不设门。
	FreshManSettled bool `json:"freshmanSettled,omitempty"`
	// FreshManBoost 待结算标：存储服取档时给没有 FreshManSettled 的旧档打上并回写，世界服装载
	// 时消费（freshManLoginPrepare）——消费即清。
	FreshManBoost bool `json:"freshmanBoost,omitempty"`
	// FreshManLeft 学过生活职业（单向标，AddLifeJob 置）：学第一门即脱离新手保护，之后放弃
	// 职业也不回来（拜师确认文案 ui_sh_xsbh_01「在学习此生活职业后将脱离新手保护」）——
	// 不另记这个标的话，放弃到一门不剩保护就复活，人还站在江湖模式里。
	FreshManLeft bool `json:"freshmanLeft,omitempty"`
	// Cards 风物志：Collected 已收集的卡号（持有卡牌道具即收集；CardRec 位图）、Equipped
	// 穿戴中的卡号（按穿戴序；同部位后者覆盖前者；UseCardRec 一行一张）。
	Cards Cards `json:"cards,omitempty"`
	// Fashion 身份装 / 时装：Suits 已激活的整套服装（equipment.ini 节名，FashionSuitRec 一行
	// 一套；客户端 IsFashionSuitActived 的数据源）。穿戴是真实栏位件（装备槽 16–19 /
	// 40–43），不在这里另记。
	Fashion Fashion `json:"fashion,omitempty"`
	// Mounts 已激活的新坐骑（NewRideRec 行；按坐骑号升序＝行序。时效结算与
	// 骑乘会话态在 fssoloworld/mount.go；设计书 §五）。
	Mounts []OwnedMount `json:"mounts,omitempty"`
	// Vip 名俊 / 精修（vip_info_rec 两行的数据源；fssoloworld/vip.go）。下标＝
	// VIP 型（1 江湖名俊 / 2 少侠精修），见 vip.go。旧档缺键＝非 VIP；全零不落盘
	//（omitzero——结构体 / 定长数组上 omitempty 不起作用）。
	Vip Vip `json:"vip,omitzero"`
	// AttireSuits 梳妆阁套装槽（记录表 blend_collect_suit 四行的数据源：
	// "图纸cfg,图纸cfg,…"，空串＝空槽；精修功能，fssoloworld/attire.go）。
	AttireSuits [4]string `json:"attireSuits,omitzero"`
	// AttireCollected 梳妆阁已收藏的图纸（记录表 blend_collect_rec 的 OWNNUM 列：图纸
	// ConfigID → 收藏件数；没有的图纸＝未收藏）。右键图纸收藏（C2S 685 / msg31）累加；
	// 拓印得的图纸道具先收藏才入账（fssoloworld/attirecollect.go）。
	AttireCollected map[string]int32 `json:"attireCollected,omitempty"`
	// AttireCollectStrict 梳妆阁图纸收藏按存档记账（AttireCollected 件数 > 0 才算收藏）；
	// 建号打标（BuildRoleState）。缺省＝存量号：12-16 之前全解锁、收过什么无从得知，本性别
	// 图纸一律视为已收藏（AttireOwned）。
	AttireCollectStrict bool `json:"attireCollectStrict,omitempty"`
	// Body 小体格（fssoloworld/bodysize.go）：体型 / 体型值与小体格期间收起的成人
	// 装备。零值＝没吃过体型药（按性别取常服体型）。全零不落盘。
	Body BodyState `json:"body,omitzero"`
	// Life 生活职业（fssoloworld/lifejob.go：拜师 / 升级 / 放弃 / 采集熟练度；行帧＝
	// job_rec 九列，体力属性 Ene / MaxEne）。零值＝没学过。见 rolestate/life.go。
	Life LifeState `json:"life,omitzero"`
	// WuJi 武技面板（fssoloworld/wuji.go：解锁格 / 穿戴 / 激活；C2S 150 子令
	// 21–28、S2C 435）。零值＝没开过面板。见 rolestate/wuji.go。
	WuJi WuJiState `json:"wuji,omitzero"`
	// School 门派（fssoloworld/school.go：拜师 / 叛出；表在 internal/schooldata）：玩家
	// 属性 School / Force / NewSchool / LastSchool / LeaveSchoolType 的数据源。零值＝
	// 无门派。见 rolestate/school.go。
	School SchoolState `json:"school,omitzero"`
}

// BodyState 小体格存档面（share/rule/body_item.ini 的体型药改的就是它）。
type BodyState struct {
	// Type 体型：1 女 / 2 男（常服）、3 萝莉 / 4 正太、5 御姐 / 6 壮汉；0＝没设过。
	Type int32 `json:"type,omitempty"`
	// Size 体型值：≤0，越小越小（下限 -100）；维持体型的药每吃一颗减 Add。
	Size int32 `json:"size,omitempty"`
	// Stash 小体格期间从身体四槽收起的成人装备（原槽位随行保留；恢复常服时穿回）。
	Stash []EquipItem `json:"stash,omitempty"`
}

// EffectiveBodyType 此刻生效的体型号：存档体型合法（1–6 且与性别同奇偶——女奇
// 男偶）就用它，否则按性别取常服体型（男 2 / 女 1）。
func (b BodyState) EffectiveBodyType(sex int) int32 {
	parity := int32(0) // 男（sex=1）配偶数号
	if sex == 2 {
		parity = 1 // 女配奇数号
	}
	if b.Type >= 1 && b.Type <= 6 && b.Type%2 == parity {
		return b.Type
	}
	if sex == 2 {
		return 1
	}
	return 2
}

// AttireSuitCount 梳妆阁套装槽数（记录表 blend_collect_suit 恒推四行）。
const AttireSuitCount = 4

// Cards 风物志收集与穿戴。
type Cards struct {
	Collected []int32 `json:"collected,omitempty"`
	Equipped  []int32 `json:"equipped,omitempty"`
}

// Fashion 身份装 / 时装的激活集。
type Fashion struct {
	Suits []string `json:"suits,omitempty"`
}

// BingLuRow 一行兵录（binglu_rank_rec 三列 u16）：等级 / 进度 / 上限。
// Max=0＝未扩充（客户端回落 BingLuBaseInfo.ini 的 MaxLevel），非 0＝
// BingLuExpandInfo.ini 扩充后的上限。
type BingLuRow struct {
	Level int `json:"level"`
	Fill  int `json:"fill"`
	Max   int `json:"max,omitempty"`
}

// Letter 一封邮件（2433 线 letterEntry 同源）：Serial 是读信(353)/领附件
// (359)回执键；Type 101=系统邮件（LETTER_SYSTEM_POST_USER，101..199 客户端
// 归系统页签，发件人空串显示「系统邮件」）；Gold/Silver 官方方言是数字
// 窄串；Appendix 为附件 XML（AppendixXML 格式，领取后清空置已读）。
type Letter struct {
	Serial    string `json:"serial"`
	Type      int32  `json:"type"`
	Sender    string `json:"sender,omitempty"`
	SenderUID string `json:"senderUID,omitempty"`
	Title     string `json:"title"`
	Content   string `json:"content"`
	Gold      string `json:"gold,omitempty"`
	Silver    string `json:"silver,omitempty"`
	Appendix  string `json:"appendix,omitempty"`
	DateUnix  int64  `json:"dateUnix"`
	Read      bool   `json:"read,omitempty"`
}

// Repute 一条声望记录（Repute_Record 行：名称、数值、标志）。
type Repute struct {
	Name  string `json:"name"`
	Count int32  `json:"count"`
	// Flag 行的标志列：只对新加行有意义（任务完成奖励 1、再战江湖跳过引导
	// 奖励 2）；累加已有行只写数值格，标志不动。旧档无此键＝0。
	Flag int32 `json:"flag,omitempty"`
}

// CloneRec 一条副本检查点（clone_rec_save 一行；官服列口径＝SourceID /
// 实例 ID / 32 位键 / 进入时刻 FILETIME 毫秒 / 0 / 空 / 难度——暮色抓包 §五；
// c2/c5 推行时现算，其余落档）。
type CloneRec struct {
	SceneID  int    `json:"sceneID"`          // scenes.ini 首节号（客户端反查配置串）
	Config   string `json:"config"`           // ini\scene\cloneXXX（服务端权威键）
	Level    int    `json:"level"`            // 难度 1..4
	Progress int    `json:"progress"`         // 已通关关数（续打初值）
	EnterAt  int64  `json:"enterAt"`          // 进入时刻（Unix 秒；7 天过期＝A5）
	Source   int    `json:"source,omitempty"` // 0x0B/147 c0 的 SourceID（scenes.ini 难度变体节号；建行时定格）
	InstID   int    `json:"instID,omitempty"` // 0x0B/147 c1 的 ID（实例序 2000+实例号；行帧推送时定格）
}

// CloneChallenge 148 clone_challenge_success_rec 一行：配置串 / 成功次数 /
// 附加值（官服 clone003 行 215→216、9501；附加值语义未知，存档原样回放）。
type CloneChallenge struct {
	Config string `json:"config"`
	Count  int    `json:"count"`
	Aux    int    `json:"aux,omitempty"`
}

// CloneSuccessLevel 149 clone_success_level_rec 一行：配置串 + 各难度成功
// 次数（下标 0..3＝难度 1..4；官服难度 3 → 第 3 列 42→43）。
type CloneSuccessLevel struct {
	Config string `json:"config"`
	Levels [4]int `json:"levels"`
}

// WuxueNote 九阴志「武学来历」一行（note_wuxue_rec，官方表头六列 [i32,i32,串,串,i32,串]）：
// 日期 yyyymmdd、当日秒、场景路径（ini\scene\…）、区域名（官服按玩家所在区域给，
// 可为空；本服未取区域数据，恒空）、类别（1 内功 / 2 招式 / 3 轻功）、武学 ConfigID。
type WuxueNote struct {
	Day   int32  `json:"day"`
	Time  int32  `json:"time"`
	Scene string `json:"scene,omitempty"`
	Area  string `json:"area,omitempty"`
	Kind  int32  `json:"kind"`
	Name  string `json:"name"`
}

// TitleRow 一条已拥有称号（official2433 title_rec 三列 [i32,u8,i64] 的服务端
// 面：ID/分类/到期）。Type 存档冗余自目录（internal/titledata；目录后续增删
// 不影响老存档行帧）；ExpireMs=0 永久，否则到期 unix 毫秒（登录核销）。
type TitleRow struct {
	ID       int32 `json:"id"`
	Type     int32 `json:"type,omitempty"`     // 1=江湖 2=门派 3=生活 4=临时 5..8 其它
	ExpireMs int64 `json:"expireMs,omitempty"` // 0=永久
}

// BagItem 背包行（2433 线 bagRow 精简口径）：ViewID 分类页 1 道具/2 装备/
// 3 材料/4 任务；Amount 堆叠数（客户端按 ConfigID 聚合显示）；Seq 行身份
// （跨表移动携带）、UID 实例稳定身份（获取时生成，NewItemUID）。
type BagItem struct {
	Slot      int    `json:"slot"`
	ConfigID  string `json:"configID"`
	ItemType  int    `json:"itemType,omitempty"`
	Amount    int    `json:"amount,omitempty"`
	ViewID    int    `json:"viewID,omitempty"`
	Seq       int64  `json:"seq,omitempty"`
	UID       string `json:"uid,omitempty"`
	EquipType string `json:"equipType,omitempty"` // 装备行必发真值（渲染闸）
	Photo     string `json:"photo,omitempty"`     // 图标（可缺省）
	// MaxAmount 堆叠上限（入包时取自物品模板行；0=未记——行帧回落旧口径，
	// 叠堆不设限）。
	MaxAmount int `json:"maxAmount,omitempty"`
	// PackRemain 扩容包从扩展页取下时携带的计时（0=未记——全新包计时未开始，
	// 行上 Hardiness 回落模板满额）：按天的包记**绝对到期 unix 秒**（Expires
	// 原值，下线仍在走，再放回原样归还）、按小时的包记取下时的剩余在线秒
	//（在背包里不消耗）；再次落锚从它续算，行上 Hardiness 按剩余显示。
	PackRemain int64 `json:"packRemain,omitempty"`
	// ItemTraits 实例属性面（装备系统模型设计书 §四）：品质 / 词条 / 幻化 / 耐久 /
	// 开光 / 绑定——背包行与装备行共用，穿脱时随件携带。
	ItemTraits
}

// ItemTraits 物品实例的属性面。全部可缺省：旧档没有这些键，零值＝未记（行帧回落
// 旧口径）。
type ItemTraits struct {
	// ColorLevel 品质 1–6＝木铜铁银金玉（装备模板 ColorLevel；0＝未记，行帧回落 1）。
	ColorLevel int `json:"colorLevel,omitempty"`
	// Props 词条：属性包 ID（proppack，源表序）——进属性容器，来源是该件装备。
	Props []string `json:"props,omitempty"`
	// Skills 词条：招式加成包 ID（skillpack，源表序）。
	Skills []string `json:"skills,omitempty"`
	// Skin 幻化：外观用的装备 ConfigID（空＝用自身）。
	Skin string `json:"skin,omitempty"`
	// Blend 梳妆阁图纸：绑定到这件实例的图纸 ConfigID（Tab_b_* / Tab_g_*；空＝未绑）。
	// 这件的模型与图标从此按图纸走（行帧 ReplacePack / ReplaceID）；随件穿脱、落档。
	// 与 Skin 同时有：图纸优先（图标与模型必须同源，fssoloworld/attire.go）。
	Blend string `json:"blend,omitempty"`
	// Hardiness / MaxHardiness 耐久（0＝未记，行帧回落 100）。
	Hardiness    int `json:"hardiness,omitempty"`
	MaxHardiness int `json:"maxHardiness,omitempty"`
	// BuildCount / MaxBuildCount 开光：已开次数（0＝没开过）与次数上限（模板写死的值，没写
	// 按品质 木 / 铜 2、铁 / 银 4、金 / 玉 6）。
	BuildCount    int `json:"buildCount,omitempty"`
	MaxBuildCount int `json:"maxBuildCount,omitempty"`
	// BuildRule 开光链上当前这一步的规则号（rule/equip_prop_rule.ini 节号；新件入包时定
	// 链头，开一步往下走一步）。0＝模板不可开光 / 数据里配不出链头。
	BuildRule int `json:"buildRule,omitempty"`
	// BuildStop 被继续概率掐断：还没开满也不能再开。
	BuildStop bool `json:"buildStop,omitempty"`
	// Built 开光出来的词条，按开的顺序记 "1,<属性包>" / "2,<招式包>"（行帧 PropBuilt 的源；
	// 包本身同时记在 Props / Skills 里进属性容器）。随机词条不记在这里。
	Built []string `json:"built,omitempty"`
	// Bind 绑定状态（0 未绑定；后置玩法）。
	Bind int `json:"bind,omitempty"`
	// Level 实例等级档（0＝未记，行帧回落目录真值）；宝物精炼后写 QLV。
	Level int `json:"level,omitempty"`
	// Treasure 宝物（异宝）权威显示轨与养成态；nil＝不是宝物 / 未掷词条。
	// 指针＋omitempty：旧档没有这个键。战斗轨仍是本结构的 Props / Skills。
	Treasure *TreasureState `json:"treasure,omitempty"`
}

// TreasureState 宝物实例的权威态（异宝系统，自参考服 9yin-go-server2 移植）。
// RandomPropRec / RandomSkillRec 记录行的数据源：ID 是 propstore.ini /
// skillstore.ini 的节号（不是 proppack / skillpack id——客户端按节号渲染文案）。
type TreasureState struct {
	// RandomProps 属性行（RandomPropRec，源表序）：ID=propstore 节号，Value=显示数值。
	RandomProps []TreasureProp `json:"randomProps,omitempty"`
	// RandomSkills 招式行（RandomSkillRec，源表序）：ID=skillstore 节号；SkillID
	// 必须为 0（非 0 整行被客户端 tooltip 跳过）；TaoLuType 0=主套路、>0=副套路槽号。
	RandomSkills []TreasureSkill `json:"randomSkills,omitempty"`
	// Temp 预览行（TempTersureRec）：会话级，不落盘（视图重建时随记录行重发）。
	Temp []TreasureTemp `json:"-"`
	// SecondTaoLuCounts / SecondTaoLuActive / SecondTaoLuDisabled 副套路已开槽数 /
	// 当前激活槽（0=未激活）/ 封存标记。
	SecondTaoLuCounts   int32 `json:"secondCounts,omitempty"`
	SecondTaoLuActive   int32 `json:"secondActive,omitempty"`
	SecondTaoLuDisabled int32 `json:"secondDisabled,omitempty"`
	// TersureLevel 精炼进程档（sdupgradetersure.ini Step）；TersureReqLevel 精炼后
	// 实力限制（ReqLevel）——客户端 tooltip「实力限制」行读它。
	TersureLevel    int32 `json:"tersureLevel,omitempty"`
	TersureReqLevel int32 `json:"tersureReqLevel,omitempty"`
	// TersureTaoLuValue 套路值（技能洗炼每消耗一个火浣台 +1，套路指定消耗）。
	TersureTaoLuValue int32 `json:"taoluValue,omitempty"`
	// TaoluID 主套路名（第一条主套路招式行所在套路的 ConfigID；视图属性 TaoLuID）、
	// Star 稀有度（视图属性 CurGrandPropCounts，副套路费用的分档键）——两者都由
	// 权威行派生，treasure.SyncCombat 每次改动后重算。
	TaoluID string `json:"taoluId,omitempty"`
	Star    int32  `json:"star,omitempty"`
}

// TreasureProp 一条 RandomPropRec 属性行。Lock/Flag/ReviseLevel/RevisePower 是洗炼
// 表单的列：Lock=1 锁定（洗炼保留）、其余预留。
type TreasureProp struct {
	ID          int32   `json:"id"`
	Value       float64 `json:"value"`
	Lock        int32   `json:"lock,omitempty"`
	Flag        int32   `json:"flag,omitempty"`
	ReviseLevel int32   `json:"reviseLevel,omitempty"`
	RevisePower int32   `json:"revisePower,omitempty"`
}

// TreasureSkill 一条 RandomSkillRec 招式行。Value 是「每击伤害+N」的 N。
type TreasureSkill struct {
	ID        int32   `json:"id"`
	SkillID   int32   `json:"skillId,omitempty"`
	Value     float64 `json:"value"`
	TaoLuType int32   `json:"taoluType,omitempty"`
}

// TreasureTemp 一条 TempTersureRec 预览行：Type 1=属性、0=招式；Flag 在副套路
// 指定的招式行上是目标槽号（客户端按 col7 筛行）。
type TreasureTemp struct {
	Type        int32   `json:"type"`
	ID          int32   `json:"id"`
	Value       float64 `json:"value"`
	SkillID     int32   `json:"skillId,omitempty"`
	Flag        int32   `json:"flag,omitempty"`
	ReviseLevel int32   `json:"reviseLevel,omitempty"`
	RevisePower int32   `json:"revisePower,omitempty"`
}

// EquipItem 装备行（2433 线 equipRow 精简口径）：Slot=身体槽位（hat=1/
// cloth=3/pants=4/wrist=6/leg=7/shoes=8/weapon=22/treasure=25..29——
// equipbox.ini [EquipType] 槽位表）；实例属性面见 ItemTraits。
type EquipItem struct {
	Slot      int    `json:"slot"`
	ConfigID  string `json:"configID"`
	ItemType  int    `json:"itemType,omitempty"`
	EquipType string `json:"equipType,omitempty"`
	Seq       int64  `json:"seq,omitempty"`
	UID       string `json:"uid,omitempty"`
	ItemTraits
}

// bagSlotMax 背包分类页容量（90 格，2433 线 freeBagSlot 口径）。
const bagSlotMax = 90

// StarterEquips 初始布衣三件（官服初始号 view1 真机口径：穿着进场，
// cloth/pants/shoes (b|g)0001，ItemType 141/142/143、PhyDef 每件 +6）。
// UniqueID 官方形状 {roleUID}-001-{unix}-{序}，跨穿脱/存档稳定。
func StarterEquips(sex int, roleUID string, nowUnix int64) []EquipItem {
	suffix := "b"
	if sex == 2 {
		suffix = "g"
	}
	rows := []struct {
		slot      int
		part      string
		itemType  int
		equipType string
	}{
		{3, "cloth", 141, "Cloth"},
		{4, "pants", 142, "Pants"},
		{8, "shoes", 143, "Shoes"},
	}
	equips := make([]EquipItem, 0, len(rows))
	for i, row := range rows {
		equips = append(equips, EquipItem{
			Slot:      row.slot,
			ConfigID:  row.part + "_" + suffix + "0001",
			ItemType:  row.itemType,
			EquipType: row.equipType,
			Seq:       int64(i + 1),
			UID:       fmt.Sprintf("%s-001-%d-%04d", roleUID, nowUnix, i+1),
		})
	}
	return equips
}

// NextItemSeq 物品行身份分配（max+1，0 起步；入包/穿戴跨表移动携带）。
func (s *RoleState) NextItemSeq() int64 {
	var max int64
	for _, item := range s.BagItems {
		if item.Seq > max {
			max = item.Seq
		}
	}
	for _, item := range s.Equips {
		if item.Seq > max {
			max = item.Seq
		}
	}
	return max + 1
}

// NewItemUID 物品**获取时**生成实例唯一 ID（裁决 Q-E7）：官方形状
// {roleUID}-001-{unix}-{序}，序号取下一个行身份——每件一个、跨穿脱 / 存档稳定。
// 调用方随后把这个序号写进行身份（NextItemSeq 会给出同一个值）。RoleUID 缺席时
// 从已有物品的 UID 前缀取，再不行用 "0"。
func (s *RoleState) NewItemUID(nowUnix int64) string {
	roleUID := s.RoleUID
	if roleUID == "" {
		for _, item := range s.Equips {
			if prefix, _, found := strings.Cut(item.UID, "-"); found && prefix != "" {
				roleUID = prefix
				break
			}
		}
	}
	if roleUID == "" {
		roleUID = "0"
	}
	return fmt.Sprintf("%s-001-%d-%04d", roleUID, nowUnix, s.NextItemSeq())
}

// FreeBagSlot 分类页首个空格（1..90；全满 0）。
func (s *RoleState) FreeBagSlot(viewID int) int {
	taken := map[int]bool{}
	for _, item := range s.BagItems {
		if item.ViewID == viewID {
			taken[item.Slot] = true
		}
	}
	for slot := 1; slot <= bagSlotMax; slot++ {
		if !taken[slot] {
			return slot
		}
	}
	return 0
}

// FreeBagSlots 分类页空格数（入包容量预检用）。
func (s *RoleState) FreeBagSlots(viewID int) int {
	taken := 0
	for _, item := range s.BagItems {
		if item.ViewID == viewID && item.Slot >= 1 && item.Slot <= bagSlotMax {
			taken++
		}
	}
	return max(bagSlotMax-taken, 0)
}

// ShortcutRow shortcut_rec 一行：可见栏位索引、类型（"skill"/"item"…）
// 与 config ID（栏位索引非记录行号——客户端 C2S 201 传的也是栏位索引）。
type ShortcutRow struct {
	Index int32  `json:"index"`
	Kind  string `json:"kind"`
	ID    string `json:"id"`
}

// 建号基线不无条件合成打坐快捷键（zs_default_01 条目已随 StarterSitcrossShortcut
// 撤销）：打坐调息只在再战江湖跳线授予（fssoloworld guide.go
// guideGrantSitcross），未跳线的档以 Shortcuts 原样为准。

// StarterSkill 初始武学行（View40 技能行 + 0x28 档案技能区共用）。
type StarterSkill struct {
	ConfigID   string  `json:"configID"`
	StaticData int     `json:"staticData"`
	ItemType   int     `json:"itemType"`
	Level      int     `json:"level"`
	MaxLevel   int     `json:"maxLevel"`
	Total      int     `json:"total,omitempty"`
	PauseTime  float64 `json:"pauseTime,omitempty"`
	// Fill 本层已积修炼度（View40 行 CurFillValue；易筋丹 / 凤血丹一类灌注写，
	// 升层归零）。当前层的修炼度需求以 wuxuelevelinfo 现算，不靠上面的建号种子 Total。
	Fill int `json:"fill,omitempty"`
}

// shortcutIndexMax 栏位索引上限（fssoloworld 快捷栏编辑链同口径）。
const shortcutIndexMax = 4096

// parseShortcutPos StarterSet 的 ShortcutPos → 0 基栏位索引（ok=false
// ＝不上栏）。
//
// ShortcutPos 是 1 基栏位序号：索引 0..199＝下方数字栏 20 页×10 格
// （客户端 shortcut_game.lua：索引 = 格号 + 页×10 + 栏起始 0），200 起
// 为上方 Ctrl 栏（grid_shortcut_2）。官服新号登录 0x29 批实证
// （建号.pcapng 42.430s、建号-04 10.561s、完整引导-女 17.663s 等同构）：
//
//	[0,func,normal_attack] [1,skill,CS_jh_cqgf01]
//	[2,skill,CS_jh_cqgf04] [3,skill,CS_jh_cqgf06]
//
// 即 StarterSet 的 ShortcutPos 1..4。空/缺省＝不上栏；非整数或超出
// 1..4097 报错（内嵌资产的编写错误，建号即败好过静默不上栏）。
func parseShortcutPos(configID, raw string) (index int32, ok bool, err error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, false, nil
	}
	pos, perr := strconv.Atoi(raw)
	if perr != nil || pos < 1 || pos-1 > shortcutIndexMax {
		return 0, false, fmt.Errorf("rolestate: StarterSet.xml Skill %s: ShortcutPos %q 须为 1..%d 的整数（1 基栏位序号）",
			configID, raw, shortcutIndexMax+1)
	}
	return int32(pos - 1), true, nil
}

// normalAttackFunc 普攻快捷条目：[栏位,func,normal_attack]——客户端 shortcut_game.lua
// 对 func/normal_attack 调引擎 fight:GetNormalAttackSkillID()，按手持武器现挑普攻
// （动作集 → zs_normal_0N；暗器普攻另走 func/normal_anqi_attack）。官服新号快捷栏
// 首格就是它（建号.pcapng 42.430s [0,func,normal_attack]）。
const normalAttackFunc = "normal_attack"

// IsNormalAttackSkill 这个 ConfigID 是不是基础普攻招式（zs_normal_NN，武器普攻族）。
func IsNormalAttackSkill(configID string) bool {
	return strings.HasPrefix(configID, "zs_normal_") && len(configID) == len("zs_normal_00")
}

// NormalizeNormalAttackShortcuts 把绑死成某一招普攻（skill,zs_normal_NN）的快捷条目改成
// 普攻函数条目（func,normal_attack）：普攻要随手持武器换（用户 2026-12-03），绑死
// zs_normal_00 的格子穿什么兵器都是空手。返回改了几行。
func NormalizeNormalAttackShortcuts(rows []ShortcutRow) int {
	changed := 0
	for i := range rows {
		if rows[i].Kind == "skill" && IsNormalAttackSkill(rows[i].ID) {
			rows[i].Kind, rows[i].ID = "func", normalAttackFunc
			changed++
		}
	}
	return changed
}

// starterShortcutRows StarterSkills 行 → 快捷栏建号基线（kind "skill"、id＝ConfigID；
// 普攻招式按官服口径记 func/normal_attack；栏位升序）。栏位是行主键（编辑链同索引
// 原位替换）：两个 Skill 写同一位置即资产自相矛盾，报错。
func starterShortcutRows(skills []starterSkillXML) ([]ShortcutRow, error) {
	var rows []ShortcutRow
	for _, sk := range skills {
		index, ok, err := parseShortcutPos(sk.ConfigID, sk.ShortcutPos)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		for _, row := range rows {
			if row.Index == index {
				return nil, fmt.Errorf("rolestate: StarterSet.xml ShortcutPos %d 重复（%s 与 %s）",
					index+1, row.ID, sk.ConfigID)
			}
		}
		rows = append(rows, ShortcutRow{Index: index, Kind: "skill", ID: sk.ConfigID})
	}
	NormalizeNormalAttackShortcuts(rows)
	sort.Slice(rows, func(i, j int) bool { return rows[i].Index < rows[j].Index })
	return rows, nil
}

// ActiveBuff 身上在效的一个 buff（RoleState.Buffs；面板按 ConfigID + Level 取它的
// 两层属性包）。
type ActiveBuff struct {
	ConfigID string `json:"configID"`
	Level    int    `json:"level,omitempty"`
	// StaticData / Category buff_static 行（BufferInfo 槽串首列、m169 末位）。
	StaticData int `json:"staticData,omitempty"`
	Category   int `json:"category,omitempty"`
	// Caster 施法者名（空＝自己）。
	Caster string `json:"caster,omitempty"`
	// ExpireAt 到期时刻（Unix 毫秒；0＝持久或只剩剩余时长）。
	ExpireAt int64 `json:"expireAt,omitempty"`
	// RemainMS LifeTimeType=0 的 buff 只计在线时间：存档时换成下线那刻的剩余
	// 时长，登录重挂用它。LifeTimeType=1 计全部时间，用 ExpireAt。
	RemainMS int64 `json:"remainMS,omitempty"`
	// LifeTimeType 0 只计在线时间 / 1 计全部时间（含下线）。
	LifeTimeType int `json:"lifeTimeType,omitempty"`
	// Persistent OffLineClear=0：存档保留、登录重挂。
	Persistent bool `json:"persistent,omitempty"`
	// LuaScript 钩子脚本路径（到期 / 周期触发的 buffer_* 钩子）。
	LuaScript string `json:"luaScript,omitempty"`
	// ScriptRows 脚本挂 buff 时写进属性记录表的行（Direct/Continue/RolePropertyRec
	// 的非 HP 行：CantMove / DodgeProb…），随 buff 进面板来源（entergen.buffSource）；
	// HP 行不在这里（挂载即改 / 周期改走 combatbuff.go）。
	ScriptRows []BuffScriptRow `json:"scriptRows,omitempty"`
	// Stacks 叠层层数（逐级行 OverlayCount>0 的 buff 在身时再挂：层数累加到上限，
	// 属性包与技能参数包按层数放大；0＝不叠层）。跨登录保留的随存档回来（stance.go）。
	Stacks int `json:"stacks,omitempty"`
	// Slot 会话内分到的 BufferInfo 槽号（0＝没有；不存档，登录重挂时重分）。
	Slot int `json:"-"`
}

// BuffScriptRow 脚本写的 buff 属性行：属性名 + 直加值。
type BuffScriptRow struct {
	Prop  string  `json:"prop"`
	Value float64 `json:"value"`
}

// NeiGongBook 初始内功书（View43 行 + 修为/五维加成来源）。
type NeiGongBook struct {
	ConfigID       string `json:"configID"`
	Fill           int    `json:"fill,omitempty"` // 本层已积累修炼度（CurFillValue；修炼/演武结算写）
	StaticData     int    `json:"staticData"`
	ItemType       int    `json:"itemType"`
	Level          int    `json:"level"`
	MaxLevel       int    `json:"maxLevel"`
	Total          int    `json:"total"`
	Power          int    `json:"power"`
	MaxPower       int    `json:"maxPower"`
	BuffID         string `json:"buffID,omitempty"`
	BuffStaticData int    `json:"buffStaticData,omitempty"`
	BuffLevel      int    `json:"buffLevel,omitempty"`
	StrAdd         int    `json:"strAdd,omitempty"`
	StaAdd         int    `json:"staAdd,omitempty"`
	DexAdd         int    `json:"dexAdd,omitempty"`
	IngAdd         int    `json:"ingAdd,omitempty"`
	SpiAdd         int    `json:"spiAdd,omitempty"`
	MaxHPAdd       int    `json:"maxHPAdd,omitempty"`
	MaxMPAdd       int    `json:"maxMPAdd,omitempty"`
	MaxParryAdd    int    `json:"maxParryAdd,omitempty"`
	MinMagicDefAdd int    `json:"minMagicDefAdd,omitempty"`
	// WuXing 五行（wuxuebaseinfo nWuXing：内功 5=太极/6=阴柔/7=阳刚——
	// View43 书行与内修面板 form_wuxue_faculty 属性列的显示源；0=未取
	//（refreshNeiGongBooks 随目录补，档缺保持）。
	WuXing int `json:"wuXing,omitempty"`
	// NeiGongLevel / VarPropNo 该书当前层的 varprop 档点数与档号（View43
	// 书行 NeiGongLevel / VarPropNo；客户端引擎按书行 NeiGongLevel 取 max 当
	// 实力点数——与层数不是一回事）。0＝未取（refreshNeiGongBooks / 升层随
	// 目录补，档缺保持；书行编码回落层数 / 0）。
	NeiGongLevel int `json:"neigongLevel,omitempty"`
	VarPropNo    int `json:"varPropNo,omitempty"`
}

// starterMoney 建号碎银初值（2433 线 flag starter-silver 默认 99999 的
// 测试口径；官方建号货币基线未逆向，先对齐 fork 线便于对拍）。
const starterMoney = 99999

// Meridian 已开通经脉行（View45；官服 0x18 行属性集：ConfigID/ItemType
// 恒 1003/VarPropNo/StaticData/Level/TotalFillValue，前十三脉另带
// Quality/WuXing）。StaticData 是经脉模板行号（抓包原值）。Level 是周天，
// VarPropNo 随层（= 100000 + StaticData×1000 + Level），Total 是升下一层
// 所需真气（View45 行 TotalFillValue；有经脉目录时以目录曲线为准）。
type Meridian struct {
	ConfigID   string `json:"configID"`
	VarPropNo  int    `json:"varPropNo,omitempty"`
	StaticData int    `json:"staticData"`
	Level      int    `json:"level,omitempty"`
	Total      int    `json:"total,omitempty"`
	Quality    int    `json:"quality,omitempty"`
	WuXing     int    `json:"wuXing,omitempty"`
	// Fill 当前周天已积真气（View45 行 CurFillValue）。
	Fill int `json:"fill,omitempty"`
	// BufferID / BufferCondition / BufferLevel 该层档行的经脉 buff 位（View45
	// 行同名列，官服登录行原样下发；随层重取，镜像内功书档的 Buff 族——
	// 阴维/冲脉全档、阳维 138-180、逆脉 216 顶档才有）。
	BufferID        string `json:"bufferID,omitempty"`
	BufferCondition string `json:"bufferCondition,omitempty"`
	BufferLevel     int32  `json:"bufferLevel,omitempty"`
}

// JingMaiState 经脉系统的玩家状态（除 View45 行集以外的全部）。
type JingMaiState struct {
	// Cur / Last 当前修炼、上次修炼的经脉（玩家属性 CurJingMai / LastJingMai）。
	Cur  string `json:"cur,omitempty"`
	Last string `json:"last,omitempty"`
	// XueWei 已打通的穴位 ID（开穴序＝View44 行序）。
	XueWei []string `json:"xueWei,omitempty"`
	// XueWeiRonghui 穴位融汇段（开穴规则的 86 层行把已打通穴位升段，只升
	// 不降；跷脉第 180 层门槛要求照海/申脉融汇 >= 2 → 放行 181-225 层）。
	XueWeiRonghui map[string]int32 `json:"xueWeiRonghui,omitempty"`
	// Active 已激活的经脉（官服「激活经脉表」active_jingmai_rec 行的 ConfigID）。
	Active []string `json:"active,omitempty"`
	// ActLimit 可同时激活的经脉条数上限（玩家属性 jmActCount；官方初始 3，
	// 丹药逐级加到 9）。0＝缺省 3。
	ActLimit int32 `json:"actLimit,omitempty"`
	// PowerLevel 实力等级——每日真气配额的档（zhenqi.ini power_zhenqi）。
	PowerLevel int32 `json:"powerLevel,omitempty"`
	// ZhenQiDay 真气日计数所属日期（YYYY-MM-DD；换日清零已得与追加额度）。
	ZhenQiDay string `json:"zhenQiDay,omitempty"`
	// ZhenQiGain 今日已得真气（玩家属性 ZhenQiDayValue）。
	ZhenQiGain int64 `json:"zhenQiGain,omitempty"`
	// ZhenQiExtra 丹药追加的今日额度（ZQActValue）。
	ZhenQiExtra int64 `json:"zhenQiExtra,omitempty"`
	// ZhenQiBank 真气累积额度（ZQUnUsedValue）：今日配额用尽后动用。
	ZhenQiBank int64 `json:"zhenQiBank,omitempty"`
	// Tonics 珍宝记录（挂在各经脉行上的 plug_record 表：某属性的已获得效果）。
	Tonics []TonicRecord `json:"tonics,omitempty"`
	// WuJiSpent 已花掉的武技点（玩家属性 WuJiPoint＝MaxWuJiPoint − 本项；
	// MaxWuJiPoint＝已冲开各穴的奖励之和，由 XueWei 推导不另存）。武技面板的
	// 开格 / 学习消耗还没接，现只有 GM 能改。
	WuJiSpent int32 `json:"wuJiSpent,omitempty"`
}

// TonicRecord 一条珍宝记录（plug_record 行：属性名、当前值、珍宝 ID）。
type TonicRecord struct {
	JingMai string `json:"jingMai"`
	Prop    string `json:"prop"`
	Value   int64  `json:"value"`
	Item    string `json:"item,omitempty"`
}

// GuideMeridians 再战江湖开通的十六脉（官服建号-04.pcapng 26.748s 簇
// #468..#612 逐行照抄：slot 序＝下发序＝丹田、手三阴三阳、足三阴三阳、
// 带脉/阴阳跷维；末三脉（带脉 jm_zutaiyang_jin 与阴跷/阳跷维脉）官服行
// 无 Quality/WuXing 列）。Level 恒 1、ItemType 恒 1003（行编码器常量）。
var GuideMeridians = []Meridian{
	{ConfigID: "jm_dantian", VarPropNo: 141001, StaticData: 41, Level: 1, Total: 20100, Quality: 1, WuXing: 3},
	{ConfigID: "jm_zuyangming", VarPropNo: 111001, StaticData: 11, Level: 1, Total: 10528, Quality: 6, WuXing: 5},
	{ConfigID: "jm_zushaoyin", VarPropNo: 107001, StaticData: 7, Level: 1, Total: 10528, Quality: 3, WuXing: 3},
	{ConfigID: "jm_shoutaiyin", VarPropNo: 103001, StaticData: 3, Level: 1, Total: 10528, Quality: 2, WuXing: 1},
	{ConfigID: "jm_shoutaiyang", VarPropNo: 106001, StaticData: 6, Level: 1, Total: 10528, Quality: 6, WuXing: 4},
	{ConfigID: "jm_zutaiyin", VarPropNo: 109001, StaticData: 9, Level: 1, Total: 10528, Quality: 3, WuXing: 5},
	{ConfigID: "jm_zushaoyang", VarPropNo: 110001, StaticData: 10, Level: 1, Total: 10528, Quality: 3, WuXing: 2},
	{ConfigID: "jm_zujueyin", VarPropNo: 108001, StaticData: 8, Level: 1, Total: 10528, Quality: 3, WuXing: 2},
	{ConfigID: "jm_shoushaoyang", VarPropNo: 104001, StaticData: 4, Level: 1, Total: 10528, Quality: 2, WuXing: 7},
	{ConfigID: "jm_shouyangming", VarPropNo: 105001, StaticData: 5, Level: 1, Total: 10528, Quality: 6, WuXing: 1},
	{ConfigID: "jm_zutaiyang", VarPropNo: 112001, StaticData: 12, Level: 1, Total: 10528, Quality: 6, WuXing: 3},
	{ConfigID: "jm_shoushaoyin", VarPropNo: 101001, StaticData: 1, Level: 1, Total: 10528, Quality: 2, WuXing: 4},
	{ConfigID: "jm_shoujueyin", VarPropNo: 102001, StaticData: 2, Level: 1, Total: 10528, Quality: 2, WuXing: 4},
	{ConfigID: "jm_zutaiyang_jin", VarPropNo: 150001, StaticData: 50, Level: 1, Total: 10528},
	{ConfigID: "jm_yinqiao_wei", VarPropNo: 143001, StaticData: 43, Level: 1, Total: 15800},
	{ConfigID: "jm_yangqiao_wei", VarPropNo: 142001, StaticData: 42, Level: 1, Total: 15800},
}

// ---- RoleBaseProp.xml ----

type roleBasePropXML struct {
	Property []roleBasePropRow `xml:"Property"`
}

type roleBasePropRow struct {
	ID          string `xml:"ID,attr"`
	Scene       string `xml:"Scene,attr"`
	Sex         string `xml:"Sex,attr"`
	Str         string `xml:"Str,attr"`
	Dex         string `xml:"Dex,attr"`
	Ing         string `xml:"Ing,attr"`
	Spi         string `xml:"Spi,attr"`
	Sta         string `xml:"Sta,attr"`
	HP          string `xml:"HP,attr"`
	MP          string `xml:"MP,attr"`
	SP          string `xml:"SP,attr"`
	Parry       string `xml:"Parry,attr"`
	NewbieSkill string `xml:"NewbieSkill,attr"`
	InitTask    string `xml:"InitTask,attr"`
	BaishiTask  string `xml:"BaishiTask,attr"`
}

// ---- StarterSet.xml ----

// starterSkillXML StarterSkills/Skill 行（属性串原样保留，BuildRoleState
// 折算成 StarterSkill 与快捷栏行）。
type starterSkillXML struct {
	ConfigID   string `xml:"ConfigID,attr"`
	StaticData string `xml:"StaticData,attr"`
	ItemType   string `xml:"ItemType,attr"`
	Level      string `xml:"Level,attr"`
	MaxLevel   string `xml:"MaxLevel,attr"`
	Total      string `xml:"Total,attr"`
	PauseTime  string `xml:"PauseTime,attr"`
	// ShortcutPos 快捷栏位置（1 基栏位序号）；空/缺省＝不上栏。
	ShortcutPos string `xml:"ShortcutPos,attr"`
}

type starterSetXML struct {
	Skills struct {
		Skill []starterSkillXML `xml:"Skill"`
	} `xml:"StarterSkills"`
	QingGong struct {
		Category struct {
			IDs string `xml:"IDs,attr"`
		} `xml:"Category"`
		Instance struct {
			IDs string `xml:"IDs,attr"`
		} `xml:"Instance"`
	} `xml:"QingGong"`
	TaskGates struct {
		Unlock struct {
			FunctionUnlock string `xml:"FunctionUnlock,attr"`
			FacultyAlt     string `xml:"FacultyAlt,attr"`
			FacultyActAlt  string `xml:"FacultyActAlt,attr"`
			OpenGate       string `xml:"OpenGate,attr"`
		} `xml:"Unlock"`
		Guide struct {
			First string `xml:"First,attr"`
			Last  string `xml:"Last,attr"`
		} `xml:"Guide"`
		SchoolLead struct {
			First string `xml:"First,attr"`
			Last  string `xml:"Last,attr"`
		} `xml:"SchoolLead"`
		Act struct {
			First string `xml:"First,attr"`
			Last  string `xml:"Last,attr"`
		} `xml:"Act"`
		FuncGate struct {
			IDs string `xml:"IDs,attr"`
		} `xml:"FuncGate"`
	} `xml:"TaskGates"`
	CollectSkills struct {
		IDs string `xml:"IDs,attr"`
	} `xml:"CollectSkills"`
	NeiGong struct {
		Book []struct {
			ConfigID       string `xml:"ConfigID,attr"`
			StaticData     string `xml:"StaticData,attr"`
			ItemType       string `xml:"ItemType,attr"`
			Level          string `xml:"Level,attr"`
			MaxLevel       string `xml:"MaxLevel,attr"`
			Total          string `xml:"Total,attr"`
			Power          string `xml:"Power,attr"`
			MaxPower       string `xml:"MaxPower,attr"`
			BuffID         string `xml:"buffID,attr"`
			BuffStaticData string `xml:"buffStaticData,attr"`
			BuffLevel      string `xml:"buffLevel,attr"`
			StrAdd         string `xml:"strAdd,attr"`
			StaAdd         string `xml:"staAdd,attr"`
			DexAdd         string `xml:"dexAdd,attr"`
			IngAdd         string `xml:"ingAdd,attr"`
			SpiAdd         string `xml:"spiAdd,attr"`
			MaxHPAdd       string `xml:"maxHPAdd,attr"`
			MaxMPAdd       string `xml:"maxMPAdd,attr"`
			MaxParryAdd    string `xml:"maxParryAdd,attr"`
			MinMagicDefAdd string `xml:"minMagicDefAdd,attr"`
		} `xml:"Book"`
	} `xml:"NeiGong"`
}

func atoi(s string) int {
	v, _ := strconv.Atoi(strings.TrimSpace(s))
	return v
}

func atou32(s string) uint32 {
	v, _ := strconv.ParseUint(strings.TrimSpace(s), 10, 32)
	return uint32(v)
}

func atof(s string) float64 {
	// PauseTime 生成器写的是 Go 表达式残余（如 43 * 1000.0 / 30）——
	// gen_starter_set 已折算；容错裸数。
	v, _ := strconv.ParseFloat(strings.TrimSpace(s), 64)
	return v
}

func splitIDs(s string) []string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	parts := strings.Split(s, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func splitU32(s string) []uint32 {
	parts := splitIDs(s)
	out := make([]uint32, 0, len(parts))
	for _, p := range parts {
		out = append(out, atou32(p))
	}
	return out
}

// roleStateData 建号资产的进程内单次装载结果。
type roleStateData struct {
	base    []roleBasePropRow
	starter starterSetXML
	birth   map[string]string
	books   map[string]bookEntry
}

// bookEntry 剧本表一行（books.ini）。
type bookEntry struct {
	BornName         string // 出生地节名（ChushengCJ000002）
	FallbackBornName string // 节缺席时的显式回落节（book3→千灯镇、book8→烟雨庄）
	ShowTextID       string // 客户端介绍文案键（地域后缀=出生地线索）
}

// 建号资产在数据根 rep 层的仓内名（反斜杠是 rep 路径方言）。
const (
	roleBasePropResName = `ini\CreateRole\RoleBaseProp.xml`
	locationResName     = `location.ini`
	booksResName        = `ini\selectbook\books.ini`
)

// readRoleAsset 读一份建号资产：一律走 res 层数据源（散文件 > 高层 rep >
// 低层 rep；NINEYIN_DATA_ROOT / 部署 Res / 仓内 testdata 候选，npcfeed.
// ResolveRoot 同款规则的自包含版——本包不依赖 npcfeed）。开发测试用
// testdata 散文件直接改，部署入 rep 包（同名散文件优先覆盖）。
func readRoleAsset(resName string) []byte {
	for _, root := range roleDataRoots() {
		if raw, err := res.ReadFile(filepath.Join(root, resName)); err == nil {
			return raw
		}
	}
	return nil
}

// roleDataRoots 数据根候选（按优先序）。
func roleDataRoots() []string {
	var out []string
	if v := strings.TrimSpace(os.Getenv("NINEYIN_DATA_ROOT")); v != "" {
		out = append(out, v)
	}
	return append(out, "Res", "../Res", "../../Res", ".", "..", "../..",
		"testdata", "../testdata", "../../testdata")
}

// loadRoleStateData 装载建号资产（进程内单次）。
var roleStateAssets = func() (out roleStateData) {
	raw := readRoleAsset(roleBasePropResName)
	if raw == nil {
		panic("rolestate: ini\\CreateRole\\RoleBaseProp.xml missing (data root)")
	}
	var bx roleBasePropXML
	if err := xml.Unmarshal(raw, &bx); err != nil {
		panic("rolestate: RoleBaseProp.xml parse: " + err.Error())
	}
	out.base = bx.Property

	raw, err := roledataFS.ReadFile("roledata/StarterSet.xml")
	if err != nil {
		panic("rolestate: roledata/StarterSet.xml missing: " + err.Error())
	}
	var sx starterSetXML
	if err := xml.Unmarshal(raw, &sx); err != nil {
		panic("rolestate: StarterSet.xml parse: " + err.Error())
	}
	out.starter = sx

	// location.ini：出生点（BornCJ）/ 出生地（ChushengCJ）/ 复活点
	//（ReliveCJ，出生地复活点属地化备用）全节入 map（"节名.键"→值）。
	raw = readRoleAsset(locationResName)
	if raw == nil {
		panic("rolestate: location.ini missing (data root)")
	}
	out.birth = map[string]string{}
	section := ""
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			section = line[1 : len(line)-1]
			continue
		}
		if i := strings.Index(line, "="); i > 0 &&
			(strings.HasPrefix(section, "BornCJ") || strings.HasPrefix(section, "ChushengCJ") || strings.HasPrefix(section, "ReliveCJ")) {
			out.birth[section+"."+line[:i]] = strings.TrimSpace(line[i+1:])
		}
	}

	// books.ini：剧本表（客户端 ini\selectbook\books.ini 权威抄录）。
	raw = readRoleAsset(booksResName)
	if raw == nil {
		panic("rolestate: ini\\selectbook\\books.ini missing (data root)")
	}
	out.books = map[string]bookEntry{}
	section = ""
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			section = line[1 : len(line)-1]
			continue
		}
		if i := strings.Index(line, "="); i > 0 && strings.HasPrefix(section, "book") {
			e := out.books[section]
			switch line[:i] {
			case "BornName":
				e.BornName = strings.TrimSpace(line[i+1:])
			case "FallbackBornName":
				e.FallbackBornName = strings.TrimSpace(line[i+1:])
			case "ShowTextID":
				e.ShowTextID = strings.TrimSpace(line[i+1:])
			}
			out.books[section] = e
		}
	}
	return out
}()

// InferSexFromPara 从建角外观串推断性别（world 侧 roles.go inferSex 同口径：
// photo girl/boy > 发型 g_/b_；缺证据默认男=1）。
func InferSexFromPara(para string) int {
	fields := strings.Split(para, ",")
	contains := func(sub string) bool { return strings.Contains(para, sub) }
	if len(fields) > 0 {
		photo := fields[0]
		if strings.Contains(photo, "girl") {
			return 2
		}
		if strings.Contains(photo, "boy") {
			return 1
		}
	}
	if contains("g_hair") || contains("_g_") {
		return 2
	}
	if contains("b_hair") || contains("_b_") {
		return 1
	}
	return 1
}

// GuideScene 新手副本（单机引导场景）resource：建号首登一律落此（官服
// 建号.pcapng 首帧 0x0B=ini\scene\born_single_01 实证），引导完成/再战
// 江湖后切出生地（fssoloworld/guide.go）。location.ini BornCJ000100 节
// 是副本首登锚。
const GuideScene = "born_single_01"

// GuideScenePath / GuideSceneLanding 新手副本的场景全名与建号落点。
// GuideLanding() 数据驱动（location.ini BornCJ000100）缺席时的回落锚
// =此二值；GM「新手引导」传送预设（fssoloworld/scenepresets.go）同源
// 引用。落点取引导起点 NPC funnpcborn003031（沙滩的赵子亟）旁偏移 2m。
const GuideScenePath = `ini\scene\born_single_01`

var GuideSceneLanding = [4]float64{197.626, 4.746, -108.829, -2.746}

// DefaultBook 缺省剧本（外观串无剧本线索的旧档/补建）：book2 烟雨庄——
// 与旧出生地默认 born03 同义（官服抓包建号即 book2）。
const DefaultBook = "book2"

// DefaultBirthSection 默认出生地节（books.ini/坐标链尽头的兜底）：烟雨庄。
const DefaultBirthSection = "ChushengCJ000002"

// InferBookFromPara 从建角外观串（save_para1）解析剧本 key：官服 op05
// 外观序列携带 "book2"（建号.pcapng 实证，rolePara f26 同值回显）。
// 缺证据回空（BuildRoleState 回落 DefaultBook）。
func InferBookFromPara(para string) string {
	for _, f := range strings.Split(para, ",") {
		if len(f) > 4 && strings.HasPrefix(f, "book") {
			if _, err := strconv.Atoi(f[4:]); err == nil {
				return f
			}
		}
	}
	return ""
}

// appearanceKnownSlot 已知外观槽的值形态（icon\ photo / obj\char\ 发型 /
// cloth_/pants_/shoes_ 三件 / book\d 剧本 / school_\w 心仪门派 / 短数字 /
// 空串）。捏脸槽是自由二进制串——**可能含逗号**（简单捏脸 3333..X38 恰无
// 逗号，复杂捏脸含 0x2C），经 para 逗号 join/split 往返即被炸碎、后续槽
// 位整体错位（真机 2026-11-27 实证：0x0D 的 Hair/Face 属性缺席=没头发）。
func appearanceKnownSlot(s string) bool {
	if s == "" {
		return true
	}
	if strings.HasPrefix(s, `icon\`) || strings.HasPrefix(s, "icon/") {
		return true
	}
	if strings.HasPrefix(s, `obj\`) || strings.HasPrefix(s, "obj/") {
		return true
	}
	if strings.HasPrefix(s, "cloth_") || strings.HasPrefix(s, "pants_") || strings.HasPrefix(s, "shoes_") {
		return true
	}
	if len(s) >= 5 && strings.HasPrefix(s, "book") {
		if _, err := strconv.Atoi(s[4:]); err == nil {
			return true
		}
	}
	if strings.HasPrefix(s, "school_") {
		return true
	}
	if len(s) <= 2 {
		if _, err := strconv.Atoi(s); err == nil {
			return true
		}
	}
	return false
}

// NormalizeAppearance 把 para 逗号拆出的段归位回外观槽：连续未知段合并为
// 一个捏脸槽项（碎片按原序用逗号接回）。已知形态段各占一槽。
func NormalizeAppearance(fields []string) []string {
	out := make([]string, 0, len(fields))
	face := make([]string, 0, 4)
	flush := func() {
		if len(face) > 0 {
			out = append(out, strings.Join(face, ","))
			face = face[:0]
		}
	}
	for _, f := range fields {
		if appearanceKnownSlot(f) {
			flush()
			out = append(out, f)
			continue
		}
		face = append(face, f)
	}
	flush()
	return out
}

// Birthplace 剧本解析出的出生地（BuildRoleState 建档与引导落位共用）。
type Birthplace struct {
	Section  string     // location.ini 节名（ChushengCJ000002；rolePara f24）
	Scene    string     // 场景配置路径（ini\scene\born03_YanYuZhuang）
	Resource string     // 场景 resource 短名（born03；属性行匹配键）
	Position [4]float64 // 落点坐标
}

// BirthplaceOf 剧本 key → 出生地。取值序（books.ini + location.ini 数据
// 驱动，2026-11-26 四出生地用户口径全命中）：
//
//	book 空/查无 → DefaultBook；
//	BornName 节在且坐标非 0 → 直取（book1 千灯镇 / book2 烟雨庄）；
//	节在但坐标全 0 → 同场景 BornCJ 节首个非 0 坐标（book5 鸡鸣驿
//	  ChushengCJ000003→BornCJ000001、book4 成都 000009→000017、
//	  book6 洛阳 000008→000016）；
//	节缺席（books.ini 比数据新）→ FallbackBornName 显式回落
//	  （book3→千灯镇、book8→烟雨庄）；
//	链尽头 → DefaultBirthSection。
func BirthplaceOf(book string) Birthplace {
	assets := roleStateAssets
	entry, ok := assets.books[book]
	if !ok {
		entry = assets.books[DefaultBook]
	}
	for _, section := range []string{entry.BornName, entry.FallbackBornName, DefaultBirthSection} {
		if section == "" {
			continue
		}
		scene, pos, found := sectionLanding(section)
		if !found {
			continue
		}
		return Birthplace{Section: section, Scene: scene, Resource: resourceOfScene(scene), Position: pos}
	}
	return Birthplace{}
}

// BirthSectionOf 剧本 key → 出生地节名（world 端选人 0x04 的 f24 用，
// 官服口径下发节名如 ChushengCJ000002；链尽头回落 DefaultBirthSection）。
func BirthSectionOf(book string) string {
	if b := BirthplaceOf(book); b.Section != "" {
		return b.Section
	}
	return DefaultBirthSection
}

// relivePinned 官服抓包实证的出生地复活点节（场景 resource → 节名）。同场景
// 的复活点节有好几个，出生地节里没有指向其中哪一个的键，官服怎么取无从查
// 数据——成都建号抓包取的是 ReliveCJ101702（完整引导-女 #12785），不是节序
// 首个：按抓包钉住。没钉的出生地取节序首个（鸡鸣驿官服串
// ui_pos_ReliveCJ100101 与首节一致）。表里还有一节写岔的（ReliveCJ101606
// 的 Scene 写成 city05_LuoYang，按 resource 会并进成都、节序还排在最前）。
var relivePinned = map[string]string{"city05": "ReliveCJ101702"}

// ReliveOfScene 场景配置路径 → 复活点串（location.ini 同场景的 ReliveCJ 节；
// 串方言 "<场景号>,x,y,z,朝向,ui_pos_<节名>"——首段是场景号（官服抓包：
// 鸡鸣驿 4,693.908,...,ui_pos_ReliveCJ100101、成都
// 17,915.753,...,ui_pos_ReliveCJ101702），由调用方给（rolestate 不装场景
// 表）；键名对官服两串，坐标是节表值（与抓包值有偏差，节表口径先发、真机
// 对拍后校）。场景号缺席（负数）或节缺席 false（调用方保底）。
func ReliveOfScene(scene string, sceneID int) (string, bool) {
	if sceneID < 0 {
		return "", false
	}
	birth := roleStateAssets.birth
	res := resourceOfScene(scene) // 场景等价按 resource：裸目录/带后缀两写法互认
	names := make([]string, 0, 4)
	for key := range birth {
		if strings.HasPrefix(key, "ReliveCJ") && strings.HasSuffix(key, ".Scene") &&
			strings.EqualFold(resourceOfScene(birth[key]), res) {
			names = append(names, strings.TrimSuffix(key, ".Scene"))
		}
	}
	if len(names) == 0 {
		return "", false
	}
	sort.Strings(names)
	name := names[0]
	if pinned := relivePinned[strings.ToLower(res)]; birth[pinned+".Location"] != "" {
		name = pinned
	}
	pos := parseLocation(birth[name+".Location"])
	return fmt.Sprintf("%d,%g,%g,%g,%g,ui_pos_%s", sceneID, pos[0], pos[1], pos[2], pos[3], name), true
}

// sectionLanding 出生点/出生地节 → 场景与坐标。found=false 表示节缺席
// （或场景缺席）；坐标全 0 时单独降级（hasZeroPos）由调用方走同场景
// BornCJ 回落。
func sectionLanding(section string) (scene string, pos [4]float64, found bool) {
	birth := roleStateAssets.birth
	scene, found = birth[section+".Scene"]
	if !found || scene == "" {
		return "", pos, false
	}
	pos = parseLocation(birth[section+".Location"])
	zero := true
	for _, v := range pos {
		if v != 0 {
			zero = false
			break
		}
	}
	if zero { // 坐标全 0：同场景 BornCJ 节首个非 0 坐标。场景等价按
		// resource 短名比对——ChushengCJ 节常写裸目录（ini\scene\city05），
		// BornCJ 节带地名后缀（city05_ChengDu），全等永远不中。
		res := resourceOfScene(scene)
		keys := make([]string, 0, 8)
		for key := range birth {
			if strings.HasPrefix(key, "BornCJ") && strings.HasSuffix(key, ".Scene") &&
				strings.EqualFold(resourceOfScene(birth[key]), res) {
				keys = append(keys, key)
			}
		}
		sort.Strings(keys)
		for _, key := range keys {
			alt := parseLocation(birth[strings.TrimSuffix(key, ".Scene")+".Location"])
			if alt != ([4]float64{}) {
				return scene, alt, true
			}
		}
	}
	return scene, pos, true
}

// parseLocation "x,y,z,orient" 四段解析（缺段零值）。
func parseLocation(loc string) (pos [4]float64) {
	parts := strings.Split(loc, ",")
	if len(parts) != 4 {
		return pos
	}
	for i := 0; i < 4; i++ {
		pos[i], _ = strconv.ParseFloat(strings.TrimSpace(parts[i]), 64)
	}
	return pos
}

// resourceOfScene 场景配置路径 → resource 短名：末段截到首个 '_'
// （born03_YanYuZhuang → born03；无 '_' 保持全名 born_single_01）。
// 与 BirthSceneOptions 的 Key 推导同口径。
func resourceOfScene(scene string) string {
	seg := scene
	if i := strings.LastIndexAny(scene, `\/`); i >= 0 {
		seg = scene[i+1:]
	}
	if i := strings.Index(seg, "_"); i > 0 {
		return seg[:i]
	}
	return seg
}

// GuideLanding 副本首登落点（location.ini BornCJ000100；数据缺席回落
// GuideScenePath/GuideSceneLanding 锚——赵子亟旁偏移 2m，与
// extraSceneDestinations 同值）。注意不能经 resourceOfScene 匹配：
// born_single_01 自身含 '_'，会被截成 "born"。
func GuideLanding() (scene string, pos [4]float64) {
	birth := roleStateAssets.birth
	for key, val := range birth {
		seg := val
		if i := strings.LastIndexAny(val, `\/`); i >= 0 {
			seg = val[i+1:]
		}
		if strings.HasPrefix(key, "BornCJ") && strings.HasSuffix(key, ".Scene") &&
			strings.EqualFold(seg, GuideScene) {
			return val, parseLocation(birth[strings.TrimSuffix(key, ".Scene")+".Location"])
		}
	}
	return GuideScenePath, GuideSceneLanding
}

// SceneOption location.ini BornCJ 节导出的一个可选场景目的地
// （GM 场景切换/传送门共用）：Key=场景 resource 短名（born03/city01…），
// Config=场景配置路径（ini\scene\…），Position=该节出生点坐标。
type SceneOption struct {
	Key      string
	Config   string
	Position [4]float64
}

// BirthSceneOptions 全部 BornCJ 出生态场景选项（按节序稳定输出；同
// resource 只保留首见节）。Key 推导口径：Scene 路径末段截到首个 '_'
// （born03_YanYuZhuang → born03，无 '_' 保持全名 clone001）。只收 BornCJ
// 节（ChushengCJ 是出生地表、ReliveCJ 是复活点表，不进 GM 目的地域）；
// 新手副本 born_single_01 节也跳过——'_' 截断会产生坏键 "born"，GM 传送
// 走 fssoloworld extraSceneDestinations（别名「新手引导」）。
func BirthSceneOptions() []SceneOption {
	birth := roleStateAssets.birth
	keys := make([]string, 0, len(birth))
	for key := range birth {
		if strings.HasPrefix(key, "BornCJ") && strings.HasSuffix(key, ".Scene") {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys) // BornCJ 节名定宽数字序——首见节稳定
	seen := map[string]bool{}
	out := make([]SceneOption, 0, len(keys))
	for _, key := range keys {
		scenePath := birth[key]
		seg := scenePath
		if i := strings.LastIndexAny(scenePath, `\/`); i >= 0 {
			seg = scenePath[i+1:]
		}
		if strings.EqualFold(seg, GuideScene) {
			continue
		}
		resourceKey := seg
		if i := strings.Index(seg, "_"); i > 0 {
			resourceKey = seg[:i]
		}
		if seen[resourceKey] {
			continue
		}
		seen[resourceKey] = true
		opt := SceneOption{Key: resourceKey, Config: scenePath}
		name := strings.TrimSuffix(key, ".Scene")
		if loc, ok := birth[name+".Location"]; ok {
			parts := strings.Split(loc, ",")
			if len(parts) == 4 {
				for i := 0; i < 4; i++ {
					opt.Position[i], _ = strconv.ParseFloat(strings.TrimSpace(parts[i]), 64)
				}
			}
		}
		out = append(out, opt)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out
}

// FindSceneOption 按 resource 短名查场景选项（大小写不敏感；缺席 false）。
func FindSceneOption(key string) (SceneOption, bool) {
	for _, opt := range BirthSceneOptions() {
		if strings.EqualFold(opt.Key, key) {
			return opt, true
		}
	}
	return SceneOption{}, false
}

// BuildRoleState 按（剧本 key, 性别, 外观串）构建建号初始状态。
// book 经 books.ini → 出生地节 → 属性行（行 Scene=出生地场景）；首登
// 场景一律新手副本 GuideScene（官服建号.pcapng：首登 0x0B=
// ini\scene\born_single_01，引导完成/再战江湖后按 Birth* 落位）。book
// 空/查无回落 DefaultBook；facultySeed 为修为种子（b-line 口径，可配）。
// 快捷栏基线取 StarterSkills 的 ShortcutPos（1 基栏位序号，空＝不上栏；
// 未编辑基线，ShortcutsSet=false）。
func BuildRoleState(book string, sex int, para string, facultySeed int64) (RoleState, error) {
	if book == "" {
		book = DefaultBook
	}
	if sex == 0 {
		sex = InferSexFromPara(para)
	}
	base, starter := roleStateAssets.base, roleStateAssets.starter
	// 建角自定义外观（save_para1 逗号拆+槽位归位 NormalizeAppearance——
	// 捏脸串可能含逗号，裸拆会碎片化错位；发型/照片/捏脸属玩家自定义数据，
	// 进场渲染按槽位取，档内缺席回退默认）
	var appearance []string
	if para != "" {
		appearance = NormalizeAppearance(strings.Split(para, ","))
	}

	// 剧本 → 出生地（books.ini + location.ini 数据驱动）。
	place := BirthplaceOf(book)
	if place.Scene == "" {
		return RoleState{}, fmt.Errorf("rolestate: book %s 出生地解析失败（books.ini/location.ini）", book)
	}
	var row *roleBasePropRow
	for i := range base {
		if base[i].Scene == place.Resource && base[i].Sex == strconv.Itoa(sex) {
			r := base[i]
			row = &r
			break
		}
	}
	if row == nil {
		return RoleState{}, fmt.Errorf("rolestate: RoleBaseProp.xml has no row for scene=%s sex=%d", place.Resource, sex)
	}

	state := RoleState{
		Sex:                sex,
		Appearance:         appearance,
		Str:                atoi(row.Str),
		Dex:                atoi(row.Dex),
		Ing:                atoi(row.Ing),
		Spi:                atoi(row.Spi),
		Sta:                atoi(row.Sta),
		HP:                 atoi(row.HP),
		MP:                 atoi(row.MP),
		SP:                 atoi(row.SP),
		Parry:              atoi(row.Parry),
		NewbieSkill:        atou32(row.NewbieSkill),
		InitTask:           atou32(row.InitTask),
		BaishiTask:         atou32(row.BaishiTask),
		QingGongCategories: splitIDs(starter.QingGong.Category.IDs),
		QingGongSkills:     splitIDs(starter.QingGong.Instance.IDs),
		CollectSkills:      splitIDs(starter.CollectSkills.IDs),
		FacultySeed:        facultySeed,
		Faculty:            int32(facultySeed), // 修为初值 = 种子（b-line initialFaculty 口径）
		// 碎银初值对拍 2433 线 starter-silver 测试口径（CapitalType1）。
		Money: starterMoney,
	}
	// 首登场景 = 新手副本（Scene 配置路径与落点取 GuideLanding；Resource
	// = GuideScene——0x0B 帧 Resource 用 resource 短名，真机实证 born03
	// 口径；副本名含 '_' 本身即 resource 全名）。出生地记入 Birth* 字段，
	// 引导完成/再战江湖 transferPlayer 落位（fssoloworld/guide.go）。
	guideScene, guidePos := GuideLanding()
	state.Scene, state.Resource, state.Position = guideScene, GuideScene, guidePos
	state.Book, state.BirthSection = book, place.Section
	// 图纸收藏按记账（存量号没有这个标记＝全部视为已收藏，AttireOwned）。
	state.AttireCollectStrict = true
	state.BirthScene, state.BirthResource, state.BirthPosition = place.Scene, place.Resource, place.Position

	for _, sk := range starter.Skills.Skill {
		state.Skills = append(state.Skills, StarterSkill{
			ConfigID: sk.ConfigID, StaticData: atoi(sk.StaticData), ItemType: atoi(sk.ItemType),
			Level: atoi(sk.Level), MaxLevel: atoi(sk.MaxLevel),
			Total: atoi(sk.Total), PauseTime: atof(sk.PauseTime),
		})
	}
	// 快捷栏建号基线：带 ShortcutPos 的武学预置上栏（栏位口径见
	// parseShortcutPos）。ShortcutsSet 保持 false（未编辑基线；打坐条目
	// 不在其中——再战江湖跳线才授予，见文件头注）。
	shortcuts, err := starterShortcutRows(starter.Skills.Skill)
	if err != nil {
		return RoleState{}, err
	}
	state.Shortcuts = shortcuts
	for _, bk := range starter.NeiGong.Book {
		state.NeiGong = append(state.NeiGong, NeiGongBook{
			ConfigID: bk.ConfigID, StaticData: atoi(bk.StaticData), ItemType: atoi(bk.ItemType),
			Level: atoi(bk.Level), MaxLevel: atoi(bk.MaxLevel), Total: atoi(bk.Total),
			Power: atoi(bk.Power), MaxPower: atoi(bk.MaxPower),
			BuffID: bk.BuffID, BuffStaticData: atoi(bk.BuffStaticData), BuffLevel: atoi(bk.BuffLevel),
			StrAdd: atoi(bk.StrAdd), StaAdd: atoi(bk.StaAdd), DexAdd: atoi(bk.DexAdd),
			IngAdd: atoi(bk.IngAdd), SpiAdd: atoi(bk.SpiAdd),
			MaxHPAdd: atoi(bk.MaxHPAdd), MaxMPAdd: atoi(bk.MaxMPAdd),
			MaxParryAdd: atoi(bk.MaxParryAdd), MinMagicDefAdd: atoi(bk.MinMagicDefAdd),
		})
	}
	if len(state.NeiGong) > 0 {
		state.CurNeiGong = state.NeiGong[0].ConfigID
	}

	// 任务门：Task_Accepted 行集（guide + alt + schoolLead + act + actAlt）
	// 与 Task_Completed 位图集（unlock + openGate + funcGate）——b-line
	// facultyAcceptedTaskIDs/grantFunctionUnlock 同口径展开（SeedTaskIDs
	// 是同一集合的查询面，任务链推进用它区分种子门行与玩家进度）。
	seedAccepted, seedCompleted := SeedTaskIDs()
	state.TaskAccepted = append(state.TaskAccepted, seedAccepted...)
	state.TaskCompleted = append(state.TaskCompleted, seedCompleted...)

	return state, nil
}

// MarshalRoleState 序列化为 nx_roles.role_state_json 内容。
func MarshalRoleState(state RoleState) (string, error) {
	b, err := json.Marshal(state)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// UnmarshalRoleState 反解（LoadRole/回读）。
func UnmarshalRoleState(raw string) (RoleState, error) {
	var state RoleState
	if strings.TrimSpace(raw) == "" {
		return RoleState{}, nil
	}
	if err := json.Unmarshal([]byte(raw), &state); err != nil {
		return RoleState{}, err
	}
	return state, nil
}

// BinaryString 按字节保真的串字段：JSON 里编码为 {"b64":"<base64>"}，
// 不经 encoding/json 对 string 的 UTF-8 清洗（非法字节会被换成 U+FFFD，
// 且一个字节膨胀成三个——定长字节配置串自此整体错位）。
type BinaryString string

type binaryStringJSON struct {
	B64 string `json:"b64"`
}

// replacementBytes 旧编码器清洗非法 UTF-8 时写入的 U+FFFD（线上的
// EF BF BD）。必须按字节子串匹配：ContainsRune 会把任何非法 UTF-8
// 字节解码成 U+FFFD，合法的高字节取值会被误判。
const replacementBytes = "\uFFFD"

// MarshalJSON base64 包装。
func (b BinaryString) MarshalJSON() ([]byte, error) {
	return json.Marshal(binaryStringJSON{B64: base64.StdEncoding.EncodeToString([]byte(b))})
}

// UnmarshalJSON 兼容两种形态：新档 {"b64":…}；旧档裸串（清洗前写下的
// 控制字符转义串）——仅当不含 U+FFFD 时采用，含则视为已被清洗的坏串
// 丢弃（宁可不恢复配置，也不把错位的配置回推客户端）。
func (b *BinaryString) UnmarshalJSON(data []byte) error {
	data = bytes.TrimSpace(data)
	if len(data) > 0 && data[0] == '"' {
		var legacy string
		if err := json.Unmarshal(data, &legacy); err != nil {
			return err
		}
		if strings.Contains(legacy, replacementBytes) {
			legacy = ""
		}
		*b = BinaryString(legacy)
		return nil
	}
	var wrapped binaryStringJSON
	if err := json.Unmarshal(data, &wrapped); err != nil {
		return err
	}
	raw, err := base64.StdEncoding.DecodeString(wrapped.B64)
	if err != nil {
		return fmt.Errorf("binary string base64: %w", err)
	}
	*b = BinaryString(raw)
	return nil
}

// ValidCustomizing 报告客户端 107 上传的配置串可入库：不含 U+FFFD。
// 客户端本地配置一旦被历史坏串污染，其转储会原样带着 U+FFFD 上传——
// 收下即把坏值固化进存档。
func ValidCustomizing(config string) bool {
	return !strings.Contains(config, replacementBytes)
}
