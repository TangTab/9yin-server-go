package entergen

// views_skillparam_test.go View40 技能行参数帧（官服 A-登陆 19.203 #1835..#1843 定版：
// 视图行集之后、玩家对象属性帧之前，每个有加成的 (行, 参数) 一帧 18 字节的
// 0x10 [View40, 行] 单属性帧）。

import (
	"encoding/binary"
	"math"
	"testing"
	"time"
)

// decodeSkillParamFrame 拆 0x10 [View40, 行] 单属性帧；不是这一形返回 ok=false。
func decodeSkillParamFrame(f []byte) (row int, index uint16, value uint32, ok bool) {
	if len(f) != 18 || f[0] != 0x10 || f[1] != 1 || binary.LittleEndian.Uint32(f[2:]) != ViewportSkill ||
		binary.LittleEndian.Uint16(f[10:]) != 1 {
		return 0, 0, 0, false
	}
	return int(binary.LittleEndian.Uint32(f[6:])), binary.LittleEndian.Uint16(f[12:]),
		binary.LittleEndian.Uint32(f[14:]), true
}

// TestSkillParamFramesOfficialShape 帧形逐字节对官服：#1839 `10 01 28 00 00 00 dd 00
// 00 00 01 00 <StiDamageAdd idx> 82 00 00 00`（221 行 130）、#1835 `…1b 00 00 00 <PhyDamageMul
// idx> cd cc 8c 3f`（27 行 1.1 float32）。每击位按表型走 int32，倍率位走 float32。
func TestSkillParamFramesOfficialShape(t *testing.T) {
	testContext(t)
	frames, err := SkillParamFrames([]SkillParam{
		{Row: 221, Param: "StiDamageAdd", Value: 130},
		{Row: 27, Param: "PhyDamageMul", Value: 1.1},
		{Row: 159, Param: "JujDamageAdd", Value: 35},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(frames) != 3 {
		t.Fatalf("帧数 = %d, want 3", len(frames))
	}
	want := []struct {
		row   int
		param string
		value uint32
	}{
		{221, "StiDamageAdd", 130},
		{27, "PhyDamageMul", math.Float32bits(1.1)},
		{159, "JujDamageAdd", 35},
	}
	for i, w := range want {
		row, index, value, ok := decodeSkillParamFrame(frames[i])
		if !ok {
			t.Fatalf("#%d 不是 0x10 [View40, 行] 单属性帧: % x", i, frames[i])
		}
		if row != w.row || index != playerIdx(w.param) || value != w.value {
			t.Errorf("#%d = 行 %d idx %d 值 0x%x, want 行 %d idx %d 值 0x%x（%s）", i, row, index, value,
				w.row, playerIdx(w.param), w.value, w.param)
		}
	}
	if got := frames[0]; got[0] != 0x10 || got[1] != 1 || got[6] != 0xdd || got[14] != 130 || got[15] != 0 {
		t.Errorf("221 行帧 = % x", got)
	}
}

// TestReadyFramesSkillParamsPlacement 就绪簇编排：参数帧在视图族之后、玩家对象属性帧
// （0x10 x=0）之前，连续、按给定次序；没有参数零帧（既有快照不变量）。
func TestReadyFramesSkillParamsPlacement(t *testing.T) {
	ctx := testContext(t)
	now := time.Now()
	bare, err := ReadyFrames(ctx, now)
	if err != nil {
		t.Fatal(err)
	}
	params := []SkillParam{{Row: 1, Param: "StiDamageAdd", Value: 130}, {Row: 3, Param: "PhyDamageMul", Value: 1.1}}
	ctx.SkillParams = params
	with, err := ReadyFrames(ctx, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(with) != len(bare)+len(params) {
		t.Fatalf("参数帧未编排: bare=%d with=%d, want +%d", len(bare), len(with), len(params))
	}
	first := -1
	for i := range with {
		if _, _, _, ok := decodeSkillParamFrame(with[i]); ok {
			if first >= 0 && i != first+len(params)-1 {
				t.Fatalf("参数帧不连续: %d / %d", first, i)
			}
			if first < 0 {
				first = i
			}
		}
	}
	if first < 0 {
		t.Fatal("没找到参数帧")
	}
	for i, p := range params {
		if row, index, _, _ := decodeSkillParamFrame(with[first+i]); row != p.Row || index != playerIdx(p.Param) {
			t.Errorf("参数帧 #%d = 行 %d idx %d, want 行 %d idx %d", i, row, index, p.Row, playerIdx(p.Param))
		}
	}
	// 之后紧跟的第一帧必须是玩家对象属性帧（0x10 x=0 obj=玩家）；之前的帧不是。
	next := with[first+len(params)]
	if next[0] != 0x10 || next[1] != 0 || binary.LittleEndian.Uint32(next[2:]) != ctx.Identity.ObjectID {
		t.Errorf("参数帧之后不是玩家对象属性帧: op=0x%02x x=%d obj=%d", next[0], next[1], binary.LittleEndian.Uint32(next[2:]))
	}
	if _, _, _, ok := decodeSkillParamFrame(with[first-1]); ok {
		t.Errorf("参数帧之前不该还有参数帧")
	}
}
