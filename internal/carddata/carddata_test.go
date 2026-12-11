package carddata

// carddata_test.go 卡牌目录装载（合成 GBK 树）、位图数学、模型槽解析、武器卡动作集；
// 真实树核验设 NINEYIN_CARD_ROOT。

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"golang.org/x/text/encoding/simplifiedchinese"
)

const sampleCardINI = "" +
	"[1]\nConfigID=14400\nFemaleModelData=Weapon,blade_card_001\nItemType=101\nLevel=1\nMainType=1\n" +
	"MaleModelData=Weapon,blade_card_001\nName=屠龙刀鞘\nSubType=3\nflag=1\n\n" +
	"[//注释节]\nItemType=602\nArtPack=1\n\n" +
	"[31]\n//CardRec 位 0 落到前一行的第 32 位\nName=位32卡\nMainType=4\nSubType=2\nflag=2\n\n" +
	"[118]\nItemType=180\nLevel=3\nMainType=2\nMaleModelData=Cloth,obj\\char\\b_118\\b_cloth;Pants,obj\\char\\b_118\\b_pants\n" +
	"FemaleModelData=Cloth,obj\\char\\g_118\\g_cloth;\nName=流云衫\nSubType=1\nflag=1\nMainSkillID=fwz_s024_003, fwz_s006_001\nFemaleSkillID=fwz_g08_002\n\n" +
	"[258]\nItemType=180\nMainType=2\nSubType=1\nMaleModelData=;Cloth,obj\\char\\b_258;\nName=前导分号\n\n" +
	"[601]\nFemaleModelData=Waist,obj\\part\\part_waist_1_7\\part_waist_1_7\nMainType=5\nMaleModelData=Waist,obj\\part\\part_waist_1_7\\part_waist_1_7\nName=腰饰\nSubType=2\n\n" +
	"[751]\nFemaleFaceBuffEffectID=buf_fwz_g_face01\nMaleFaceBuffEffectID=buf_fwz_b_face01\nMainType=5\nName=面具\nSubType=5\n\n" +
	"[600]\nFemaleModelData=back,back_84\nLevel=3\nMainType=5\nMaleModelData=back,back_81\nName=扇子\nSubType=3\nflag=1\n\n"

const sampleToolINI = "" +
	"[cloth_b0001]\nItemType=141\nArtPack=1401\n\n" +
	"[card_item_10001]\nCardID=1\nItemType=88\nName=屠龙刀鞘\nscript=CardItem\n\n" +
	"[card_item_10751]\nCardID=751\nItemType=88\nscript=CardItem\n\n" +
	"[card_item_19999]\nCardID=9999\nItemType=88\n\n" +
	"[Tab_b_cloth_001]\nCardID=118\nItemType=602\n\n"

// sampleCardHeadINI 风物志头表（ini/ui/attire/card_head.ini；真实文件是 UTF-8）：118 男女
// 各带头，258 只有动作没有头，9999 不在目录。
const sampleCardHeadINI = "" +
	"[118]\nFemaleModelData=Hat,obj\\char\\g_118\\g_helmet\nFemaleIcon=icon\\equip\\g_118.png\n" +
	"MaleModelData=Hat,obj\\char\\b_118\\b_helmet\nMaleIcon=icon\\equip\\b_118.png\nMaleAction=cs_0h_10\n\n" +
	"[258]\nMaleAction=fwz_weapon_junzi\n\n" +
	"[9999]\nMaleModelData=Hat,obj\\char\\b_9999\\b_helmet\n"

func writeCardTree(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	enc := simplifiedchinese.GB18030.NewEncoder()
	write := func(rel, text string) {
		raw, err := enc.Bytes([]byte(text))
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, raw, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("share/rule/card.ini", sampleCardINI)
	write("share/item/tool_item.ini", sampleToolINI)
	write("ini/ui/attire/card_head.ini", sampleCardHeadINI)
	return root
}

func TestLoadCatalog(t *testing.T) {
	c, err := Load(writeCardTree(t))
	if err != nil {
		t.Fatal(err)
	}
	if c.Len() != 7 || c.MaxID() != 751 {
		t.Fatalf("卡数=%d 最大卡号=%d, want 7/751", c.Len(), c.MaxID())
	}
	if got := joinIDs(c.IDs()); got != "1,31,118,258,600,601,751" {
		t.Fatalf("卡号序=%s", got)
	}
	card, ok := c.Get(1)
	if !ok || card.Name != "屠龙刀鞘" || card.ConfigID != "14400" || card.ItemType != 101 || card.MainType != MainWeapon ||
		card.SubType != 3 || card.Level != 1 || card.Flag != 1 {
		t.Fatalf("卡 1 字段: %+v", card)
	}
	// 模型槽按性别；空段跳过。
	if slots := c.Slots(118, SexMale); slots[PartCloth] != `obj\char\b_118\b_cloth` || slots[PartPants] != `obj\char\b_118\b_pants` || len(slots) != 2 {
		t.Fatalf("男装槽=%v", slots)
	}
	if slots := c.Slots(118, SexFemale); len(slots) != 1 || slots[PartCloth] != `obj\char\g_118\g_cloth` {
		t.Fatalf("女装槽=%v", slots)
	}
	if slots := c.Slots(258, SexMale); len(slots) != 1 || slots[PartCloth] != `obj\char\b_258` {
		t.Fatalf("前导分号的槽=%v", slots)
	}
	if slots := c.Slots(999, SexMale); slots != nil {
		t.Fatalf("不存在的卡应有 nil 槽: %v", slots)
	}
	// 技能与面具 buff。
	if got := strings.Join(c.Skills(118, SexMale), "|"); got != "fwz_s024_003|fwz_s006_001" {
		t.Fatalf("男技能=%q", got)
	}
	if got := strings.Join(c.Skills(118, SexFemale), "|"); got != "fwz_g08_002" {
		t.Fatalf("女技能=%q", got)
	}
	if c.FaceBuff(751, SexMale) != "buf_fwz_b_face01" || c.FaceBuff(751, SexFemale) != "buf_fwz_g_face01" || c.FaceBuff(600, SexMale) != "" {
		t.Fatal("面具 buff 取值错")
	}
	// 卡牌道具映射：CardID 与 ItemType 88 同时在的节才认；只映 card.ini 里有的卡号。
	for item, want := range map[string]int32{"card_item_10001": 1, "card_item_10751": 751} {
		if id, ok := c.CardOfItem(item); !ok || id != want {
			t.Fatalf("道具 %s → %d %v, want %d", item, id, ok, want)
		}
	}
	for _, item := range []string{"cloth_b0001", "card_item_19999", "Tab_b_cloth_001"} {
		if _, ok := c.CardOfItem(item); ok {
			t.Fatalf("道具 %s 不应映射（不是卡牌道具 / 卡号不在目录）", item)
		}
	}
	if n := len(c.items); n != 2 {
		t.Fatalf("映射数=%d, want 2", n)
	}
	// 反查（GM 发卡牌道具用）：卡号 → 物品表里最靠前的那个卡牌道具；没有道具的卡 ok=false。
	for id, want := range map[int32]string{1: "card_item_10001", 751: "card_item_10751"} {
		if item, ok := c.ItemOfCard(id); !ok || item != want {
			t.Fatalf("卡 %d → 道具 %q %v, want %q", id, item, ok, want)
		}
	}
	if _, ok := c.ItemOfCard(118); ok {
		t.Fatal("卡 118 没有卡牌道具，不应反查出道具")
	}
	// 风物志的头（card_head.ini）：按卡号 / 性别取 Hat 段；只有动作的节、目录外的卡号不记。
	for id, want := range map[int32][2]string{
		118: {`obj\char\b_118\b_helmet`, `obj\char\g_118\g_helmet`},
		258: {"", ""},
		751: {"", ""},
	} {
		for i, sex := range []int{SexMale, SexFemale} {
			if got := c.Head(id, sex); got != want[i] {
				t.Fatalf("卡 %d 性别 %d 的头 = %q, want %q", id, sex, got, want[i])
			}
		}
	}
	if c.Head(9999, SexMale) != "" {
		t.Fatal("目录外的卡号不应有头")
	}
}

// TestCardHeadOwnHatNotRecorded 卡在该性别下自带 Hat 时不记头（客户端 on_grid_head_click：
// 衣卡模型里有 Hat 就不理会单独配置的头）；按性别各判各的。
func TestCardHeadOwnHatNotRecorded(t *testing.T) {
	root := t.TempDir()
	mkdir := func(rel string) string {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		return path
	}
	cardINI := "[10]\nName=自带帽\nMainType=2\nSubType=1\nflag=1\n" +
		"MaleModelData=Hat,obj\\char\\b_10\\b_helmet;Cloth,obj\\char\\b_10\\b_cloth\n" +
		"FemaleModelData=Cloth,obj\\char\\g_10\\g_cloth\n"
	headINI := "[10]\nMaleModelData=Hat,obj\\char\\b_10\\b_other_helmet\nFemaleModelData=Hat,obj\\char\\g_10\\g_helmet\n"
	if err := os.WriteFile(mkdir("share/rule/card.ini"), []byte(cardINI), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(mkdir("ini/ui/attire/card_head.ini"), []byte(headINI), 0o644); err != nil {
		t.Fatal(err)
	}
	c, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if got := c.Head(10, SexMale); got != "" {
		t.Fatalf("男装自带 Hat，不应另记头：得 %q", got)
	}
	if got := c.Head(10, SexFemale); got != `obj\char\g_10\g_helmet` {
		t.Fatalf("女装没有自带 Hat，头 = %q", got)
	}
}

// TestLoadWithoutHeadTable 数据根没铺 card_head.ini 不算错：目录照常，头一律空。
func TestLoadWithoutHeadTable(t *testing.T) {
	root := writeCardTree(t)
	if err := os.Remove(filepath.Join(root, "ini", "ui", "attire", "card_head.ini")); err != nil {
		t.Fatal(err)
	}
	c, err := Load(root)
	if err != nil || c.Len() != 7 {
		t.Fatalf("缺头表装载：err=%v 卡数=%d", err, c.Len())
	}
	if c.Head(118, SexMale) != "" {
		t.Fatal("没有头表不应有头")
	}
}

func joinIDs(ids []int32) string {
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = strconv.Itoa(int(id))
	}
	return strings.Join(out, ",")
}

func TestCardRecBitmap(t *testing.T) {
	// 位序号＝卡号＋1：卡 0 → 行 0 位 0；卡 31 → 行 0 位 31；卡 32 → 行 1 位 0。
	for _, tc := range []struct {
		id   int32
		row  uint32
		mask uint32
	}{{0, 0, 1}, {31, 0, 1 << 31}, {32, 1, 1}, {63, 1, 1 << 31}, {64, 2, 1}} {
		row, mask := CardRecBit(tc.id)
		if row != tc.row || mask != tc.mask {
			t.Fatalf("卡 %d → 行 %d 掩码 %#x, want %d/%#x", tc.id, row, mask, tc.row, tc.mask)
		}
	}
	// 位序号＝卡号＋1（1 基）：卡 5 → 行 0 位 6；卡 40 → 行 1 位 9；卡 100 → 行 3 位 5（行 2 是稠密空行）。
	rows := CardRecBitmap([]int32{5, 100, 40})
	if len(rows) != 4 || rows[0] != 1<<5 || rows[1] != 1<<8 || rows[2] != 0 || rows[3] != 1<<4 {
		t.Fatalf("稠密位图=%#v", rows)
	}
	if CardRecBitmap(nil) != nil {
		t.Fatal("空集应 nil")
	}
	if !CardRecHas(rows, 5) || !CardRecHas(rows, 100) || CardRecHas(rows, 6) || CardRecHas(rows, 200) {
		t.Fatal("CardRecHas 与位图不一致")
	}
}

func TestWeaponModeOf(t *testing.T) {
	for model, want := range map[string]string{
		"blade_card_001":                         "blade1_1",
		"obj\\weapon\\sword_card_01":             "sword1_1",
		"obj\\weapon\\blade_card_027\\composite": "blade1_1", // 真实树 5 张「目录 \composite」尾的卡：族名在上一级
		"obj\\weapon\\stuff_card_021\\composite": "stuff1_1",
		"lstuff_card_001":                        "lstuff1_1",
		"stuff_card_001":                         "stuff1_1",
		"ssword_card_001":                        "dsword1_1",
		"zither_card_001":                        "dsword1_1",
		"axe_xt_0003":                            "dax1_1",
		"bow_card_001":                           "bow1_1",
		"unknown_thing":                          "",
		"obj\\weapon\\thing\\composite":          "",
	} {
		if got := WeaponModeOf(model); got != want {
			t.Fatalf("%s → %q, want %q", model, got, want)
		}
	}
}

func TestLoadErrors(t *testing.T) {
	if _, err := Load(t.TempDir()); err == nil {
		t.Fatal("缺 card.ini 应报错")
	}
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "share", "rule"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "share", "rule", "card.ini"), []byte("[//只有注释]\nName=x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(root); err == nil {
		t.Fatal("没有数字节应报错")
	}
}

// TestLoadRealRoot 真实树：卡数 / 卡号范围 / 主类型分布 / 道具映射规模（部署根 2026-12-03
// 实测 1238 张、卡号 1..1725、卡牌道具 1107 件）。
func TestLoadRealRoot(t *testing.T) {
	root := strings.TrimSpace(os.Getenv("NINEYIN_CARD_ROOT"))
	if root == "" {
		t.Skip("设 NINEYIN_CARD_ROOT 指向带 share 的数据根")
	}
	c, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if c.Len() < 1000 || c.MaxID() < 1700 {
		t.Fatalf("真实树卡数=%d 最大卡号=%d", c.Len(), c.MaxID())
	}
	items, bad, noMode := 0, 0, 0
	for _, id := range c.IDs() {
		card, _ := c.Get(id)
		if card.MainType < MainWeapon || card.MainType > MainReturnAction {
			t.Fatalf("卡 %d MainType 异常: %+v", id, card)
		}
		if card.MainType == MainEquip && len(c.Slots(id, SexMale)) == 0 && len(c.Slots(id, SexFemale)) == 0 {
			bad++
		}
		for _, sex := range []int{SexMale, SexFemale} {
			if model, has := c.Slots(id, sex)["Weapon"]; has && WeaponModeOf(model) == "" {
				noMode++
				t.Errorf("武器卡 %d（%s）的模型 %q 推不出动作集", id, card.ConfigID, model)
			}
		}
	}
	items = len(c.items)
	if items < 1000 {
		t.Fatalf("真实树卡牌道具映射=%d", items)
	}
	if bad > c.Len()/20 {
		t.Fatalf("衣着卡没有模型的过多：%d", bad)
	}
	// 头表（真实树 2026-12-10 实测 183 节、161 张带 Hat 段；进目录的客户端树 159 张、部署根 158 张）。
	// 官服大号登陆包本人建档帽位就是在用衣卡墨染玉尘衫 [435] 的头（tmp/wholebody/dahao_full.txt #142）。
	heads := 0
	for _, id := range c.IDs() {
		if c.Head(id, SexMale) != "" || c.Head(id, SexFemale) != "" {
			heads++
		}
	}
	if heads < 150 || heads > 170 {
		t.Fatalf("真实树进目录的带头卡 = %d, want 159（客户端树）/ 158（部署根）", heads)
	}
	if got := c.Head(435, SexMale); got != `obj\char\b_festival_1_62\b_helmet_1_62` {
		t.Fatalf("卡 435 男头 = %q", got)
	}
	if got := c.Head(118, SexFemale); got != `obj\char\g_festival_1_2\g_helmet_1_2` {
		t.Fatalf("卡 118 女头 = %q", got)
	}
	t.Logf("真实树卡 %d 张、最大卡号 %d、卡牌道具 %d 件、衣着卡无模型 %d、武器卡无动作集 %d、带头模型的卡 %d", c.Len(), c.MaxID(), items, bad, noMode, heads)
}
