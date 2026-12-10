package npcshop

// npcshop_test.go shop.ini 方言解析单测：GBK/UTF-8 自适应、元数据键、
// 重复数字键物品行、页数合成、脏行报错。

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/text/encoding/simplifiedchinese"
)

const sampleShopINI = `[Shop_yaopin_00101]
NameID=药堂
PageInfo=Page1,Page2
Type=0
0=drug_hp_small,99,0,500,0,1,0,0,0,
0=drug_mp_small,99,1,800,0,1,1,0,0,
1=exchange_token,1,3,0,0,2,0,13094,543,,

[Shop_weapon_00401]
NameID=铁匠铺
Type=1
// 注释行跳过
0=sword_iron_001,1,0,2500,0,1,0,,
`

func TestParseShopINI(t *testing.T) {
	catalog, err := Parse([]byte(sampleShopINI))
	if err != nil {
		t.Fatal(err)
	}
	if catalog.Count() != 2 {
		t.Fatalf("节数 = %d, want 2", catalog.Count())
	}
	sec, ok := catalog.Section("Shop_yaopin_00101")
	if !ok {
		t.Fatal("缺 Shop_yaopin_00101")
	}
	if sec.NameID != "药堂" || sec.Type != 0 {
		t.Fatalf("元数据异常: %+v", sec)
	}
	if sec.Pages != 2 { // 货架 3 行＝1 页，PageInfo 2 个页签取大
		t.Fatalf("页数 = %d, want 2", sec.Pages)
	}
	if len(sec.Items) != 3 {
		t.Fatalf("物品数 = %d, want 3", len(sec.Items))
	}
	first := sec.Items[0]
	if first.ConfigID != "drug_hp_small" || first.Amount != 99 || first.CapitalType != 0 ||
		first.Price != 500 || first.Page != 1 || first.Position != 0 {
		t.Fatalf("行 0 解析异常: %+v", first)
	}
	second := sec.Items[1]
	if second.Position != 1 || second.CapitalType != 1 || second.Price != 800 {
		t.Fatalf("行 1 解析异常: %+v", second)
	}
	third := sec.Items[2]
	if third.Page != 2 || third.Position != 0 || third.CapitalType != 3 ||
		third.ExchangeID != 13094 || third.ConditionID != 543 {
		t.Fatalf("兑换行解析异常: %+v", third)
	}
	wpn, ok := catalog.Section("Shop_weapon_00401")
	if !ok || wpn.Pages != 1 || len(wpn.Items) != 1 || wpn.Type != 1 {
		t.Fatalf("武器店异常: %+v", wpn)
	}
	// 货位坐标＝货架序：第 3 行在货架第 0 页第 3 格（表列写的是 page 2 pos 0）。
	if listing, ok := sec.Listing(0, 3); !ok || listing != &sec.Items[2] {
		t.Fatalf("Listing(0,3) = %v ok=%v", listing, ok)
	}
	if _, ok := sec.Listing(0, 4); ok {
		t.Fatal("第 4 格是空的")
	}
	if _, ok := sec.Listing(1, 1); ok {
		t.Fatal("货架只有 1 页")
	}
	// 11 行＝2 页；PageInfo 缺席。
	wide, err := Parse([]byte("[W]\n" + strings.Repeat("0=item,1,1,10,0,1,0,,\n", 11)))
	if err != nil {
		t.Fatal(err)
	}
	if w, _ := wide.Section("W"); w.Pages != 2 {
		t.Fatalf("11 行页数 = %d, want 2", w.Pages)
	}
	// 缺节/空档。
	if _, ok := catalog.Section("nope"); ok {
		t.Fatal("未知节应未命中")
	}
	if _, err := Parse([]byte("")); err == nil {
		t.Fatal("空档应报错")
	}
	if _, err := Parse([]byte("[S]\n0=a,1\n")); err == nil {
		t.Fatal("列数不足应报错")
	}
}

// TestLowestSilver 最低碎银单价表（回购定价封顶用）：标价摊到单件、多家取低、大小写
// 不分；只拿黄金 / 官银 / 兑换卖的、标价 0 的不入表。兑换位看兑换号不看币种。
func TestLowestSilver(t *testing.T) {
	catalog, err := Parse([]byte(strings.Join([]string{
		"[A]",
		"0=herb,1,1,20,0,1,0,,", // 单价 20
		"0=ore,3,1,9,0,1,1,,",   // 3 件 9 碎银 → 单价 3
		"[B]",
		"0=HERB,5,1,12,0,1,0,,", // 5 件 12 碎银 → 单价 2，取低
		"0=ore,1,1,50,0,1,1,,",
		"0=goldonly,1,0,30,0,1,2,,",
		"0=zeroprice,1,1,0,0,1,3,,",
		"0=odd,3,1,2,0,1,4,,",               // 3 件 2 碎银 → 摊到单件不足 1，记 1
		"0=voucher,1,1,500,0,1,5,13094,0,,", // 碎银币种却带兑换号：成本在兑换节，不入表
		"",
	}, "\n")))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		id   string
		unit int64
	}{
		{"herb", 2}, {" Herb ", 2}, {"ore", 3}, {"odd", 1},
	} {
		if unit, ok := catalog.LowestSilver(c.id); !ok || unit != c.unit {
			t.Errorf("LowestSilver(%q) = %d,%v, want %d", c.id, unit, ok, c.unit)
		}
	}
	for _, id := range []string{"goldonly", "zeroprice", "voucher", "nope"} {
		if unit, ok := catalog.LowestSilver(id); ok {
			t.Errorf("商店不拿碎银卖的 %s 不该入表: %d", id, unit)
		}
	}
	var none *Catalog
	if _, ok := none.LowestSilver("herb"); ok {
		t.Fatal("nil 目录不该有单价")
	}
	if (&Item{CapitalType: 3}).Exchange() || (*Item)(nil).Exchange() {
		t.Fatal("没兑换号 / nil 不是兑换位")
	}
	if !(&Item{CapitalType: 2, ExchangeID: 3480}).Exchange() {
		t.Fatal("官银币种带兑换号也是兑换位")
	}
}

func TestLoadGBKAdaptive(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "shop.ini")
	if err := os.WriteFile(path, []byte(sampleShopINI), 0o644); err != nil {
		t.Fatal(err)
	}
	catalog, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if catalog.Count() != 2 {
		t.Fatalf("UTF-8 直通节数 = %d", catalog.Count())
	}
	// GBK 档（NameID 中文走 GBK 字节）。
	gbkDir := t.TempDir()
	gbkPath := filepath.Join(gbkDir, "shop.ini")
	raw, encErr := simplifiedchinese.GBK.NewEncoder().Bytes([]byte(sampleShopINI))
	if encErr != nil {
		t.Skipf("GBK 编码器不可用: %v", encErr)
	}
	if err := os.WriteFile(gbkPath, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	gbkCatalog, err := Load(gbkPath)
	if err != nil {
		t.Fatal(err)
	}
	sec, ok := gbkCatalog.Section("Shop_yaopin_00101")
	if !ok || sec.NameID != "药堂" {
		t.Fatalf("GBK 转码异常: %+v ok=%v", sec, ok)
	}
}
