package entergen

// teamframe.go 组队官服帧族（docs\official\组队系统官服抓包定版.md，2026-12-08
// 资料\队伍.pcapng 定版）：记录 91 team_rec（玩家域、每队员一行）＋玩家属性块
// 352-360＋m395/m396/m681（native handler）＋0x14 卸表帧。列语义由客户端
// lua64\define\team_rec_define.lua 定名。
//
//	team_rec 91 十三列 [8 7 1 1 1 4 7 1 1 7 7 3 3]：
//	  c0 NAME(宽) c1 SCENE c2 ISFIGHTING c3 TEAMPOSITION c4 TEAMWORK
//	  c5 ISOFFLINE(i64) c6 SIGN_STR c7 POWERLEVEL c8 CAMP c9 LEVELTITLE
//	  c10 SCHOOL c11 CHARACTERFLAG c12 CHARACTERVALUE
//	属性块：TeamID(352,i32 计数器) TeamCaptain(353,宽) TeamPickMode(354,byte
//	  0 自由/1 轮流/2 队伍/3 队长/4 需求/5 竞拍) TeamPickQuality(355,byte
//	  1 木..5 金) TeamPickRoll(356) TeamCamp(357) TeamType(358)
//	  TeamMemberCount(359,i32) TeamUniqueID(360,32 位十六进制串)

import (
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"strings"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
)

// 组队 native 路由号（客户端引擎侧 handler）。
const (
	ServerCustomTeamNotify   int32 = 395 // 队员加入 [0,名,X,Z,0,0,0.0,''] / 队伍清空 [4]
	ServerCustomTeamStatus   int32 = 396 // 队员状态 [2,名,(k,v)…]（键序＝TEAM_SUB_REC_COL_*）
	ServerCustomTeamRegister int32 = 681 // 建队/解散登记 [3|4, 渠道 4|19[, 串]]
)

var recordTeam = clientdata.MustRecordIndexByName("team_rec")

// TeamRecordIndex team_rec 官方下标（fssoloworld 重入重推用）。
func TeamRecordIndex() uint16 { return recordTeam }

// team_rec 列下标（客户端 team_rec_define.lua）。
const (
	TeamColScene    = 1 // SCENE（跨场景同步）
	TeamColTeamwork = 4 // TEAMWORK（分配方式变更时写 0→1 两帧；模式 3 例外零帧）
	TeamColPower    = 7 // POWERLEVEL
	TeamColLevelTtl = 9 // LEVELTITLE
)

// TeamColPosition c3 TEAMPOSITION：客户端普通队不读它（队长认 TeamCaptain 属性），团队
// （TYPE_LARGE_TEAM）拿它 /10 当组号。
const TeamColPosition = 3

// NewTeamUniqueID TeamUniqueID 的 32 位十六进制串（官服样本 63009CC5…；每次
// 建队不同）。crypto/rand 16 字节大写十六进制。
func NewTeamUniqueID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "00000000000000000000000000000000"
	}
	return strings.ToUpper(hex.EncodeToString(b[:]))
}

// TeamRecRowCells team_rec 一行 13 列的建队形（官服两步：行先推 c1/c7/c9 空值，
// 随后三帧 0x13 补写——照抄）。
func TeamRecRowCells(captain string) []RecordCell {
	return []RecordCell{
		RecordString(captain), // c0 NAME（宽串列）
		RecordString(""),      // c1 SCENE（0x13 补写）
		RecordByte(0),         // c2 ISFIGHTING
		RecordByte(0),         // c3 TEAMPOSITION（单人样本恒 0）
		RecordByte(1),         // c4 TEAMWORK
		RecordInt64(0),        // c5 ISOFFLINE
		RecordString(""),      // c6 SIGN_STR
		RecordByte(0),         // c7 POWERLEVEL（0x13 补写）
		RecordByte(0),         // c8 CAMP
		RecordString(""),      // c9 LEVELTITLE（0x13 补写）
		RecordString(""),      // c10 SCHOOL
		RecordInt(0),          // c11 CHARACTERFLAG
		RecordInt(0),          // c12 CHARACTERVALUE
	}
}

// TeamRecRowFrame 0x11 行 0（玩家域）。
func TeamRecRowFrame(objectID, ownerID uint32, captain string) ([]byte, error) {
	return RecordAddRowTargetFrame(0, objectID, ownerID, recordTeam, 0, TeamRecRowCells(captain))
}

// TeamRecMemberRowFrame 0x11 行 1：队长以外的队员（江湖伙伴这类服务端队员，fssoloworld/
// companionteam.go）——场景与 c3 一步写满（官服单人样本的补写三帧 0x13 是建队后再写，
// 这里直接给值；c3 写 1 照参考服）。
func TeamRecMemberRowFrame(objectID, ownerID uint32, name, scene string) ([]byte, error) {
	cells := TeamRecRowCells(name)
	cells[TeamColScene] = RecordString(scene)
	cells[TeamColPosition] = RecordByte(1)
	return RecordAddRowTargetFrame(0, objectID, ownerID, recordTeam, 1, cells)
}

// TeamRecDelRowFrame 0x12 删 team_rec 的某一行（队员离队）。
func TeamRecDelRowFrame(objectID, ownerID uint32, row uint16) []byte {
	return RecordDelRowTargetFrame(0, objectID, ownerID, recordTeam, row)
}

// TeamMemberCountFrame 单推 TeamMemberCount。
func TeamMemberCountFrame(objectID, ownerID uint32, count int32) ([]byte, error) {
	return ObjectPropertyFrame(objectID, ownerID, 0, []IndexedProperty{
		NamedProperty("TeamMemberCount", Int32Value(count))})
}

// TeamRecGridFrame 0x13 逐格写（行 0）：c1 场景 / c7 实力 / c9 称号 / c4 TEAMWORK。
func TeamRecGridFrame(objectID, ownerID uint32, column int, value RecordCell) ([]byte, error) {
	cell := RecordGridCell{Column: column, Value: value}
	return RecordGridTargetFrame(0, objectID, ownerID, recordTeam, 0, cell)
}

// TeamRecUnmountFrame 0x14 sub=0 记录卸载（解散/退队簇的整表清；12B 官服形）。
func TeamRecUnmountFrame(objectID, ownerID uint32) []byte {
	msg := make([]byte, 12)
	msg[0] = 0x14
	msg[1] = 0
	binary.LittleEndian.PutUint32(msg[2:], objectID)
	binary.LittleEndian.PutUint32(msg[6:], ownerID)
	binary.LittleEndian.PutUint16(msg[10:], recordTeam)
	return msg
}

// TeamProps 建队 / 解散要推的属性块取值面（解散全零）。
type TeamProps struct {
	TeamID      int32
	Captain     string
	PickMode    byte
	PickQuality byte
	MemberCount int32
	UniqueID    string
}

// TeamPropsFrames 属性块六条 0x10 单属性帧（TeamID/TeamCaptain/TeamPickMode/
// TeamPickQuality/TeamMemberCount/TeamUniqueID；官服建队簇同序同六条）。
func TeamPropsFrames(objectID, ownerID uint32, p TeamProps) ([][]byte, error) {
	props := []IndexedProperty{
		NamedProperty("TeamID", Int32Value(p.TeamID)),
		NamedProperty("TeamCaptain", WideValue(p.Captain)),
		NamedProperty("TeamPickMode", ByteValue(p.PickMode)),
		NamedProperty("TeamPickQuality", ByteValue(p.PickQuality)),
		NamedProperty("TeamMemberCount", Int32Value(p.MemberCount)),
		NamedProperty("TeamUniqueID", StringValue(p.UniqueID)),
	}
	frames := make([][]byte, 0, len(props))
	for _, prop := range props {
		frame, err := ObjectPropertyFrame(objectID, ownerID, 0, []IndexedProperty{prop})
		if err != nil {
			return nil, err
		}
		frames = append(frames, frame)
	}
	return frames, nil
}

// TeamPickModePropFrame 单推 TeamPickMode（分配方式变更簇）。
func TeamPickModePropFrame(objectID, ownerID uint32, mode byte) ([]byte, error) {
	return ObjectPropertyFrame(objectID, ownerID, 0, []IndexedProperty{
		NamedProperty("TeamPickMode", ByteValue(mode))})
}

// TeamJoinNotifyFrame m395 [0, 名, 0.0, 0.0, 0, 0, 0.0, ”]（官服建队形：新员
// 状态零值）。
func TeamJoinNotifyFrame(name string) ([]byte, error) {
	return CustomMessageFrame(ServerCustomTeamNotify,
		CustomInt(0), CustomWideString(name),
		CustomFloat32(0), CustomFloat32(0), CustomInt(0), CustomInt(0),
		CustomFloat32(0), CustomString(""))
}

// TeamClearNotifyFrame m395 [4]（队伍清空）。
func TeamClearNotifyFrame() ([]byte, error) {
	return CustomMessageFrame(ServerCustomTeamNotify, CustomInt(4))
}

// TeamJoinStatusFrame m395 [0, 名, X, Z, HP%, MP%, SP%, buff 串]：队员加入、带当前状态
// （与 TeamStatusFrame 的七个值同口径；官服建队样本是零值形 TeamJoinNotifyFrame）。
func TeamJoinStatusFrame(name string, x, z float32, hp, mp int, sp float32, buffs string) ([]byte, error) {
	return CustomMessageFrame(ServerCustomTeamNotify,
		CustomInt(0), CustomWideString(name),
		CustomFloat32(x), CustomFloat32(z), CustomInt(int32(hp)), CustomInt(int32(mp)),
		CustomFloat32(sp), CustomString(buffs))
}

// TeamMemberLeaveFrame m396 [3, 名]：队员移出（396 首参 1 加 / 2 改 / 3 删——官服
// 样本只拍到 2，1 / 3 按参考服同款客户端的口径）。
func TeamMemberLeaveFrame(name string) ([]byte, error) {
	return CustomMessageFrame(ServerCustomTeamStatus, CustomInt(3), CustomWideString(name))
}

// TeamStatusFrame m396 [2, 名, (1,X)(2,Z)(3,HP%)(4,MP%)(5,SP%)(6,buff 串)]——
// 键值对的键序＝客户端 TEAM_SUB_REC_COL_*。
func TeamStatusFrame(name string, x, z float32, hp, mp int, sp float32, buffs string) ([]byte, error) {
	return CustomMessageFrame(ServerCustomTeamStatus,
		CustomInt(2), CustomWideString(name),
		CustomInt(1), CustomFloat32(x),
		CustomInt(2), CustomFloat32(z),
		CustomInt(3), CustomInt(int32(hp)),
		CustomInt(4), CustomInt(int32(mp)),
		CustomInt(5), CustomFloat32(sp),
		CustomInt(6), CustomString(buffs))
}

// TeamRegisterFrames m681 两条（建队 [3,4]/[3,19]、解散 [4,4]/[4,19]）。官服建队
// 各带 153 字符混淆串（语义未定）——先发空参真机试（定版文档 §九）。
func TeamRegisterFrames(create bool) ([][]byte, error) {
	sub := int32(4)
	if create {
		sub = 3
	}
	frames := make([][]byte, 0, 2)
	for _, channel := range []int32{4, 19} {
		frame, err := CustomMessageFrame(ServerCustomTeamRegister, CustomInt(sub), CustomInt(channel))
		if err != nil {
			return nil, err
		}
		frames = append(frames, frame)
	}
	return frames, nil
}

// TeamPickModeTip 分配方式 → m1 文案键（官服 7323/7324/7325/7326/7364；模式 4
// 无专属文案——返回空＝不发）。
func TeamPickModeTip(mode byte) string {
	switch mode {
	case 0:
		return "7323" // 自由分配
	case 1:
		return "7324" // 轮流分配
	case 2:
		return "7325" // 队伍分配
	case 3:
		return "7326" // 队长分配
	case 5:
		return "7364" // 竞拍分配
	}
	return ""
}

// TeamPickQualityTip 品质下限 → m1 文案键（1 木 7338 / 2 铁 7339 / 3 铜 7340 /
// 4 银 7341 / 5 金 7342；官服样本 2→7339、3→7340，其余按品质序推定）。
func TeamPickQualityTip(quality byte) string {
	switch quality {
	case 1:
		return "7338"
	case 2:
		return "7339"
	case 3:
		return "7340"
	case 4:
		return "7341"
	case 5:
		return "7342"
	}
	return ""
}
