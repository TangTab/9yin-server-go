package fivedim

// realdata_test.go 真实 share 树对拍：数据根取 env NINEYIN_DATA_ROOT，否则仓内
// testdata（rep 层）；没有经脉档表时跳过。锚点出自 2026-11-29 对客户端树的脚本
// 核对（tmp/fivedim/b8_packs.py）与官服建号抓包（开通 ≠ 激活）。
//
//	go test ./internal/fivedim -run Real -v

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/modifypack"
	"github.com/lizhanyin/9yin-server-go/internal/mpq/res"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

func realRoot(t *testing.T) string {
	t.Helper()
	root := strings.TrimSpace(os.Getenv("NINEYIN_DATA_ROOT"))
	if root == "" {
		root = filepath.Join("..", "..", "testdata")
	}
	probe := filepath.Join(root, "share", "skill", "jingmai", "jingmai_varprop.ini")
	if _, err := res.Stat(probe); err != nil {
		t.Skipf("数据根没有 share/skill/jingmai/jingmai_varprop.ini（%v）；设 NINEYIN_DATA_ROOT 指向带 share 的数据根", err)
	}
	return root
}

func realCatalog(t *testing.T) *Catalog {
	t.Helper()
	cat, err := Load(realRoot(t))
	if err != nil {
		t.Fatalf("装载经脉档目录: %v", err)
	}
	return cat
}

func rowsOfCatalog(cat *Catalog) LevelRows {
	return func(staticData, level int32) ([]modifypack.Row, bool) {
		lv, ok := cat.LevelOf(staticData, level)
		if !ok {
			return nil, false
		}
		return lv.Rows, true
	}
}

func TestRealCatalog(t *testing.T) {
	cat := realCatalog(t)
	t.Logf("数据根 %s：档 %d，缺包引用 %d", cat.Source, cat.Count(), cat.MissingPacks)
	// 客户端树 35 条经脉全部 7,326 档。
	if cat.Count() != 7326 || cat.Levels != 7326 {
		t.Errorf("档数 = %d / %d，要 7326", cat.Count(), cat.Levels)
	}
	if cat.MissingPacks != 0 {
		t.Errorf("缺包引用 = %d", cat.MissingPacks)
	}
	// 数据上限三档：正经 216（手少阴＝经脉号 1）、跷脉 225（阴跷＝13）、丹田 180（41）。
	for _, tc := range []struct {
		name            string
		staticData, max int32
	}{{"手少阴", 1, 216}, {"阴跷", 13, 225}, {"丹田", 41, 180}} {
		if _, ok := cat.LevelOf(tc.staticData, tc.max); !ok {
			t.Errorf("%s 该有 %d 级档", tc.name, tc.max)
		}
		if _, ok := cat.LevelOf(tc.staticData, tc.max+1); ok {
			t.Errorf("%s 不该有 %d 级档", tc.name, tc.max+1)
		}
	}
	// 档号公式：档号的等级三位＝档行 Level。
	seen := 0
	cat.Each(func(no int32, lv *Level) bool {
		if seen++; no != VarPropNoOf((no-100000)/1000, lv.Level) {
			t.Errorf("档 %d 与 Level=%d 对不上", no, lv.Level)
		}
		return true
	})
	if seen != 7326 {
		t.Errorf("Each 走了 %d 档", seen)
	}
	// 足太阳经筋（经脉号 50）1 级档 150001，挂包 58001——官服「完整引导-女」
	// t=566.68 激活 jm_zutaiyang_jin 后逐值下发的就是这一包：MaxHPAdd +81、
	// MaxMPAdd +19、StiDefAdd 13、VaDefAdd 7、MagicHitAdd 4、PhyHitAdd 4（无五维行）。
	lv, ok := cat.LevelOf(50, 1)
	if !ok || lv.VarPropNo != 150001 || lv.Level != 1 || len(lv.PackIDs) != 1 || lv.PackIDs[0] != "58001" {
		t.Fatalf("LevelOf(50,1) = %+v %v", lv, ok)
	}
	rows := map[string]float64{}
	for _, row := range lv.Rows {
		rows[row.Prop] = row.Value
	}
	for name, want := range map[string]float64{"MaxHPAdd": 81, "MaxMPAdd": 19, "StiDefAdd": 13, "VaDefAdd": 7, "MagicHitAdd": 4, "PhyHitAdd": 4} {
		if rows[name] != want {
			t.Errorf("58001 的 %s = %v，要 %v", name, rows[name], want)
		}
	}
	if len(rows) != 6 {
		t.Errorf("58001 共 %d 个属性，要 6", len(rows))
	}
}

// TestRealGuideMeridians 引导开通的 16 脉：开通 ≠ 激活（官服两份建号抓包——
// 引导簇开完脉，五维 Add 仍只有坐忘功的 2/3/2/2/2）；全部激活后五维经脉分量
// ＝臂 15 / 息 18 / 身 17 / 罡 14 / 体 4（逐层属性包是该等级总量，1 级档直接
// 累加）。
func TestRealGuideMeridians(t *testing.T) {
	cat := realCatalog(t)
	rowsOf := rowsOfCatalog(cat)
	st := &rolestate.RoleState{}
	for _, m := range rolestate.GuideMeridians {
		row := m
		row.Level = 1
		st.JingMai = append(st.JingMai, row)
	}
	if got, stat := MeridianFive(st, rowsOf); got != (Values{}) || stat != (JingMaiStat{}) {
		t.Errorf("只开通不激活 = %v %+v，要零", got, stat)
	}
	for _, m := range rolestate.GuideMeridians {
		st.JingMaiState.Active = append(st.JingMaiState.Active, m.ConfigID)
	}
	got, stat := MeridianFive(st, rowsOf)
	if got != (Values{Str: 15, Ing: 18, Dex: 17, Spi: 14, Sta: 4}) {
		t.Errorf("引导 16 脉全激活 = %v，要 15/18/17/14/4", got)
	}
	if stat != (JingMaiStat{Applied: 16}) {
		t.Errorf("stat = %+v", stat)
	}
	// 只激活一条：手少阴 1 级档（包 54001）的 SpiAdd 2 / StaAdd 2。
	one := &rolestate.RoleState{
		JingMai:      []rolestate.Meridian{{ConfigID: "jm_shoushaoyin", StaticData: 1, Level: 1}},
		JingMaiState: rolestate.JingMaiState{Active: []string{"jm_shoushaoyin"}},
	}
	if got, _ := MeridianFive(one, rowsOf); got != (Values{Spi: 2, Sta: 2}) {
		t.Errorf("手少阴 1 级 = %v，要 Spi 2 Sta 2", got)
	}
	// 等级越高档越大：手少阴 216 级 SpiAdd 28（jingmaidata 对拍同锚）。
	one.JingMai[0].Level = 216
	if got, _ := MeridianFive(one, rowsOf); got[Spi] != 28 {
		t.Errorf("手少阴 216 级 Spi = %v，要 28", got[Spi])
	}
	// 珍宝记录落在五维上的跟着经脉激活状态走。
	one.JingMaiState.Tonics = []rolestate.TonicRecord{{JingMai: "jm_shoushaoyin", Prop: "StaAdd", Value: 4, Item: "qizhen_0101"}}
	if got, _ := MeridianFive(one, rowsOf); got[Sta] != 32 {
		t.Errorf("手少阴 216 级 ＋ 珍宝 Sta = %v，要 32", got[Sta])
	}
	one.JingMaiState.Active = nil
	if got, _ := MeridianFive(one, rowsOf); got != (Values{}) {
		t.Errorf("取消激活后 = %v，要零", got)
	}
}
