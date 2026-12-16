package equipdata

// build_test.go 开光规则表：品质档（继续概率 + 材料）、部位 / 兵器过滤、链头选取、链上
// 定位与减免券。夹具按真实链的形状搭（奇数步链头职业、终点自环）；真实数据锚点出自官服
// 物品行（tmp/equipprobe/rowchain.py / findrule.py：模板 → 当前行上的（池, 下一步）→ 回溯
// 到链头）。

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/mpq/res"
)

// writeBuildTree 开光夹具：铁匠 / 厨师 / 毒师 1 级各几条链，兵器限制 枪 103 / 刀 101。
func writeBuildTree(t *testing.T) string {
	t.Helper()
	return writeTree(t, map[string]string{
		"share/item/equipment.ini": "[cloth_b0001]\nEquipType=Cloth\nItemType=141\n",
		"share/rule/equip_prop_rand.ini": strings.Join([]string{
			"[101]", "JobName=sh_tj", "JobLevel=1", "Cost=10000", "Item=ronghe_10001,8,0", "SkillPack=1,2", // 铜枪
			"[102]", "JobName=sh_tj", "JobLevel=1", "Cost=10000", "Item=ronghe_10001,5,0", "SkillPack=3,4", // 铁枪
			"[103]", "JobName=sh_tj", "JobLevel=1", "Cost=10000", "Item=ronghe_10001,3,0", "SkillPack=5", // 铜刀
			"[104]", "JobName=sh_cs", "JobLevel=1", "Cost=10000", "Item=ronghe_10001,8,0", "PropPack=11,12", // 铜近战
			"[105]", "JobName=sh_cs", "JobLevel=1", "Cost=10000", "Item=ronghe_10001,5,0", "PropPack=13", // 铁暗器
			"[106]", "JobName=sh_ds", "JobLevel=1", "Cost=10000", "Item=ronghe_50001,8,0", "PropPack=14", // 铜（毒师）
			"[107]", "JobName=sh_tj", "JobLevel=1", "Cost=10000", "Item=ronghe_10001,8,0", "SkillPack=6", // 铜（拳）
			"[108]", "JobName=sh_tj", "JobLevel=1", "Cost=10000", "Item=ronghe_10001,8,0", "SkillPack=7", // 铜（腿）
			"[109]", "JobName=sh_tj", "JobLevel=1", "Cost=10000", "Item=ronghe_10001,8,0", "SkillPack=8", // 铜（铁头功）
			"[201]", "JobName=sh_tj", "JobLevel=1", "Cost=10000", "PropPack=11",
			"[202]", "JobName=sh_tj", "JobLevel=1", "Cost=10000", "PropPack=13",
			"[203]", "JobName=sh_cf", "JobLevel=1", "Cost=10000", "PropPack=14",
		}, "\n"),
		"share/rule/equip_prop_rule.ini": strings.Join([]string{
			"[501]", "r=1,101,511,0.8", "[511]", "r=1,201,511,0.8",
			"[502]", "r=1,102,512,0.95", "[512]", "r=1,201,512,0.8",
			"[503]", "r=1,103,511,0.8", // 与 501 同池终点：链头按池去重后等概率
			"[504]", "r=1,104,514,0.8", "[514]", "r=1,201,514,0.8",
			"[505]", "r=1,105,515,0.95", "[515]", "r=1,202,515,0.8",
			"[506]", "r=1,106,516,0.8", "[516]", "r=1,203,516,0.8",
			"[507]", "r=1,107,517,0.8", "[517]", "r=1,203,517,0.8",
			"[508]", "r=1,108,518,0.8", "[518]", "r=1,203,518,0.8",
			"[509]", "r=1,109,519,0.8", "[519]", "r=1,203,519,0.8",
		}, "\n"),
		"share/modifypack/skillpack.ini": strings.Join([]string{
			"[1]", "Comment=岳家枪法的拨草寻蛇威力增加1成", "r=spear_a,PhyDamageMul,0.1,0",
			"[2]", "Comment=岳家枪法的金钱镖威力增加1成", "r=spear_b,PhyDamageMul,0.1,0",
			"[3]", "Comment=岳家枪法的拨草寻蛇威力增加1成", "r=spear_a,PhyDamageMul,0.1,0",
			"[4]", "Comment=岳家枪法的上挑威力增加1成", "r=spear_c,PhyDamageMul,0.1,0",
			"[5]", "Comment=天魔追魂刀的力劈威力增加1成", "r=blade_a,PhyDamageMul,0.1,0",
			"[6]", "Comment=鹰爪拳的鹰击长空威力增加1成", "r=fist_a,StiDamageMul,0.1,0",
			"[7]", "Comment=逍遥腿法的三叠落梅威力增加1成", "r=leg_a,PhyDamageMul,0.1,0",
			"[8]", "Comment=铁头功的童子拜佛威力增加1成", "r=head_a,PhyDamageMul,0.1,0",
		}, "\n"),
		"share/skill/skill_new.ini": strings.Join([]string{
			"[spear_a]", "UseLimit=1", "[spear_b]", "UseLimit=1", "[spear_c]", "UseLimit=1",
			"[blade_a]", "UseLimit=2", "[fist_a]", "UseLimit=3", "[leg_a]", "UseLimit=3", "[head_a]", "UseLimit=3",
		}, "\n"),
		"share/skill/skill_use_limit.ini": strings.Join([]string{
			"[1]", "Comment=必须使用枪", "r=0,ItemType,103,==,",
			"[2]", "Comment=必须使用单手刀", "r=0,ItemType,101,==,",
			"[3]", "Comment=必须徒手", "r=0,LogicState,1,==,",
		}, "\n"),
		"share/modifypack/proppack.ini": strings.Join([]string{
			"[11]", "r=,MinMeleeDamage,3,0", "[12]", "r=,MinMeleeDamage,4,0",
			"[13]", "r=,MinShotDamage,3,0", "[14]", "r=,PhyDef,10,0",
		}, "\n"),
		"share/life/equip_sale.ini":      "[coupon_a]\nlevel=11,21\nColorLevel=1,2\nReduce=10000,9000\n[coupon_b]\nColorLevel=2\nReduce=5000\n",
		"share/life/equip_sale_cost.ini": "[Weapon]\nNeedMet=coupon_a,coupon_b\n",
	})
}

// always 恒返回 n-1 的随机源。
func always(n int) int { return n - 1 }

func headRules(heads []Head) []int {
	out := make([]int, 0, len(heads))
	for _, h := range heads {
		out = append(out, h.Rule)
	}
	return out
}

func TestBuildFixture(t *testing.T) {
	c, err := Load(writeBuildTree(t))
	if err != nil {
		t.Fatal(err)
	}
	b := c.Build()
	if b == nil {
		t.Fatal("Build() = nil")
	}
	if c.Build() != b {
		t.Fatal("Build() 应复用第一次的结果")
	}
	if !b.typed || len(b.heads) != 9 {
		t.Fatalf("typed = %t, heads = %d, want true, 9", b.typed, len(b.heads))
	}
	spear := Item{EquipType: "Weapon", ItemType: 103, ColorLevel: 2, Level: 21, IsCanBuild: true}
	for _, tc := range []struct {
		name  string
		item  Item
		want  []int
		last  int // Pick(随机源恒取最大) 的落点
		first int // Pick(随机源恒取 0) 的落点
	}{
		{"铜枪：铁匠（枪套路）＋厨师（近战）", spear, []int{501, 504}, 504, 501},
		{"铁枪：0.95 档，厨师的铁档是暗器伤害 → 只剩铁匠", Item{EquipType: "Weapon", ItemType: 103, ColorLevel: 3, Level: 21, IsCanBuild: true}, []int{502}, 502, 502},
		{"铜刀：只有刀套路的铁匠链", Item{EquipType: "Weapon", ItemType: 101, ColorLevel: 2, Level: 21, IsCanBuild: true}, []int{503, 504}, 504, 503},
		{"铜暗器：厨师按远程伤害选链", Item{EquipType: "ShotWeapon", ItemType: 116, ColorLevel: 3, Level: 21, IsCanBuild: true}, []int{505}, 505, 505},
		{"铜护腕：拳类套路", Item{EquipType: "Wrist", ItemType: 145, ColorLevel: 2, Level: 21, IsCanBuild: true}, []int{507}, 507, 507},
		{"铜护腿：腿法套路", Item{EquipType: "Leg", ItemType: 144, ColorLevel: 2, Level: 21, IsCanBuild: true}, []int{508}, 508, 508},
		{"铜帽：毒师 ＋ 铁头功", Item{EquipType: "Hat", ItemType: 140, ColorLevel: 2, Level: 21, IsCanBuild: true}, []int{506, 509}, 509, 506},
		{"铜衣：毒师", Item{EquipType: "Cloth", ItemType: 141, ColorLevel: 2, Level: 21, IsCanBuild: true}, []int{506}, 506, 506},
		// 某个职业在这个职业等级上没有链（夹具只有 1 级的毒师链）：没有可选链头，不越界。
		{"铜衣 31 级：夹具没有 2 级的链", Item{EquipType: "Cloth", ItemType: 141, ColorLevel: 2, Level: 31, IsCanBuild: true}, nil, 0, 0},
		{"玉装：夹具没有 1 档的链", Item{EquipType: "Cloth", ItemType: 141, ColorLevel: 6, Level: 21, IsCanBuild: true}, nil, 0, 0},
		{"模板不可开", Item{EquipType: "Cloth", ItemType: 141, ColorLevel: 2, Level: 21}, nil, 0, 0},
		{"面具有模板位也不可开（没有职业）", Item{EquipType: "Mask", ColorLevel: 2, Level: 21, IsCanBuild: true}, nil, 0, 0},
		{"显式链头", Item{EquipType: "Fingerring", ColorLevel: 1, Level: 1, IsCanBuild: true, RandomRulePack: 502}, []int{502}, 502, 502},
		{"显式链头不在表里", Item{EquipType: "Fingerring", ColorLevel: 1, Level: 1, IsCanBuild: true, RandomRulePack: 99999}, nil, 0, 0},
	} {
		heads := b.Heads(tc.item)
		got := headRules(heads)
		if len(got) != len(tc.want) {
			t.Errorf("%s: Heads = %v, want %v", tc.name, got, tc.want)
			continue
		}
		for i := range got {
			if got[i] != tc.want[i] {
				t.Errorf("%s: Heads = %v, want %v", tc.name, got, tc.want)
				break
			}
		}
		pick, ok := b.Pick(tc.item, always)
		if len(tc.want) == 0 {
			if ok {
				t.Errorf("%s: Pick = %+v,%t, want 不可开光", tc.name, pick, ok)
			}
			continue
		}
		if !ok || pick.Rule != tc.last {
			t.Errorf("%s: Pick(最大) = %+v,%t, want 规则 %d", tc.name, pick, ok, tc.last)
		}
		pick, ok = b.Pick(tc.item, func(int) int { return 0 })
		if !ok || pick.Rule != tc.first {
			t.Errorf("%s: Pick(0) = %+v,%t, want 规则 %d", tc.name, pick, ok, tc.first)
		}
	}
	// 职业等级：21 → 1、31 → 2、41 → 4、51 → 8、61 / 71 → 10。
	for level, want := range map[int]int{1: 1, 21: 1, 31: 2, 41: 4, 51: 8, 61: 10, 71: 10} {
		if got := buildJobLevel(level); got != want {
			t.Errorf("buildJobLevel(%d) = %d, want %d", level, got, want)
		}
	}
	// 上限：模板写了用模板，没写按品质（木 / 铜 2、铁 / 银 4、金 / 玉 6）。
	for _, tc := range []struct {
		item Item
		want int
	}{
		{Item{ColorLevel: 1}, 2}, {Item{ColorLevel: 2}, 2}, {Item{ColorLevel: 3}, 4}, {Item{ColorLevel: 4}, 4},
		{Item{ColorLevel: 5}, 6}, {Item{ColorLevel: 6}, 6}, {Item{ColorLevel: 6, MaxBuildCount: 1}, 1},
	} {
		if got := BuildMax(tc.item); got != tc.want {
			t.Errorf("BuildMax(%+v) = %d, want %d", tc.item, got, tc.want)
		}
	}
	// 链上定位与池 / 规则查询。
	r, ok := b.Step(502, 0)
	if !ok || r.Pool != 102 || r.Next != 512 || r.Keep != 0.95 {
		t.Errorf("Step(502, 0) = %+v,%t", r, ok)
	}
	if r, ok := b.Step(502, 1); !ok || r.ID != 512 {
		t.Errorf("Step(502, 1) = %+v,%t, want 规则 512", r, ok)
	}
	if r, ok := b.Step(502, 9); !ok || r.ID != 512 {
		t.Errorf("Step(502, 9) = %+v,%t, want 终点自环 512", r, ok)
	}
	if _, ok := b.Step(99999, 0); ok {
		t.Error("Step(99999, 0) 不该有")
	}
	p, ok := b.Pool(104)
	if !ok || p.Job != "sh_cs" || p.JobLevel != 1 || p.Cost != 10000 || len(p.Materials) != 1 || p.Materials[0] != (Material{Item: "ronghe_10001", Count: 8}) || len(p.PropPacks) != 2 {
		t.Errorf("Pool(104) = %+v,%t", p, ok)
	}
	// 减免额（Reduce）：带券的花费＝池 Cost − 减免额——铜刀 10000 − 9000 = 1000、木装 10000 − 10000 = 0。
	if cost, ok := b.CouponReduce("coupon_a", 2); !ok || cost != 9000 {
		t.Errorf("CouponReduce(coupon_a, 2) = %d,%t, want 9000", cost, ok)
	}
	if _, ok := b.CouponReduce("coupon_a", 5); ok {
		t.Error("CouponReduce(coupon_a, 5) 不该有")
	}
	if _, ok := b.CouponReduce("coupon_x", 1); ok {
		t.Error("CouponReduce(coupon_x, 1) 不该有")
	}
	// 券的适用：部位 NeedMet 列了它、level 含这件的等级、该品质有减免值、品质 ≤ 4。
	for _, tc := range []struct {
		coupon, equipType string
		level, color      int
		want              bool
	}{
		{"coupon_a", "Weapon", 21, 2, true},
		{"coupon_a", "Weapon", 21, 4, false}, // 夹具只给了品质 1 / 2 的减免值
		{"coupon_a", "Weapon", 31, 2, false}, // 等级不在 level 里
		{"coupon_a", "Cloth", 21, 2, false},  // 部位没列
		{"coupon_b", "Weapon", 21, 2, false}, // 没写 level 的券：任何等级都不适用
		{"coupon_x", "Weapon", 21, 2, false}, // 表里没有
	} {
		if got := b.CouponApplies(tc.coupon, tc.equipType, tc.level, tc.color); got != tc.want {
			t.Errorf("CouponApplies(%s, %s, %d, %d) = %t, want %t", tc.coupon, tc.equipType, tc.level, tc.color, got, tc.want)
		}
	}
	if got := b.Coupons("Weapon", 21, 2); len(got) != 1 || got[0] != "coupon_a" {
		t.Errorf("Coupons(Weapon, 21, 2) = %v, want [coupon_a]", got)
	}
}

// TestBuildUnTyped 兵器 / 套路信息缺席时不按部位、兵器过滤（只按品质档）。
func TestBuildUnTyped(t *testing.T) {
	root := writeBuildTree(t)
	c, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	// 夹具里去掉三张兵器 / 套路表与属性包表。
	for _, name := range []string{"share/modifypack/skillpack.ini", "share/skill/skill_new.ini", "share/skill/skill_use_limit.ini", "share/modifypack/proppack.ini"} {
		if err := os.Remove(filepath.Join(root, filepath.FromSlash(name))); err != nil {
			t.Fatal(err)
		}
	}
	b := c.Build()
	if b == nil {
		t.Fatal("Build() = nil")
	}
	if b.typed {
		t.Fatal("兵器 / 套路信息缺席时不应标记 typed")
	}
	heads := headRules(b.Heads(Item{EquipType: "Weapon", ItemType: 103, ColorLevel: 2, Level: 21, IsCanBuild: true}))
	want := []int{501, 503, 504, 507, 508, 509} // 不过滤：刀套路 / 护腕 / 护腿 / 帽子的链都在
	if len(heads) != len(want) {
		t.Fatalf("Heads = %v, want %v", heads, want)
	}
	for i := range heads {
		if heads[i] != want[i] {
			t.Fatalf("Heads = %v, want %v", heads, want)
		}
	}
}

// TestBuildMissing 规则表缺席：Build 给 nil，重复调用不重复读。
func TestBuildMissing(t *testing.T) {
	root := writeBuildTree(t)
	for _, name := range []string{"share/rule/equip_prop_rule.ini"} {
		if err := os.Remove(filepath.Join(root, filepath.FromSlash(name))); err != nil {
			t.Fatal(err)
		}
	}
	c, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if b := c.Build(); b != nil {
		t.Fatalf("缺规则表时 Build() = %+v, want nil", b)
	}
	if b := c.Build(); b != nil {
		t.Fatal("第二次 Build() 也应是 nil")
	}
}

// TestBuildRealAnchors 客户端 share 树：官服物品行上见过的每一件，它的链头都要在 Heads
// 里；厨师开头的取规则号最小那条，要正好是官服那条。
func TestBuildRealAnchors(t *testing.T) {
	root := strings.TrimSpace(os.Getenv("NINEYIN_DATA_ROOT"))
	if root == "" {
		root = filepath.Join("..", "..", "testdata")
	}
	if _, err := res.Stat(filepath.Join(root, "share", "rule", "equip_prop_rand.ini")); err != nil {
		t.Skipf("数据根没有 share/rule/equip_prop_rand.ini（%v）；设 NINEYIN_DATA_ROOT 指向带 share 的数据根", err)
	}
	c, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	b := c.Build()
	if b == nil {
		t.Fatal("Build() = nil")
	}
	t.Logf("开光规则表装载耗时 %v；链头 %d，typed = %t", time.Since(start), len(b.heads), b.typed)
	if !b.typed || len(b.heads) < 8000 {
		t.Fatalf("链头 %d，typed = %t（兵器 / 套路表没读到？）", len(b.heads), b.typed)
	}
	for _, tc := range []struct {
		id       string
		head     int   // 官服行上那一条的链头（同池多变体时任一条命中即可）
		also     []int // 同一件的其它官服变体
		chefPick int   // 厨师开头：Pick 在厨师组里取规则号最小的一条，应是它（0＝不是厨师开头的样本）
	}{
		{"thorn_drop_20201", 5842, nil, 0},  // 铜枪 0/2
		{"blade_drop_30201", 6060, nil, 0},  // 铁刀 0/4
		{"sblade_60701", 27723, nil, 0},     // 玉双刀
		{"flute_60701", 28443, nil, 0},      // 玉剑（笛子外观）
		{"hw_claws_50701", 27088, nil, 0},   // 金双爪（暗器）
		{"sword_60701", 29703, nil, 5220},   // 玉剑（厨师开头；官服走 29703，同档最小号是 5220）
		{"hw_claws_50601", 7904, nil, 7904}, // 金双爪（厨师开头）
		{"flute_60201", 5216, nil, 5216},    // 玉剑 21 级（厨师开头）
		{"helmet_60705", 24393, nil, 0},     // 玉帽（毒师开头）
		{"pants_60702", 24393, nil, 0},
		{"shoes_60702", 24393, nil, 0},
		{"pants_60704", 24393, nil, 0},
		{"cloth_60701", 23853, []int{24123}, 0},
		{"shoes_60704", 23853, nil, 0},
		{"cloth_50704", 24388, nil, 0}, // 金衣
		{"pants_50704", 23848, nil, 0},
		{"helmet_60502", 683, nil, 0}, // 玉帽 51 级
		{"cloth_60501", 683, nil, 0},
		{"shoes_60502", 35, []int{683}, 0},
		{"pants_60502", 1331, nil, 0},
		{"shoes_60403", 682, nil, 0},    // 玉鞋 41 级（按步走满的那件）
		{"helmet_60704", 29793, nil, 0}, // 玉帽（铁匠开头的铁头功链）
		{"wrist_50704", 26278, nil, 0},  // 金护腕
		{"wrist_60704", 26913, []int{25563}, 0},
		{"wrist_60502", 3150, nil, 0},
		{"leg_50704", 27268, nil, 0},
		{"leg_60704", 27273, nil, 0},
		{"leg_60502", 19921, nil, 0},
		{"ear_50704", 24028, []int{24568}, 0}, // 金耳环（药师开头）
		{"amulet_50704", 24208, nil, 0},
		{"ring_60701", 24303, []int{24033}, 0},
		{"ear_60704", 24573, nil, 0},
		{"amulet_60704", 24483, nil, 0},
		{"ear_60301", 1113, nil, 0}, // 玉耳环 31 级
		{"ring_60301", 1113, nil, 0},
		{"amulet_60301", 897, nil, 0},
	} {
		item, ok := c.Item(tc.id)
		if !ok {
			t.Errorf("模板 %s 不在数据树里", tc.id)
			continue
		}
		if !item.IsCanBuild {
			t.Errorf("%s: 模板 IsCanBuild = false", tc.id)
			continue
		}
		heads := b.Heads(item)
		want := append([]int{tc.head}, tc.also...)
		hit := -1
		for _, h := range heads {
			for _, w := range want {
				if h.Rule == w {
					hit = w
				}
			}
		}
		if hit < 0 {
			t.Errorf("%s: Heads %v 里没有官服链头 %v", tc.id, headRules(heads), want)
			continue
		}
		for _, h := range heads {
			rule, _ := b.Rule(h.Rule)
			pool, _ := b.Pool(h.Pool)
			if pool == nil || pool.Job != h.Job || pool.JobLevel != buildJobLevel(item.Level) {
				t.Errorf("%s: 链头 %+v 的池 %d 职业 / 等级不对", tc.id, h, h.Pool)
			}
			if rule.Pool != h.Pool {
				t.Errorf("%s: 链头 %+v 的规则池 = %d", tc.id, h, rule.Pool)
			}
		}
		if tc.chefPick != 0 {
			pick := 0
			for _, h := range heads {
				if h.Job == "sh_cs" && (pick == 0 || h.Rule < pick) {
					pick = h.Rule
				}
			}
			if pick != tc.chefPick {
				t.Errorf("%s: 厨师开头取到的链头 = %d, want %d（候选 %v）", tc.id, pick, tc.chefPick, headRules(heads))
			}
		}
	}
	// 官服行的材料档：金 71 级毒师 ×8、玉 ×11；铁匠 1 级铜枪 ×8、铁刀 ×5。
	for pool, want := range map[int]Material{8381: {"ronghe_50003", 8}, 8386: {"ronghe_50003", 11}, 2422: {"ronghe_10001", 8}, 2532: {"ronghe_10001", 5}, 8476: {"ronghe_10003", 11}} {
		p, ok := b.Pool(pool)
		if !ok || len(p.Materials) != 1 || p.Materials[0] != want {
			t.Errorf("Pool(%d) = %+v,%t, want 材料 %+v", pool, p, ok, want)
		}
	}
	// Pick 两种随机源都只能落在 Heads 里。
	for _, id := range []string{"sword_60701", "helmet_60705", "wrist_60704", "ear_60301", "thorn_drop_20201", "blade_60701"} {
		item, _ := c.Item(id)
		heads := b.Heads(item)
		if len(heads) == 0 {
			t.Errorf("%s: 不可开光", id)
			continue
		}
		for _, intn := range []func(int) int{always, func(int) int { return 0 }} {
			pick, ok := b.Pick(item, intn)
			found := false
			for _, h := range heads {
				found = found || h == pick
			}
			if !ok || !found {
				t.Errorf("%s: Pick = %+v,%t 不在 Heads %v 里", id, pick, ok, heads)
			}
		}
	}
}
