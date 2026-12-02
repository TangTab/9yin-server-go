package attire

// attire_test.go 图纸目录装载：合成 tool_item.ini（GBK，含中文名）覆盖部位按
// ItemType 定、名字前缀不规范的条目、非图纸 Tab_ 节、无外观包、非 Tab 节、注释节、
// 重复节；真实树核验设 NINEYIN_ATTIRE_ROOT。

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/equipdata"
	"golang.org/x/text/encoding/simplifiedchinese"
)

const sampleINI = "" +
	"[cloth_b0001]\nItemType=141\nArtPack=1401\nName=角色创建_男上衣1\n\n" +
	"[//注释节]\nItemType=602\nArtPack=1\n\n" +
	"[Tab_b_cloth_001]\nAmount=1\nArtPack=1401\nItemType=602\nName=青色粗布衫（图纸）\nPhoto=icon\\huanpi\\huanpi_1_2.png\nscript=ToolItem\n\n" +
	"[Tab_g_cloth_001]\nArtPack=1401\nItemType=602\nName=暗花白玉裳（图纸）\n\n" +
	"[Tab_b_helmet003]\nArtPack=1201\nItemType=601\nName=银丝发饰（图纸）\n\n" +
	"[Tab_g_head_002]\nArtPack=1202\nItemType=601\n\n" +
	"[Tab_b_pants_001]\nArtPack=1601\nItemType=603\n\n" +
	"[Tab_g_shoes_001]\nArtPack=1801\nItemType=604\n\n" +
	"[Tab_b_cloth_002]\nArtPack=\nItemType=602\n\n" +
	"[Tab_b_other_001]\nArtPack=5\nItemType=900\n\n" +
	"[Tab_b_cloth_001]\nArtPack=9999\nItemType=602\nName=重复节\n\n" +
	"[not_a_blueprint]\nArtPack=1401\nItemType=602\n\n"

func writeRoot(t *testing.T, ini string) string {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, "share", "item")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	// 真实树是 GBK；写 GBK 顺带核转码链。
	encoded, err := simplifiedchinese.GB18030.NewEncoder().Bytes([]byte(ini))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "tool_item.ini"), encoded, 0o644); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestLoadCatalog(t *testing.T) {
	c, err := Load(writeRoot(t, sampleINI))
	if err != nil {
		t.Fatal(err)
	}
	if c.Len() != 6 {
		t.Fatalf("图纸数 = %d, want 6（非图纸类型 / 无外观包 / 非 Tab 节 / 注释节都不算）", c.Len())
	}
	if c.Skipped() != 2 {
		t.Fatalf("跳过的 Tab_ 节数 = %d, want 2", c.Skipped())
	}
	male, female := c.ForSex(SexMale), c.ForSex(SexFemale)
	if len(male) != 3 || len(female) != 3 {
		t.Fatalf("男 %d / 女 %d, want 3 / 3", len(male), len(female))
	}
	// 按性别分组、ConfigID 升序（记录行的确定性顺序）。
	var ids []string
	for _, b := range male {
		ids = append(ids, b.ConfigID)
	}
	if got := strings.Join(ids, ","); got != "Tab_b_cloth_001,Tab_b_helmet003,Tab_b_pants_001" {
		t.Fatalf("男图纸顺序 = %s", got)
	}
	if got := strings.Join([]string{female[0].ConfigID, female[1].ConfigID, female[2].ConfigID}, ","); got != "Tab_g_cloth_001,Tab_g_head_002,Tab_g_shoes_001" {
		t.Fatalf("女图纸顺序 = %s", got)
	}
	// 名字前缀不规范（helmet003）也按 ItemType 归到帽。
	b, ok := c.Get("Tab_b_helmet003")
	if !ok || b.Slot != SlotHat || b.ItemType != ItemTypeHat || b.Sex != SexMale || b.ArtPack != 1201 {
		t.Fatalf("Tab_b_helmet003 异常: %+v %v", b, ok)
	}
	if b.Name != "银丝发饰（图纸）" {
		t.Fatalf("GBK 名字转码异常: %q", b.Name)
	}
	// 重复节首见胜出。
	if b, _ := c.Get("Tab_b_cloth_001"); b.ArtPack != 1401 || b.Name != "青色粗布衫（图纸）" || b.Photo != `icon\huanpi\huanpi_1_2.png` {
		t.Fatalf("重复节应首见胜出: %+v", b)
	}
	if b, _ := c.Get("Tab_g_cloth_001"); b.Slot != SlotCloth || b.GearItemType() != 141 {
		t.Fatalf("衣服图纸部位 / 装备ItemType 异常: %+v", b)
	}
	if _, ok := c.Get("Tab_b_cloth_002"); ok {
		t.Fatal("无外观包的图纸不应入目录")
	}
	if _, ok := c.Get("Tab_b_other_001"); ok {
		t.Fatal("非图纸 ItemType 不应入目录")
	}
	if _, ok := c.Get("not_a_blueprint"); ok {
		t.Fatal("非 Tab 节不应入目录")
	}
	// 性别非法按男。
	if len(c.ForSex(0)) != 3 || len(c.ForSex(7)) != 3 {
		t.Fatal("性别非法应按男")
	}
	// nil 目录安全。
	var nilCatalog *Catalog
	if nilCatalog.Len() != 0 || nilCatalog.ForSex(SexMale) != nil || nilCatalog.Source() != "" || nilCatalog.Skipped() != 0 {
		t.Fatal("nil 目录应全零值")
	}
	if _, ok := nilCatalog.Get("x"); ok {
		t.Fatal("nil 目录不应取到图纸")
	}
}

func TestSlotMapping(t *testing.T) {
	for itemType, slot := range map[int]string{601: SlotHat, 602: SlotCloth, 603: SlotPants, 604: SlotShoes, 600: "", 605: "", 141: ""} {
		if got := SlotOf(itemType); got != slot {
			t.Errorf("SlotOf(%d) = %q, want %q", itemType, got, slot)
		}
	}
	for gear, want := range map[int]int{140: 601, 141: 602, 142: 603, 143: 604, 139: 0, 144: 0} {
		if got := BlueprintItemTypeFor(gear); got != want {
			t.Errorf("BlueprintItemTypeFor(%d) = %d, want %d", gear, got, want)
		}
	}
	if got := (Blueprint{ItemType: 900}).GearItemType(); got != 0 {
		t.Errorf("非图纸类型的 GearItemType = %d, want 0", got)
	}
	for id, sex := range map[string]int{"Tab_b_x": SexMale, "Tab_g_x": SexFemale, "Tab_x": 0, "": 0, "tab_b_x": 0} {
		if got := SexOfConfigID(id); got != sex {
			t.Errorf("SexOfConfigID(%q) = %d, want %d", id, got, sex)
		}
	}
}

func TestLoadErrors(t *testing.T) {
	// 缺文件。
	if _, err := Load(t.TempDir()); err == nil {
		t.Fatal("缺 tool_item.ini 应报错")
	}
	// 没有图纸节。
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "share", "item"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "share", "item", "tool_item.ini"), []byte("[a]\nItemType=1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(root); err == nil {
		t.Fatal("没有图纸节应报错")
	}
}

// TestLoadRealRoot 真实树核验（部署根 / 客户端 resources）：男 1168 / 女 1227 张、
// 部位四类齐全、每张的 ArtPack 都是正数。NINEYIN_ATTIRE_ROOT 未设时跳过。
func TestLoadRealRoot(t *testing.T) {
	root := strings.TrimSpace(os.Getenv("NINEYIN_ATTIRE_ROOT"))
	if root == "" {
		t.Skip("设 NINEYIN_ATTIRE_ROOT 指向带 share 的数据根")
	}
	c, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	male, female := c.ForSex(SexMale), c.ForSex(SexFemale)
	if len(male) < 1000 || len(female) < 1000 {
		t.Fatalf("真实树图纸 男 %d / 女 %d", len(male), len(female))
	}
	for _, list := range [][]Blueprint{male, female} {
		slots := map[string]int{}
		for _, b := range list {
			slots[b.Slot]++
			if b.ArtPack <= 0 || b.GearItemType() < 140 || b.GearItemType() > 143 {
				t.Fatalf("图纸 %s 异常: %+v", b.ConfigID, b)
			}
		}
		for _, slot := range []string{SlotHat, SlotCloth, SlotPants, SlotShoes} {
			if slots[slot] == 0 {
				t.Fatalf("真实树缺 %s 部位的图纸: %v", slot, slots)
			}
		}
	}
	t.Logf("真实树图纸 男 %d / 女 %d / 跳过 %d", len(male), len(female), c.Skipped())
}

// TestRealRootBlueprintModels 真实树：图纸的外观包几乎都在 itemartstatic 里且本性别有
// 模型（世界服按此绑定时拒掉没模型的——部署根 2026-12-02 实测 2395 张里 2 张没有）。
func TestRealRootBlueprintModels(t *testing.T) {
	root := strings.TrimSpace(os.Getenv("NINEYIN_ATTIRE_ROOT"))
	if root == "" {
		t.Skip("设 NINEYIN_ATTIRE_ROOT 指向带 share 的数据根")
	}
	c, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	equip, err := equipdata.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	var missing []string
	for _, sex := range []int{SexMale, SexFemale} {
		for _, b := range c.ForSex(sex) {
			look, ok := equip.Look(b.ArtPack)
			if !ok || look.Model(sex) == "" {
				missing = append(missing, b.ConfigID)
			}
		}
	}
	if len(missing) > len(c.byID)/50 {
		t.Fatalf("真实树没有本性别模型的图纸过多（%d）: %v", len(missing), missing)
	}
	t.Logf("真实树图纸 %d 张，没有本性别模型的 %d 张: %v", c.Len(), len(missing), missing)
}
