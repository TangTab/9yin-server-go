package entergen

// cardframes.go 风物志 / 身份装的记录表帧（官方 0x0A 表，按名取下标）：
//
//	CardRec       322 [3]        收集位图：一行 32 个卡号，位序号＝卡号＋1（carddata.CardRecBitmap）
//	UseCardRec    324 [2 2]      穿戴中的卡：一行一张 (卡号 u16, 0)
//	CardSkillRec  326 [7 5 5 2]  生效卡牌技能：(技能 ConfigID, 半径 f32, 射程 f32, 卡号 u16)
//	FashionSuitRec 315 [7 3 3 4 3 3] 已激活的整套服装：(ConfigID, ValidTime 0, ValidTime2 0, BeginTime 0, LeftTime 0, 永久 1)
//
// 记录表加行（0x11）在活对象上是再插：登录 / 切图重入往新建的玩家对象上直接整推；运行期
// 变化用「倒序 0x12 删旧行 → 0x11 整表重加」（recordRebuildFrames），行数由宿主记着。
// 列型形态来自参考服在同款客户端上跑通的填法，官服无帧样本。

import (
	"sync/atomic"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// 记录表下标按官方名取（缺名 panic——编码期暴露）。
func recordIndexOf(name string) uint16 { return clientdata.MustRecordIndexByName(name) }

// recordRowsPerFrame 一帧 0x11 多行整行加的片宽（与 blend_collect_rec 同款 64）。
const recordRowsPerFrame = 64

// RecordAddRowsFrames 0x11 多行整行加：rows 从 rowStart 起按 schema 列型写满，每帧至多 64 行。
func RecordAddRowsFrames(objectID, ownerID uint32, record uint16, rowStart int, rows [][]RecordCell) ([][]byte, error) {
	frames := make([][]byte, 0, (len(rows)+recordRowsPerFrame-1)/recordRowsPerFrame)
	for start := 0; start < len(rows); start += recordRowsPerFrame {
		frame, err := RecordAddCellsRowsFrame(objectID, ownerID, record, rowStart+start, rows[start:min(start+recordRowsPerFrame, len(rows))])
		if err != nil {
			return nil, err
		}
		frames = append(frames, frame)
	}
	return frames, nil
}

// RecordClearFrames 某张记录表前 rows 行的删行帧（从尾行倒序 0x12——行号重编号永不参与）；
// rows≤0 零帧。
func RecordClearFrames(objectID, ownerID uint32, record uint16, rows int) [][]byte {
	if rows <= 0 {
		return nil
	}
	if rows > 0xFFFF {
		rows = 0xFFFF
	}
	frames := make([][]byte, 0, rows)
	for row := rows - 1; row >= 0; row-- {
		frames = append(frames, RecordDelRowFrame(objectID, ownerID, record, uint16(row)))
	}
	return frames
}

// RecordRebuildFrames 活对象上重建某张记录表：倒序删 oldRows 行 → 从 0 行起整推 rows。
func RecordRebuildFrames(objectID, ownerID uint32, record uint16, oldRows int, rows [][]RecordCell) ([][]byte, error) {
	add, err := RecordAddRowsFrames(objectID, ownerID, record, 0, rows)
	if err != nil {
		return nil, err
	}
	frames := RecordClearFrames(objectID, ownerID, record, oldRows)
	return append(frames, add...), nil
}

// ---- CardRec 收集位图 ----

// CardRecRows 位图行 → 记录行（一列 int32）。
func CardRecRows(bitmap []uint32) [][]RecordCell {
	rows := make([][]RecordCell, len(bitmap))
	for i, value := range bitmap {
		rows[i] = []RecordCell{RecordInt(value)}
	}
	return rows
}

// CardRecFrames 收集位图整推（从 0 行起稠密；空位图零帧）。
func CardRecFrames(objectID, ownerID uint32, bitmap []uint32) ([][]byte, error) {
	if len(bitmap) == 0 {
		return nil, nil
	}
	return RecordAddRowsFrames(objectID, ownerID, recordIndexOf("CardRec"), 0, CardRecRows(bitmap))
}

// ---- UseCardRec 穿戴中的卡 ----

// UseCardRecRows 穿戴卡号 → 记录行 (卡号 u16, 0)。
func UseCardRecRows(equipped []int32) [][]RecordCell {
	rows := make([][]RecordCell, 0, len(equipped))
	for _, id := range equipped {
		if id <= 0 || id > 0xFFFF {
			continue
		}
		rows = append(rows, []RecordCell{RecordInt(uint32(id)), RecordInt(0)})
	}
	return rows
}

// UseCardRecFrames 穿戴卡整推（空表零帧）。
func UseCardRecFrames(objectID, ownerID uint32, equipped []int32) ([][]byte, error) {
	rows := UseCardRecRows(equipped)
	if len(rows) == 0 {
		return nil, nil
	}
	return RecordAddRowsFrames(objectID, ownerID, recordIndexOf("UseCardRec"), 0, rows)
}

// ---- CardSkillRec 生效卡牌技能 ----

// CardSkillRow 一条生效的卡牌技能（风物志技能快捷栏 form_card_skill 的数据源）。
type CardSkillRow struct {
	Skill  string  // 技能 ConfigID
	Radius float32 // 地面目标的半径（自施法技能 0）
	Range  float32 // 射程
	Card   int32   // 所属卡号
}

// CardSkillRecRows 生效技能 → 记录行 (技能, 半径, 射程, 卡号)。
func CardSkillRecRows(skills []CardSkillRow) [][]RecordCell {
	rows := make([][]RecordCell, 0, len(skills))
	for _, sk := range skills {
		if sk.Skill == "" || sk.Card <= 0 || sk.Card > 0xFFFF {
			continue
		}
		rows = append(rows, []RecordCell{RecordString(sk.Skill), RecordFloat32(sk.Radius), RecordFloat32(sk.Range), RecordInt(uint32(sk.Card))})
	}
	return rows
}

// CardSkillRecFrames 生效技能整推（空表零帧）。
func CardSkillRecFrames(objectID, ownerID uint32, skills []CardSkillRow) ([][]byte, error) {
	rows := CardSkillRecRows(skills)
	if len(rows) == 0 {
		return nil, nil
	}
	return RecordAddRowsFrames(objectID, ownerID, recordIndexOf("CardSkillRec"), 0, rows)
}

// ---- FashionSuitRec 已激活的整套服装 ----

// FashionSuitRecRows 服装 ConfigID → 记录行 (ConfigID, 0, 0, 0, 0, 1)：永久激活。
func FashionSuitRecRows(suits []string) [][]RecordCell {
	rows := make([][]RecordCell, 0, len(suits))
	for _, id := range suits {
		if id == "" {
			continue
		}
		rows = append(rows, []RecordCell{RecordString(id), RecordInt(0), RecordInt(0), RecordInt64(0), RecordInt(0), RecordInt(1)})
	}
	return rows
}

// FashionSuitRecFrames 已激活服装整推（空表零帧）。
func FashionSuitRecFrames(objectID, ownerID uint32, suits []string) ([][]byte, error) {
	rows := FashionSuitRecRows(suits)
	if len(rows) == 0 {
		return nil, nil
	}
	return RecordAddRowsFrames(objectID, ownerID, recordIndexOf("FashionSuitRec"), 0, rows)
}

// ---- View40 预留的卡牌技能行 ----

// CardSkillViewBase View40 里卡牌技能行的起始行号（1 基；容量 800，末段 785..799 留给
// 风物志技能——客户端本地施放只在技能容器里解析技能，不在容器里的卡牌技能会被静默丢弃）。
const (
	CardSkillViewBase = 785
	CardSkillViewMax  = 15
)

// CardSkillIDsFunc 生效中的卡牌技能 ConfigID 列表（View40 预留段的数据源，顺序即行序）。
type CardSkillIDsFunc func(state rolestate.RoleState) []string

var cardSkillIDs atomic.Pointer[CardSkillIDsFunc]

// SetCardSkillIDs 登记卡牌技能取面（nil＝撤销＝登录 / 重入的 View40 不带预留段）。
func SetCardSkillIDs(fn CardSkillIDsFunc) {
	if fn == nil {
		cardSkillIDs.Store(nil)
		return
	}
	cardSkillIDs.Store(&fn)
}

// CardSkillViewRows 卡牌技能 → View40 行帧（从 CardSkillViewBase 起逐行；行不带 MaxLevel，
// CanUse 可用就带在行里——参考服同款客户端实测的卡牌技能行形态，列走技能行数据面）。
// 超出的技能丢弃。
func CardSkillViewRows(state rolestate.RoleState, skills []string) ([][]byte, error) {
	frames := make([][]byte, 0, CardSkillViewMax)
	for i, id := range skills {
		if i >= CardSkillViewMax {
			break
		}
		frame, err := ViewAddFrame(ViewportSkill, uint16(CardSkillViewBase+i), skillRowProps(state, rolestate.StarterSkill{ConfigID: id, Level: 1}, true, false))
		if err != nil {
			return nil, err
		}
		frames = append(frames, frame)
	}
	return frames, nil
}

// CardSkillViewRowsFor 登录 / 切图重入整推里的预留段：没有登记取面 / 没有生效技能零帧。
func CardSkillViewRowsFor(state rolestate.RoleState) ([][]byte, error) {
	fn := cardSkillIDs.Load()
	if fn == nil {
		return nil, nil
	}
	return CardSkillViewRows(state, (*fn)(state))
}

// CardSkillViewClearFrames View40 卡牌技能行的清位帧（预留段全部清掉，再按当前重加）。
func CardSkillViewClearFrames() [][]byte {
	frames := make([][]byte, 0, CardSkillViewMax)
	for i := 0; i < CardSkillViewMax; i++ {
		frames = append(frames, ViewRemoveFrame(ViewportSkill, uint16(CardSkillViewBase+i)))
	}
	return frames
}
