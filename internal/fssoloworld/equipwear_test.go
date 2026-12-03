package fssoloworld

// equipwear_test.go 2026-12-03 真机回归（抓包 127-0-0-1-63802 / 52146）：
//
//   - 定制武器拖进装备栏零应答：sword_60501 的穿戴条件 200202 是 Type 19 活动函数门，
//     canWear 按「求不了＝不满足」拒收。现在只拦求得了且不满足的部分（condrule.Blocked）。
//   - 脱下的翡翠墨玉璜并进包里同模板那一行成 Amount=2：装备 / 宝物逐件成行，不叠。

import (
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

func rowsOf(pl *Player, configID string) []rolestate.BagItem {
	var out []rolestate.BagItem
	for _, item := range pl.roleState.BagItems {
		if item.ConfigID == configID {
			out = append(out, item)
		}
	}
	return out
}

// TestWearCustomWeaponThroughFuncGate m30 [121,1,1,22]：定制单剑（穿戴条件＝函数门）
// 穿进 22 槽，脱回装备页仍是独立一行。
func TestWearCustomWeaponThroughFuncGate(t *testing.T) {
	s := newNpcTestServer(t)
	pl := equipTestPlayer()
	pl.roleState.BagItems = []rolestate.BagItem{
		{Slot: 1, ConfigID: "sword_60501", ItemType: 102, EquipType: "Weapon", ViewID: 2, Seq: 1, Amount: 1, UID: "W-1"},
	}
	if reason := s.canWear(&pl.roleState, "sword_60501"); reason != "" {
		t.Fatalf("定制单剑不应被穿戴条件拦下：%s", reason)
	}
	s.handleMoveItem(pl, moveMsg(121, 1, 1, 22))
	if len(pl.roleState.Equips) != 1 || pl.roleState.Equips[0].Slot != 22 ||
		pl.roleState.Equips[0].ConfigID != "sword_60501" || pl.roleState.Equips[0].EquipType != "Weapon" {
		t.Fatalf("穿后装备列: %+v", pl.roleState.Equips)
	}
	if len(pl.roleState.BagItems) != 0 {
		t.Fatalf("穿后背包应空: %+v", pl.roleState.BagItems)
	}
	// 脱回（m30 [1,22,121,0]）：入包行带 EquipType / UID / ItemType。
	s.handleMoveItem(pl, moveMsg(1, 22, 121, 0))
	rows := rowsOf(pl, "sword_60501")
	if len(pl.roleState.Equips) != 0 || len(rows) != 1 {
		t.Fatalf("脱后: equips=%+v rows=%+v", pl.roleState.Equips, rows)
	}
	if rows[0].ViewID != 2 || rows[0].EquipType != "Weapon" || rows[0].UID != "W-1" || rows[0].ItemType != 102 {
		t.Errorf("脱回的行 = %+v, want 装备页、Weapon、UID W-1、ItemType 102", rows[0])
	}
}

// TestUnequipKeepsEquipInstancesApart 脱下的宝物不与包里同模板的行堆叠（m30 [1,25,121,0]
// 曾并成 Amount=2）；包内挪格也不并；普通可叠物照旧叠。
func TestUnequipKeepsEquipInstancesApart(t *testing.T) {
	s := newNpcTestServer(t)
	pl := equipTestPlayer()
	treasure := func(slot int, uid string) rolestate.BagItem {
		return rolestate.BagItem{Slot: slot, ConfigID: "treasure_31111", ItemType: 146, EquipType: "Treasure",
			ViewID: 2, Amount: 1, MaxAmount: 2, UID: uid}
	}
	pl.roleState.BagItems = []rolestate.BagItem{treasure(5, "T-bag")}
	pl.roleState.Equips = []rolestate.EquipItem{{Slot: 25, ConfigID: "treasure_31111", ItemType: 146,
		EquipType: "Treasure", UID: "T-worn"}}

	s.handleMoveItem(pl, moveMsg(1, 25, 121, 0))
	rows := rowsOf(pl, "treasure_31111")
	if len(pl.roleState.Equips) != 0 || len(rows) != 2 {
		t.Fatalf("脱下后宝物应两行: equips=%+v rows=%+v", pl.roleState.Equips, rows)
	}
	for _, row := range rows {
		if row.Amount != 1 {
			t.Errorf("宝物行叠成了 Amount=%d（slot %d）", row.Amount, row.Slot)
		}
	}
	if rows[0].Slot == rows[1].Slot {
		t.Errorf("两行落同一格 %d", rows[0].Slot)
	}
	seen := map[string]bool{}
	for _, row := range rows {
		seen[row.UID] = true
	}
	if !seen["T-bag"] || !seen["T-worn"] {
		t.Errorf("实例 UID 应各自保留: %+v", rows)
	}

	// 包内把一行宝物拖到另一行上：挪到空格，不并。
	src, dst := rows[0].Slot, rows[1].Slot
	s.handleMoveItem(pl, moveMsg(121, int32(src), 121, int32(dst)))
	if rows = rowsOf(pl, "treasure_31111"); len(rows) != 2 {
		t.Fatalf("包内挪格把两件宝物并成一行: %+v", rows)
	}

	// 对照：普通可叠物照旧叠（行上限 30）。
	pl.roleState.BagItems = append(pl.roleState.BagItems,
		rolestate.BagItem{Slot: 6, ConfigID: "yaopin_00100", ItemType: 1, ViewID: 2, Amount: 6, MaxAmount: 30})
	if _, err := s.stackOrAddBagItem(pl, rolestate.BagItem{Slot: 0, ConfigID: "yaopin_00100", ItemType: 1, ViewID: 2, Amount: 1}); err != nil {
		t.Fatal(err)
	}
	if got := rowsOf(pl, "yaopin_00100"); len(got) != 1 || got[0].Amount != 7 {
		t.Errorf("可叠物应并成一行 Amount=7: %+v", got)
	}
}

// TestEquipRowClassification 逐件成行的判定：行值 / 物品目录 / 装备目录任一认得是
// 装备就算；目录外的普通消耗品不因 ConfigID 前缀被当成装备。
func TestEquipRowClassification(t *testing.T) {
	s := newNpcTestServer(t)
	if !s.equipmentRow("treasure_31111", "") || !s.equipmentRow("sword_60501", "Weapon") ||
		!s.equipmentRow("blade_devote_jz_001", "") {
		t.Error("宝物 / 武器应判为装备行")
	}
	if s.equipmentRow("yaopin_00100", "") || s.equipmentRow("book_qinggong_5", "") {
		t.Error("药品 / 书不是装备行")
	}
	if s.equipmentRow("no_such_item", "") {
		t.Error("目录里没有的件不是装备行")
	}
	if !s.equipmentRow("no_such_item", "Weapon") {
		t.Error("行值 EquipType 非空即装备行")
	}
}
