package fssoloworld

// equippanel_test.go 装备在宿主上的端到端（装备系统模型设计书 §七 的验收锚点）：穿脱的
// 面板 diff（官服布衣 18↔12）、获取时生成 UID、穿戴门槛、招式加成的聚合、套装 buff
// 进面板、幻化只换外观。数据是真实 share 树。

import (
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/attrspace"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/equipdata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// equipFixture 进场（连带登记装备 / buff / 条件取面）后的战斗夹具。
func equipFixture(t *testing.T) *combatFixture {
	t.Helper()
	f := newCombatFixture(t, 1, nil)
	// 内功目录是进程级缓存：别的用例的清理会撤掉面板登记面，这里先清缓存再进场，
	// 让进场重新登记（装备 / buff / 条件取面都挂在这一次登记上）。
	resetNeiGongCatalog()
	t.Cleanup(resetNeiGongCatalog)
	if !f.s.storeLoadEnter(0, storeEnterPayload(f.pl)) {
		t.Fatal("storeLoadEnter rejected")
	}
	// 面板的取面登记跟着内功目录的首次装载走；战斗夹具的进场不一定走到那一步，
	// 这里显式触发一次并核对八个取面都在。（轻功心法取面随大轻功目录另一次登记，
	// 数据根没有轻功目录时它就是没登记——与这里核对的面无关，比之前抹掉。）
	f.s.neiGongCatalogOf()
	reg := entergen.Registered()
	reg.QingGongPacks = false
	if reg != (entergen.Registrations{NeiGongPacks: true, NeiGongEquipPacks: true, FormulaEval: true,
		BuffPacks: true, EquipItems: true, CondEval: true, EquipLooks: true}) {
		t.Fatalf("面板取面没登记全: %+v", reg)
	}
	if f.s.equipCatalogOf() == nil {
		t.Skip("数据根没有装备目录")
	}
	buffText(f) // 丢掉进场帧
	return f
}

// TestWearUnequipPanelDelta 官服穿脱锚点：布衣三件 PhyDef 18，脱一件 12，穿回 18；
// UID 与实例属性面随件在背包 / 装备栏之间携带。
func TestWearUnequipPanelDelta(t *testing.T) {
	f := equipFixture(t)
	s, pl := f.s, f.pl
	pl.roleState.Sex = 1 // 夹具角色的性别没定；穿戴门槛按性别判（存档 Sex：1 男 / 2 女）
	pl.roleState.Equips = rolestate.StarterEquips(1, "ROLE", 1000)
	s.markPanelSynced(pl)

	s.moveUnequip(pl, 3, 121, 5)
	if got := strings.Join(buffText(f), " | "); !strings.Contains(got, "me:PhyDef=12") {
		t.Fatalf("脱一件后应推 PhyDef=12: %v", got)
	}
	var bag *rolestate.BagItem
	for i := range pl.roleState.BagItems {
		if pl.roleState.BagItems[i].ConfigID == "cloth_b0001" {
			bag = &pl.roleState.BagItems[i]
		}
	}
	if bag == nil || bag.UID != "ROLE-001-1000-0001" {
		t.Fatalf("脱下入包的那件 UID = %+v, want ROLE-001-1000-0001", bag)
	}

	s.moveEquip(pl, int32(entergen.BagWireViewOf(bag.ViewID)), int32(bag.Slot), 0)
	if got := strings.Join(buffText(f), " | "); !strings.Contains(got, "me:PhyDef=18") {
		t.Fatalf("穿回应推 PhyDef=18: %v", got)
	}
	for _, equip := range pl.roleState.Equips {
		if equip.Slot == 3 && equip.UID != "ROLE-001-1000-0001" {
			t.Errorf("穿回的 UID = %q, want ROLE-001-1000-0001（跨穿脱稳定）", equip.UID)
		}
	}
}

// TestGrantItemGeneratesUID 获取时生成 UID（裁决 Q-E7）：两件同模板的装备 ID 不同；
// 品质 / 耐久取模板写进实例，开光＝次数上限＋链头、已开次数从 0 起（equipbuild.go）；
// 旧档没有 RoleUID 时从已有装备的 UID 前缀回落。
func TestGrantItemGeneratesUID(t *testing.T) {
	f := equipFixture(t)
	s, pl := f.s, f.pl
	pl.roleState.Equips, pl.roleState.BagItems, pl.roleState.RoleUID = nil, nil, "ROLE9"
	a, push, err := s.grantBagItem(pl, "blade_10101", 1, 2) // 新手木刀：品质木、开光上限 2
	if err != nil {
		t.Fatal(err)
	}
	b, _, err := s.grantBagItem(pl, "blade_10101", 1, 2)
	if err != nil {
		t.Fatal(err)
	}
	if a.UID == b.UID || !strings.HasPrefix(a.UID, "ROLE9-001-") || !strings.HasPrefix(b.UID, "ROLE9-001-") {
		t.Errorf("两件新手刀的 UID = %q / %q, want 不同、前缀 ROLE9-001-", a.UID, b.UID)
	}
	if a.ColorLevel != 1 || a.BuildCount != 0 || a.MaxBuildCount != 2 {
		t.Errorf("实例属性面 = %+v, want 品质 1（木）/ 开光 0/2（新件没开过）", a.ItemTraits)
	}
	// 数据里给木刀配得出链头时新件就带上；配不出（规则表缺席）只有上限。
	tpl, _ := s.equipCatalogOf().Item("blade_10101")
	heads := s.equipBuildTables().Heads(tpl)
	if (a.BuildRule > 0) != (len(heads) > 0) || a.BuildStop {
		t.Errorf("链头规则 = %d, want %t（可选链头 %d 条）；掐断 = %t, want false", a.BuildRule, len(heads) > 0, len(heads), a.BuildStop)
	}
	if len(push) == 0 {
		t.Error("入包应发行帧")
	}
	pl.roleState.Equips = rolestate.StarterEquips(1, "OLD", 1)
	pl.roleState.RoleUID = ""
	if c, _, _ := s.grantBagItem(pl, "blade_10101", 1, 2); !strings.HasPrefix(c.UID, "OLD-001-") {
		t.Errorf("旧档的 UID = %q, want 前缀 OLD-001-（从已有装备回落）", c.UID)
	}
}

// TestCanWear 穿戴门槛：性别（NeedSex 0 男 / 1 女 / 2 不限）、穿戴条件（EquipConditionID）。
func TestCanWear(t *testing.T) {
	f := equipFixture(t)
	s := f.s
	male, female := rolestate.RoleState{Sex: 1}, rolestate.RoleState{Sex: 2}
	for _, tc := range []struct {
		name   string
		state  *rolestate.RoleState
		config string
		ok     bool
	}{
		{"女衣给男号", &male, "cloth_g0001", false},
		{"女衣给女号", &female, "cloth_g0001", true},
		{"男衣给男号", &male, "cloth_b0001", true},
		{"男衣给女号", &female, "cloth_b0001", false},
		{"不限性别", &male, "cloth001", true},
		{"目录里没有的件", &male, "no_such_item", true},
		// 穿戴条件是 Type 19 活动函数门（六伤玉斧 121212＝121194&115323、60501 家族
		// 200202）：服务端求不了、客户端拖拽前自己判过——只拦求得了且不满足的部分，
		// 门不拦（此前按「求不了＝不满足」拒收，定制武器拖进装备栏零应答）。
		{"六伤玉斧的穿戴条件是函数门，不拦", &male, "axe_leader_xt_master_60501", true},
		{"定制单剑的穿戴条件是函数门，不拦", &male, "sword_60501", true},
		{"定制单剑给女号也不拦", &female, "sword_60501", true},
	} {
		if reason := s.canWear(tc.state, tc.config); (reason == "") != tc.ok {
			t.Errorf("%s：canWear = %q, want 可穿=%t", tc.name, reason, tc.ok)
		}
	}
	// 门槛在穿装入口感是生效的：女衣给男号拒收、状态不变。
	pl := f.pl
	pl.roleState.Equips, pl.roleState.BagItems = nil, []rolestate.BagItem{{Slot: 3, ViewID: 2, ConfigID: "cloth_g0001", EquipType: "Cloth", Amount: 1}}
	s.moveEquip(pl, 121, 3, 0)
	if len(pl.roleState.Equips) != 0 || len(pl.roleState.BagItems) != 1 {
		t.Errorf("性别不符的件不该穿上: equips=%+v bag=%+v", pl.roleState.Equips, pl.roleState.BagItems)
	}
}

// TestEquippedSkillBonus 招式加成（裁决 Q-E8）：不同招式分开、同一招式累加、按引用
// 次数；模板 @SkillModifyPackRec 与实例词条都算；卸下就没有。
func TestEquippedSkillBonus(t *testing.T) {
	f := equipFixture(t)
	s := f.s
	if s.skillPacksOf() == nil {
		t.Skip("数据根没有 skillpack.ini")
	}
	// 实例词条：skillpack [1]（JN_001：Cdtime +50% / PHYDAMAGE +100 / AConsumeMP −20；JN_012：PHYDAMAGE +100）挂两次。
	st := rolestate.RoleState{Equips: []rolestate.EquipItem{{Slot: 22, ConfigID: "nope",
		ItemTraits: rolestate.ItemTraits{Skills: []string{"1", "1"}}}}}
	want := []SkillBonus{{"AConsumeMP", 0, -40, ""}, {"Cdtime", 1, 100, ""}, {"PHYDAMAGE", 0, 200, ""}}
	if got := s.equippedSkillBonus(&st, "JN_001"); !reflect.DeepEqual(got, want) {
		t.Errorf("JN_001 = %+v, want %+v", got, want)
	}
	if got := s.equippedSkillBonus(&st, "JN_012"); !reflect.DeepEqual(got, []SkillBonus{{"PHYDAMAGE", 0, 200, ""}}) {
		t.Errorf("JN_012 = %+v, want 只有自己的 PHYDAMAGE 200（不同招式分开）", got)
	}
	if got := s.equippedSkillBonus(&st, "JN_999"); len(got) != 0 {
		t.Errorf("没加成的招式 = %+v, want 空", got)
	}
	// 模板招式包：blade_40302_sell03 的 @SkillModifyPackRec。
	tpl := rolestate.RoleState{Equips: []rolestate.EquipItem{{Slot: 22, ConfigID: "blade_40302_sell03"}}}
	item, _ := s.equipCatalogOf().Item("blade_40302_sell03") // 模板里 4666 写了两行 → 两次引用
	if got := s.equippedSkillPacks(&tpl); !reflect.DeepEqual(got, item.SkillPacks) || len(got) == 0 {
		t.Errorf("模板招式包 = %v, want %v", got, item.SkillPacks)
	}
	if got := s.equippedSkillBonus(&rolestate.RoleState{}, "JN_001"); len(got) != 0 {
		t.Errorf("没穿装备 = %+v, want 空", got)
	}
}

// TestSetBuffThroughHost 套装 buff 真挂在玩家身上（2026-12-17 裁决，改 Q-E2）：套装 10004 的
// 5 品凑 6 件 → eqp_blink_2c → 招架上限加成 +1000，少一件没有；凑齐走宿主的推面板路径时
// 属性位 → BufferInfoN 槽串 → m169 挂。
func TestSetBuffThroughHost(t *testing.T) {
	f := equipFixture(t)
	s, pl := f.s, f.pl
	var set []string
	s.equipCatalogOf()
	equipCatalogCached.Each(func(item equipdata.Item) bool {
		if item.TaozhuangID == "10004" && item.Grade() == 5 {
			set = append(set, item.ConfigID)
		}
		return true
	})
	// 取名字序的前 6 件（护腕 / 鞋自带 +100 招架上限，不在其列）：凑齐后的招架上限加成位＝1000。
	sort.Strings(set)
	if len(set) < 6 {
		t.Skipf("套装 10004 的 5 品件不足 6 件（%d）", len(set))
	}
	book := derefBookOrZero(runningBookOf(&pl.roleState))
	wear := func(n int) *attrspace.Snapshot {
		pl.roleState.Equips = nil
		for i, id := range set[:n] {
			pl.roleState.Equips = append(pl.roleState.Equips, rolestate.EquipItem{Slot: 20 + i, ConfigID: id})
		}
		s.syncEquipBuffs(pl, false)
		return entergen.PanelOf(pl.roleState, book).Snapshot()
	}
	id := attrspace.SourceID{Kind: attrspace.KindBuff, Key: "eqp_blink_2c"}
	if _, ok := wear(5).Part(id, "MaxParryAdd"); ok {
		t.Error("5 件没凑够，不该有套装 buff")
	}
	six := wear(6)
	if v, ok := six.Part(id, "MaxParryAdd"); !ok || v != 1000 {
		t.Errorf("6 件的套装 buff 分量 = %g,%t, want 1000,true；来源 = %v", v, ok, six.Sources())
	}
	// 凑齐第 6 件走宿主的推面板路径：属性位 → 槽串（eqp_blink_2c 的静态号 7237＝0x1C45）→ m169 挂。
	wear(5)
	s.markPanelSynced(pl)
	buffText(f)
	pl.roleState.Equips = append(pl.roleState.Equips, rolestate.EquipItem{Slot: 25, ConfigID: set[5]})
	s.pushEquipPanel(pl)
	got := strings.Join(buffText(f), " | ")
	for _, want := range []string{"me:MaxParryAdd=1000", "me:BufferInfo", "=1C45,1,1,1,", "m169(i:0,s:eqp_blink_2c,me,me,"} {
		if !strings.Contains(got, want) {
			t.Errorf("凑齐 6 件应推 %q: %v", want, got)
		}
	}
}

// TestTransmogModelHost 幻化只换外观（裁决 Q-E6）：模型取幻化件，面板属性不变，
// 幻化随件进背包。
func TestTransmogModelHost(t *testing.T) {
	f := equipFixture(t)
	s, pl := f.s, f.pl
	pl.roleState.Equips = rolestate.StarterEquips(1, "R", 1)
	book := derefBookOrZero(runningBookOf(&pl.roleState))
	before := entergen.PanelOf(pl.roleState, book).Snapshot()
	pl.roleState.Equips[0].Skin = "cloth_b0003"
	if got := entergen.EquipSlotModel(&pl.roleState, 3); !strings.Contains(got, "b_jianghu003") {
		t.Errorf("幻化后上衣模型 = %q, want 003 族", got)
	}
	if got := entergen.PanelOf(pl.roleState, book).Snapshot(); got.X("PhyDef") != before.X("PhyDef") || got.X("PhyDef") != 18 {
		t.Errorf("幻化不该改属性：PhyDef %g → %g, want 都是 18", before.X("PhyDef"), got.X("PhyDef"))
	}
	s.markPanelSynced(pl)
	buffText(f)
	s.moveUnequip(pl, 3, 121, 6)
	for i := range pl.roleState.BagItems {
		if pl.roleState.BagItems[i].ConfigID == "cloth_b0001" && pl.roleState.BagItems[i].Skin != "cloth_b0003" {
			t.Errorf("幻化应随件进背包: %+v", pl.roleState.BagItems[i])
		}
	}
}
