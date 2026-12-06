package entergen

// cultivated.go 主修炼位（玩家属性 FacultyName）的进度三值：内修书、招式或轻功。
//
// 登录数据批 / 外观批（playerdata.go、appearance.go）与运行期资源批
// （fssoloworld sendFacultyState）同一口径：FacultyName 指向内功书取书行
// （View43），指向招式取技能行（View40——层 / 本层修炼度，本层所需按
// wuxuelevelinfo 当前级现算），指向轻功取轻功行（View46——层需求同表，
// qinggongframes.go QingGongProgressOf）；空、或三边都对不上时回退运行书。
//
// 招式 / 轻功进主修炼位是 2026-12-06 起有的（招式 / 轻功面板「修炼」发 C2S
// 1006/1 [号]，与内功书同一条消息、同一个内修面板 form_wuxue_faculty.lua；
// 易筋丹 / 凤血丹的 PropModifyPack 是 CurFillValue，使用条件「当前修炼武学类型
// ＝招式」），应答帧序没有官服样本，属本服口径。

import (
	"bytes"
	"fmt"
	"sort"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// SkillProgressUpdateFrame View40 技能行的行级增量帧（0x10 isView=1 view=40，
// owner＝行号），只带 CurFillValue：已存在行的层数 / 修炼度变化必须走属性增量——
// 裸 0x18 对已存在行号不触发客户端 databinder 的 updateitem（BookUpdateFrame 注）。
// 升层用 SkillRowLevelUpFrame。
func SkillProgressUpdateFrame(row int, skill rolestate.StarterSkill) ([]byte, error) {
	if row < 1 || row > 0xFFFF {
		return nil, fmt.Errorf("entergen: 技能行号越界 %d", row)
	}
	return ObjectPropertyFrame(uint32(ViewportSkill), uint32(row), 1,
		[]IndexedProperty{NamedProperty("CurFillValue", Int32Value(int32(max(skill.Fill, 0))))})
}

// SkillRowLevelUpFrame View40 技能行升层后的行级增量（寻址同 SkillProgressUpdateFrame）：
// 升层前后两套行属性（skillRowProps）里变了的列一帧带出——Level / CurFillValue /
// TotalFillValue，以及**逐级可变的那一档**：技能定义按 (ConfigID, 层) 取 varprop 行，
// VarPropNo、冷却、消耗、范围、流程包号都跟着新层走，不推的话客户端这一行停在
// 旧层的档（显示与判定都是旧层的数），服务端却已按新层结算。before＝升层前的技能
// 行（层与进度）、after＝升层后的。从非零变回零的列显式推 0（整推行的零省只管
// 0x18）。没有变化的列不出；一列都没变返回 (nil, nil)。
func SkillRowLevelUpFrame(state rolestate.RoleState, row int, before, after rolestate.StarterSkill) ([]byte, error) {
	if row < 1 || row > 0xFFFF {
		return nil, fmt.Errorf("entergen: 技能行号越界 %d", row)
	}
	props := viewRowDelta(skillRowProps(state, before, false, true), skillRowProps(state, after, false, true))
	if len(props) == 0 {
		return nil, nil
	}
	return ObjectPropertyFrame(uint32(ViewportSkill), uint32(row), 1, props)
}

// viewRowDelta 两套行属性里变了的列（SkillRowLevelUpFrame / QingGongRowLevelUpFrame
// 共用）：新套里旧套没有或值不同的列带新值；旧套有、新套零省没出的列按表线型显式推 0
// （整推行的零省只管 0x18）。没有变化的列不出；按新套的列序出，归零的列排在后面。
func viewRowDelta(before, after []ViewProperty) []IndexedProperty {
	encoded := func(p ViewProperty) []byte {
		return appendProperty(nil, IndexedProperty{Index: p.Index, Value: p.Value})
	}
	old := map[uint16][]byte{}
	for _, p := range before {
		old[p.Index] = encoded(p)
	}
	var props []IndexedProperty
	var reset []uint16
	for _, p := range after {
		was := old[p.Index]
		delete(old, p.Index)
		if bytes.Equal(was, encoded(p)) {
			continue
		}
		props = append(props, IndexedProperty{Index: p.Index, Value: p.Value})
	}
	for index := range old {
		reset = append(reset, index)
	}
	sort.Slice(reset, func(i, j int) bool { return reset[i] < reset[j] })
	for _, index := range reset {
		// 新层这一列是零（零省没出）：按表线型显式推 0。
		entry, ok := clientdata.PropertyByIndex(int(index))
		if !ok {
			continue
		}
		if zero, ok := propertyZero(entry); ok {
			props = append(props, IndexedProperty{Index: index, Value: zero})
		}
	}
	return props
}

// propertyZero 按表线型的零值。
func propertyZero(entry clientdata.PropertyEntry) (PropertyValue, bool) {
	switch entry.Type {
	case clientdata.WireByte:
		return ByteValue(0), true
	case clientdata.WireWord:
		return WordValue(0), true
	case clientdata.WireInt32:
		return Int32Value(0), true
	case clientdata.WireInt64:
		return Int64Value(0), true
	case clientdata.WireFloat32:
		return Float32Value(0), true
	case clientdata.WireString:
		return StringValue(""), true
	}
	return PropertyValue{}, false
}

// CultivatedProgress 主修炼位的 CurLevel / CurFillValue / TotalFillValue。
// running 是运行书（回退用）。
func CultivatedProgress(state rolestate.RoleState, running rolestate.NeiGongBook) (level, fill, total int) {
	name := state.FacultyName
	if name == "" {
		name = running.ConfigID
	}
	for i := range state.NeiGong {
		if state.NeiGong[i].ConfigID == name {
			book := state.NeiGong[i]
			return book.Level, book.Fill, book.Total
		}
	}
	for _, skill := range state.Skills {
		if skill.ConfigID == name {
			return SkillProgress(state, skill)
		}
	}
	// 轻功（主修炼位选了轻功实例）：层 / 本层进度 / 层需求取 QingGongProgressOf；目录
	// 没登记时对不上，回退运行书。
	for _, id := range state.QingGongSkills {
		if id != name {
			continue
		}
		if p, ok := QingGongProgressOf(&state, id); ok {
			return int(p.Level), int(p.Fill), int(p.Total)
		}
		break
	}
	return running.Level, running.Fill, running.Total
}

// SkillProgress 招式行的进度三值：层 / 本层已积 / 本层所需。所需取 wuxuelevelinfo
// 当前级一行（技能行数据面登记后；没登记或曲线缺这一层回落存档 Total）。
func SkillProgress(state rolestate.RoleState, skill rolestate.StarterSkill) (level, fill, total int) {
	level = skill.Level
	if level <= 0 {
		level = 1
	}
	total = skill.Total
	if info := skillRowInfoOf(state, skill); info.HasTotalFill {
		total = info.TotalFill
	}
	return level, skill.Fill, total
}
