package entergen

// cultivated_test.go 主修炼位进度三值（cultivated.go）：内功书 / 招式 / 轻功 / 回退运行书；
// 技能行级增量帧的列集。

import (
	"encoding/binary"
	"strconv"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
	"github.com/lizhanyin/9yin-server-go/internal/skilldata"
)

func TestCultivatedProgress(t *testing.T) {
	running := rolestate.NeiGongBook{ConfigID: "ng_run", Level: 4, Fill: 40, Total: 400}
	other := rolestate.NeiGongBook{ConfigID: "ng_other", Level: 2, Fill: 20, Total: 750}
	state := rolestate.RoleState{NeiGong: []rolestate.NeiGongBook{running, other},
		Skills: []rolestate.StarterSkill{{ConfigID: "CS_x", Level: 3, Fill: 120, Total: 999}, {ConfigID: "CS_y"}}}
	cases := []struct {
		name               string
		faculty            string
		level, fill, total int
	}{
		{"没选：回退运行书", "", 4, 40, 400},
		{"内功书：取书行", "ng_other", 2, 20, 750},
		{"招式：取技能行（曲线回落存档 Total）", "CS_x", 3, 120, 999},
		{"两边都没有：回退运行书", "ng_ghost", 4, 40, 400},
	}
	for _, c := range cases {
		state.FacultyName = c.faculty
		level, fill, total := CultivatedProgress(state, running)
		if level != c.level || fill != c.fill || total != c.total {
			t.Errorf("%s: = %d/%d/%d，要 %d/%d/%d", c.name, level, fill, total, c.level, c.fill, c.total)
		}
	}
	// 技能行数据面登记后：所需取 wuxuelevelinfo 当前级一行；层缺省按 1。
	SetSkillRowSource(func(_ rolestate.RoleState, skill rolestate.StarterSkill) (SkillRowInfo, bool) {
		return SkillRowInfo{TotalFill: 19950, HasTotalFill: true, CurFill: skill.Fill}, true
	})
	t.Cleanup(func() { SetSkillRowSource(nil) })
	state.FacultyName = "CS_x"
	if level, fill, total := SkillProgress(state, state.Skills[0]); level != 3 || fill != 120 || total != 19950 {
		t.Errorf("登记数据面后 = %d/%d/%d，要 3/120/19950", level, fill, total)
	}
	if level, _, _ := SkillProgress(state, state.Skills[1]); level != 1 {
		t.Errorf("层缺省应按 1，得 %d", level)
	}
}

// 主修炼位选了轻功实例：登录数据批的进度三值取轻功行（层 / 本层已积 / 层需求同
// wuxuelevelinfo 当前级一行）；满层没有「本层所需」；目录没登记（或没学过）回退运行书。
func TestCultivatedProgressQingGong(t *testing.T) {
	running := rolestate.NeiGongBook{ConfigID: "ng_run", Level: 4, Fill: 40, Total: 400}
	state := rolestate.RoleState{NeiGong: []rolestate.NeiGongBook{running},
		QingGongSkills: []string{"QG_x", "QG_max"},
		QingGongLevel:  map[string]int32{"QG_x": 2, "QG_max": 5},
		QingGongFill:   map[string]int32{"QG_x": 300, "QG_max": 50},
		FacultyName:    "QG_x"}
	level, fill, total := CultivatedProgress(state, running)
	if level != 4 || fill != 40 || total != 400 {
		t.Fatalf("数据面没登记应回退运行书：得 %d/%d/%d，要 4/40/400", level, fill, total)
	}
	SetQingGongRowSource(func(id string, savedLevel int32) (QingGongSkillRowInfo, bool) {
		if id != "QG_x" && id != "QG_max" {
			return QingGongSkillRowInfo{}, false
		}
		return QingGongSkillRowInfo{Level: max(savedLevel, 1), MaxLevel: 5}, true
	})
	SetQingGongTotalSource(func(id string, at int32) (int32, bool) { return 79600 * at, true })
	t.Cleanup(func() {
		SetQingGongRowSource(nil)
		SetQingGongTotalSource(nil)
	})
	if level, fill, total := CultivatedProgress(state, running); level != 2 || fill != 300 || total != 159200 {
		t.Fatalf("轻功位 = %d/%d/%d，要 2/300/159200", level, fill, total)
	}
	state.FacultyName = "QG_max"
	if level, fill, total := CultivatedProgress(state, running); level != 5 || fill != 50 || total != 0 {
		t.Fatalf("满层轻功 = %d/%d/%d，要 5/50/0（满层没有本层所需）", level, fill, total)
	}
	state.FacultyName = "QG_ghost"
	if level, fill, total := CultivatedProgress(state, running); level != 4 || fill != 40 || total != 400 {
		t.Fatalf("没学的轻功应回退运行书：得 %d/%d/%d", level, fill, total)
	}
}

// 技能行级增量帧：只带 CurFillValue，寻址 [View40, 行号]。
func TestSkillProgressUpdateFrame(t *testing.T) {
	skill := rolestate.StarterSkill{ConfigID: "CS_x", Level: 2, MaxLevel: 5, Fill: 300}
	frame, err := SkillProgressUpdateFrame(7, skill)
	if err != nil {
		t.Fatal(err)
	}
	if frame[0] != 0x10 || frame[1] != 1 || binary.LittleEndian.Uint32(frame[2:6]) != ViewportSkill ||
		binary.LittleEndian.Uint32(frame[6:10]) != 7 {
		t.Fatalf("应寻址 [View40,7]：% x", frame[:12])
	}
	if got := skillFrameProps(t, frame); got != "CurFillValue=300" {
		t.Fatalf("列集 = %s，要 CurFillValue=300", got)
	}
	if _, err := SkillProgressUpdateFrame(0, skill); err == nil {
		t.Fatal("行号 0 应报错")
	}
}

// 升层行帧：层数 / 进度 / 新层需求，连同逐级可变的那一档（VarPropNo、内息消耗）里
// 变了的列；从非零变回零的列（打断包）显式推 0 排在最后；没变的不出（ItemType /
// ConfigID / MaxLevel / 冷却）。
func TestSkillRowLevelUpFrame(t *testing.T) {
	SetSkillRowSource(func(_ rolestate.RoleState, skill rolestate.StarterSkill) (SkillRowInfo, bool) {
		level := max(skill.Level, 1) // 与 fssoloworld skillRowInfo 同口径：存档层 0 按 1 层取档
		def := skilldata.Definition{ItemType: 1005, StaticData: 321, Levels: 5, CoolDownMS: 6000}
		def.VarPropNo = 88000 + level
		def.Consume.MP = 3 * level
		if level == 1 {
			def.BreakPack = 5001
		}
		return SkillRowInfo{Def: def, TotalFill: 19950 * level, HasTotalFill: true, CurFill: skill.Fill}, true
	})
	t.Cleanup(func() { SetSkillRowSource(nil) })
	before := rolestate.StarterSkill{ConfigID: "CS_x", ItemType: 1005, Level: 1, MaxLevel: 5, Fill: 19950}
	after := before
	after.Level, after.Fill = 2, 0
	frame, err := SkillRowLevelUpFrame(rolestate.RoleState{}, 7, before, after)
	if err != nil {
		t.Fatal(err)
	}
	if frame[0] != 0x10 || frame[1] != 1 || binary.LittleEndian.Uint32(frame[6:10]) != 7 {
		t.Fatalf("应寻址 [View40,7]：% x", frame[:12])
	}
	// 变了的非零列按行序，变回零的列（CurFillValue / 打断包）按属性序排在后面。
	want := "Level=2 VarPropNo=88002 TotalFillValue=39900 AConsumeMP=6 CurFillValue=0 BreakPackage=0"
	if got := skillFrameProps(t, frame); got != want {
		t.Fatalf("升层行帧列集 = %s\n要 %s", got, want)
	}
	// 存档层 0 按 1 层显示：灌满升到 1 层时层数列不出（客户端本来就是 1 层），只推进度。
	zero := before
	zero.Level, zero.Fill = 0, 100
	one := zero
	one.Level, one.Fill = 1, 0
	frame, err = SkillRowLevelUpFrame(rolestate.RoleState{}, 7, zero, one)
	if err != nil {
		t.Fatal(err)
	}
	if got := skillFrameProps(t, frame); got != "CurFillValue=0" {
		t.Fatalf("层 0 → 1 的列集 = %s，要只有 CurFillValue=0", got)
	}
	// 前后一样：没有帧。
	if frame, err = SkillRowLevelUpFrame(rolestate.RoleState{}, 7, after, after); err != nil || frame != nil {
		t.Fatalf("没有变化应不出帧：% x %v", frame, err)
	}
	if _, err := SkillRowLevelUpFrame(rolestate.RoleState{}, 0, before, after); err == nil {
		t.Fatal("行号 0 应报错")
	}
}

func skillFrameProps(t *testing.T, frame []byte) string {
	t.Helper()
	out := ""
	for i, offset := 0, 12; i < int(binary.LittleEndian.Uint16(frame[10:12])); i++ {
		entry, _ := clientdata.PropertyByIndex(int(binary.LittleEndian.Uint16(frame[offset:])))
		offset += 2
		var value uint32
		switch entry.Type {
		case clientdata.WireByte:
			value = uint32(frame[offset])
			offset++
		case clientdata.WireInt32:
			value = binary.LittleEndian.Uint32(frame[offset:])
			offset += 4
		default:
			t.Fatalf("未覆盖的属性线型 %v（%s）", entry.Type, entry.Name)
		}
		if out != "" {
			out += " "
		}
		out += entry.Name + "=" + strconv.Itoa(int(value))
	}
	return out
}
