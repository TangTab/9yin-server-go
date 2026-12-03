package doll

// doll_test.go 娃娃属性行掷值：合成根的七表读法与回落、真实数据根上 25 件 NeedRandom=3
// 模板逐件可掷（newtreasure_1_x_0N 区间随机、grow 单属性定死），附加行按品质追加、
// 值落在对应品质 / 等级 1 的值域里。

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

func writeTree(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for rel, body := range files {
		path := filepath.Join(root, filepath.FromSlash(filepath.Join(ruleDir, rel)))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// syntheticTree 合成根：基础三表＋附加行三表（品质 6 → 2 条附加；属性池 40 / 50 各半，
// 品质池 1 / 2 各半；等级 1 的值域 40@1=10,20 40@2=30,40 50@1=5,5 50@2=缺）。
func syntheticTree(t *testing.T) string {
	return writeTree(t, map[string]string{
		"newtersure/newtemplate.ini":     "[7]\nbase_rule=1\n[8]\nbase_rule=0\n",
		"newtersure/baseproprule.ini":    "[0]\nr=0,5999,10\nr=6000,9999,20\n[1]\nr=0,9999,30\n",
		"newtersure/baseproplevel_6.ini": "[10]\n56=1.5\n[20]\n56=2\n[30]\n56=7\n[10]\n57=9\n",
		"boxlevel.ini":                   "[Treasure]\nr=0,1,3\n[NewTreasure]\nr=3,3,2\nr=6,6,2\n",
		"newtersure/addproprule.ini":     "[Prop]\nr=0,4999,40\nr=5000,9999,50\n[Color]\nr=0,4999,1\nr=5000,9999,2\n",
		"newtersure/addproplevel_1.ini":  "[40]\n1=10,20\n2=100,200\n[50]\n1=5,5\n",
		"newtersure/addproplevel_2.ini":  "[40]\n1=30,40\n",
		"propstore.ini":                  "[10]\nPropName=AA\nRatio=50\n[20]\nPropName=BB\n[30]\nPropName=CC\n[40]\nPropName=DD\n[50]\nPropName=EE\n",
	})
}

func TestLoadAndRollSynthetic(t *testing.T) {
	tables := Load(syntheticTree(t))
	if len(tables.Missing) != 0 {
		t.Fatalf("规则表缺席: %v", tables.Missing)
	}
	// 模板 7 → 规则 1：单区间定死。
	for i := 0; i < 20; i++ {
		if p, ok := tables.RollBase(7, 6, 56); !ok || p.ID != 30 || p.Value != 7 || p.Flag != 0 {
			t.Fatalf("RollBase(7,6,56) = %+v %v, want {30 7} flag=0", p, ok)
		}
	}
	// 模板 8 → 规则 0：60% 取 10（值 1.5）、40% 取 20（值 2）。
	ten, twenty := 0, 0
	for i := 0; i < 4000; i++ {
		p, ok := tables.RollBase(8, 6, 56)
		if !ok {
			t.Fatal("RollBase(8,6,56) 不成立")
		}
		switch p.ID {
		case 10:
			if p.Value != 1.5 {
				t.Fatalf("属性 10 的值 = %v, want 1.5", p.Value)
			}
			ten++
		case 20:
			twenty++
		default:
			t.Fatalf("掷出区间外的属性 %+v", p)
		}
	}
	if r := float64(ten) / 4000; r < 0.56 || r > 0.64 {
		t.Errorf("属性 10 的占比 = %.3f, want 0.60", r)
	}
	// 全套：基础行在行 0（flag=0），之后按品质追加——品质 6 → 最多 2 条附加行（flag=1、
	// 品质 1..2、等级 1），值落在该品质 / 等级 1 的值域里；每条独立掷，50@品质 2（约 1/4
	// 的样本）没有值域的那条跳过——总行数 3 / 2 / 1 的占比约 56% / 38% / 6%。
	counts := map[int]int{}
	for i := 0; i < 600; i++ {
		props, ok := tables.Roll(8, 6, 56)
		if !ok || len(props) < 1 || props[0].Flag != 0 {
			t.Fatalf("Roll(8,6,56) = %+v %v：行 0 应是基础行", props, ok)
		}
		counts[len(props)]++
		for _, p := range props[1:] {
			if !IsAddRow(p) || p.RevisePower != AddLevel || p.ReviseLevel < 1 || p.ReviseLevel > 2 {
				t.Fatalf("附加行形不对: %+v", p)
			}
			if p.ID == 50 && p.ReviseLevel == 2 {
				t.Fatalf("50@品质 2 没有值域不该掷出: %+v", p)
			}
			lo, hi := bandOf(tables, p.ReviseLevel, p.ID)
			if p.Value < lo || p.Value > hi || p.Value != float64(int(p.Value)) {
				t.Fatalf("附加行值 %v 不在 [%v,%v] 内或不是整数: %+v", p.Value, lo, hi, p)
			}
		}
	}
	if counts[1]+counts[2]+counts[3] != 600 || counts[0] != 0 || counts[1] < 10 || counts[1] > 70 ||
		counts[2] < 150 || counts[2] > 310 || counts[3] < 260 || counts[3] > 400 {
		t.Errorf("品质 6 应 1 基础行 + 0..2 附加行（每条约 1/4 跳过）: %v", counts)
	}
	// 品质 3 → 2 条；品质没登记（5）→ 0 条。
	if got := tables.AddCount(3); got != 2 {
		t.Errorf("AddCount(3) = %d, want 2", got)
	}
	if got := tables.AddCount(5); got != 0 {
		t.Errorf("AddCount(5) = %d, want 0", got)
	}
	if got := len(tables.RollAdds(3, tables.AddCount(3))); got > 2 {
		t.Errorf("品质 3 最多掷 2 条附加行: %d", got)
	}
	// 模板没登记 / 品质没表 / 该等级没值 → 不成立。
	for _, c := range [][3]int{{9, 6, 56}, {7, 5, 56}, {7, 6, 57}} {
		if _, ok := tables.Roll(c[0], c[1], c[2]); ok {
			t.Errorf("Roll(%v) 应不成立", c)
		}
	}
	if name, ok := tables.PropName(20); !ok || name != "BB" {
		t.Errorf("PropName(20) = %q %v", name, ok)
	}
	if _, ok := tables.PropName(99); ok {
		t.Error("PropName(99) 应没有")
	}
	var nilTables *Tables
	if _, ok := nilTables.Roll(7, 6, 56); ok {
		t.Error("nil 表不应掷出")
	}
	if _, ok := nilTables.PropName(10); ok {
		t.Error("nil 表不应给属性名")
	}
	if nilTables.AddCount(6) != 0 {
		t.Error("nil 表不应给条数")
	}
	if !IsDoll("newtreasure_1_6_01", "", 0) || !IsDoll("x", "NewTreasure", 0) || !IsDoll("x", "", 193) ||
		IsDoll("treasure_31111", "Treasure", 146) {
		t.Error("娃娃判定：ConfigID 前缀 / EquipType / ItemType 任一")
	}
}

// bandOf 该品质 / 等级 1 下这个属性的值域。
func bandOf(tables *Tables, quality int32, id int32) (float64, float64) {
	if quality == 2 && id == 50 {
		return -1, -1 // 没有值域：不该掷出
	}
	if band, ok := tables.addLevels[int(quality)][id][AddLevel]; ok {
		return band[0], band[1]
	}
	return -1, -1
}

func TestLoadMissingTables(t *testing.T) {
	root := writeTree(t, map[string]string{"propstore.ini": "[10]\nPropName=AA\n"})
	tables := Load(root)
	joined := strings.Join(tables.Missing, " ")
	if len(tables.Missing) != 4 || !strings.Contains(joined, "newtemplate.ini") ||
		!strings.Contains(joined, "baseproprule.ini") || !strings.Contains(joined, "boxlevel.ini") ||
		!strings.Contains(joined, "addproprule.ini") {
		t.Errorf("缺席表 = %v, want newtemplate / baseproprule / boxlevel / addproprule", tables.Missing)
	}
	// 品质表天然就不全（真实树只有 3..6）：缺的不算 Missing。
	for _, m := range tables.Missing {
		if strings.Contains(m, "baseproplevel_") || strings.Contains(m, "addproplevel_") {
			t.Errorf("品质表缺席不该记 Missing: %v", tables.Missing)
		}
	}
	if _, ok := tables.Roll(1, 6, 56); ok {
		t.Error("没有模板表不该掷出")
	}
	// 附加行三表缺席：只有基础三表的根照样掷基础行、0 条附加行。
	root = writeTree(t, map[string]string{
		"newtersure/newtemplate.ini":     "[7]\nbase_rule=1\n",
		"newtersure/baseproprule.ini":    "[1]\nr=0,9999,30\n",
		"newtersure/baseproplevel_6.ini": "[30]\n56=7\n",
		"propstore.ini":                  "[30]\nPropName=CC\n",
	})
	tables = Load(root)
	props, ok := tables.Roll(7, 6, 56)
	if !ok || len(props) != 1 || props[0].ID != 30 {
		t.Errorf("附加行表缺席应只有基础行: %+v %v（缺席 %v）", props, ok, tables.Missing)
	}
	if adds := tables.RollAdds(6, 5); len(adds) != 0 {
		t.Errorf("没有池表不该掷出附加行: %+v", adds)
	}
}

// TestRollRealTree 真实数据根（仓库 testdata 的资源层）：25 件 NeedRandom=3 的娃娃模板
// 逐件可掷；newtreasure_1_6_01（模板 1000、品质 6、等级 56）的基础行落在 血回复 114 /
// 内力回复 33 / 招架恢复 12 三者之一，grow 系列（模板 1006–1018）定死一种；附加行条数
// 按品质 3..6 → 2/3/4/5，值落在 addproplevel_<品质> 等级 1 的值域里。
func TestRollRealTree(t *testing.T) {
	root := strings.TrimSpace(os.Getenv("NINEYIN_DOLL_ROOT"))
	if root == "" {
		root = "../../testdata"
	}
	tables := Load(root)
	if len(tables.Missing) > 0 {
		t.Skipf("数据根 %s 缺娃娃规则表 %v", root, tables.Missing)
	}
	seen := map[int32]float64{}
	for i := 0; i < 600; i++ {
		p, ok := tables.RollBase(1000, 6, 56)
		if !ok {
			t.Fatal("newtreasure_1_6_01 的模板 1000 掷不出")
		}
		seen[p.ID] = p.Value
	}
	want := map[int32]float64{2: 114, 3: 33, 5: 12}
	for id, value := range want {
		if seen[id] != value {
			t.Errorf("模板 1000 品质 6 等级 56：属性 %d 没掷到或值不对（%v）", id, seen)
		}
	}
	if len(seen) != len(want) {
		t.Errorf("模板 1000 只该出 %d 种属性: %v", len(want), seen)
	}
	if name, _ := tables.PropName(2); name != "HPUpSpeedAdd" {
		t.Errorf("propstore[2] = %q, want HPUpSpeedAdd", name)
	}
	// 模板 1006–1018：base_rule 6–18，各定死一种属性，600 次里取值不变。
	for tmpl := 1006; tmpl <= 1018; tmpl++ {
		first, ok := tables.RollBase(tmpl, 6, 56)
		if !ok {
			t.Fatalf("模板 %d 掷不出", tmpl)
		}
		for i := 0; i < 200; i++ {
			if p, _ := tables.RollBase(tmpl, 6, 56); p != first {
				t.Fatalf("模板 %d 应定死一种属性: %+v vs %+v", tmpl, p, first)
			}
		}
	}
	// 品质 5 的值表独立：同一模板换品质取另一张表的值。
	p5, ok5 := tables.RollBase(1010, 5, 56)
	p6, _ := tables.RollBase(1010, 6, 56)
	if !ok5 || p5.ID != p6.ID || p5.Value == p6.Value {
		t.Errorf("模板 1010 品质 5 / 6 = %+v / %+v, want 同属性不同值", p5, p6)
	}
	// 附加行：条数按品质，形与值域对 addproplevel。
	for color, count := range map[int]int{3: 2, 4: 3, 5: 4, 6: 5} {
		if got := tables.AddCount(color); got != count {
			t.Errorf("品质 %d 附加行条数 = %d, want %d", color, got, count)
		}
		for i := 0; i < 300; i++ {
			props, ok := tables.Roll(1000, color, 56)
			if !ok {
				t.Fatalf("模板 1000 品质 %d 掷不出", color)
			}
			if len(props) != count+1 || props[0].Flag != 0 {
				t.Fatalf("品质 %d 应 1 基础行 + %d 附加行: %d 行", color, count, len(props))
			}
			for _, p := range props[1:] {
				band, ok := tables.addLevels[int(p.ReviseLevel)][p.ID][AddLevel]
				if !IsAddRow(p) || p.RevisePower != AddLevel || p.ReviseLevel < 1 || p.ReviseLevel > 4 || !ok ||
					p.Value < band[0] || p.Value > band[1] || p.Value != float64(int(p.Value)) {
					t.Fatalf("附加行不对（品质 %d）: %+v 值域 %v", color, p, band)
				}
			}
		}
	}
	// 真实池：属性 0（MaxHPAdd）品质 1 等级 1 = 12..200。
	if band := tables.addLevels[1][0][AddLevel]; band != [2]float64{12, 200} {
		t.Errorf("addproplevel_1[0][1] = %v, want 12..200", band)
	}
}

// TestRollAddsShapeIsRecordShape 附加行的六个记录列（propstore 节号 / 值 / 锁 0 / 有效 1 /
// 品质 / 等级）——参考仓 2433 randomPropRecRows 的娃娃行方言。
func TestRollAddsShapeIsRecordShape(t *testing.T) {
	tables := Load(syntheticTree(t))
	adds := tables.RollAdds(6, 200)
	if len(adds) < 100 {
		t.Fatalf("掷 200 条只剩 %d 条", len(adds))
	}
	for _, p := range adds {
		row := [6]int32{p.ID, int32(p.Value), p.Lock, p.Flag, p.ReviseLevel, p.RevisePower}
		if row[2] != 0 || row[3] != 1 || row[5] != 1 {
			t.Fatalf("附加行记录形 = %v, want [id,value,0,1,品质,1]", row)
		}
	}
	var base rolestate.TreasureProp = rolestate.TreasureProp{ID: 2, Value: 114}
	if IsAddRow(base) {
		t.Error("基础行 flag=0 不是显示行")
	}
}
