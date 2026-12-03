package fssoloworld

// doll_test.go 翡翠娃娃入包烙印（2026-12-03「娃娃没生成属性」「参考 2433」）：发进背包即按
// 模板掷全套属性行（行 0 基础属性 flag=0＋按品质追加的附加行 flag=1）、入包帧带 RandomPropRec
// 记录行；穿进 30 槽面板吃这些行的值、脱下归零；登录时存量件补掷、只落过基础行的补齐
// 附加行。真实 share 树。

import (
	"strings"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/attrdef"
	"github.com/lizhanyin/9yin-server-go/internal/doll"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

func TestDollStampedAndEffective(t *testing.T) {
	f := equipFixture(t)
	s, pl := f.s, f.pl
	pl.roleState.Sex = 1
	tables := s.dollTables()
	if tables == nil || len(tables.Missing) > 0 {
		t.Skipf("数据根缺娃娃规则表: %v", tables)
	}
	addCount := tables.AddCount(6)
	if addCount != 5 {
		t.Skipf("boxlevel[NewTreasure] 品质 6 的附加条数 = %d（想要 5）", addCount)
	}
	pl.roleState.Equips, pl.roleState.BagItems = nil, nil
	item, push, err := s.grantBagItem(pl, "newtreasure_1_6_01", 1, 2)
	if err != nil {
		t.Fatal(err)
	}
	if item.Treasure == nil || len(item.Treasure.RandomProps) != 1+addCount {
		t.Fatalf("入包应烙 1 基础行 + %d 附加行: %+v", addCount, item.Treasure)
	}
	row := item.Treasure.RandomProps[0]
	name, ok := tables.PropName(row.ID)
	want := map[int32]float64{2: 114, 3: 33, 5: 12} // 模板 1000：血回复 114 / 内力回复 33 / 招架恢复 12
	if !ok || want[row.ID] != row.Value || row.Lock != 0 || row.Flag != 0 {
		t.Fatalf("基础属性行 = %+v（%s）, want 三者之一、未锁、flag 0", row, name)
	}
	for _, add := range item.Treasure.RandomProps[1:] {
		band, has := tables.BandOf(add.ReviseLevel, add.ID, doll.AddLevel)
		if !doll.IsAddRow(add) || add.Lock != 0 || add.RevisePower != doll.AddLevel || add.ReviseLevel < 1 || add.ReviseLevel > 4 ||
			!has || add.Value < band[0] || add.Value > band[1] {
			t.Fatalf("附加行 = %+v（值域 %v %t）, want flag 1、品质 1..4、等级 1、值在值域内", add, band, has)
		}
	}
	if len(item.Props) != 0 || len(item.Skills) != 0 {
		t.Errorf("娃娃不走 Props / Skills（按实例属性行直加）: %v %v", item.Props, item.Skills)
	}
	records := 0
	for _, frame := range push {
		if len(frame) > 0 && frame[0] == 0x11 {
			records++
		}
	}
	if records == 0 {
		t.Error("入包帧没带 RandomPropRec 记录行")
	}

	// 已穿件带行进装备栏时面板吃这些行的值（基础行 + 附加行都是直加）。
	buffText(f)
	s.moveEquip(pl, int32(entergen.BagWireViewOf(item.ViewID)), int32(item.Slot), 30)
	var worn *rolestate.EquipItem
	for i := range pl.roleState.Equips {
		if pl.roleState.Equips[i].Slot == 30 {
			worn = &pl.roleState.Equips[i]
		}
	}
	if worn == nil || worn.Treasure == nil || len(worn.Treasure.RandomProps) != 1+addCount {
		t.Fatalf("娃娃没穿进 30 槽: %+v", pl.roleState.Equips)
	}
	got := strings.Join(buffText(f), " | ")
	if !strings.Contains(got, "me:"+name+"=") {
		t.Errorf("穿上后面板应推 %s: %s", name, got)
	}
	for _, add := range item.Treasure.RandomProps[1:] {
		addName, _ := tables.PropName(add.ID)
		// 面板只推官服 0x10 推过的属性（attrdef.Pushable）；<系>FinalDamageReduce 一类只进快照。
		if !attrdef.Pushable(addName) {
			continue
		}
		if !strings.Contains(got, "me:"+addName+"=") {
			t.Errorf("穿上后面板应推附加行 %s: %s", addName, got)
		}
	}
	s.moveUnequip(pl, 30, 121, 0)
	rows := rowsOf(pl, "newtreasure_1_6_01")
	if len(pl.roleState.Equips) != 0 || len(rows) != 1 || rows[0].Treasure == nil || len(rows[0].Treasure.RandomProps) != 1+addCount {
		t.Fatalf("脱下后娃娃行应带全套属性行回背包: equips=%+v rows=%+v", pl.roleState.Equips, rows)
	}
	if got := strings.Join(buffText(f), " | "); !strings.Contains(got, "me:"+name+"=") {
		t.Errorf("脱下面板应重推 %s: %s", name, got)
	}
	// 再过一遍登录自愈：行数已齐，不动（幂等）。
	s.dollLoginPrepare(pl)
	if rows = rowsOf(pl, "newtreasure_1_6_01"); len(rows[0].Treasure.RandomProps) != 1+addCount {
		t.Errorf("行数已齐不该再补: %d 行", len(rows[0].Treasure.RandomProps))
	}
}

// TestDollLoginHeal 存量娃娃（背包与已穿）没有属性行的登录补掷；首版只落了基础行
// （flag=0 不显示）的按品质补齐附加行、基础行不动；任务娃娃不走模板掷。
func TestDollLoginHeal(t *testing.T) {
	f := equipFixture(t)
	s, pl := f.s, f.pl
	tables := s.dollTables()
	if tables == nil || len(tables.Missing) > 0 || tables.AddCount(6) != 5 || tables.AddCount(5) != 4 {
		t.Skipf("数据根缺娃娃规则表: %v", tables)
	}
	pl.roleState.BagItems = []rolestate.BagItem{
		{Slot: 3, ConfigID: "newtreasure_1_6_01", ItemType: 193, EquipType: "NewTreasure", ViewID: 2, Amount: 1},
		{Slot: 4, ConfigID: "newtreasure_grow_6_01", ItemType: 193, EquipType: "NewTreasure", ViewID: 2, Amount: 1,
			Treasure: &rolestate.TreasureState{RandomProps: []rolestate.TreasureProp{{ID: 2, Value: 999}}}},
	}
	pl.roleState.Equips = []rolestate.EquipItem{{Slot: 30, ConfigID: "newtreasure_1_5_01", EquipType: "NewTreasure", ItemType: 193}}
	s.treasureLoginPrepare(pl)
	if pl.roleState.BagItems[0].Treasure == nil || len(pl.roleState.BagItems[0].Treasure.RandomProps) != 6 {
		t.Errorf("背包里的存量娃娃应补掷 1+5 行: %+v", pl.roleState.BagItems[0].Treasure)
	}
	legacy := pl.roleState.BagItems[1].Treasure.RandomProps
	if got := legacy[0]; got.ID != 2 || got.Value != 999 || got.Flag != 0 {
		t.Errorf("已有基础行的不该重掷: %+v", got)
	}
	if len(legacy) != 6 {
		t.Errorf("只落过基础行的应补齐 5 条附加行: %d 行", len(legacy))
	}
	for _, add := range legacy[1:] {
		if !doll.IsAddRow(add) {
			t.Errorf("补的应是附加行（flag=1）: %+v", add)
		}
	}
	if pl.roleState.Equips[0].Treasure == nil || len(pl.roleState.Equips[0].Treasure.RandomProps) != 5 {
		t.Errorf("已穿的存量娃娃应补掷 1+4 行（品质 5）: %+v", pl.roleState.Equips[0].Treasure)
	}
	// 任务娃娃（NeedRandom=4）不走模板掷：不烙、也不补附加行。
	pl.roleState.BagItems = []rolestate.BagItem{{Slot: 5, ConfigID: "newtreasure_task_3_1", ItemType: 193, EquipType: "NewTreasure", ViewID: 2, Amount: 1,
		Treasure: &rolestate.TreasureState{RandomProps: []rolestate.TreasureProp{{ID: 2, Value: 5}}}}}
	if s.dollStamp(&pl.roleState.BagItems[0]) {
		t.Error("任务娃娃的行写死在 newtreasuretask.ini，不该按模板掷")
	}
	s.dollLoginPrepare(pl)
	if got := pl.roleState.BagItems[0].Treasure.RandomProps; len(got) != 1 || got[0].Value != 5 {
		t.Errorf("任务娃娃已有的行不该被改: %+v", got)
	}
}
