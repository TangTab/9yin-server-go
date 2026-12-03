package fssoloworld

// normalattack_test.go View41 基础普攻容器：行集逐列对官服（资料\初始账号登陆-跳过引导-男
// #2154..#2162、#898..#905：CreateView cap=512＋zs_normal_00..14,16 共 16 行），换装时
// CanUse 差分（建号-05-轻功2 #902 / #7156），暗器槽 23，登录自愈。

import (
	"encoding/binary"
	"strconv"
	"strings"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// officialNormalAttackRows 官服 view41 行（空手新号登录）：1 基行号 → 列（值按
// decodeViewRow 口径：整数原样、浮点去掉 .0）。行 8（zs_normal_07）在抓包里被流尾截断，
// 不入夹具——其余 15 行覆盖全部列形。
var officialNormalAttackRows = map[int]string{
	1:  "ItemType=1000|ConfigID=zs_normal_00|CanUse=1|StaticData=13|Level=1|VarPropNo=241|Quality=1|WuXing=5|TargetShapePara1=120|TargetShapePara2=2|CoolDownTime=1200|HPHealMul=1|MPHealMul=1|PhyDamageMul=1|StiDamageMul=1|JujDamageMul=1|NegDamageMul=1|MasDamageMul=1|Flow=1",
	2:  "ItemType=1000|ConfigID=zs_normal_01|StaticData=14|UseLimit=1|Level=1|VarPropNo=261|Quality=1|WuXing=1|TargetShapePara1=120|TargetShapePara2=2|CoolDownTime=1200|HPHealMul=1|MPHealMul=1|PhyDamageMul=1|StiDamageMul=1|JujDamageMul=1|NegDamageMul=1|MasDamageMul=1|Flow=280",
	3:  "ItemType=1000|ConfigID=zs_normal_02|StaticData=15|UseLimit=2|Level=1|VarPropNo=281|Quality=1|WuXing=2|TargetShapePara1=120|TargetShapePara2=2|CoolDownTime=1200|HPHealMul=1|MPHealMul=1|PhyDamageMul=1|StiDamageMul=1|JujDamageMul=1|NegDamageMul=1|MasDamageMul=1|Flow=281",
	4:  "ItemType=1000|ConfigID=zs_normal_03|StaticData=16|UseLimit=3|Level=1|VarPropNo=301|Quality=1|WuXing=2|TargetShapePara1=120|TargetShapePara2=2|CoolDownTime=1200|HPHealMul=1|MPHealMul=1|PhyDamageMul=1|StiDamageMul=1|JujDamageMul=1|NegDamageMul=1|MasDamageMul=1|Flow=282",
	5:  "ItemType=1000|ConfigID=zs_normal_04|StaticData=2627|UseLimit=4|Level=1|VarPropNo=52521|Quality=1|WuXing=1|TargetShapePara1=120|TargetShapePara2=2|CoolDownTime=1200|HPHealMul=1|MPHealMul=1|PhyDamageMul=1|StiDamageMul=1|JujDamageMul=1|NegDamageMul=1|MasDamageMul=1|Flow=3482",
	6:  "ItemType=1000|ConfigID=zs_normal_05|StaticData=17|UseLimit=5|Level=1|VarPropNo=321|Quality=1|WuXing=5|TargetShapePara1=120|TargetShapePara2=2|CoolDownTime=1200|HPHealMul=1|MPHealMul=1|PhyDamageMul=1|StiDamageMul=1|JujDamageMul=1|NegDamageMul=1|MasDamageMul=1|Flow=284",
	7:  "ItemType=1000|ConfigID=zs_normal_06|StaticData=18|UseLimit=6|Level=1|VarPropNo=341|Quality=1|WuXing=2|TargetShapePara1=120|TargetShapePara2=2|CoolDownTime=1200|HPHealMul=1|MPHealMul=1|PhyDamageMul=1|StiDamageMul=1|JujDamageMul=1|NegDamageMul=1|MasDamageMul=1|Flow=285",
	9:  "ItemType=1000|ConfigID=zs_normal_08|StaticData=20|UseLimit=8|Level=1|VarPropNo=381|Quality=1|WuXing=1|TargetShapePara1=120|TargetShapePara2=2|CoolDownTime=1200|HPHealMul=1|MPHealMul=1|PhyDamageMul=1|StiDamageMul=1|JujDamageMul=1|NegDamageMul=1|MasDamageMul=1|Flow=287",
	10: "ItemType=1000|ConfigID=zs_normal_09|StaticData=17636|UseLimit=555|Level=1|VarPropNo=352701|Quality=1|WuXing=5|TargetShapePara1=120|TargetShapePara2=2|CoolDownTime=1200|HPHealMul=1|MPHealMul=1|PhyDamageMul=1|StiDamageMul=1|JujDamageMul=1|NegDamageMul=1|MasDamageMul=1|Flow=37874",
	11: "ItemType=1000|ConfigID=zs_normal_10|StaticData=17637|UseLimit=556|Level=1|VarPropNo=352721|Quality=1|WuXing=5|TargetShapePara1=120|TargetShapePara2=2|CoolDownTime=1200|HPHealMul=1|MPHealMul=1|PhyDamageMul=1|StiDamageMul=1|JujDamageMul=1|NegDamageMul=1|MasDamageMul=1|Flow=37875",
	12: "ItemType=1000|ConfigID=zs_normal_11|StaticData=17638|UseLimit=557|Level=1|VarPropNo=352741|Quality=1|WuXing=5|TargetShapePara1=120|TargetShapePara2=2|CoolDownTime=1200|HPHealMul=1|MPHealMul=1|PhyDamageMul=1|StiDamageMul=1|JujDamageMul=1|NegDamageMul=1|MasDamageMul=1|Flow=37876",
	13: "ItemType=1000|ConfigID=zs_normal_12|StaticData=17635|UseLimit=554|Level=1|VarPropNo=352681|Quality=1|WuXing=5|TargetShapePara1=120|TargetShapePara2=2|CoolDownTime=1200|HPHealMul=1|MPHealMul=1|PhyDamageMul=1|StiDamageMul=1|JujDamageMul=1|NegDamageMul=1|MasDamageMul=1|Flow=37877",
	14: "ItemType=1000|ConfigID=zs_normal_13|StaticData=17938|UseLimit=570|Level=1|VarPropNo=358741|Quality=1|WuXing=5|TargetShapePara1=120|TargetShapePara2=2|CoolDownTime=1200|HPHealMul=1|MPHealMul=1|PhyDamageMul=1|StiDamageMul=1|JujDamageMul=1|NegDamageMul=1|MasDamageMul=1|Flow=38698",
	15: "ItemType=1000|ConfigID=zs_normal_14|StaticData=18367|UseLimit=589|Level=1|VarPropNo=367321|TargetShapePara2=25|CoolDownTime=1200|HPHealMul=1|MPHealMul=1|PhyDamageMul=1|StiDamageMul=1|JujDamageMul=1|NegDamageMul=1|MasDamageMul=1|Flow=40430",
	16: "ItemType=1000|ConfigID=zs_normal_16|StaticData=20163|UseLimit=637|Level=1|VarPropNo=403241|TargetShapePara1=120|TargetShapePara2=2|CoolDownTime=1200|HPHealMul=1|MPHealMul=1|PhyDamageMul=1|StiDamageMul=1|JujDamageMul=1|NegDamageMul=1|MasDamageMul=1|Flow=46258",
}

// TestNormalAttackViewFramesOfficial 行集逐列对官服：建视图 cap=512、16 行、行内 CanUse
// 只有空手那一行、不带 MaxLevel。
func TestNormalAttackViewFramesOfficial(t *testing.T) {
	s, pl := newCustomTestServer(t)
	if s.skillCatalog() == nil {
		t.Skip("数据根没有技能产物")
	}
	frames, err := entergen.NormalAttackViewFrames(pl.roleState)
	if err != nil {
		t.Fatal(err)
	}
	if len(frames) != 17 {
		t.Fatalf("帧数 = %d, want 1 建视图 + 16 行", len(frames))
	}
	first := frames[0]
	if first[0] != 0x15 || binary.LittleEndian.Uint16(first[1:]) != entergen.ViewportNormalAttack ||
		binary.LittleEndian.Uint16(first[3:]) != 512 {
		t.Errorf("建视图帧 = % x, want 0x15 v=41 cap=512", first)
	}
	for i, frame := range frames[1:] {
		if frame[0] != 0x18 || binary.LittleEndian.Uint16(frame[1:]) != entergen.ViewportNormalAttack ||
			int(binary.LittleEndian.Uint16(frame[3:])) != i+1 {
			t.Fatalf("第 %d 帧不是 view41 的第 %d 行: % x", i+1, i+1, frame)
		}
		want, ok := officialNormalAttackRows[i+1]
		if !ok {
			continue
		}
		if got := decodeViewRow(t, frame); got != want {
			t.Errorf("行 %d\n got  %s\n want %s", i+1, got, want)
		}
	}
	if cols := decodeViewRow(t, frames[8]); !strings.Contains(cols, "ConfigID=zs_normal_07|") || strings.Contains(cols, "MaxLevel=") {
		t.Errorf("行 8（抓包里被截断）应来自目录且不带 MaxLevel: %s", cols)
	}
}

// decodeNormalAttackProp View41 单属性帧（0x10 x=1 obj=41 owner=行 n=1）解成 行 / 属性名 / 值。
func decodeNormalAttackProp(t *testing.T, frame []byte) (row int, prop, value string) {
	t.Helper()
	if len(frame) != 15 || frame[0] != 0x10 || frame[1] != 1 ||
		binary.LittleEndian.Uint32(frame[2:]) != entergen.ViewportNormalAttack ||
		binary.LittleEndian.Uint16(frame[10:]) != 1 {
		t.Fatalf("不是 View41 单属性帧: % x", frame)
	}
	idx := int(binary.LittleEndian.Uint16(frame[12:]))
	entry, ok := clientdata.PropertyByIndex(idx)
	if !ok {
		t.Fatalf("属性表里没有 idx %d: %x", idx, frame)
	}
	if entry.Type != clientdata.WireByte {
		t.Fatalf("属性 %s 线型 %d: % x", entry.Name, entry.Type, frame)
	}
	return int(binary.LittleEndian.Uint32(frame[6:])), entry.Name, strconv.Itoa(int(frame[14]))
}

// TestNormalAttackCanUseDeltaFrames 换装后普攻行的 CanUse 按变化补推：空手只有行 1；穿单手剑
// （ItemType 102）多出行 3（zs_normal_02，官服 #902 同形）；脱下推行 3 CanUse=0（官服
// #7156）；同槽换刀并行推行 2 CanUse=1、行 3 CanUse=0，按行号升序。
func TestNormalAttackCanUseDeltaFrames(t *testing.T) {
	s, pl := newCustomTestServer(t)
	if s.skillCatalog() == nil {
		t.Skip("数据根没有技能产物")
	}
	s.markSkillParamsSynced(pl)
	if len(pl.normalCanUseSynced) != 16 {
		t.Fatalf("基线应有 16 行: %v", pl.normalCanUseSynced)
	}
	for row, usable := range pl.normalCanUseSynced {
		if usable != (row == 1) {
			t.Fatalf("空手时只有 zs_normal_00 可用，got %v", pl.normalCanUseSynced)
		}
	}
	if got := s.normalAttackCanUseDeltaFrames(pl); len(got) != 0 {
		t.Fatalf("没换装应零帧: %x", got)
	}
	sword := rolestate.EquipItem{Slot: 22, ConfigID: "sword_60501", EquipType: "Weapon", ItemType: 102}
	pl.roleState.Equips = []rolestate.EquipItem{sword}
	got := s.normalAttackCanUseDeltaFrames(pl)
	if len(got) != 1 {
		t.Fatalf("穿单手剑应只动行 3: %x", got)
	}
	// 官服帧形：15 字节 0x10 x=1 obj=41 owner=行 n=1 CanUse=1。
	if row, prop, value := decodeNormalAttackProp(t, got[0]); row != 3 || prop != "CanUse" || value != "1" {
		t.Errorf("穿剑的 CanUse 帧 = %d %s=%s, want 3 CanUse=1", row, prop, value)
	}
	if got := s.normalAttackCanUseDeltaFrames(pl); len(got) != 0 {
		t.Errorf("没变化应零帧: %x", got)
	}
	// 脱下：行 3 CanUse=0（官服 #7156 同形）。
	pl.roleState.Equips = nil
	if got := s.normalAttackCanUseDeltaFrames(pl); len(got) != 1 {
		t.Fatalf("脱下应只动行 3: %x", got)
	} else if row, prop, value := decodeNormalAttackProp(t, got[0]); row != 3 || prop != "CanUse" || value != "0" {
		t.Errorf("脱下的 CanUse 帧 = %d %s=%s, want 3 CanUse=0", row, prop, value)
	}
	// 同槽换刀（ItemType 101）：先穿回单手剑（行 3 CanUse=1），再换刀——行 2 CanUse=1、
	// 行 3 CanUse=0，按行号升序。
	pl.roleState.Equips = []rolestate.EquipItem{sword}
	s.normalAttackCanUseDeltaFrames(pl)
	pl.roleState.Equips = []rolestate.EquipItem{{Slot: 22, ConfigID: "blade_jy_10101", EquipType: "Weapon", ItemType: 101}}
	got = s.normalAttackCanUseDeltaFrames(pl)
	if len(got) != 2 {
		t.Fatalf("换刀应动行 2、行 3: %x", got)
	}
	if row, _, value := decodeNormalAttackProp(t, got[0]); row != 2 || value != "1" {
		t.Errorf("第 1 帧 = 行 %d CanUse=%s, want 2 CanUse=1", row, value)
	}
	if row, _, value := decodeNormalAttackProp(t, got[1]); row != 3 || value != "0" {
		t.Errorf("第 2 帧 = 行 %d CanUse=%s, want 3 CanUse=0", row, value)
	}
	// 没有基线（没经过整推的会话）：以此刻建基线、不推。
	pl.normalCanUseSynced = nil
	if got := s.normalAttackCanUseDeltaFrames(pl); len(got) != 0 || !pl.normalCanUseSynced[2] || pl.normalCanUseSynced[3] {
		t.Errorf("没基线应只建基线: frames=%x synced=%v", got, pl.normalCanUseSynced)
	}
}

// TestEquipSlotShotWeapon 暗器穿 23 槽（equipbox.ini ShotWeapon=23；此前错并进武器槽 22）；
// 武器仍 22；显式报槽不符拒收。
func TestEquipSlotShotWeapon(t *testing.T) {
	if got := equipSlotForEquipType("ShotWeapon", 0, nil); got != 23 {
		t.Errorf("暗器自动槽 = %d, want 23", got)
	}
	if got := equipSlotForEquipType("Weapon", 0, nil); got != 22 {
		t.Errorf("武器自动槽 = %d, want 22", got)
	}
	if got := equipSlotForEquipType("ShotWeapon", 22, nil); got != 0 {
		t.Errorf("暗器报到武器槽应拒收, got %d", got)
	}
}

// TestNormalAttackLoginPrepare 登录自愈：快捷栏里绑死的普攻条目改 func/normal_attack；错穿在
// 武器槽 22 的暗器挪到 23；23 槽已被占着就不挪。
func TestNormalAttackLoginPrepare(t *testing.T) {
	s, pl := newCustomTestServer(t)
	pl.roleState.Shortcuts = []rolestate.ShortcutRow{
		{Index: 0, Kind: "skill", ID: "zs_normal_00"},
		{Index: 1, Kind: "skill", ID: "CS_jh_cqgf01"},
		{Index: 2, Kind: "func", ID: "normal_attack"},
	}
	pl.roleState.Equips = []rolestate.EquipItem{{Slot: 22, ConfigID: "claws_jy_10101", EquipType: "ShotWeapon", ItemType: 116}}
	s.normalAttackLoginPrepare(pl)
	rows := pl.roleState.Shortcuts
	if rows[0] != (rolestate.ShortcutRow{Index: 0, Kind: "func", ID: "normal_attack"}) || rows[1].ID != "CS_jh_cqgf01" || rows[2].Kind != "func" {
		t.Errorf("快捷栏自愈后 = %+v", rows)
	}
	if pl.roleState.Equips[0].Slot != entergen.EquipSlotShotWeapon {
		t.Errorf("武器槽上的暗器应挪到 23, got %d", pl.roleState.Equips[0].Slot)
	}
	pl.roleState.Equips = []rolestate.EquipItem{
		{Slot: 22, ConfigID: "shot_old", EquipType: "ShotWeapon", ItemType: 113},
		{Slot: 23, ConfigID: "shot_new", EquipType: "ShotWeapon", ItemType: 114},
	}
	s.normalAttackLoginPrepare(pl)
	if pl.roleState.Equips[0].Slot != 22 {
		t.Errorf("23 槽已被占着不该再挪: %+v", pl.roleState.Equips)
	}
}
