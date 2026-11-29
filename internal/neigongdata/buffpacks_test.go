package neigongdata

// buffpacks_test.go 运行书来源包取面（RunningPacks）：档行包 + 常驻 buff 档包。
// 夹具用例覆盖映射链的每一环缺席时的降级；真实数据锚点出自客户端 share 树
// 2026-11-29 审计（tmp/attraudit/m2_buff2.py / m2_owners.py）。

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/mpq/res"
)

func TestRunningPacksFixture(t *testing.T) {
	root := writeTree(t, map[string]string{
		"share/faculty/wuxuebaseinfo.ini":         "[ng_x]\nnWuXing=6\n",
		"share/skill/neigong/neigong.ini":         "[mind_ng_x]\nQName=ng_x\nStaticData=1001\n[ng_x]\nQName=ng_x\nStaticData=1\n",
		"share/skill/neigong/neigong_static.ini":  "[1]\nMinVarPropNo=101\nMaxVarPropNo=103\n",
		"share/skill/neigong/neigong_varprop.ini": "[101]\nLevel=1\nStrAdd=2\n@PropModifyPackRec=1504,1802\n[102]\nLevel=2\n@PropModifyPackRec=1505\nBufferID=mind_buf_ng_x\nBufferLevel=1\n[103]\nLevel=3\nBufferID=mind_buf_ng_x\nBufferLevel=9\n@PropModifyPackRec=1515\n",
		"share/skill/buff_new.ini":                "[mind_buf_ng_x]\nStaticData=28682\n",
		"share/skill/buff_static.ini":             "[28682]\nMinVarPropNo=572386\nMaxVarPropNo=572387\nPhoto=x.png\n",
		"share/skill/buff_varprop.ini":            "[572386]\nLevel=1\nEventProcess=2515\n@PropModifyPackRec=8683 , 10148\n[572387]\nLevel=2\n@PropModifyPackRec=13979\n[572388]\nLevel=3\n",
		"share/modifypack/proppack.ini":           "",
	})
	c, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name      string
		level     int32
		row, buff []string
		ok        bool
	}{
		{"1 级：档行两个包，没有常驻 buff", 1, []string{"1504", "1802"}, nil, true},
		{"2 级：常驻 buff 1 级档带两个包（源表序，逗号两侧空白去掉）", 2, []string{"1505"}, []string{"8683", "10148"}, true},
		{"3 级：BufferLevel 超出 buff 档数，常驻 buff 不给属性", 3, []string{"1515"}, nil, true},
		{"层越界", 4, nil, nil, false},
	} {
		row, buff, ok := c.RunningPacks(1, tc.level)
		if ok != tc.ok || !reflect.DeepEqual(row, tc.row) || !reflect.DeepEqual(buff, tc.buff) {
			t.Errorf("%s：RunningPacks = %v / %v / %t，want %v / %v / %t", tc.name, row, buff, ok, tc.row, tc.buff, tc.ok)
		}
	}
	if _, _, ok := c.RunningPacks(1001, 1); ok {
		t.Error("StaticData 1001 没有档区间，应 ok=false")
	}
	if n, ok := c.BuffLevelRange("mind_buf_ng_x"); !ok || n != 2 {
		t.Errorf("mind_buf_ng_x 等级档数 = %d,%t，want 2", n, ok)
	}
	var nilCat *Catalog
	if _, _, ok := nilCat.RunningPacks(1, 1); ok {
		t.Error("nil 目录应 ok=false")
	}
}

// 降级：buff 三张表任一缺席，档行包照给、常驻 buff 不给属性。
func TestRunningPacksDegradesWithoutBuffTables(t *testing.T) {
	files := map[string]string{
		"share/faculty/wuxuebaseinfo.ini":         "[ng_x]\nnWuXing=6\n",
		"share/skill/neigong/neigong_varprop.ini": "[101]\nLevel=1\n@PropModifyPackRec=1504\nBufferID=mind_buf_ng_x\nBufferLevel=1\n",
	}
	for _, tc := range []struct{ name, extra string }{
		{"没有 neigong_static（档区间）", ""},
	} {
		root := writeTree(t, files)
		c, err := Load(root)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, ok := c.RunningPacks(1, 1); ok {
			t.Errorf("%s：应查不到档行", tc.name)
		}
	}
	files["share/skill/neigong/neigong_static.ini"] = "[1]\nMinVarPropNo=101\nMaxVarPropNo=101\n"
	for _, tc := range []struct {
		name  string
		extra map[string]string
	}{
		{"三张 buff 表都缺席", nil},
		{"只有 buff_new（没有档区间）", map[string]string{"share/skill/buff_new.ini": "[mind_buf_ng_x]\nStaticData=28682\n"}},
		{"buff_static 没有这个 buff", map[string]string{
			"share/skill/buff_new.ini":    "[mind_buf_ng_x]\nStaticData=28682\n",
			"share/skill/buff_static.ini": "[1]\nMinVarPropNo=1\nMaxVarPropNo=1\n",
		}},
	} {
		all := map[string]string{}
		for k, v := range files {
			all[k] = v
		}
		for k, v := range tc.extra {
			all[k] = v
		}
		c, err := Load(writeTree(t, all))
		if err != nil {
			t.Fatal(err)
		}
		row, buff, ok := c.RunningPacks(1, 1)
		if !ok || !reflect.DeepEqual(row, []string{"1504"}) || len(buff) != 0 {
			t.Errorf("%s：RunningPacks = %v / %v / %t，want [1504] / [] / true", tc.name, row, buff, ok)
		}
	}
}

// TestRunningPacksRealData 真实 share 树：常规宗派内功的常驻 buff 档不带属性包
// （面板不受第三层影响——官服两个样本坐忘功、七绝经、溪月花香集都在此）；特色
// 内功从首个带 buff 的层起挂自己的属性包。
func TestRunningPacksRealData(t *testing.T) {
	root := strings.TrimSpace(os.Getenv("NINEYIN_DATA_ROOT"))
	if root == "" {
		root = filepath.Join("..", "..", "testdata")
	}
	if _, err := res.Stat(filepath.Join(root, "share", "skill", "buff_varprop.ini")); err != nil {
		t.Skipf("数据根没有 share/skill/buff_varprop.ini（%v）；设 NINEYIN_DATA_ROOT 指向带 share 的数据根", err)
	}
	c, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	staticOf := func(q string) int32 {
		t.Helper()
		meta, ok := c.BookMetaOf(q)
		if !ok {
			t.Fatalf("BookMetaOf(%s) 未命中", q)
		}
		return meta.StaticData
	}
	for _, tc := range []struct {
		book  string
		level int32
		row   []string
		buff  []string
	}{
		// 坐忘功（官服完整引导-女的号）：1 级只有档行包；5 级起带常驻 buff，但 buff 档不带包。
		{"ng_jh_001", 1, []string{"1504", "1802"}, nil},
		{"ng_jh_001", 5, []string{"1511", "1804"}, nil},
		{"ng_jh_001", 6, []string{"1513", "1804"}, nil},
		{"ng_wd_001", 6, []string{"1553", "1832", "11459", "3506"}, nil},
		{"ng_tm_001", 36, []string{"1693", "1916", "11495", "3510"}, nil},
		{"ng_jz_006", 6, []string{"7536", "2034", "11795", "3521"}, nil},
		// 特色内功：常驻 buff 档带属性包。
		{"ng_em_001", 36, []string{"1710", "1912", "11605", "3510"}, []string{"10148", "8683"}},  // 气桩功：内力 +200、罡气 +5
		{"ng_em_002", 36, []string{"7512", "1957", "11575", "3515"}, []string{"35002", "13974"}}, // 五符经：内力 +150、罡气 +15
		{"ng_jz_002", 6, []string{"1640", "1866", "11486", "3507"}, []string{"9693"}},            // 明玉功：移速 0.7
		{"ng_jz_002", 36, nil, []string{"9696"}},                                                 // 明玉功 36 级：移速 1.3
		{"ng_tm_002", 6, []string{"1618", "1871", "11489", "3507"}, []string{"9994"}},            // 六合经：暴击伤害 +20%
		{"ng_gb_005", 6, []string{"7512", "1956", "11755", "3515"}, nil},                         // 擒龙功：每击伤害的公式行包 97481–97485 是废弃数据（用户 2026-11-30 裁决），滤掉
		{"ng_gb_005", 49, nil, nil}, // 同上（97485）
		{"ng_gb_101", 4, nil, nil},  // 会意功（丐帮）4 级同挂 97485，同上
		{"ng_wd_003", 6, []string{"1690", "1894", "11522", "3509"}, []string{"35812"}},  // 上清无极功：三段跳速度 +3
		{"ng_mj_003", 6, []string{"1676", "1902", "11541", "3509"}, []string{"99347"}},  // 炽日心经：怒气消耗
		{"ng_ts_003", 6, []string{"1676", "1902", "11573", "3509"}, []string{"99554"}},  // 灵雁录：内力消耗
		{"ng_wxp_003", 6, []string{"1693", "1893", "11724", "3509"}, []string{"16475"}}, // 玄息功：水下呼吸
	} {
		sd := staticOf(tc.book)
		row, buff, ok := c.RunningPacks(sd, tc.level)
		if !ok {
			t.Errorf("%s L%d：档行查不到（StaticData %d）", tc.book, tc.level, sd)
			continue
		}
		if tc.row != nil && !reflect.DeepEqual(row, tc.row) {
			t.Errorf("%s L%d 档行包 = %v，want %v", tc.book, tc.level, row, tc.row)
		}
		if !reflect.DeepEqual(buff, tc.buff) {
			t.Errorf("%s L%d 常驻 buff 包 = %v，want %v", tc.book, tc.level, buff, tc.buff)
		}
	}
	// 常驻 buff 的等级档数：内功 buff 都是 20 档。
	for _, q := range []string{"ng_jh_001", "ng_jz_002", "ng_gb_005"} {
		if n, ok := c.BuffLevelRange("mind_buf_" + q); !ok || n != 20 {
			t.Errorf("mind_buf_%s 等级档数 = %d,%t，want 20", q, n, ok)
		}
	}
	for id, want := range map[string]bool{"97481": true, "97485": true, "9693": false, "9994": false} {
		if got := IsDeprecatedBuffPack(id); got != want {
			t.Errorf("IsDeprecatedBuffPack(%s) = %t, want %t", id, got, want)
		}
	}
}
