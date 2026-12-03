package fssoloworld

// skillparam_test.go View40 技能行参数面（skillparam.go）：取值与出招时的 applySkillBonus 同源
//（装备 skillpack 行＋宝物招式行掷值），差分推送与面板同款；真实树里官服 7 行 ↔ 异宝
// skillstore 节的对应（A-登陆 #1835..#1843）。

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
	"github.com/lizhanyin/9yin-server-go/internal/treasure"
)

// installSkillStore 宝物规则表只给 skillstore（节 → 招式, 伤害分支；treasure.Load 的
// 单表形态），直接写进进程级缓存、测试结束还原。
func installSkillStore(t *testing.T, s *Server, body string) {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, "share", "rule", "randomequiprule")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "skillstore.ini"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	treasureMu.Lock()
	prevTried, prevCached := treasureTried, treasureCached
	treasureTried, treasureCached = s.equipCatalogOf().Source, treasure.Load(root, nil, nil)
	treasureMu.Unlock()
	t.Cleanup(func() {
		treasureMu.Lock()
		treasureTried, treasureCached = prevTried, prevCached
		treasureMu.Unlock()
	})
}

// treasureEquip 一件只带招式行的宝物（槽 25）。
func treasureEquip(rows ...rolestate.TreasureSkill) rolestate.EquipItem {
	return rolestate.EquipItem{Slot: 25, ConfigID: "treasure_x", EquipType: "Treasure",
		ItemTraits: rolestate.ItemTraits{Treasure: &rolestate.TreasureState{RandomSkills: rows}}}
}

// skillEquip 一件只带招式加成包的装备（槽 22）。
func skillEquip(packs ...string) rolestate.EquipItem {
	return rolestate.EquipItem{Slot: 22, ConfigID: "x", EquipType: "Weapon", ItemType: 101,
		ItemTraits: rolestate.ItemTraits{Skills: packs}}
}

func skillRows(ids ...string) []rolestate.StarterSkill {
	out := make([]rolestate.StarterSkill, 0, len(ids))
	for _, id := range ids {
		out = append(out, rolestate.StarterSkill{ConfigID: id})
	}
	return out
}

func sameParams(t *testing.T, got, want []entergen.SkillParam) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("参数值 = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("参数值 #%d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

// TestSkillParamValues 取值：倍率＝1＋Σ（直加行取比例值、百分比行取值/100），每击＝Σ直加行
// ＋宝物掷值；每击不认百分比行；未激活的副套路槽不计；消耗/冷却/射程/范围/冲锋加成接入；
// 非本面参数（UnknownParam / HitCount）不计；回到基值的不列；按行号、同行按表序。
func TestSkillParamValues(t *testing.T) {
	f := newCombatFixture(t, 1, nil)
	s, pl := f.s, f.pl
	installSkillPacks(t, s, "[91001]\nr=CS_a_01,PhyDamageMul,0.25,0\nr=CS_a_01,StiDamageAdd,7,0\n"+
		"[91002]\nr=CS_a_01,PhyDamageMul,25,1\nr=CS_a_01,JujDamageAdd,50,1\nr=CS_a_02,JujDamageMul,-0.25,0\n"+
		"[91003]\nr=CS_a_03,PhyDamageMul,0.3,0\nr=CS_a_03,PhyDamageMul,-0.3,0\n"+
		"[91004]\nr=CS_a_01,CoolDownTime,500,0\nr=CS_a_01,HitCount,10,0\nr=CS_a_01,UnknownParam,99,0\n"+
		"[91005]\nr=CS_a_02,GRushRange,10,0\nr=CS_a_02,TargetShapePara2,3.5,0\n")
	installSkillStore(t, s, "[519]\nSubSkill=CS_a_03,StiDamageAdd\nTaoLu=CS_a\n"+
		"[520]\nSubSkill=CS_a_01,StiDamageAdd\nTaoLu=CS_a\n[291]\nSubSkill=CS_a_01,JujDamageAdd\nTaoLu=CS_a\n")
	pl.roleState.Skills = skillRows("CS_a_01", "CS_a_02", "CS_a_03", "CS_z_01")

	if got := s.skillParamValues(&pl.roleState); len(got) != 0 {
		t.Fatalf("没有穿戴：参数值 = %v, want 空", got)
	}
	pl.roleState.Equips = []rolestate.EquipItem{skillEquip("91001", "91002", "91003", "91004", "91005")}
	pl.roleState.Equips = append(pl.roleState.Equips, treasureEquip(
		rolestate.TreasureSkill{ID: 519, Value: 59}, rolestate.TreasureSkill{ID: 520, Value: 130},
		rolestate.TreasureSkill{ID: 291, Value: 4},
		rolestate.TreasureSkill{ID: 520, Value: 999, TaoLuType: 1})) // 未激活的副套路槽
	sameParams(t, s.skillParamValues(&pl.roleState), []entergen.SkillParam{
		{Row: 1, Param: "CoolDownTime", Value: 500},
		{Row: 1, Param: "PhyDamageMul", Value: 1.5}, // 0.25 ＋ 25%
		{Row: 1, Param: "StiDamageAdd", Value: 137}, // 装备 7 ＋ 宝物 130
		{Row: 1, Param: "JujDamageAdd", Value: 4},   // 宝物 4；百分比行 50 不计
		{Row: 2, Param: "TargetShapePara2", Value: 3.5},
		{Row: 2, Param: "JujDamageMul", Value: 0.75},
		{Row: 2, Param: "GRushRange", Value: 10},
		{Row: 3, Param: "StiDamageAdd", Value: 59}, // 行 3 的 +0.3 / −0.3 抵消，倍率不列
	})
}

// TestSkillParamDeltaFrames 差分：穿宝物推当前值；没变零帧；脱掉推基值复位；换装备只推
// 变化的参数。
func TestSkillParamDeltaFrames(t *testing.T) {
	f := newCombatFixture(t, 1, nil)
	s, pl := f.s, f.pl
	installSkillPacks(t, s, "[91001]\nr=CS_a_01,PhyDamageMul,0.5,0\nr=CS_a_01,StiDamageAdd,7,0\n")
	installSkillStore(t, s, "[520]\nSubSkill=CS_a_01,StiDamageAdd\nTaoLu=CS_a\n")
	pl.roleState.Skills = skillRows("CS_a_01", "CS_a_02")
	s.markSkillParamsSynced(pl)

	expect := func(name string, got [][]byte, want ...entergen.SkillParam) {
		t.Helper()
		var expected [][]byte
		if len(want) > 0 {
			expected, _ = entergen.SkillParamFrames(want)
		}
		if len(got) != len(expected) {
			t.Fatalf("%s：帧数 = %d, want %d\n got  % x\n want % x", name, len(got), len(expected), got, expected)
		}
		for i := range expected {
			if !bytes.Equal(got[i], expected[i]) {
				t.Errorf("%s：帧 #%d = % x, want % x", name, i, got[i], expected[i])
			}
		}
	}
	pl.roleState.Equips = []rolestate.EquipItem{treasureEquip(rolestate.TreasureSkill{ID: 520, Value: 130})}
	expect("穿宝物", s.skillParamDeltaFrames(pl), entergen.SkillParam{Row: 1, Param: "StiDamageAdd", Value: 130})
	expect("没变", s.skillParamDeltaFrames(pl))
	pl.roleState.Equips = append(pl.roleState.Equips, skillEquip("91001"))
	expect("再穿装备", s.skillParamDeltaFrames(pl),
		entergen.SkillParam{Row: 1, Param: "PhyDamageMul", Value: 1.5},
		entergen.SkillParam{Row: 1, Param: "StiDamageAdd", Value: 137})
	pl.roleState.Equips = pl.roleState.Equips[:1] // 脱装备：每击回 130（仍有加成，推当前值）、倍率回 1（复位）
	expect("脱装备", s.skillParamDeltaFrames(pl),
		entergen.SkillParam{Row: 1, Param: "StiDamageAdd", Value: 130},
		entergen.SkillParam{Row: 1, Param: "PhyDamageMul", Value: 1})
	pl.roleState.Equips = nil
	expect("脱宝物", s.skillParamDeltaFrames(pl), entergen.SkillParam{Row: 1, Param: "StiDamageAdd", Value: 0})
}

// TestLearnedSkillParamFrames 学会新招式：这一行有加成才跟参数帧（行帧 / MaxLevel / CanUse
// 之后），并记进认定集——随后的差分零帧；没有加成的行零帧。
func TestLearnedSkillParamFrames(t *testing.T) {
	f := newCombatFixture(t, 1, nil)
	s, pl := f.s, f.pl
	installSkillStore(t, s, "[520]\nSubSkill=CS_a_01,StiDamageAdd\nTaoLu=CS_a\n")
	pl.roleState.Equips = []rolestate.EquipItem{treasureEquip(rolestate.TreasureSkill{ID: 520, Value: 130})}
	s.markSkillParamsSynced(pl)

	pl.roleState.Skills = append(pl.roleState.Skills, rolestate.StarterSkill{ConfigID: "CS_a_01"})
	want, _ := entergen.SkillParamFrames([]entergen.SkillParam{{Row: 1, Param: "StiDamageAdd", Value: 130}})
	got := s.learnedSkillParamFrames(pl, 0)
	if len(got) != 1 || !bytes.Equal(got[0], want[0]) {
		t.Fatalf("学会有加成的招式：帧 = % x, want % x", got, want)
	}
	if frames := s.skillParamDeltaFrames(pl); len(frames) != 0 {
		t.Errorf("学会后差分应零帧，got %d 帧", len(frames))
	}
	pl.roleState.Skills = append(pl.roleState.Skills, rolestate.StarterSkill{ConfigID: "CS_a_09"})
	if frames := s.learnedSkillParamFrames(pl, 1); len(frames) != 0 {
		t.Errorf("学会没加成的招式：帧 = % x, want 零帧", frames)
	}
}

// TestEnterFramesCarrySkillParams 登录整推：发帧上下文带技能行参数，就绪簇里有对应的单属性
// 帧；没有加成的号零帧（既有快照不变量）。面板侧的 roleContext 不带（playerPanel 重建
// 面板时也走它）。
func TestEnterFramesCarrySkillParams(t *testing.T) {
	f := newCombatFixture(t, 1, nil)
	s, pl := f.s, f.pl
	installSkillStore(t, s, "[520]\nSubSkill=CS_a_01,StiDamageAdd\nTaoLu=CS_a\n")
	pl.roleState.Skills = skillRows("CS_a_01", "CS_a_02")
	now := time.Now()
	want, _ := entergen.SkillParamFrames([]entergen.SkillParam{{Row: 1, Param: "StiDamageAdd", Value: 130}})
	bare, err := entergen.ReadyFrames(s.enterContext(pl, false), now)
	if err != nil {
		t.Fatal(err)
	}
	if indexOfFrame(bare, want[0]) >= 0 {
		t.Fatalf("没穿戴就不该有参数帧")
	}
	pl.roleState.Equips = []rolestate.EquipItem{treasureEquip(rolestate.TreasureSkill{ID: 520, Value: 130})}
	if role := s.roleContext(pl); role.SkillParams != nil {
		t.Errorf("roleContext 不该带技能行参数: %v", role.SkillParams)
	}
	with, err := entergen.ReadyFrames(s.enterContext(pl, false), now)
	if err != nil {
		t.Fatal(err)
	}
	at := indexOfFrame(with, want[0])
	if at < 0 {
		t.Fatalf("就绪簇没带参数帧：with=%d 帧", len(with))
	}
	if row, ok := decodeParamRow(with[at]); !ok || row != 1 {
		t.Errorf("参数帧 = % x, want 0x10 [View40, 1] 单属性帧", with[at])
	}
	// 之后紧跟玩家对象属性帧（官服就绪簇次序：参数帧 → StrAdd 等 0x10 x=0）。
	if next := with[at+1]; next[0] != 0x10 || next[1] != 0 {
		t.Errorf("参数帧之后 = op=0x%02x x=%d, want 玩家对象属性帧", next[0], next[1])
	}
}

// indexOfFrame 帧在切片里的下标（找不到返回 -1）。
func indexOfFrame(frames [][]byte, frame []byte) int {
	for i, f := range frames {
		if bytes.Equal(f, frame) {
			return i
		}
	}
	return -1
}

// decodeParamRow 拆 0x10 [View40, 行] 单属性帧的行号；不是这一形 ok=false。
func decodeParamRow(f []byte) (row int, ok bool) {
	if len(f) != 18 || f[0] != 0x10 || f[1] != 1 || binary.LittleEndian.Uint32(f[2:]) != entergen.ViewportSkill ||
		binary.LittleEndian.Uint16(f[10:]) != 1 {
		return 0, false
	}
	return int(binary.LittleEndian.Uint32(f[6:])), true
}

// TestSkillParamOfficialMapping 真实树：官服大号带 <系>DamageAdd 的 7 个技能行（A-登陆
// #1836..#1842：行 221 / 225 / 226 / 227 StiDamageAdd 130 / 77 / 59 / 114，行 159 / 162 /
// 163 JujDamageAdd 35 / 16 / 4）与异宝 skillstore 的节一一对应——掷值行按节展开就是
// 技能行的参数。
func TestSkillParamOfficialMapping(t *testing.T) {
	s, _ := newCustomTestServer(t)
	tables := s.treasureTables()
	if tables == nil {
		t.Skip("数据根没有宝物规则表")
	}
	for _, tc := range []struct {
		index int32
		skill string
		param string
	}{
		{519, "CS_jh_xfz01", "StiDamageAdd"}, {520, "CS_jh_xfz02", "StiDamageAdd"},
		{521, "CS_jh_xfz05", "StiDamageAdd"}, {522, "CS_jh_xfz06", "StiDamageAdd"},
		{291, "CS_jh_hyjf01", "JujDamageAdd"}, {293, "CS_jh_hyjf03", "JujDamageAdd"},
		{295, "CS_jh_hyjf07", "JujDamageAdd"},
	} {
		// 一节可写多条 SubSkill（武技变体 wuji_*），只要含这一条。
		adds := tables.CombatSkillAdds(&rolestate.TreasureState{RandomSkills: []rolestate.TreasureSkill{{ID: tc.index, Value: 1}}})
		found := false
		for _, add := range adds {
			found = found || (add.Skill == tc.skill && add.Param == tc.param)
		}
		if !found {
			t.Errorf("skillstore[%d] → %+v, want 含 %s,%s", tc.index, adds, tc.skill, tc.param)
		}
	}
}
