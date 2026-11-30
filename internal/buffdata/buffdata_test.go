package buffdata

// buffdata_test.go 两层属性包取面（Packs）与静态信息（Static）：夹具覆盖映射链的
// 每一环，真实数据锚点出自客户端 share 树 2026-11-30 审计（tmp/attraudit/m3_audit.py）。

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/mpq/res"
)

func writeTree(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for name, body := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestLoadFixture(t *testing.T) {
	c, err := Load(writeTree(t, map[string]string{
		"share/skill/buff_new.ini": "[buf_a]\nStaticData=11\n@PropModifyPackRec=6301 , 6302\n[buf_b]\nStaticData=12\n[buf_c]\nStaticData=13\n",
		"share/skill/buff_static.ini": "[11]\nMinVarPropNo=101\nMaxVarPropNo=103\nCategory=7\nOffLineClear=0\nDeadClear= 1\nEndFightClear=\n" +
			"LeaveSceneClear=1\nLifeTimeType=2\nEffectType=3\n[12]\nMinVarPropNo=201\nMaxVarPropNo=201\nCategory=2048\n",
		"share/skill/buff_varprop.ini": "[101]\nLevel=1\nLifeTime=1000\n@PropModifyPackRec=6401\n[102]\nLevel=2\n@PropModifyPackRec=6402,6403\n[103]\nLevel=3\n[201]\nLevel=1\n",
	}))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name     string
		buff     string
		level    int
		def, lvl []string
		ok       bool
	}{
		{"定义层＋等级层 L1（空白去掉，源表序）", "buf_a", 1, []string{"6301", "6302"}, []string{"6401"}, true},
		{"等级层随层换", "buf_a", 2, []string{"6301", "6302"}, []string{"6402", "6403"}, true},
		{"等级层的档没有包", "buf_a", 3, []string{"6301", "6302"}, nil, true},
		{"等级越界：只剩定义层", "buf_a", 4, []string{"6301", "6302"}, nil, true},
		{"等级 <1 不查等级层", "buf_a", 0, []string{"6301", "6302"}, nil, true},
		{"两层都没有包", "buf_b", 1, nil, nil, true},
		{"静态行没有档区间", "buf_c", 1, nil, nil, true},
		{"buff_new 没有这个 buff", "nope", 1, nil, nil, false},
	} {
		def, lvl, ok := c.Packs(tc.buff, tc.level)
		if ok != tc.ok || !reflect.DeepEqual(def, tc.def) || !reflect.DeepEqual(lvl, tc.lvl) {
			t.Errorf("%s：Packs(%s, %d) = %v / %v / %t，want %v / %v / %t", tc.name, tc.buff, tc.level, def, lvl, ok, tc.def, tc.lvl, tc.ok)
		}
	}
	want := Static{ConfigID: "buf_a", StaticData: 11, Category: 7, LifeTimeType: 2, EffectType: 3,
		OffLineClear: false, DeadClear: true, EndFightClear: false, LeaveSceneClear: true}
	if got, ok := c.Static("buf_a"); !ok || got != want {
		t.Errorf("Static(buf_a) = %+v,%t, want %+v,true", got, ok, want)
	}
	if got, _ := c.Static("buf_c"); got != (Static{ConfigID: "buf_c", StaticData: 13}) {
		t.Errorf("静态行缺席的 buff 标志全 0: %+v", got)
	}
	if _, ok := c.Static("nope"); ok {
		t.Error("Static(nope) 应 ok=false")
	}
	if c.Stats.Buffs != 3 || c.Stats.WithDefPack != 1 || c.Stats.VarRows != 4 || c.Stats.WithVarPack != 2 || len(c.Stats.MissingFiles) != 0 {
		t.Errorf("Stats = %+v", c.Stats)
	}
}

// 降级：静态表与等级表缺席时只剩定义层的包，标志全 0；buff_new 缺席是硬错误。
func TestLoadDegrades(t *testing.T) {
	c, err := Load(writeTree(t, map[string]string{"share/skill/buff_new.ini": "[buf_a]\nStaticData=11\n@PropModifyPackRec=6301\n"}))
	if err != nil {
		t.Fatal(err)
	}
	def, lvl, ok := c.Packs("buf_a", 1)
	if !ok || !reflect.DeepEqual(def, []string{"6301"}) || lvl != nil {
		t.Errorf("Packs = %v / %v / %t，want [6301] / [] / true", def, lvl, ok)
	}
	if got, _ := c.Static("buf_a"); got != (Static{ConfigID: "buf_a", StaticData: 11}) {
		t.Errorf("Static = %+v", got)
	}
	if !reflect.DeepEqual(c.Stats.MissingFiles, []string{"buff_static.ini", "buff_varprop.ini"}) {
		t.Errorf("MissingFiles = %v", c.Stats.MissingFiles)
	}
	if _, err := Load(t.TempDir()); err == nil {
		t.Error("没有 buff_new.ini 应返回错误")
	}
}

// nil 目录：一律查不到。
func TestNilCatalog(t *testing.T) {
	var c *Catalog
	if _, _, ok := c.Packs("buf_a", 1); ok {
		t.Error("nil 目录 Packs 应 ok=false")
	}
	if _, ok := c.Static("buf_a"); ok {
		t.Error("nil 目录 Static 应 ok=false")
	}
}

// TestRealData 客户端 share 树上的锚点（数值出自 tmp/attraudit/m3_audit.py）。
func TestRealData(t *testing.T) {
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
	if len(c.Stats.MissingFiles) != 0 {
		t.Errorf("三张表都该在: %v", c.Stats.MissingFiles)
	}
	if c.Stats.Buffs != 28889 || c.Stats.WithDefPack != 7814 || c.Stats.VarRows != 34599 || c.Stats.WithVarPack != 13003 {
		t.Errorf("Stats = %+v（审计：28,889 节 / 定义层带包 7,814 / 带 Level 列的档 34,599 / 带包 13,003）", c.Stats)
	}
	for _, tc := range []struct {
		buff     string
		level    int
		def, lvl []string
	}{
		{"buf_lock1", 1, []string{"6301", "6302", "8584"}, nil},           // 定义层三行键全收（不能移动 / 不能攻击 / 无法格档）；没有档区间
		{"buf_test_01", 1, []string{"8530"}, []string{"8530"}},            // 两层同指一个包
		{"buf_qg_fast", 1, nil, []string{"6311"}},                         // 跑路速度 +3
		{"buf_qg_fast", 2, nil, []string{"6307"}},                         // +1
		{"buf_qg_fast", 6, nil, []string{"6311"}},                         // +3
		{"buf_qg_light", 1, nil, nil},                                     // 1 级档不带包
		{"buf_qg_light", 6, nil, []string{"6331"}},                        // 重力加速度 -3
		{"buf_weak", 1, nil, []string{"6420"}},                            // 移动速度降低 10%（定义层的键是空串，不算包）
		{"buf_weak", 6, nil, []string{"6425"}},                            // -60%
		{"buf_Clone017_camp", 1, nil, []string{"6428"}},                   // 臂力 +300
		{"buf_fixed_red", 1, []string{"9679"}, []string{"9679", "16336"}}, // 官服 731.152 的 CantBeSkillLocked / CantBeSkillMustLocked
		{"BuffInParry", 1, nil, []string{"8583", "12127"}},                // InParry / RunSpeedAdd -70% / ParryUpSpeedAdd -100%
		{"buf_CantParry", 20, nil, []string{"8584"}},                      // CantParry,1
		{"buf_baosd_02", 1, nil, nil},                                     // 没有 Level 列的档
	} {
		def, lvl, ok := c.Packs(tc.buff, tc.level)
		if !ok || !reflect.DeepEqual(def, tc.def) || !reflect.DeepEqual(lvl, tc.lvl) {
			t.Errorf("Packs(%s, %d) = %v / %v / %t，want %v / %v / true", tc.buff, tc.level, def, lvl, ok, tc.def, tc.lvl)
		}
	}
	for buff, want := range map[string]Static{
		"buf_lock1":        {ConfigID: "buf_lock1", StaticData: 1, Category: 134217729, LifeTimeType: 1, EffectType: 1, OffLineClear: true, DeadClear: true},
		"buf_test_01":      {ConfigID: "buf_test_01", StaticData: 4396, Category: 1, LifeTimeType: 0, EffectType: 1, OffLineClear: true, DeadClear: true},
		"buf_clone001_002": {ConfigID: "buf_clone001_002", StaticData: 1050, Category: 4195333, LifeTimeType: 0, EffectType: 3, OffLineClear: true},
		"buf_weak":         {ConfigID: "buf_weak", StaticData: 1298, LifeTimeType: 0, EffectType: 1, DeadClear: true}, // OffLineClear=0：跨登录保留
		"buf_qg_light":     {ConfigID: "buf_qg_light", StaticData: 218, Category: 2048, LifeTimeType: 2, EffectType: 4, OffLineClear: true, DeadClear: true, LeaveSceneClear: true},
		"BuffInParry":      {ConfigID: "BuffInParry", StaticData: 4558, LifeTimeType: 2, EffectType: 1, OffLineClear: true, DeadClear: true},
		"buf_baosd_02":     {ConfigID: "buf_baosd_02", StaticData: 7735, LifeTimeType: 2, EffectType: 1, OffLineClear: true},
	} {
		if got, ok := c.Static(buff); !ok || got != want {
			t.Errorf("Static(%s) = %+v,%t, want %+v,true", buff, got, ok, want)
		}
	}
}
