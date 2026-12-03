package fssoloworld

// itembind_test.go 物品绑定（itembind.go）：绑定类型取自逻辑包、拾取 / 穿 / 用三个落定口、
// 行帧带 BindStatus=1、脱下随件携带、登录自愈。

import (
	"strconv"
	"strings"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// sentBindStatus 一批发出的行帧（0x18）里，指定 ConfigID 那一行的 BindStatus。
func sentBindStatus(t *testing.T, frames [][]byte, configID string) (int, bool) {
	t.Helper()
	for _, frame := range frames {
		if len(frame) < 7 || frame[0] != 0x18 {
			continue
		}
		cols := decodeViewRow(t, frame)
		if !contains(cols, "ConfigID="+configID+"|") {
			continue
		}
		for _, part := range strings.Split(cols, "|") {
			if value, ok := strings.CutPrefix(part, "BindStatus="); ok {
				n, _ := strconv.Atoi(value)
				return n, true
			}
		}
	}
	return 0, false
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

// captureSents 接住之后发给客户端的全部帧；返回取走当前已发帧的函数（测试结束撤销）。
func captureSents(t *testing.T) func() [][]byte {
	t.Helper()
	var sent [][]byte
	clientSendObserver = func(_ *Player, frame []byte) { sent = append(sent, frame) }
	t.Cleanup(func() { clientSendObserver = nil })
	return func() [][]byte {
		out := sent
		sent = nil
		return out
	}
}

// TestBindTypeOf 绑定类型取自逻辑包静态列：定制单剑 sword_60501＝逻辑包 3＝装备绑定（2）；
// 引导给的 blade_jy_10101＝逻辑包 2＝拾取绑定（1）（官服新号包里这行 BindStatus=1）；
// 目录里没有的件 0。
func TestBindTypeOf(t *testing.T) {
	s := newNpcTestServer(t)
	if s.itemCatalogOf() == nil {
		t.Skip("数据根没有物品目录")
	}
	if got := s.bindTypeOf("sword_60501"); got != bindTypeEquip {
		t.Errorf("sword_60501 绑定类型 = %d, want 装备绑定 2", got)
	}
	if got := s.bindTypeOf("blade_jy_10101"); got != bindTypePickup {
		t.Errorf("blade_jy_10101 绑定类型 = %d, want 拾取绑定 1", got)
	}
	if got := s.bindTypeOf("no_such_item"); got != bindTypeNone {
		t.Errorf("目录里没有的件绑定类型 = %d, want 0", got)
	}
}

// TestGrantBindsOnPickup 拾取绑定件入包即绑：行帧自带 BindStatus=1（两条发放链同口径）。
func TestGrantBindsOnPickup(t *testing.T) {
	s := newNpcTestServer(t)
	if s.itemCatalogOf() == nil || s.bindTypeOf("blade_jy_10101") != bindTypePickup {
		t.Skip("数据根没有 blade_jy_10101 / 不是拾取绑定")
	}
	pl := equipTestPlayer()
	item, push, err := s.grantBagItem(pl, "blade_jy_10101", 1, 2)
	if err != nil {
		t.Fatal(err)
	}
	if item.Bind != 1 {
		t.Fatalf("入包后 Bind = %d, want 1", item.Bind)
	}
	if got, ok := sentBindStatus(t, push, "blade_jy_10101"); !ok || got != 1 {
		t.Errorf("入包行帧 BindStatus = %d,%t, want 1", got, ok)
	}
	pl.roleState.BagItems = nil
	if !s.grantItemUnits(pl, "blade_jy_10101", 1, "test", func(rolestate.BagItem, string) {}) {
		t.Fatal("grantItemUnits 发放失败")
	}
	if pl.roleState.BagItems[0].Bind != 1 {
		t.Errorf("grantItemUnits 的行 Bind = %d, want 1", pl.roleState.BagItems[0].Bind)
	}
	// 不绑定的件（逻辑包 BindType=0）照旧 0：zs 招式书一类不在目录时跳过。
	for _, id := range []string{"book_qinggong_5", "yaopin_00100", "treasure_31111"} {
		if s.bindTypeOf(id) != bindTypeNone {
			continue
		}
		pl.roleState.BagItems = nil
		if granted, _, err := s.grantBagItem(pl, id, 1, 1); err == nil && granted.Bind != 0 {
			t.Errorf("%s 不是绑定件，入包后 Bind = %d", id, granted.Bind)
		}
	}
}

// TestWearBindsOnEquip 装备绑定件穿上即绑：m30 穿进 22 槽后纸娃娃行帧 BindStatus=1；
// 脱下入包那一行仍是 1（随件携带）——客户端不再按「装备后绑定」弹确认窗。
func TestWearBindsOnEquip(t *testing.T) {
	s := newNpcTestServer(t)
	if s.itemCatalogOf() == nil || s.bindTypeOf("sword_60501") != bindTypeEquip {
		t.Skip("数据根没有 sword_60501 / 不是装备绑定")
	}
	pl := equipTestPlayer()
	pl.roleState.BagItems = []rolestate.BagItem{
		{Slot: 1, ConfigID: "sword_60501", ItemType: 102, EquipType: "Weapon", ViewID: 2, Seq: 1, Amount: 1, UID: "W-1"},
	}
	take := captureSents(t)
	s.handleMoveItem(pl, moveMsg(121, 1, 1, 22))
	if len(pl.roleState.Equips) != 1 || pl.roleState.Equips[0].Bind != 1 {
		t.Fatalf("穿后: %+v（应已绑定）", pl.roleState.Equips)
	}
	if got, ok := sentBindStatus(t, take(), "sword_60501"); !ok || got != 1 {
		t.Errorf("纸娃娃行帧 BindStatus = %d,%t, want 1", got, ok)
	}
	s.handleMoveItem(pl, moveMsg(1, 22, 121, 0))
	rows := rowsOf(pl, "sword_60501")
	if len(pl.roleState.Equips) != 0 || len(rows) != 1 || rows[0].Bind != 1 {
		t.Fatalf("脱后: equips=%+v rows=%+v（应仍是已绑）", pl.roleState.Equips, rows)
	}
	if got, ok := sentBindStatus(t, take(), "sword_60501"); !ok || got != 1 {
		t.Errorf("脱下入包行帧 BindStatus = %d,%t, want 1", got, ok)
	}
	// 已绑的件再穿不再改（幂等）：值仍 1。
	s.handleMoveItem(pl, moveMsg(121, int32(rows[0].Slot), 1, 22))
	if pl.roleState.Equips[0].Bind != 1 {
		t.Errorf("再穿后 Bind = %d", pl.roleState.Equips[0].Bind)
	}
}

// TestBindOnUseAndPrepare 使用绑定按类型落定；登录自愈给已穿件与包里的拾取绑定件补绑，
// 不绑定的件不动。
func TestBindOnUseAndPrepare(t *testing.T) {
	s := newNpcTestServer(t)
	pl := equipTestPlayer()
	// 类型分派：只有使用绑定（3）在使用时绑，装备 / 拾取绑定不在这里绑。
	var traits rolestate.ItemTraits
	if !bindIf(&traits, bindTypeUse, bindTypeUse) || traits.Bind != 1 {
		t.Error("使用绑定件受理应置 1")
	}
	traits.Bind = 0
	if bindIf(&traits, bindTypeEquip, bindTypeUse) || bindIf(&traits, bindTypePickup, bindTypeUse) {
		t.Error("装备 / 拾取绑定件不该在使用时绑")
	}
	traits.Bind = 1
	if bindIf(&traits, bindTypeUse, bindTypeUse) {
		t.Error("已绑的件不应再改")
	}
	if s.itemCatalogOf() == nil || s.bindTypeOf("sword_60501") != bindTypeEquip || s.bindTypeOf("blade_jy_10101") != bindTypePickup {
		t.Skip("数据根没有物品目录")
	}
	pl.roleState.Equips = []rolestate.EquipItem{{Slot: 22, ConfigID: "sword_60501", EquipType: "Weapon", UID: "W-old"}}
	pl.roleState.BagItems = []rolestate.BagItem{
		{Slot: 1, ConfigID: "blade_jy_10101", EquipType: "Weapon", ViewID: 2, Amount: 1, UID: "B-old"},
		{Slot: 2, ConfigID: "sword_60501", EquipType: "Weapon", ViewID: 2, Amount: 1, UID: "W-bag"},
	}
	s.bindLoginPrepare(pl)
	if pl.roleState.Equips[0].Bind != 1 {
		t.Errorf("已穿的装备绑定件应补绑: %+v", pl.roleState.Equips[0])
	}
	if pl.roleState.BagItems[0].Bind != 1 {
		t.Errorf("包里的拾取绑定件应补绑: %+v", pl.roleState.BagItems[0])
	}
	if pl.roleState.BagItems[1].Bind != 0 {
		t.Errorf("包里的装备绑定件没穿不该绑: %+v", pl.roleState.BagItems[1])
	}
}
