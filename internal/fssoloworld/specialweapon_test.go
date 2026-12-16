package fssoloworld

// specialweapon_test.go 特殊武器（各宗派镇派兵器 / 倚天剑）在宿主上的端到端：按数据认、
// 面板按实力点数命中波段（倚天剑的华山论剑开关恒真后只看波段）、发放与穿脱的词条记录行与
// 特效包位、招式 +10 成、实力换档补推面板。数值锚点出自 proppack.ini 原文（部署根与仓内
// testdata 同值）。数据是真实 share 树。

import (
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/condrule"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/equipdata"
	"github.com/lizhanyin/9yin-server-go/internal/modifypack"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// TestStrengthScaledCriterion 「按实力分档」的判定口径——特殊武器按数据认，认的就是它：
// 每一行都带条件、条件求得了、且只看实力点数，缺一条都不算。掺了求不了的场景门那一支
// 属性名也只有 PowerLevel（求不了的叶子不带名），要靠 Known 排除。
func TestStrengthScaledCriterion(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "share", "rule"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		"condition.ini": "[1]\nType=1\nName=PowerLevel\nPara1=<>\nmin=1\nmax=10\n[2]\nType=1\nName=PowerLevel\nPara1=<>\nmin=11\nmax=20\n" +
			"[3]\nType=19\nName=Func\nPara1=48\nPara2=0\n[4]\nType=1\nName=InteractStatus\nPara1===\nmin=173\n" +
			"[5]\nType=1\nName=Sex\nPara1===\nmin=1\n",
		"condition_formula.ini": "[101]\nFormula=1\n[102]\nFormula=2\n[103]\nFormula=1&3\n[104]\nFormula=1&4\n" +
			"[105]\nFormula=1&5\n[106]\nFormula=5\n",
	} {
		if err := os.WriteFile(filepath.Join(root, "share", "rule", name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	evaluator, err := condrule.Load(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	pack := func(conds ...string) *modifypack.Pack {
		rows := make([]modifypack.Row, 0, len(conds))
		for _, cond := range conds {
			rows = append(rows, modifypack.Row{Prop: "MaxHPAdd", Cond: cond})
		}
		return &modifypack.Pack{Rows: rows}
	}
	if !strengthScaled(pack("101", "102"), evaluator) {
		t.Error("每行按实力波段：该算")
	}
	for name, p := range map[string]*modifypack.Pack{
		"没有行":       {},
		"有不带条件的行":   pack("101", ""),
		"掺了求不了的场景门": pack("101", "103"),
		"还看宗派战状态":   pack("101", "104"),
		"还看别的属性":    pack("101", "105"), // 排序后 PowerLevel 在前——不能只看第一个
		"只看别的属性":    pack("106"),        // 只看性别——同样只有一个属性
		"条件不存在":     pack("101", "999"),
	} {
		if strengthScaled(p, evaluator) {
			t.Errorf("%s：不该算", name)
		}
	}
}

// ---- 按数据认（测试核对数据事实用的取面；行与面板都不认特殊武器，见 specialweapon.go）----

// strengthScaled 属性包是不是「按实力等级分档」的动态包：每一行都带条件，条件求得了，
// 且只看实力点数（恒真的开关不带属性名，不计）。求不了的叶子同样不带属性名——所以
// 「波段 & 求不了的场景门」要靠 Known 排除。调用方保证 pack / evaluator 非空。
func strengthScaled(pack *modifypack.Pack, evaluator *condrule.Evaluator) bool {
	if len(pack.Rows) == 0 {
		return false
	}
	for _, row := range pack.Rows {
		if !evaluator.Known(row.Cond) {
			return false
		}
		if props := evaluator.Props(row.Cond); len(props) != 1 || props[0] != "PowerLevel" {
			return false
		}
	}
	return true
}

// specialWeaponPacks 一件特殊武器的模板面：Props 是 @PropModifyPackRec、Skills 是
// @SkillModifyPackRec（源表序）。
type specialWeaponPacks struct {
	Props, Skills []string
}

// specialWeaponTable 特殊武器表：按装备目录 / 属性包集 / 条件求值器三样输入建一次；任一
// 输入换了（测试重置目录）下一次取面重建。
type specialWeaponTable struct {
	catalog   *equipdata.Catalog
	packs     *modifypack.Set
	evaluator *condrule.Evaluator
	items     map[string]specialWeaponPacks
}

// specialWeaponsCached 上一次建的表；equipCatalogMu 保护（装备目录与求值器也在那把锁后面换）。
var specialWeaponsCached *specialWeaponTable

// specialWeaponPacksOf 一件是不是特殊武器、模板包是什么；ok=false＝不是特殊武器（或装备
// 目录 / 属性包集 / 求值器还没就位）。
func specialWeaponPacksOf(configID string) (specialWeaponPacks, bool) {
	equipCatalogMu.Lock()
	catalog, packs, evaluator := equipCatalogCached, modifypack.Default(), condEvalCached
	table := specialWeaponsCached
	if table == nil || table.catalog != catalog || table.packs != packs || table.evaluator != evaluator {
		table = buildSpecialWeapons(catalog, packs, evaluator)
		specialWeaponsCached = table
	}
	equipCatalogMu.Unlock()
	found, ok := table.items[configID]
	return found, ok
}

// buildSpecialWeapons 按三样输入建表（调用方持 equipCatalogMu）；输入不全给空表。
func buildSpecialWeapons(catalog *equipdata.Catalog, packs *modifypack.Set, evaluator *condrule.Evaluator) *specialWeaponTable {
	table := &specialWeaponTable{catalog: catalog, packs: packs, evaluator: evaluator,
		items: map[string]specialWeaponPacks{}}
	if catalog != nil && packs != nil && evaluator != nil {
		catalog.Each(func(item equipdata.Item) bool {
			for _, pid := range item.Packs {
				if pack, found := packs.Prop(pid); found && strengthScaled(pack, evaluator) {
					table.items[item.ConfigID] = specialWeaponPacks{
						Props: item.Packs, Skills: item.SkillPacks,
					}
					break
				}
			}
			return true
		})
	}
	return table
}

// zhenpaiBands 镇派兵器（13 把共用包 95258 / 95259 / 95252 / 95253）各实力波段的四条属性：
// 气血上限 / 内力上限 / 轻功值上限 / 招架耐力上限。
var zhenpaiBands = map[int32][4]int32{
	5:   {1500, 200, 100, 10000},
	10:  {1500, 200, 100, 10000},
	11:  {2500, 400, 100, 15000},
	33:  {6000, 900, 150, 25000},
	67:  {12000, 1800, 200, 50000},
	100: {18000, 2700, 300, 80000},
	101: {20000, 3000, 300, 100000},
	240: {20000, 3000, 300, 100000}, // 101+ 无上限
}

// yitianBands 倚天剑（专属包 95510–95513，5 级波段 & 华山论剑开关）：气血 / 内力 /
// 招架值 / 轻功值上限——注意招架这一位是「招架值」150–2100，镇派兵器是「招架耐力」
// 上万，同名属性、量级差约 50 倍。
var yitianBands = map[int32][4]int32{
	1:  {500, 200, 20, 150},
	5:  {500, 200, 20, 150},
	6:  {1000, 400, 40, 300},
	33: {5000, 1400, 140, 1050},
	65: {11000, 2600, 260, 1950},
	66: {12000, 2800, 280, 2100},
	99: {12000, 2800, 280, 2100}, // 66+ 无上限
}

// wornPanel 已穿一把武器、实力点数 power 时的面板四条动态属性（气血 / 内力 / 轻功值 / 招架）。
func wornPanel(pl *Player, configID string, power int32) [4]int32 {
	pl.roleState.JingMaiState.PowerLevel = power
	pl.roleState.Equips = []rolestate.EquipItem{{Slot: 22, ConfigID: configID, EquipType: "Weapon"}}
	sn := entergen.PanelOf(pl.roleState, derefBookOrZero(runningBookOf(&pl.roleState))).Snapshot()
	return [4]int32{int32(sn.Slot("MaxHPAdd")), int32(sn.Slot("MaxMPAdd")),
		int32(sn.Slot("MaxQingGongPointAdd")), int32(sn.Slot("MaxParryAdd"))}
}

// TestSpecialWeaponsByData 「特殊武器」按数据认：正好是 13 把镇派兵器＋倚天剑（含限时
// 镜像条目）；60501 族的定制兵器不算（「镇派兵器（仅宗派战）」族带求不了的场景门）。
func TestSpecialWeaponsByData(t *testing.T) {
	f := equipFixture(t)
	s := f.s
	want := []string{
		"axe_leader_xt_001", "blade_leader_jyw_001", "bow_leader_mj_001", "cosh_leader_gb_001",
		"cosh_leader_wxp_001", "lstuff_leader_sl_001", "sblade_leader_jlg_001", "sthorn_leader_em_001",
		"sword_leader_jzt_001", "sword_leader_ts_001", "sword_leader_wd_001", "sword_ytj_001",
		"sword_ytj_001_s", "thorn_leader_tm_001", "zither_leader_kl_001",
	}
	var got []string
	s.equipCatalogOf().Each(func(item equipdata.Item) bool {
		if _, ok := specialWeaponPacksOf(item.ConfigID); ok {
			got = append(got, item.ConfigID)
		}
		return true
	})
	sort.Strings(got)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("特殊武器名单 = %v\nwant %v", got, want)
	}
	for _, plain := range []string{"axe_leader_xt_master_60501", "sword_60501", "blade_10101", "no_such_item"} {
		if packs, ok := specialWeaponPacksOf(plain); ok {
			t.Errorf("%s 不该算特殊武器: %+v", plain, packs)
		}
	}
	// 模板面：镇派兵器 4 条属性包＋招式包；倚天剑只有 4 条属性包。EffectPackID 不在这份面里——
	// 所有装备行都从装备属性取面带（TestEquipRowsCarryTemplateEffectPack）。
	lengyue, _ := specialWeaponPacksOf("blade_leader_jyw_001")
	if want := (specialWeaponPacks{Props: []string{"95258", "95259", "95252", "95253"},
		Skills: []string{"9659", "9679", "9699", "9719", "9739", "10562", "12715"}}); !reflect.DeepEqual(lengyue, want) {
		t.Errorf("冷月刀模板面 = %+v, want %+v", lengyue, want)
	}
	yitian, _ := specialWeaponPacksOf("sword_ytj_001")
	if want := (specialWeaponPacks{Props: []string{"95510", "95511", "95512", "95513"}}); !reflect.DeepEqual(yitian, want) {
		t.Errorf("倚天剑模板面 = %+v, want %+v", yitian, want)
	}
}

// TestSpecialWeaponPanelByStrength 面板按实力点数命中波段（活算）：镇派兵器 10 级一档、
// 倚天剑 5 级一档（开关族恒真后只看波段）；实力 0 点两把都不命中（波段从 1 点起）。
func TestSpecialWeaponPanelByStrength(t *testing.T) {
	f := equipFixture(t)
	for _, tc := range []struct {
		config string
		bands  map[int32][4]int32
	}{
		{"blade_leader_jyw_001", zhenpaiBands},
		{"sword_ytj_001", yitianBands},
	} {
		powers := make([]int32, 0, len(tc.bands))
		for power := range tc.bands {
			powers = append(powers, power)
		}
		sort.Slice(powers, func(i, j int) bool { return powers[i] < powers[j] })
		for _, power := range powers {
			if got := wornPanel(f.pl, tc.config, power); got != tc.bands[power] {
				t.Errorf("%s 实力 %d：面板 = %v, want %v", tc.config, power, got, tc.bands[power])
			}
		}
		if got := wornPanel(f.pl, tc.config, 0); got != [4]int32{} {
			t.Errorf("%s 实力 0：面板 = %v, want 全 0", tc.config, got)
		}
	}
	// 同在各自顶档：倚天剑的招架位是「招架值」2100，镇派兵器是「招架耐力」50000。
	if zhenpai, yitian := wornPanel(f.pl, "blade_leader_jyw_001", 67), wornPanel(f.pl, "sword_ytj_001", 66); zhenpai[3] != 50000 || yitian[3] != 2100 {
		t.Errorf("招架位：冷月刀 %d / 倚天剑 %d, want 50000 / 2100", zhenpai[3], yitian[3])
	}
	// 60501 族定制兵器的「仅宗派战」族：本服没有宗派战，四条都不计（原行为）。
	if got := wornPanel(f.pl, "axe_leader_xt_master_60501", 67); got != [4]int32{} {
		t.Errorf("六伤玉斧的仅宗派战词条 = %v, want 全 0", got)
	}
}

// itemRecordRows 一批帧里的物品记录行（0x11 target=1 单行帧）："表名=首列"。
func itemRecordRows(frames [][]byte) []string {
	var out []string
	for _, frame := range frames {
		if len(frame) == 20 && frame[0] == 0x11 && frame[1] == 1 && binary.LittleEndian.Uint16(frame[14:]) == 1 {
			record, _ := clientdata.RecordSchemaByIndex(int(binary.LittleEndian.Uint16(frame[10:])))
			out = append(out, fmt.Sprintf("%s=%d", record.Name, binary.LittleEndian.Uint32(frame[16:])))
		}
	}
	return out
}

// lengyueRecords 冷月刀的词条记录行（属性包倒序在前、招式包倒序在后——行加是插行 0）。
func lengyueRecords() []string {
	out := []string{}
	for _, id := range []int{95253, 95252, 95259, 95258} {
		out = append(out, "PropModifyPackRec="+strconv.Itoa(id))
	}
	for _, id := range []int{12715, 10562, 9739, 9719, 9699, 9679, 9659} {
		out = append(out, "SkillModifyPackRec="+strconv.Itoa(id))
	}
	return out
}

// textOf 一批已取出的帧的可读串（buffText 的纯函数形）。
func textOf(f *combatFixture, frames [][]byte) []string {
	out := combatText(f.s, f.pl, f.monster, frames)
	for i, item := range out {
		if m := buffSlotRe.FindStringSubmatch(item); m != nil {
			out[i] = m[1] + m[2] + "T,0"
		}
	}
	return out
}

// dollRowOf 一批帧里的纸娃娃行（视图 1 的 0x18）解成的「名=值」串；没有给空串。
func dollRowOf(t *testing.T, frames [][]byte) string {
	t.Helper()
	for _, frame := range frames {
		if len(frame) > 7 && frame[0] == 0x18 && int32(binary.LittleEndian.Uint16(frame[1:])) == equipViewWire {
			return decodeViewRow(t, frame)
		}
	}
	return ""
}

// TestSpecialWeaponGrantAndWearFrames 发放入包与穿戴：行上带特效包、不带 PropBuilt，
// 词条走记录行（属性包 / 招式包）；穿上后面板吃到四条属性，脱下归零；招式 +10 成进
// equippedSkillBonus。
func TestSpecialWeaponGrantAndWearFrames(t *testing.T) {
	f := equipFixture(t)
	s, pl := f.s, f.pl
	pl.roleState.Sex = 1
	pl.roleState.Equips, pl.roleState.BagItems = nil, nil
	pl.roleState.JingMaiState.PowerLevel = 67

	item, push, err := s.grantBagItem(pl, "blade_leader_jyw_001", 1, 2)
	if err != nil {
		t.Fatal(err)
	}
	if item.Props != nil || item.Skills != nil {
		t.Fatalf("特殊武器不该往实例里烙词条（面板以模板包为准）: %+v", item.ItemTraits)
	}
	// 0x19 预清 + 0x18 行 + 0x19 镜像清位 + 4 属性包 + 7 招式包。
	if len(push) != 14 {
		t.Fatalf("入包帧组 = %d 帧, want 14", len(push))
	}
	row := decodeViewRow(t, push[1])
	if !strings.Contains(row, "ConfigID=blade_leader_jyw_001") || !strings.Contains(row, "EffectPackID=1715") || strings.Contains(row, "PropBuilt") {
		t.Errorf("背包行应带 EffectPackID=1715、不带 PropBuilt: %s", row)
	}
	if got := itemRecordRows(push); !reflect.DeepEqual(got, lengyueRecords()) {
		t.Errorf("入包记录行 = %v\nwant %v", got, lengyueRecords())
	}
	for _, frame := range push[3:] {
		if obj, own := binary.LittleEndian.Uint32(frame[2:]), binary.LittleEndian.Uint32(frame[6:]); obj != 121 || int(own) != item.Slot {
			t.Fatalf("记录行寻址 = 视图 %d / 槽 %d, want 121 / %d", obj, own, item.Slot)
		}
	}

	// 穿上：纸娃娃行带特效包＋记录行；面板 diff 推四条动态属性。
	s.markPanelSynced(pl)
	buffText(f)
	s.moveEquip(pl, 121, int32(item.Slot), 0)
	frames := f.take()
	if doll := dollRowOf(t, frames); !strings.Contains(doll, "EffectPackID=1715") || strings.Contains(doll, "PropBuilt") {
		t.Errorf("纸娃娃行应带 EffectPackID=1715、不带 PropBuilt: %s", doll)
	}
	if got := itemRecordRows(frames); !reflect.DeepEqual(got, lengyueRecords()) {
		t.Errorf("穿戴记录行 = %v\nwant %v", got, lengyueRecords())
	}
	got := strings.Join(textOf(f, frames), " | ")
	for _, want := range []string{"me:MaxHPAdd=12000", "me:MaxMPAdd=1800", "me:MaxQingGongPointAdd=200", "me:MaxParryAdd=50000"} {
		if !strings.Contains(got, want) {
			t.Errorf("穿上冷月刀后面板缺 %s：\n%s", want, got)
		}
	}
	// 招式 +10 成：skillpack 9659 的五行（血杀刀第 3 招五系威力各 +1.0）。
	var bonus []SkillBonus
	for _, param := range []string{"JujDamageMul", "MasDamageMul", "NegDamageMul", "PhyDamageMul", "StiDamageMul"} { // 按参数名升序
		bonus = append(bonus, SkillBonus{Param: param, Mode: 0, Value: 1})
	}
	if bonusOf := s.equippedSkillBonus(&pl.roleState, "CS_jy_xsd03"); !reflect.DeepEqual(bonusOf, bonus) {
		t.Errorf("冷月刀给 CS_jy_xsd03 的加成 = %+v, want %+v", bonusOf, bonus)
	}

	// 脱下：四条归零，招式加成没了。
	buffText(f)
	s.moveUnequip(pl, 22, 121, 0)
	got = strings.Join(buffText(f), " | ")
	for _, want := range []string{"me:MaxHPAdd=0", "me:MaxMPAdd=0", "me:MaxQingGongPointAdd=0", "me:MaxParryAdd=0"} {
		if !strings.Contains(got, want) {
			t.Errorf("脱下冷月刀后面板缺 %s：\n%s", want, got)
		}
	}
	if bonusOf := s.equippedSkillBonus(&pl.roleState, "CS_jy_xsd03"); len(bonusOf) != 0 {
		t.Errorf("脱下后不该还有招式加成: %+v", bonusOf)
	}
}

// TestPowerLevelChangeRepushesSpecialWeapon 实力换档：穿着镇派兵器时实力点数跨波段，四条
// 动态属性换档并补推面板（先血蓝后变化的位）；没穿特殊武器零面板帧；没基线的会话不推。
func TestPowerLevelChangeRepushesSpecialWeapon(t *testing.T) {
	f := equipFixture(t)
	s, pl := f.s, f.pl
	wear := func(config string) {
		pl.roleState.Equips = nil
		if config != "" {
			pl.roleState.Equips = []rolestate.EquipItem{{Slot: 22, ConfigID: config, EquipType: "Weapon"}}
		}
	}
	wear("blade_leader_jyw_001")
	pl.roleState.JingMaiState.PowerLevel = 5
	s.markPanelSynced(pl)
	buffText(f)
	s.applyPowerLevel(pl, 67, s.powerTitle(67))
	got := strings.Join(buffText(f), " | ")
	for _, want := range []string{"me:PowerLevel=67", "me:MaxHPAdd=12000", "me:MaxMPAdd=1800", "me:MaxQingGongPointAdd=200", "me:MaxParryAdd=50000", "me:HP=", "me:MP="} {
		if !strings.Contains(got, want) {
			t.Errorf("换档后缺 %s：\n%s", want, got)
		}
	}
	// 血蓝帧在面板位之前（上限变了先对齐当前血蓝）。
	if hp, add := strings.Index(got, "me:HP="), strings.Index(got, "me:MaxHPAdd="); hp < 0 || add < 0 || hp > add {
		t.Errorf("血蓝帧应排在面板位之前：\n%s", got)
	}
	// 没穿特殊武器：实力变了面板不变，不发面板帧。
	wear("")
	s.markPanelSynced(pl)
	buffText(f)
	s.applyPowerLevel(pl, 90, s.powerTitle(90))
	if got := strings.Join(buffText(f), " | "); strings.Contains(got, "me:HP=") || strings.Contains(got, "me:MaxHPAdd=") {
		t.Errorf("没穿特殊武器不该发面板帧：\n%s", got)
	} else if !strings.Contains(got, "me:PowerLevel=90") {
		t.Errorf("实力帧照发：\n%s", got)
	}
	// 没基线（没经过登录 / 切图整推的会话）：不推，随后的整推自带新值；战斗侧的面板视图
	// 照样作废（下一次取按新实力重建）。
	wear("sword_ytj_001")
	pl.panelSynced = nil
	pl.panel = map[string]float64{"PowerLevel": 5}
	buffText(f)
	s.applyPowerLevel(pl, 66, s.powerTitle(66))
	if got := strings.Join(buffText(f), " | "); strings.Contains(got, "me:HP=") || strings.Contains(got, "me:MaxParryAdd=") {
		t.Errorf("没基线不该发面板帧：\n%s", got)
	}
	if pl.panel != nil {
		t.Errorf("没基线也要作废战斗侧的面板视图：仍是 %v", pl.panel)
	}
	// GM 钉住走同一条路：倚天剑 5 → 6 点换到第 2 档。
	wear("sword_ytj_001")
	pl.roleState.JingMaiState.PowerLevel = 5
	s.markPanelSynced(pl)
	buffText(f)
	s.applyPowerLevel(pl, 6, s.powerTitle(6))
	if got := strings.Join(buffText(f), " | "); !strings.Contains(got, "me:MaxHPAdd=1000") || !strings.Contains(got, "me:MaxParryAdd=300") {
		t.Errorf("倚天剑 5 → 6 点应换到第 2 档：\n%s", got)
	}
}

// rowHas 一行解码串（「名=值|…」）里有没有这一位（按整段比，16215 不匹配 162150）。
func rowHas(row, kv string) bool {
	for _, field := range strings.Split(row, "|") {
		if field == kv {
			return true
		}
	}
	return false
}

// TestEquipRowsCarryTemplateEffectPack 所有装备行都带模板的 EffectPackID（官服行同款：模板
// 有才带、带的是模板值；用户 2026-12-10 裁决「加上」）。锚点取官服抓包里出现过的四件与两把
// 特殊武器；入包行、纸娃娃行同值；模板没有的不带。
func TestEquipRowsCarryTemplateEffectPack(t *testing.T) {
	equipFixture(t)
	for config, want := range map[string]string{
		"helmet_veil_40403": "16215", "ng_ss_5_1": "21021", "zs_hs_5_1": "21044", "zs_hs_5_2": "21045",
		"blade_leader_jyw_001": "1715", "sword_ytj_001": "1029",
	} {
		item, ok := equipCatalogCached.Item(config)
		if !ok || item.EffectPackID != want {
			t.Fatalf("%s：模板 EffectPackID = %q（目录里有＝%t）, want %s", config, item.EffectPackID, ok, want)
		}
		kv := "EffectPackID=" + want
		bag, err := entergen.BagItemPushFrames(rolestate.BagItem{Slot: 7, ConfigID: config,
			EquipType: item.EquipType, ItemType: item.ItemType, ViewID: 2, Amount: 1})
		if err != nil {
			t.Fatal(err)
		}
		if row := decodeViewRow(t, bag[1]); !rowHas(row, kv) {
			t.Errorf("%s 入包行应带 %s: %s", config, kv, row)
		}
		doll, err := entergen.EquipRowPushFrames(rolestate.EquipItem{Slot: 1, ConfigID: config,
			EquipType: item.EquipType, ItemType: item.ItemType})
		if err != nil {
			t.Fatal(err)
		}
		if row := decodeViewRow(t, doll[0]); !rowHas(row, kv) {
			t.Errorf("%s 纸娃娃行应带 %s: %s", config, kv, row)
		}
	}
	// 模板没有特效包的件不带（不发 0）：取目录里 ConfigID 排最前的一件。
	plain := ""
	equipCatalogCached.Each(func(item equipdata.Item) bool {
		if item.EffectPackID == "" && (plain == "" || item.ConfigID < plain) {
			plain = item.ConfigID
		}
		return true
	})
	if plain == "" {
		t.Fatal("目录里找不到没有特效包的装备")
	}
	item, _ := equipCatalogCached.Item(plain)
	bag, err := entergen.BagItemPushFrames(rolestate.BagItem{Slot: 7, ConfigID: plain,
		EquipType: item.EquipType, ItemType: item.ItemType, ViewID: 2, Amount: 1})
	if err != nil {
		t.Fatal(err)
	}
	if row := decodeViewRow(t, bag[1]); strings.Contains(row, "EffectPackID") {
		t.Errorf("%s 模板没有特效包，行上不该带: %s", plain, row)
	}
}
