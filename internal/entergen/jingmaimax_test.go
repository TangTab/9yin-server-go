package entergen

// jingmaimax_test.go View45 行 MaxLevel 帧的取值（裁决 Q10，官服建号-04.pcapng
// 26.7s #456..#613 逐帧）：按脉取数据上限——该脉在 jingmai_varprop 里的最高
// 档；特殊经脉项优先；取不到时缺省 180。

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/fivedim"
	"github.com/lizhanyin/9yin-server-go/internal/mpq/res"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// resetJingMaiMaxLevel 换掉经脉档目录与特殊经脉项，用例结束还原。
func resetJingMaiMaxLevel(t *testing.T, catalog *fivedim.Catalog, special map[string]int32) {
	t.Helper()
	prevCatalog, prevSpecial := fivedim.Default(), JingMaiMaxLevelSpecial
	t.Cleanup(func() {
		fivedim.SetDefault(prevCatalog)
		JingMaiMaxLevelSpecial = prevSpecial
	})
	fivedim.SetDefault(catalog)
	JingMaiMaxLevelSpecial = special
}

// TestJingMaiMaxLevelOf 取值次序：特殊经脉项 > 数据上限（最高档）> 缺省 180。
func TestJingMaiMaxLevelOf(t *testing.T) {
	resetJingMaiMaxLevel(t, nil, map[string]int32{})
	dantian := rolestate.Meridian{ConfigID: "jm_dantian", VarPropNo: 141001, StaticData: 41}
	if got := JingMaiMaxLevelOf(dantian); got != 180 {
		t.Fatalf("目录没登记：MaxLevel = %d, want 缺省 180", got)
	}
	JingMaiMaxLevelSpecial["jm_dantian"] = 225
	if got := JingMaiMaxLevelOf(dantian); got != 225 {
		t.Fatalf("特殊经脉项 = %d, want 225", got)
	}
	JingMaiMaxLevelSpecial = map[string]int32{}

	// 临时目录：足阳明（11）1..216、阴跷（13）1..225、丹田（41）1..180、阳跷·隐（42）只有 1..10。
	root := t.TempDir()
	var table strings.Builder
	for _, tier := range []struct{ meridian, top int }{{11, 216}, {13, 225}, {41, 180}, {42, 10}} {
		for level := 1; level <= tier.top; level++ {
			fmt.Fprintf(&table, "[%d]\nLevel=%d\n@PropModifyPackRec=60001\n", 100000+tier.meridian*1000+level, level)
		}
	}
	for name, body := range map[string]string{
		"share/modifypack/proppack.ini":           "[60001]\nr=,StrAdd,1,0\n",
		"share/skill/jingmai/jingmai_varprop.ini": table.String(),
	} {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	catalog, err := fivedim.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	resetJingMaiMaxLevel(t, catalog, map[string]int32{})
	for _, tc := range []struct {
		name string
		m    rolestate.Meridian
		want int32
	}{
		{"十二正经 216", rolestate.Meridian{ConfigID: "jm_zuyangming", VarPropNo: 111001, StaticData: 11}, 216},
		{"阴跷 225", rolestate.Meridian{ConfigID: "jm_yinqiao", StaticData: 13}, 225},
		{"丹田 180", dantian, 180},
		{"取的是最高档，不是固定值", rolestate.Meridian{ConfigID: "jm_yangqiao_wei", VarPropNo: 142001, StaticData: 42}, 10},
		{"经脉号为 0 时按 VarPropNo 推", rolestate.Meridian{ConfigID: "jm_x", VarPropNo: 111216}, 216},
		{"数据里没有的经脉 → 缺省 180", rolestate.Meridian{ConfigID: "jm_none", StaticData: 99}, 180},
	} {
		if got := JingMaiMaxLevelOf(tc.m); got != tc.want {
			t.Errorf("%s：MaxLevel = %d, want %d", tc.name, got, tc.want)
		}
	}
	// 特殊经脉项压过数据上限：给低档经脉 216 / 225，或把高档经脉压回 180；
	// 没登记的（阴跷）仍按数据走。
	JingMaiMaxLevelSpecial = map[string]int32{"jm_dantian": 216, "jm_yangqiao_wei": 225, "jm_zuyangming": 180}
	for _, tc := range []struct {
		m    rolestate.Meridian
		want int32
	}{
		{dantian, 216},
		{rolestate.Meridian{ConfigID: "jm_yangqiao_wei", StaticData: 42}, 225},
		{rolestate.Meridian{ConfigID: "jm_zuyangming", StaticData: 11}, 180},
		{rolestate.Meridian{ConfigID: "jm_yinqiao", StaticData: 13}, 225},
	} {
		if got := JingMaiMaxLevelOf(tc.m); got != tc.want {
			t.Errorf("特殊项 %s：MaxLevel = %d, want %d", tc.m.ConfigID, got, tc.want)
		}
	}
	// 0 值的特殊项不生效（按数据走）。
	JingMaiMaxLevelSpecial = map[string]int32{"jm_zuyangming": 0}
	if got := JingMaiMaxLevelOf(rolestate.Meridian{ConfigID: "jm_zuyangming", StaticData: 11}); got != 216 {
		t.Errorf("0 值特殊项应不生效：MaxLevel = %d, want 216", got)
	}
}

// TestJingMaiMaxLevelGuideMeridiansOfficial 真实 share 树：再战江湖十六脉的
// MaxLevel 与官服建号-04 逐帧一致——丹田与两条隐脉 180，其余 216；全目录 35
// 脉三档：正经 / 逆脉 / 经筋 216、阴跷 / 阳跷 225、阴维 / 阳维 / 冲 / 带 /
// 丹田 / 两条隐脉 180。数据根取 env NINEYIN_DATA_ROOT，否则仓内 testdata。
func TestJingMaiMaxLevelGuideMeridiansOfficial(t *testing.T) {
	root := strings.TrimSpace(os.Getenv("NINEYIN_DATA_ROOT"))
	if root == "" {
		root = filepath.Join("..", "..", "testdata")
	}
	probe := filepath.Join(root, "share", "skill", "jingmai", "jingmai_varprop.ini")
	if _, err := res.Stat(probe); err != nil {
		t.Skipf("数据根没有 share/skill/jingmai/jingmai_varprop.ini（%v）；设 NINEYIN_DATA_ROOT 指向带 share 的数据根", err)
	}
	catalog, err := fivedim.Load(root)
	if err != nil {
		t.Fatalf("装载经脉档目录（%s）: %v", root, err)
	}
	resetJingMaiMaxLevel(t, catalog, map[string]int32{})

	for _, m := range rolestate.GuideMeridians {
		want := int32(216)
		switch m.ConfigID {
		case "jm_dantian", "jm_yinqiao_wei", "jm_yangqiao_wei":
			want = 180
		}
		if got := JingMaiMaxLevelOf(m); got != want {
			t.Errorf("%s（经脉号 %d）：MaxLevel = %d, want %d（官服建号-04）", m.ConfigID, m.StaticData, got, want)
		}
	}
	// 全目录三档：按经脉号取最高档的分布。客户端树 35 脉 = 26 + 2 + 7；部署根
	// 的 share 是旧快照，经脉三表与客户端树相同，分布应一致。
	tiers := map[int32]int{}
	for staticData := int32(1); staticData <= 99; staticData++ {
		if top, ok := jingMaiDataMaxLevel(staticData); ok {
			tiers[top]++
		}
	}
	if tiers[216] != 26 || tiers[225] != 2 || tiers[180] != 7 {
		t.Errorf("35 脉最高档分布 = %v, want 216×26 / 225×2 / 180×7", tiers)
	}
}
