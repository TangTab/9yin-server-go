package bingludata

// bingludata_test.go 三张 INI 的装载（夹具 + 真表锚点）与行映射。

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/mpq/res"
)

// fixtureINI 真表方言样本：节前 `//` 注释、同键 Level 多行、值尾空白、
// 扩充表末行无换行。
const fixtureINI = `//注意不要修改武器配置的顺序
//格式: 级别,升级经验,增加伤害
[unarmed]
Level=0,1,0
Level=1,2,5
Level=2,0,8
[blade]
Level=0,1,0
Level=1,2,5
Level=2,4,8
Level=3,0,11
`

const fixtureExpand = `// 提升兵录等级上限
// [MaxLevel]  MaxLevel:当前兵录等级上限
// use_faculty=提升兵录等级上限需消耗的修为

[10]
use_faculty=2000000
new_max_level=15
condition_id=106646`

func writeBingLuRoot(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, "share", "skill", "binglu")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestRowForItemType(t *testing.T) {
	cases := map[int]int{
		0: RowUnarmed, 100: RowUnarmed, 101: RowBlade, 102: RowSword, 103: RowDagger,
		104: RowDblade, 105: RowDsword, 106: RowDdagger, 107: RowLstaff, 108: RowSstaff,
		109: -1, 110: RowHidden, 113: RowHidden, 119: RowHidden, 120: -1, 121: -1,
		122: RowNewWeapon, 130: RowNewWeapon, 131: -1,
	}
	for itemType, want := range cases {
		if got := RowForItemType(itemType); got != want {
			t.Fatalf("RowForItemType(%d) = %d, want %d", itemType, got, want)
		}
	}
	if row, ok := RowByName(" Blade "); !ok || row != RowBlade {
		t.Fatalf("RowByName(\" Blade \") = %d,%t want 1,true", row, ok)
	}
	if _, ok := RowByName("gloves"); ok {
		t.Fatal("RowByName(\"gloves\") 应未知")
	}
	if RowName(RowDitze) != "ditze" || RowName(RowCount) != "" {
		t.Fatal("RowName 越界 / 占位行名不对")
	}
	if HasRecord(RowDitze) || !HasRecord(RowHidden) {
		t.Fatal("笛子占位行不应有兵录")
	}
}

func TestLoadFixture(t *testing.T) {
	root := writeBingLuRoot(t, map[string]string{
		"binglubaseinfo.ini":   "// 注意不要修改武器的配置顺序\n[unarmed]\nName=ui_binglu_unarmed\nMaxLevel=10\n[blade]\nMaxLevel=10\n",
		"binglulevelinfo.ini":  fixtureINI,
		"bingluexpandinfo.ini": fixtureExpand,
	})
	c, err := Load(root)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got := c.BaseMax(RowBlade); got != 10 {
		t.Fatalf("blade 基础上限 = %d, want 10", got)
	}
	if got := c.BaseMax(RowSword); got != 0 {
		t.Fatalf("未配置行基础上限 = %d, want 0", got)
	}
	// 同键多行按级别序收录；尾空白不污染数值。
	for level, want := range map[int]int{0: 1, 1: 2, 2: 4, 3: 0, 9: 0} {
		if got := c.Need(RowBlade, level); got != want {
			t.Fatalf("Need(blade,%d) = %d, want %d", level, got, want)
		}
	}
	if got := c.DamAdd(RowBlade, 2); got != 8 {
		t.Fatalf("DamAdd(blade,2) = %d, want 8", got)
	}
	// 有效上限：记录列非 0 取记录列，否则基础。
	if c.MaxLevel(RowBlade, 0) != 10 || c.MaxLevel(RowBlade, 15) != 15 {
		t.Fatal("MaxLevel 回落不对")
	}
	expansion, ok := c.Expansion(10)
	if !ok || expansion != (ExpandRow{UseFaculty: 2000000, NewMaxLevel: 15, ConditionID: 106646}) {
		t.Fatalf("Expansion(10) = %+v,%t", expansion, ok)
	}
	if _, ok := c.Expansion(15); ok {
		t.Fatal("15 已是最高上限，不应再扩充")
	}
	// 笛子占位行：无配置、零需求。
	if c.Need(RowDitze, 0) != 0 || c.BaseMax(RowDitze) != 0 || c.levelRows(RowDitze) != nil {
		t.Fatal("笛子占位行应为空配置")
	}
}

func TestLoadMissingFile(t *testing.T) {
	root := writeBingLuRoot(t, map[string]string{"binglubaseinfo.ini": "[blade]\nMaxLevel=10\n"})
	if _, err := Load(root); err == nil {
		t.Fatal("缺 binglulevelinfo.ini 应报错")
	}
}

// TestRealBingLuTables 真表锚点：基础上限 10、升级经验 1..512、末级
// （15）需求 0、伤害 454、扩充 10 → 15。
func TestRealBingLuTables(t *testing.T) {
	root := strings.TrimSpace(os.Getenv("NINEYIN_DATA_ROOT"))
	if root == "" {
		root = filepath.Join("..", "..", "testdata")
	}
	if _, err := res.Stat(filepath.Join(root, "share", "skill", "binglu", "binglulevelinfo.ini")); err != nil {
		t.Skipf("数据根没有 share/skill/binglu（%v）；设 NINEYIN_DATA_ROOT 指向带 share 的数据根", err)
	}
	c, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	for row := 0; row < RowCount; row++ {
		if row == RowDitze {
			continue
		}
		if got := c.BaseMax(row); got != 10 {
			t.Fatalf("%s 基础上限 = %d, want 10", RowName(row), got)
		}
		for level, want := range map[int]int{0: 1, 1: 2, 9: 512, 10: 600, 14: 1000, 15: 0} {
			if got := c.Need(row, level); got != want {
				t.Fatalf("Need(%s,%d) = %d, want %d", RowName(row), level, got, want)
			}
		}
		if got := c.DamAdd(row, 15); got != 454 {
			t.Fatalf("DamAdd(%s,15) = %d, want 454", RowName(row), got)
		}
	}
	expansion, ok := c.Expansion(10)
	if !ok || expansion != (ExpandRow{UseFaculty: 2000000, NewMaxLevel: 15, ConditionID: 106646}) {
		t.Fatalf("Expansion(10) = %+v,%t", expansion, ok)
	}
}
