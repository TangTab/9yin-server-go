package fssoloworld

// equipbuild_test.go 装备行与开光的宿主端到端（装备系统模型设计书 §三 / §八）：装备行带
// 基础属性 / 套装号 / 开光位、模板包发记录行；861 的两步流程（扣费扣料 / 减免券 / 掷包 /
// 继续概率）、失败提示、旧档迁移、GM build。合成数据树（链形照真实表：奇数步链头职业、
// 终点自环）；客户端的闸照 form_enhance_reduce.lua / form_job_main_new.lua。套装 buff 对
// 金 / 玉品质的那条用真实 share 树。

import (
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/attrspace"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/equipdata"
	"github.com/lizhanyin/9yin-server-go/internal/modifypack"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// writeBuildHostTree 合成数据根。铜刀 sword_t（21 级、开光上限 2）的链：铁匠规则 503（池 103：
// 10000 文、料 ronghe_10001×3、招式包 5）→ 厨师规则 511（池 201：20000 文、料 ×2、属性包 11、
// NeedBind；自环）。sword_l 同形但要职业 2 级（规则 601 → 611）；sword_n 不可开光。券
// coupon_w：Weapon、21 级、铜 → 减免 9000。
func writeBuildHostTree(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	files := map[string]string{
		"share/item/equipment.ini": "[sword_t]\nEquipType=Weapon\nItemType=101\nColorLevel=2\nLevel=21\nIsCanBuild=1\n" +
			"Hardiness=100\nMaxHardiness=100\nMinMeleeDamage=20\nMaxMeleeDamage=30\nTaozhuangID=777\n" +
			"@PropModifyPackRec=9501\n@SkillModifyPackRec=8801\n" +
			"[sword_l]\nEquipType=Weapon\nItemType=101\nColorLevel=2\nLevel=35\nIsCanBuild=1\n" +
			"[sword_n]\nEquipType=Weapon\nItemType=101\nColorLevel=1\nLevel=21\n" +
			"MinMeleeDamage=10\nMaxMeleeDamage=12\n",
		"share/rule/equip_prop_rand.ini": strings.Join([]string{
			"[103]", "JobName=sh_tj", "JobLevel=1", "Cost=10000", "Item=ronghe_10001,3,0", "SkillPack=5",
			"[201]", "JobName=sh_cs", "JobLevel=1", "Cost=20000", "Item=ronghe_10001,2,0", "PropPack=11", "NeedBind=1",
			"[601]", "JobName=sh_tj", "JobLevel=2", "Cost=10000", "Item=ronghe_10001,3,0", "SkillPack=5",
			"[611]", "JobName=sh_cs", "JobLevel=2", "Cost=20000", "Item=ronghe_10001,2,0", "PropPack=11",
		}, "\n"),
		"share/rule/equip_prop_rule.ini": strings.Join([]string{
			"[503]", "r=1,103,511,0.8",
			"[511]", "r=1,201,511,0.8",
			"[601]", "r=1,601,611,0.8",
			"[611]", "r=1,611,611,0.8",
		}, "\n"),
		"share/modifypack/skillpack.ini": strings.Join([]string{
			"[5]", "PackCategory=5", "Comment=天魔追魂刀的力劈威力增加1成", "r=blade_a,PhyDamageMul,0.1,0",
			"[8801]", "PackCategory=5", "Comment=天魔追魂刀的开碑威力增加1成", "r=blade_b,PhyDamageMul,0.1,0",
		}, "\n"),
		"share/skill/skill_new.ini":       "[blade_a]\nUseLimit=2\n[blade_b]\nUseLimit=2\n",
		"share/skill/skill_use_limit.ini": "[2]\nComment=必须使用单手刀\nr=0,ItemType,101,==,\n",
		"share/modifypack/proppack.ini":   "[11]\nr=,MaxHPAdd,50,0\n[9501]\nr=,MaxHPAdd,20,0\n",
		"share/life/equip_sale.ini":       "[coupon_w]\nlevel=21\nColorLevel=2\nReduce=9000\n",
		"share/life/equip_sale_cost.ini":  "[Weapon]\nNeedMet=coupon_w\n",
	}
	for rel, content := range files {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// buildFixture 合成根的服＋玩家：铁匠 / 厨师 1 级、钱 100 万、料 ronghe_10001 ×10（道具页
// slot 5）。合成根没有内功目录（面板登记链走不到装备这一步）：先让内功目录探一次——结果为
// nil 时它会撤掉面板登记面——再把这件合成装备目录的取面显式登记上；之后同根再探直接
// 返回，不会中途撤掉。属性包缺省集换成合成根的（面板按它解包）。
func buildFixture(t *testing.T) (*Server, *Player) {
	t.Helper()
	root := writeBuildHostTree(t)
	t.Setenv("NINEYIN_DATA_ROOT", root)
	resetEquipCatalog()
	prevIntn, prevFloat := equipBuildIntn, equipBuildFloat
	prevPacks := modifypack.Default()
	t.Cleanup(func() {
		resetEquipCatalog()
		resetNeiGongCatalog()
		equipBuildIntn, equipBuildFloat = prevIntn, prevFloat
		modifypack.SetDefault(prevPacks)
	})
	s := newNpcTestServer(t)
	s.neiGongCatalogOf()
	s.registerEquipPanel()
	if s.equipBuildTables() == nil {
		t.Fatal("开光规则表应从夹具装载")
	}
	packs, err := modifypack.Load(root, modifypack.Prop, modifypack.Skill)
	if err != nil {
		t.Fatal(err)
	}
	modifypack.SetDefault(packs)
	pl := s.players.AddPlayer(7, 1, "acct")
	pl.State, pl.haveRoleState = PlOnline, true
	pl.posSaveAt = time.Now().Add(time.Hour)
	st := &pl.roleState
	st.Sex = 1
	st.Money = 1000000
	st.Life.Jobs = []rolestate.LifeJob{{ID: "sh_tj", Level: 1}, {ID: "sh_cs", Level: 1}}
	st.BagItems = []rolestate.BagItem{{Slot: 5, ViewID: 1, ConfigID: "ronghe_10001", ItemType: 30, Amount: 10, MaxAmount: 99, Seq: 1}}
	equipBuildIntn = func(n int) int { return 0 }
	equipBuildFloat = func() float64 { return 0.1 } // 继续概率 0.8：放行
	return s, pl
}

// buildMsg C2S 861：[861, view, index, jobid, itemreduce]（custom_sender.lua
// custom_send_qianghua：两个串恒发，不用券时 itemreduce 为空串）。
func buildMsg(view, index int32, job, coupon string) entergen.CustomInbound {
	return entergen.CustomInbound{Values: []entergen.CustomInboundValue{
		{Type: 2, Int32: int32(clientCustomBeginQiangHua)}, {Type: 2, Int32: view}, {Type: 2, Int32: index},
		{Type: 6, Text: job}, {Type: 6, Text: coupon},
	}}
}

// buildGrant 发一件进装备背包页（线视图 121），补上行数据的类型 / 部位（物品目录里没有
// 合成件）。
func buildGrant(t *testing.T, s *Server, pl *Player, configID string) {
	t.Helper()
	if _, _, err := s.grantBagItemTraits(pl, configID, 1, 2, s.itemTraitsOf(configID), func(item *rolestate.BagItem) {
		item.ItemType, item.EquipType = 101, "Weapon"
	}); err != nil {
		t.Fatal(err)
	}
}

// buildRowOf 背包里这件的行（没有＝nil）。
func buildRowOf(pl *Player, configID string) *rolestate.BagItem {
	for i := range pl.roleState.BagItems {
		if pl.roleState.BagItems[i].ConfigID == configID {
			return &pl.roleState.BagItems[i]
		}
	}
	return nil
}

// buildTraits 这件的开光态（先背包后身上）——扣件会挪背包行，每次现找、不攥指针。
func buildTraits(t *testing.T, pl *Player, configID string) rolestate.ItemTraits {
	t.Helper()
	if row := buildRowOf(pl, configID); row != nil {
		return row.ItemTraits
	}
	for i := range pl.roleState.Equips {
		if pl.roleState.Equips[i].ConfigID == configID {
			return pl.roleState.Equips[i].ItemTraits
		}
	}
	t.Fatalf("%s 不在背包 / 身上", configID)
	return rolestate.ItemTraits{}
}

// buildItemCount 背包里某物品的总数。
func buildItemCount(pl *Player, configID string) int {
	total := 0
	for i := range pl.roleState.BagItems {
		if pl.roleState.BagItems[i].ConfigID == configID {
			total += pl.roleState.BagItems[i].Amount
		}
	}
	return total
}

// buildStep 发一次 861（走分发），返回这一步的全部下行帧。
func buildStep(s *Server, pl *Player, view, index int32, job, coupon string) [][]byte {
	var sink [][]byte
	prev := pl.outSink
	pl.outSink = &sink
	s.dispatchCustom(pl, buildMsg(view, index, job, coupon))
	pl.outSink = prev
	return sink
}

// buildText 下行帧 → 可读串（framesText 方言：本人属性帧 me:名=值、自定义消息 m<号>(…)、
// 记录行 me:rec<号>+row…）。
func buildText(pl *Player, frames [][]byte) string {
	me := pl.wireIdent().orFixed()
	return strings.Join(framesText(func(obj, own uint32) string {
		if obj == me.objectID && own == me.ownerID {
			return "me"
		}
		return fmt.Sprintf("o:%d/%d", obj, own)
	}, frames), " | ")
}

// buildViewRow 帧组里线视图 view 上的最后一行 0x18（属性名 → 值）。
func buildViewRow(t *testing.T, frames [][]byte, view int) map[string]entergen.PropertyValue {
	t.Helper()
	var found map[string]entergen.PropertyValue
	for _, f := range frames {
		if len(f) > 2 && f[0] == 0x18 && int(f[1])|int(f[2])<<8 == view {
			found = decodeAnchorRow(t, f)
		}
	}
	if found == nil {
		t.Fatalf("应有视图 %d 的 0x18 行: %d 帧", view, len(frames))
	}
	return found
}

// wantRow 行上这些 Int32 属性的取值、这些属性不出现；不对的各报一条。
func wantRow(t *testing.T, row map[string]entergen.PropertyValue, wants map[string]int32, absent ...string) {
	t.Helper()
	for name, want := range wants {
		if v, ok := row[name]; !ok || v.Int32 != want {
			t.Errorf("行上 %s = %+v,%t, want %d（整行 %v）", name, v, ok, want, row)
		}
	}
	for _, name := range absent {
		if v, ok := row[name]; ok {
			t.Errorf("行上不该带 %s（%+v）", name, v)
		}
	}
}

// TestEquipRowCarriesStaticAndBuild 装备行带基础属性 / 套装号 / 开光位，模板包发记录行
// （官服物品行同形）；不可开光的件一位开光位都不带。
func TestEquipRowCarriesStaticAndBuild(t *testing.T) {
	s, pl := buildFixture(t)
	item, push, err := s.grantBagItemTraits(pl, "sword_t", 1, 2, s.itemTraitsOf("sword_t"), func(it *rolestate.BagItem) {
		it.ItemType, it.EquipType = 101, "Weapon"
	})
	if err != nil {
		t.Fatal(err)
	}
	row := buildViewRow(t, push, 121)
	wantRow(t, row, map[string]int32{
		"MinMeleeDamage": 20, "MaxMeleeDamage": 30, "TaoZhuangID": 777, "ColorLevel": 2,
		"MaxBuildCount": 2, "IsCanBuild": 1, "PropGetPack": 103, "RandomRulePack": 511,
	}, "CurBuildCount")
	if v, ok := row["PropBuilt"]; ok && v.Text != "" {
		t.Errorf("没开过的件 PropBuilt 应为空: %+v", v)
	}
	// 模板包走记录行：属性包 9501、招式包 8801 各一行。
	checkAffixRecordFrames(t, push, 121, &item, 1, 1)

	_, pushN, err := s.grantBagItemTraits(pl, "sword_n", 1, 2, s.itemTraitsOf("sword_n"), func(it *rolestate.BagItem) {
		it.ItemType, it.EquipType = 101, "Weapon"
	})
	if err != nil {
		t.Fatal(err)
	}
	wantRow(t, buildViewRow(t, pushN, 121), map[string]int32{"MinMeleeDamage": 10, "MaxMeleeDamage": 12},
		"MaxBuildCount", "CurBuildCount", "IsCanBuild", "PropGetPack", "RandomRulePack")
}

// TestEquipBuildSteps 861 两步：铁匠步（扣 10000 文、料 3——料分两行时从尾行往前扣、招式包、
// 模板包烙成实例前缀、走到下一步）→ 厨师步（带减免券：20000 − 9000 文、扣 1 张券、料 2、
// 属性包、绑定；开满不带 IsCanBuild，终点自环的下一步留着显示）→ 开满再发不受理。
func TestEquipBuildSteps(t *testing.T) {
	s, pl := buildFixture(t)
	buildGrant(t, s, pl, "sword_t")
	slot := int32(buildRowOf(pl, "sword_t").Slot)
	st := &pl.roleState
	// 料分两行（8 + 2）：从尾行往前扣——尾行 2 个不够，扣光删行后再从前一行扣 1。
	buildRowOf(pl, "ronghe_10001").Amount = 8
	st.BagItems = append(st.BagItems, rolestate.BagItem{Slot: 7, ViewID: 1, ConfigID: "ronghe_10001", ItemType: 30, Amount: 2, MaxAmount: 99, Seq: 2})

	frames := buildStep(s, pl, 121, slot, "sh_tj", "")
	traits := buildTraits(t, pl, "sword_t")
	if st.Money != 1000000-10000 || buildItemCount(pl, "ronghe_10001") != 7 || len(st.BagItems) != 2 {
		t.Fatalf("第一步应扣 10000 文、料 3 个（尾行扣光，剩一行 7 个）：money=%d 料=%d 行数=%d", st.Money,
			buildItemCount(pl, "ronghe_10001"), len(st.BagItems))
	}
	if traits.BuildCount != 1 || traits.BuildRule != 511 || traits.BuildStop || traits.Bind != 0 {
		t.Errorf("第一步后开光态 = %+v", traits)
	}
	if !reflect.DeepEqual(traits.Props, []string{"9501"}) || !reflect.DeepEqual(traits.Skills, []string{"8801", "5"}) ||
		!reflect.DeepEqual(traits.Built, []string{"2,5"}) {
		t.Errorf("第一步后词条 = 属性 %v 招式 %v 开光序列 %v, want [9501] / [8801 5] / [2,5]", traits.Props, traits.Skills, traits.Built)
	}
	row := buildViewRow(t, frames, 121)
	wantRow(t, row, map[string]int32{"MaxBuildCount": 2, "CurBuildCount": 1, "IsCanBuild": 1, "PropGetPack": 201, "RandomRulePack": 511})
	if v, _ := row["PropBuilt"]; v.Text != "2,5;" {
		t.Errorf("第一步后 PropBuilt = %q, want 2,5;", v.Text)
	}
	if ping := pingIndexOf(frames, 121, uint32(slot)); ping < 0 || ping != len(frames)-1 {
		t.Errorf("重建行后应以 ping 收尾: ping=%d 帧数=%d", ping, len(frames))
	}

	// 券行放在装备行之前：扣券删行会让其后的背包行前移——写实例、重建行都要按 (view,
	// slot) 重新定位。
	st.BagItems = append([]rolestate.BagItem{{Slot: 6, ViewID: 1, ConfigID: "coupon_w", ItemType: 30, Amount: 1, MaxAmount: 99, Seq: 2}}, st.BagItems...)
	money := st.Money
	frames = buildStep(s, pl, 121, slot, "sh_cs", "coupon_w")
	traits = buildTraits(t, pl, "sword_t")
	if st.Money != money-(20000-9000) || buildItemCount(pl, "coupon_w") != 0 || buildItemCount(pl, "ronghe_10001") != 5 {
		t.Fatalf("第二步应扣 %d 文、1 张券、料 2 个：money=%d 券=%d 料=%d", 20000-9000, st.Money,
			buildItemCount(pl, "coupon_w"), buildItemCount(pl, "ronghe_10001"))
	}
	if traits.BuildCount != 2 || traits.BuildRule != 511 || traits.BuildStop || traits.Bind != 1 {
		t.Errorf("第二步后开光态 = %+v", traits)
	}
	if !reflect.DeepEqual(traits.Props, []string{"9501", "11"}) || !reflect.DeepEqual(traits.Built, []string{"2,5", "1,11"}) {
		t.Errorf("第二步后词条 = 属性 %v 开光序列 %v, want [9501 11] / [2,5 1,11]", traits.Props, traits.Built)
	}
	row = buildViewRow(t, frames, 121)
	wantRow(t, row, map[string]int32{"MaxBuildCount": 2, "CurBuildCount": 2, "PropGetPack": 201, "RandomRulePack": 511, "BindStatus": 1}, "IsCanBuild")
	if v, _ := row["PropBuilt"]; v.Text != "2,5;1,11;" {
		t.Errorf("第二步后 PropBuilt = %q, want 2,5;1,11;", v.Text)
	}
	checkAffixRecordFrames(t, frames, 121, buildRowOf(pl, "sword_t"), 2, 2)

	money = st.Money
	if frames = buildStep(s, pl, 121, slot, "sh_cs", ""); len(frames) != 0 || st.Money != money || buildItemCount(pl, "ronghe_10001") != 5 {
		t.Errorf("开满再发不受理: %d 帧 money=%d 料=%d", len(frames), st.Money, buildItemCount(pl, "ronghe_10001"))
	}
}

// TestEquipBuildFailures 校验没过什么都不动：钱不够 1231、料不够 1232、职业没学 / 等级不够
// 1233（带职业名）、带了身上没有的券 equip_sale_cailiao；职业与这一步不符 / 券不适用 /
// 件不可开光则静默。
func TestEquipBuildFailures(t *testing.T) {
	s, pl := buildFixture(t)
	buildGrant(t, s, pl, "sword_t")
	slot := int32(buildRowOf(pl, "sword_t").Slot)
	st := &pl.roleState
	untouched := func() bool {
		return buildTraits(t, pl, "sword_t").BuildCount == 0 && st.Money == 1000000
	}

	st.Money = 9999
	if got := buildText(pl, buildStep(s, pl, 121, slot, "sh_tj", "")); !strings.Contains(got, "m1(i:2,s:1231)") || buildTraits(t, pl, "sword_t").BuildCount != 0 {
		t.Errorf("钱不够应提示 1231 且不动: %s", got)
	}
	st.Money = 1000000
	buildRowOf(pl, "ronghe_10001").Amount = 2
	if got := buildText(pl, buildStep(s, pl, 121, slot, "sh_tj", "")); !strings.Contains(got, "m1(i:2,s:1232)") || !untouched() || buildItemCount(pl, "ronghe_10001") != 2 {
		t.Errorf("料不够应提示 1232 且不动: %s", got)
	}
	buildRowOf(pl, "ronghe_10001").Amount = 10
	jobs := st.Life.Jobs
	st.Life.Jobs = nil
	// 客户端不带职业串（jobid 为空）也放行校验：提示里的职业名取这一步池的职业。
	if got := buildText(pl, buildStep(s, pl, 121, slot, "", "")); !strings.Contains(got, "m1(i:2,s:1233,s:sh_tj)") || !untouched() {
		t.Errorf("职业没学应提示 1233 并带职业名: %s", got)
	}
	st.Life.Jobs = []rolestate.LifeJob{{ID: "sh_tj", Level: 1}}
	buildGrant(t, s, pl, "sword_l") // 35 级：要职业 2 级
	slotL := int32(buildRowOf(pl, "sword_l").Slot)
	if got := buildText(pl, buildStep(s, pl, 121, slotL, "sh_tj", "")); !strings.Contains(got, "m1(i:2,s:1233") || !untouched() {
		t.Errorf("职业等级不够应提示 1233: %s", got)
	}
	st.Life.Jobs = jobs
	if got := buildText(pl, buildStep(s, pl, 121, slot, "sh_cs", "")); got != "" || !untouched() {
		t.Errorf("这一步是铁匠、客户端送厨师应静默: %s", got)
	}
	if got := buildText(pl, buildStep(s, pl, 121, slot, "sh_tj", "coupon_w")); !strings.Contains(got, "m1(i:2,s:equip_sale_cailiao)") || !untouched() {
		t.Errorf("带了身上没有的券应提示 equip_sale_cailiao: %s", got)
	}
	if got := buildText(pl, buildStep(s, pl, 121, slot, "sh_tj", "coupon_x")); got != "" || !untouched() {
		t.Errorf("不适用的券应静默: %s", got)
	}
	buildGrant(t, s, pl, "sword_n")
	slotN := int32(buildRowOf(pl, "sword_n").Slot)
	if got := buildText(pl, buildStep(s, pl, 121, slotN, "sh_tj", "")); got != "" || !untouched() {
		t.Errorf("不可开光的件应静默: %s", got)
	}
}

// TestEquipBuildStopsByChance 没开满被继续概率掐断：停在当前步、不带 IsCanBuild 与下一步
// （6 步链只开 4 次的官服行同形）；再发不受理。
func TestEquipBuildStopsByChance(t *testing.T) {
	s, pl := buildFixture(t)
	buildGrant(t, s, pl, "sword_t")
	slot := int32(buildRowOf(pl, "sword_t").Slot)
	equipBuildFloat = func() float64 { return 0.99 } // ≥ 0.8：掐断

	frames := buildStep(s, pl, 121, slot, "sh_tj", "")
	if traits := buildTraits(t, pl, "sword_t"); traits.BuildCount != 1 || traits.BuildRule != 503 || !traits.BuildStop {
		t.Errorf("掐断后开光态 = %+v, want 开 1 次、停在链头 503、掐断", traits)
	}
	wantRow(t, buildViewRow(t, frames, 121), map[string]int32{"MaxBuildCount": 2, "CurBuildCount": 1, "PropGetPack": 103},
		"IsCanBuild", "RandomRulePack")
	money := pl.roleState.Money
	if got := buildText(pl, buildStep(s, pl, 121, slot, "sh_tj", "")); got != "" || pl.roleState.Money != money {
		t.Errorf("掐断后再发不受理: %s", got)
	}
}

// TestEquipBuildWorn 身上的件走穿戴视图：清槽 + 行 + 记录行 + ping + 面板 diff——第二步掷到
// 的属性包进面板。
func TestEquipBuildWorn(t *testing.T) {
	s, pl := buildFixture(t)
	pl.roleState.Equips = []rolestate.EquipItem{{Slot: 22, ConfigID: "sword_t", EquipType: "Weapon", ItemType: 101, UID: "e1",
		ItemTraits: s.itemTraitsOf("sword_t")}}
	s.markPanelSynced(pl)
	book := derefBookOrZero(runningBookOf(&pl.roleState))
	before := entergen.PanelOf(pl.roleState, book).Snapshot().X("MaxHPAdd")

	frames := buildStep(s, pl, 1, 22, "sh_tj", "")
	wantRow(t, buildViewRow(t, frames, 1), map[string]int32{
		"CurBuildCount": 1, "IsCanBuild": 1, "PropGetPack": 201, "RandomRulePack": 511, "MinMeleeDamage": 20, "TaoZhuangID": 777})
	if i, ping := frameIndexOf(frames, 0x19), pingIndexOf(frames, 1, 22); i < 0 || ping < 0 || i > ping {
		t.Errorf("身上件应先清槽再重建行、ping 收尾: 清槽=%d ping=%d", i, ping)
	}
	if got := entergen.PanelOf(pl.roleState, book).Snapshot().X("MaxHPAdd"); got != before {
		t.Errorf("第一步只掷招式包，面板不该变：MaxHPAdd %g → %g", before, got)
	}

	frames = buildStep(s, pl, 1, 22, "sh_cs", "")
	if got := entergen.PanelOf(pl.roleState, book).Snapshot().X("MaxHPAdd"); got != before+50 {
		t.Errorf("第二步的属性包 11（MaxHPAdd +50）应进面板：MaxHPAdd %g → %g", before, got)
	}
	if got := buildText(pl, frames); !strings.Contains(got, "me:MaxHPAdd=") {
		t.Errorf("身上件开光后面板 diff 应推 MaxHPAdd: %s", got)
	}
	if traits := buildTraits(t, pl, "sword_t"); traits.BuildCount != 2 || buildItemCount(pl, "ronghe_10001") != 5 {
		t.Errorf("身上件两步后 = %+v 料=%d", traits, buildItemCount(pl, "ronghe_10001"))
	}
}

// TestConsumeItemByConfigIDInsufficient 共用的扣件（珍宝的火浣台 / 开光的材料与券，两条
// 路径都先数过才调）：不足时一个都不扣——料分两行、要的比总数多，两行都原样、不出帧。
func TestConsumeItemByConfigIDInsufficient(t *testing.T) {
	s, pl := buildFixture(t)
	st := &pl.roleState
	buildRowOf(pl, "ronghe_10001").Amount = 8
	st.BagItems = append(st.BagItems, rolestate.BagItem{Slot: 7, ViewID: 1, ConfigID: "ronghe_10001", ItemType: 30, Amount: 2, MaxAmount: 99, Seq: 2})
	var sink [][]byte
	pl.outSink = &sink
	if s.consumeItemByConfigID(pl, "ronghe_10001", 11) || len(sink) != 0 || buildItemCount(pl, "ronghe_10001") != 10 || len(st.BagItems) != 2 {
		t.Fatalf("不足时不该扣：帧 %d、料 %d、行数 %d", len(sink), buildItemCount(pl, "ronghe_10001"), len(st.BagItems))
	}
}

// TestEquipBuildLoginHealsOldRows 登录自愈：开光上线前入包的可开光件（旧口径把已开次数写成
// 满、没有链头）补链头、次数归零；已经开过的、不可开光的不动；行随之变成可开光。
func TestEquipBuildLoginHealsOldRows(t *testing.T) {
	s, pl := buildFixture(t)
	st := &pl.roleState
	old := rolestate.ItemTraits{ColorLevel: 2, Hardiness: 100, MaxHardiness: 100, BuildCount: 2, MaxBuildCount: 2}
	built := rolestate.ItemTraits{ColorLevel: 2, BuildCount: 1, MaxBuildCount: 2, BuildRule: 511, Built: []string{"2,5"}}
	plain := rolestate.ItemTraits{ColorLevel: 1}
	st.BagItems = []rolestate.BagItem{
		{Slot: 1, ViewID: 2, ConfigID: "sword_t", EquipType: "Weapon", ItemType: 101, Amount: 1, Seq: 1, UID: "a", ItemTraits: old},
		{Slot: 2, ViewID: 2, ConfigID: "sword_n", EquipType: "Weapon", ItemType: 101, Amount: 1, Seq: 2, UID: "b", ItemTraits: plain},
		{Slot: 3, ViewID: 2, ConfigID: "sword_t", EquipType: "Weapon", ItemType: 101, Amount: 1, Seq: 3, UID: "c", ItemTraits: built},
	}
	st.Equips = []rolestate.EquipItem{{Slot: 22, ConfigID: "sword_t", EquipType: "Weapon", ItemType: 101, UID: "d", ItemTraits: old}}

	s.equipBuildLoginPrepare(pl)
	healed := rolestate.ItemTraits{ColorLevel: 2, Hardiness: 100, MaxHardiness: 100, MaxBuildCount: 2, BuildRule: 503}
	if got := st.BagItems[0].ItemTraits; !reflect.DeepEqual(got, healed) {
		t.Errorf("背包里的旧件 = %+v, want %+v", got, healed)
	}
	if got := st.Equips[0].ItemTraits; !reflect.DeepEqual(got, healed) {
		t.Errorf("身上的旧件 = %+v, want %+v", got, healed)
	}
	if got := st.BagItems[1].ItemTraits; !reflect.DeepEqual(got, plain) {
		t.Errorf("不可开光的件不该动: %+v", got)
	}
	if got := st.BagItems[2].ItemTraits; !reflect.DeepEqual(got, built) {
		t.Errorf("已经开过的件不该动: %+v", got)
	}
	want := entergen.EquipBuildRow{Max: 2, Count: 0, CanBuild: true, Pool: 103, NextRule: 511}
	if got := s.equipBuildRowOf("sword_t", st.BagItems[0].ItemTraits); got != want {
		t.Errorf("自愈后的行开光位 = %+v, want %+v", got, want)
	}
}

// TestGmBuild gm build 走维护控制台的命令分发：看行 / 列链头 / 定链头（清开光态）/ 重新定
// 链头 / 规则不在表里。
func TestGmBuild(t *testing.T) {
	s, pl := buildFixture(t)
	buildGrant(t, s, pl, "sword_t")
	slot := int32(buildRowOf(pl, "sword_t").Slot)
	buildStep(s, pl, 121, slot, "sh_tj", "")
	gm := func(fields ...string) string {
		t.Helper()
		client, server := net.Pipe()
		defer client.Close()
		done := make(chan struct{})
		go func() {
			// gm 命令族挂在维护控制台上（echo.go）；不开监听，直接调用。
			(&EchoConsole{srv: s}).gmCommand(server, fields)
			server.Close()
			close(done)
		}()
		out, _ := io.ReadAll(client)
		<-done
		return string(out)
	}
	view, index := "121", strconv.Itoa(int(slot))
	got := gm("build", "acct", "info", view, index)
	for _, want := range []string{"开光 1/2", "链头规则=511", "规则 511 池 201 sh_cs 1 级 花费 20000", "开光序列=[2,5]"} {
		if !strings.Contains(got, want) {
			t.Errorf("info 应含 %q: %s", want, got)
		}
	}
	if got := gm("build", "acct", "heads", "sword_t"); !strings.Contains(got, "可选链头 1 条") || !strings.Contains(got, "规则 503") {
		t.Errorf("heads 应列出规则 503: %s", got)
	}
	// setrule：改到指定规则并清掉开光出来的词条（模板前缀留着）。
	if got := gm("build", "acct", "setrule", view, index, "503"); !strings.Contains(got, "链头规则=503 已开=0") {
		t.Errorf("setrule: %s", got)
	}
	if traits := buildTraits(t, pl, "sword_t"); traits.BuildRule != 503 || traits.BuildCount != 0 || traits.BuildStop ||
		len(traits.Built) != 0 || !reflect.DeepEqual(traits.Skills, []string{"8801"}) || !reflect.DeepEqual(traits.Props, []string{"9501"}) {
		t.Errorf("setrule 后 = %+v, want 回到链头 503、只留模板前缀", traits)
	}
	if got := gm("build", "acct", "setrule", view, index, "999"); !strings.Contains(got, "不在 equip_prop_rule.ini") {
		t.Errorf("规则不在表里应拒绝: %s", got)
	}
	if got := gm("build", "acct", "reset", view, index); !strings.Contains(got, "链头规则=503") {
		t.Errorf("reset 应重新定链头: %s", got)
	}
	if got := gm("build"); !strings.Contains(got, "|build|") {
		t.Errorf("全局用法里应列出 build: %s", got)
	}
	for _, fields := range [][]string{{"build", "acct"}, {"build", "acct", "what"}} {
		if got := gm(fields...); !strings.Contains(got, "usage: gm build") {
			t.Errorf("%v 应印 gm build 的用法: %s", fields, got)
		}
	}
}

// TestSetBuffGoldJade 套装 buff 对金 / 玉品质同样生效（同一套装品级不低于该档凑满件数 →
// 真挂在身上 → 面板有该 buff 的那一份；差一件没有），行上带 TaoZhuangID（客户端认套装靠它）。
// 真实 share 树。
func TestSetBuffGoldJade(t *testing.T) {
	f := equipFixture(t)
	s, pl := f.s, f.pl
	catalog := s.equipCatalogOf()
	buffs, packs := s.buffCatalogOf(), modifypack.Default()
	if buffs == nil || packs == nil {
		t.Skip("数据根没有 buff 目录 / 属性包")
	}
	book := derefBookOrZero(runningBookOf(&pl.roleState))
	checked := map[int]bool{}
	catalog.Each(func(item equipdata.Item) bool {
		if checked[5] && checked[6] || item.TaozhuangID == "" || (item.ColorLevel != 5 && item.ColorLevel != 6) || checked[item.ColorLevel] {
			return true
		}
		rule, ok := catalog.SetRule(item.TaozhuangID)
		if !ok {
			return true
		}
		var bonus *equipdata.SetBonus
		for i := range rule.Bonuses {
			if rule.Bonuses[i].Grade == item.Grade() {
				bonus = &rule.Bonuses[i]
				break
			}
		}
		if bonus == nil || bonus.Count < 2 {
			return true
		}
		var members []equipdata.Item
		catalog.Each(func(m equipdata.Item) bool {
			if m.TaozhuangID == item.TaozhuangID && m.Grade() == item.Grade() {
				members = append(members, m)
			}
			return true
		})
		if len(members) < bonus.Count {
			return true
		}
		// buff 的第一条直加属性行：面板上该有它这一份。
		def, level, _ := buffs.Packs(bonus.Buff, 1)
		var prop string
		var want float64
		for _, group := range [2][]string{def, level} {
			for _, pid := range group {
				pack, ok := packs.Prop(pid)
				if !ok {
					continue
				}
				for _, row := range pack.Rows {
					if prop == "" && row.Prop != "" && row.Mode == modifypack.ModeAdd && row.Value != 0 {
						prop, want = row.Prop, row.Value
					}
				}
			}
		}
		if prop == "" {
			return true
		}
		wear := func(n int) *attrspace.Snapshot {
			pl.roleState.Equips = nil
			for i := range members[:n] {
				pl.roleState.Equips = append(pl.roleState.Equips, rolestate.EquipItem{Slot: 20 + i, ConfigID: members[i].ConfigID})
			}
			s.syncEquipBuffs(pl, false)
			return entergen.PanelOf(pl.roleState, book).Snapshot()
		}
		id := attrspace.SourceID{Kind: attrspace.KindBuff, Key: bonus.Buff}
		if _, ok := wear(bonus.Count-1).Part(id, prop); ok {
			t.Errorf("品质 %d 套装 %s 差一件不该有 buff %s", item.ColorLevel, item.TaozhuangID, bonus.Buff)
		}
		if v, ok := wear(bonus.Count).Part(id, prop); !ok || v != want {
			t.Errorf("品质 %d 套装 %s（品级 %d，%d 件）凑满应有 buff %s 的 %s %g：得到 %g,%t", item.ColorLevel,
				item.TaozhuangID, item.Grade(), bonus.Count, bonus.Buff, prop, want, v, ok)
		}
		frames, err := entergen.EquipRowPushFrames(pl.roleState.Equips[0])
		if err != nil {
			t.Fatal(err)
		}
		taozhuang, _ := strconv.Atoi(members[0].TaozhuangID)
		wantRow(t, buildViewRow(t, frames, 1), map[string]int32{"TaoZhuangID": int32(taozhuang)})
		t.Logf("品质 %d：套装 %s 品级 %d 凑 %d 件 → buff %s（%s + %g）", item.ColorLevel, item.TaozhuangID,
			item.Grade(), bonus.Count, bonus.Buff, prop, want)
		checked[item.ColorLevel] = true
		return true
	})
	if !checked[5] || !checked[6] {
		t.Skipf("真实树里没找到带 buff 且凑得满的金 / 玉套装（金=%t 玉=%t）", checked[5], checked[6])
	}
}
