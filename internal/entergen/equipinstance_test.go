package entergen

// equipinstance_test.go 装备进面板与行帧（装备系统模型设计书 §三 / §四）：固定属性、
// 实例词条、套装 / 特效 buff 走到面板；行帧按实例发；幻化只换模型。真实数据锚点出自
// 客户端 share 树（tmp/attraudit/m4_audit.py / m4_weapon2.py / m4_eqp.txt）。

import (
	"math"
	"reflect"
	"strings"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/attrspace"
	"github.com/lizhanyin/9yin-server-go/internal/equipdata"
	"github.com/lizhanyin/9yin-server-go/internal/modifypack"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// newRealEquipHost 内功 / buff 宿主 + 装备目录（装备属性取面已登记）。
func newRealEquipHost(t *testing.T) (*realNeiGongHost, *equipdata.Catalog) {
	t.Helper()
	h := newRealBuffHost(t)
	catalog, err := equipdata.Load(h.root)
	if err != nil {
		t.Skipf("数据根装不了装备目录: %v", err)
	}
	t.Cleanup(func() { SetEquipItems(nil); SetEquipBuffs(nil); SetEquipLooks(nil) })
	SetEquipLooks(func(configID string, sex int) (EquipLook, bool) {
		look, ok := catalog.LookOf(configID, sex)
		if !ok {
			return EquipLook{}, false
		}
		return EquipLook{Model: look.Model(sex), ActionSet: look.ActionSet}, true
	})
	SetEquipItems(func(configID string) (EquipItemAttrs, bool) {
		item, ok := catalog.Item(configID)
		if !ok {
			return EquipItemAttrs{}, false
		}
		attrs := EquipItemAttrs{Direct: map[string]float64{}}
		for _, prop := range item.Direct {
			attrs.Direct[prop.Name] += prop.Value
		}
		attrs.Packs = item.Packs
		return attrs, true
	})
	return h, catalog
}

// wornEquips 把几件装备穿在身上（槽位随手给，面板不看槽位）。
func wornEquips(ids ...string) []rolestate.EquipItem {
	out := make([]rolestate.EquipItem, 0, len(ids))
	for i, id := range ids {
		out = append(out, rolestate.EquipItem{Slot: 20 + i, ConfigID: id})
	}
	return out
}

// packAdds 某个属性包里落在某属性上的直加值合计。
func packAdds(t *testing.T, pid, name string) float64 {
	t.Helper()
	pack, ok := modifypack.Default().Prop(pid)
	if !ok {
		t.Fatalf("属性包 %s 不在数据根", pid)
	}
	var sum float64
	for _, row := range pack.Rows {
		if row.Cond == "" && row.Expr == nil && row.Mode == modifypack.ModeAdd && row.Prop == name {
			sum += row.Value
		}
	}
	return sum
}

// TestEquipmentSourceInPanel 固定属性与实例词条进面板：空手基线、布衣 18、六伤玉斧的
// 武器区间、实例词条按引用次数累加。
func TestEquipmentSourceInPanel(t *testing.T) {
	h, _ := newRealEquipHost(t)
	book := rolestate.NeiGongBook{ConfigID: "ng_jh_001"}
	st := h.buffState()
	base := PanelOf(st, book)
	if base.X("PhyDef") != 0 || base.X("MinMeleeDamage") != 20 || base.X("MaxMeleeDamage") != 35 {
		t.Errorf("空手：PhyDef=%d 武器区间 %d~%d, want 0 / 20~35（官服初始号）", base.X("PhyDef"), base.X("MinMeleeDamage"), base.X("MaxMeleeDamage"))
	}
	// 布衣三件：外防 18（官服穿脱锚点 18↔0）。
	st.Equips = wornEquips("cloth_b0001", "pants_b0001", "shoes_b0001")
	if got := PanelOf(st, book).X("PhyDef"); got != 18 {
		t.Errorf("布衣三件 PhyDef = %d, want 18", got)
	}
	// 六伤玉斧 5 品：区间 = 基线 + 直列 25 / 42 + 包 13060×6；14884–14887 是条件行，
	// 没有条件求值器 → 全部延后不计入。
	const axe = "axe_leader_xt_master_60501"
	st.Equips = wornEquips(axe)
	panel := PanelOf(st, book)
	wantMin := 20 + 25 + 6*packAdds(t, "13060", "MinMeleeDamage")
	wantMax := 35 + 42 + 6*packAdds(t, "13060", "MaxMeleeDamage")
	if got := panel.X("MinMeleeDamage"); float64(got) != wantMin {
		t.Errorf("MinMeleeDamage = %d, want %g", got, wantMin)
	}
	if got := panel.X("MaxMeleeDamage"); float64(got) != wantMax {
		t.Errorf("MaxMeleeDamage = %d, want %g", got, wantMax)
	}
	condRows := 0
	for _, pid := range []string{"14884", "14885", "14886", "14887"} {
		if pack, ok := modifypack.Default().Prop(pid); ok {
			for _, row := range pack.Rows {
				if row.Cond != "" {
					condRows++
				}
			}
		}
	}
	if st := panel.Snapshot().Stats(); st.Deferred != condRows {
		t.Errorf("Deferred = %d, want %d（六伤的条件行）", st.Deferred, condRows)
	}
	// 实例词条：同一件挂两条 8530（外防 +3000 / 内防 +145）→ 各算两次。
	st.Equips[0].Props = []string{"8530", "8530"}
	panel = PanelOf(st, book)
	if got := panel.Add("PhyDef"); got != 6000 {
		t.Errorf("PhyDefAdd = %d, want 6000", got)
	}
	if got := panel.Add("MinMagicDef"); got != 290 {
		t.Errorf("MinMagicDefAdd = %d, want 290", got)
	}
	if got := panel.X("PhyDef"); got != 0 {
		t.Errorf("实例词条不落 X 位：PhyDef = %d, want 0", got)
	}
}

// TestEquipmentBuffsInPanel 套装 / 特效 buff 作为面板来源（裁决 Q-E2：只让属性生效）：
// 套装 10004 的 5 品凑 6 件挂 eqp_blink_2c（招架上限 +1000），少一件不挂；每件装备的
// 特效包各自生效。
func TestEquipmentBuffsInPanel(t *testing.T) {
	h, catalog := newRealEquipHost(t)
	var set []string
	catalog.Each(func(item equipdata.Item) bool {
		if item.TaozhuangID == "10004" && item.Grade() == 5 {
			set = append(set, item.ConfigID)
		}
		return true
	})
	if len(set) < 6 {
		t.Skipf("套装 10004 的 5 品件不足 6 件（%d）", len(set))
	}
	armed := true // 取面开关：关掉时同样的六件不算套装 buff
	SetEquipBuffs(func(state rolestate.RoleState) []rolestate.ActiveBuff {
		if !armed {
			return nil
		}
		worn := make([]equipdata.Worn, 0, len(state.Equips))
		for _, equip := range state.Equips {
			worn = append(worn, equipdata.Worn{ConfigID: equip.ConfigID})
		}
		var out []rolestate.ActiveBuff
		for _, ref := range catalog.EquipmentBuffs(worn) {
			out = append(out, rolestate.ActiveBuff{ConfigID: ref.ConfigID, Level: max(ref.Level, 1)})
		}
		return out
	})
	book := rolestate.NeiGongBook{ConfigID: "ng_jh_001"}
	id := attrspace.SourceID{Kind: attrspace.KindBuff, Key: "eqp_blink_2c"}
	has := func(sn *attrspace.Snapshot) bool {
		for _, src := range sn.Sources() {
			if src == id {
				return true
			}
		}
		return false
	}
	st := h.buffState()
	st.Equips = wornEquips(set[:5]...)
	five := PanelOf(st, book).Snapshot()
	if has(five) {
		t.Error("5 件没凑够 6 件，不该挂套装 buff")
	}
	st.Equips = wornEquips(set[:6]...)
	armed = false
	plain := PanelOf(st, book).Snapshot()
	armed = true
	six := PanelOf(st, book).Snapshot()
	if !has(six) || has(plain) {
		t.Fatalf("6 件应挂 eqp_blink_2c；来源 = %v / %v", six.Sources(), plain.Sources())
	}
	if v, ok := six.Part(id, "MaxParryAdd"); !ok || v != 1000 {
		t.Errorf("eqp_blink_2c 的 MaxParryAdd = %g,%t, want 1000,true", v, ok)
	}
	// 加成位的值＝直加部分＋（X 位与加成位直加部分的和）× 百分比（用户 2026-12-02 裁决）。
	// 套装的 1000 直加会进六件特效包里 mode 1 招架上限行的基数，所以挂上套装 buff 的差
	// 不只是 1000——六件是按目录遍历顺序取的（每次跑可能不同），按规则现算。
	if six.Percent("MaxParry") != 0 {
		t.Skip("招架上限 X 位上也有百分比行，本用例的期望式不含这种形态")
	}
	flatAdd := func(sn *attrspace.Snapshot) (v float64) {
		for _, src := range sn.Sources() {
			if part, ok := sn.Part(src, "MaxParryAdd"); ok {
				v += part
			}
		}
		return v
	}
	flat, x, p := flatAdd(plain), plain.X("MaxParry"), six.Percent("MaxParryAdd")/100
	want := math.Round(flat+1000+(x+flat+1000)*p) - math.Round(flat+(x+flat)*p)
	if got := six.Add("MaxParry") - plain.Add("MaxParry"); got != want {
		t.Errorf("套装 buff 给招架上限加成位带来 %g, want %g（直加 1000；六件里 mode 1 招架上限行合计 %g%% 以它为基数）",
			got, want, p*100)
	}
	// 没登记取面：套装 buff 不进面板。
	SetEquipBuffs(nil)
	if has(PanelOf(st, book).Snapshot()) {
		t.Error("撤销取面后不该再有套装 buff 来源")
	}
}

// TestItemRowsByInstance 行帧按实例发：品质 / 耐久 / 绑定取实例，旧档零值回落旧口径
// （1 / 100 / 0），UniqueID 没有时才按槽位哈希。开光位走宿主取面（equipbuild.go）：
// 取面给了才带，已开次数 0 不带 CurBuildCount；不可开光的件（取面给全零）一位都不带。
func TestItemRowsByInstance(t *testing.T) {
	value := func(props []ViewProperty, name string) PropertyValue {
		idx := playerIdx(name)
		for _, prop := range props {
			if prop.Index == idx {
				return prop.Value
			}
		}
		t.Fatalf("行里没有 %s", name)
		return PropertyValue{}
	}
	has := func(props []ViewProperty, name string) bool {
		for _, prop := range props {
			if prop.Index == playerIdx(name) {
				return true
			}
		}
		return false
	}
	// 开光位取面：实例有规则号＝可开光的件（上限、已开次数按实例；没掐断、没开满就还能开）。
	SetEquipBuild(func(configID string, traits rolestate.ItemTraits) EquipBuildRow {
		if traits.BuildRule == 0 {
			return EquipBuildRow{}
		}
		row := EquipBuildRow{Max: traits.MaxBuildCount, Count: traits.BuildCount, Pool: 2422, NextRule: 5860}
		row.CanBuild = !traits.BuildStop && traits.BuildCount < traits.MaxBuildCount
		return row
	})
	t.Cleanup(func() { SetEquipBuild(nil) })
	traits := rolestate.ItemTraits{ColorLevel: 6, Hardiness: 80, MaxHardiness: 120, BuildCount: 1, MaxBuildCount: 3, BuildRule: 5842, Bind: 1}
	for _, row := range []struct {
		name  string
		props []ViewProperty
	}{
		{"背包装备行", bagItemViewRow(rolestate.BagItem{ViewID: 2, ConfigID: "w", EquipType: "Weapon", Seq: 7, UID: "R-001-1-0007", ItemTraits: traits})},
		{"纸娃娃行", equipItemViewRow(rolestate.EquipItem{Slot: 22, ConfigID: "w", EquipType: "Weapon", Seq: 7, UID: "R-001-1-0007", ItemTraits: traits})},
	} {
		for name, want := range map[string]PropertyValue{
			"UniqueID": StringValue("R-001-1-0007"), "ColorLevel": Int32Value(6), "Hardiness": Int32Value(80),
			"MaxHardiness": Int32Value(120), "CurBuildCount": Int32Value(1), "MaxBuildCount": Int32Value(3), "BindStatus": Int32Value(1),
			"IsCanBuild": Int32Value(1), "PropGetPack": Int32Value(2422), "RandomRulePack": Int32Value(5860),
		} {
			if got := value(row.props, name); !reflect.DeepEqual(got, want) {
				t.Errorf("%s %s = %+v, want %+v", row.name, name, got, want)
			}
		}
	}
	// 旧档回落：没有规则号＝行上不带开光位。
	old := bagItemViewRow(rolestate.BagItem{ViewID: 2, ConfigID: "cloth_b0001", EquipType: "Cloth", Seq: 1})
	for name, want := range map[string]PropertyValue{
		"ColorLevel": Int32Value(1), "Hardiness": Int32Value(100), "MaxHardiness": Int32Value(100), "BindStatus": Int32Value(0),
	} {
		if got := value(old, name); !reflect.DeepEqual(got, want) {
			t.Errorf("旧档 %s = %+v, want %+v", name, got, want)
		}
	}
	for _, name := range []string{"MaxBuildCount", "CurBuildCount", "IsCanBuild", "PropGetPack", "RandomRulePack"} {
		if has(old, name) {
			t.Errorf("旧档行不该带 %s", name)
		}
	}
	if got := value(old, "UniqueID"); !reflect.DeepEqual(got, StringValue(itemUIDOf(1, 0))) {
		t.Errorf("旧档 UniqueID = %+v, want 按槽位哈希的回落", got)
	}
	// 没开过：只带上限，不带 CurBuildCount；开满 / 掐断的不带 IsCanBuild。
	fresh := equipItemViewRow(rolestate.EquipItem{ConfigID: "w", ItemTraits: rolestate.ItemTraits{BuildRule: 5842, MaxBuildCount: 4}})
	if got := value(fresh, "MaxBuildCount"); !reflect.DeepEqual(got, Int32Value(4)) || has(fresh, "CurBuildCount") || !has(fresh, "IsCanBuild") {
		t.Errorf("没开过：MaxBuildCount = %+v CurBuildCount=%t IsCanBuild=%t", got, has(fresh, "CurBuildCount"), has(fresh, "IsCanBuild"))
	}
	stopped := equipItemViewRow(rolestate.EquipItem{ConfigID: "w", ItemTraits: rolestate.ItemTraits{BuildRule: 5842, MaxBuildCount: 6, BuildCount: 2, BuildStop: true}})
	if has(stopped, "IsCanBuild") || !reflect.DeepEqual(value(stopped, "CurBuildCount"), Int32Value(2)) {
		t.Errorf("掐断：IsCanBuild=%t CurBuildCount=%+v", has(stopped, "IsCanBuild"), value(stopped, "CurBuildCount"))
	}
}

// TestTransmogModel 幻化只换模型（裁决 Q-E6）：外观取幻化件，属性仍按自身。
func TestTransmogModel(t *testing.T) {
	state := testContext(t).State
	state.Equips = []rolestate.EquipItem{{Slot: EquipSlotCloth, ConfigID: "cloth_b0001", ItemTraits: rolestate.ItemTraits{Skin: "cloth_b0003"}}}
	const want = `obj\char\b_jianghu003\b_cloth003`
	if got := EquipSlotModel(&state, EquipSlotCloth); got != want {
		t.Errorf("幻化后模型 = %q, want %q", got, want)
	}
	for _, prop := range EquipAppearanceProps(&state) {
		if prop.Name == "Cloth" && prop.Value.Text != want {
			t.Errorf("外观帧 Cloth = %q, want %q", prop.Value.Text, want)
		}
	}
	// 没有幻化：自身（001 族）；空槽：裸身。
	state.Equips[0].Skin = ""
	if got := EquipSlotModel(&state, EquipSlotCloth); !strings.Contains(got, "jianghu001") {
		t.Errorf("没幻化的模型 = %q, want 001 族", got)
	}
	state.Equips = nil
	if got := EquipSlotModel(&state, EquipSlotCloth); !strings.Contains(got, "jianghu000") {
		t.Errorf("空槽模型 = %q, want 裸身 000 族", got)
	}
}
