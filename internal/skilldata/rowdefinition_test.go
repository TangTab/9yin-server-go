package skilldata

// rowdefinition_test.go 技能行取值面：RowDefinition（不限逻辑类）＋逐级行 / 消耗包补列（Flow /
// BreakPackage / PConsumeQGP / ConsumeFaculty）。夹具值取官服 View40 行（A-登陆 大号、初始账号
// 登陆-完整引导-女 抓包，docs/combat/技能系统建模.md §一）。

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/mpq/res"
)

// loadRealCatalog 仓内 testdata 层（或 NINEYIN_DATA_ROOT）里的真实技能产物；没有就跳过。
func loadRealCatalog(t *testing.T) *Catalog {
	t.Helper()
	roots := []string{strings.TrimSpace(os.Getenv("NINEYIN_DATA_ROOT")), "testdata", "../../testdata", "../../../testdata"}
	for _, root := range roots {
		if root == "" {
			continue
		}
		if _, err := res.Stat(filepath.Join(root, "ini", "Skill", "skill_static.xml")); err != nil {
			continue
		}
		catalog, err := Load(root)
		if err != nil {
			t.Fatalf("skilldata.Load(%s): %v", root, err)
		}
		return catalog
	}
	t.Skip("数据根没有 ini/Skill 构建产物；设 NINEYIN_DATA_ROOT 指向带产物的数据根")
	return nil
}

// TestRowDefinitionOfficialValues 官服行上的列在取值面里都能拿到（逐列真值）。
func TestRowDefinitionOfficialValues(t *testing.T) {
	catalog := loadRealCatalog(t)
	for _, tc := range []struct {
		id          string
		level       int
		varPropNo   int
		pauseMS     int
		coolDownMS  int
		flowNo      int
		breakPack   int
		useLimit    int
		mp, qgp, hp int
		percentMP   float64
		percentQGP  int
		itemCount   int
		faculty     int
		prepareMS   int
		hitTimeMS   int
		leadMS      int
		leadSepMS   int
	}{
		{id: "CS_jh_xfz02", level: 12, varPropNo: 263792, coolDownMS: 8000, mp: 128, flowNo: 33048},
		{id: "CS_jh_cqgf01", level: 1, varPropNo: 88001, pauseMS: 30000, coolDownMS: 6000, mp: 3, qgp: 10},
		{id: "hw_normal_dw", level: 1, varPropNo: 12481, coolDownMS: 1500, flowNo: 1179, useLimit: 27, itemCount: 1},
		{id: "CS_change_258", level: 6, varPropNo: 188166, coolDownMS: 10000, flowNo: 13859, faculty: 7500},
		{id: "CS_jh_dpgx06", level: 1, varPropNo: 120501, coolDownMS: 10000, flowNo: 7468, useLimit: 3, percentMP: 45},
		{id: "CS_by_gxcj05", level: 1, varPropNo: 276081, pauseMS: 30000, coolDownMS: 6000, mp: 16, percentQGP: 10, useLimit: 6},
		{id: "CS_sl_djgq03", level: 2, varPropNo: 78602, coolDownMS: 3000, flowNo: 4905, breakPack: 6, mp: 14, prepareMS: 1500},
		{id: "zf_jh_01_01", level: 1, varPropNo: 4801, coolDownMS: 10000, flowNo: 682, mp: 30, hitTimeMS: 1000},
		{id: "zs_default_01", level: 1, varPropNo: 421, coolDownMS: 5000, flowNo: 5, useLimit: 9, leadMS: 10000, leadSepMS: 1500},
		{id: "CS_jh_dpgx03", level: 1, varPropNo: 120361, coolDownMS: 2000, flowNo: 7464, useLimit: 3, hp: 16},
		{id: "taolu_zhenfa_wzyx", level: 1, varPropNo: 227101, coolDownMS: 500, flowNo: 18677, useLimit: 241},
	} {
		def, err := catalog.RowDefinition(tc.id, tc.level)
		if err != nil {
			t.Errorf("%s L%d: %v", tc.id, tc.level, err)
			continue
		}
		if def.VarPropNo != tc.varPropNo || def.PauseTimeMS != tc.pauseMS || def.CoolDownMS != tc.coolDownMS ||
			def.FlowNo != tc.flowNo || def.BreakPack != tc.breakPack || def.UseLimit != tc.useLimit {
			t.Errorf("%s L%d: 行列不符 varProp=%d pause=%d cd=%d flow=%d break=%d useLimit=%d", tc.id, tc.level,
				def.VarPropNo, def.PauseTimeMS, def.CoolDownMS, def.FlowNo, def.BreakPack, def.UseLimit)
		}
		if c := def.Consume; c.MP != tc.mp || c.QingGong != tc.qgp || c.HP != tc.hp || c.PercentMP != tc.percentMP ||
			c.PercentQGP != tc.percentQGP || c.ItemCount != tc.itemCount || c.Faculty != tc.faculty {
			t.Errorf("%s L%d: 消耗包不符 %+v", tc.id, tc.level, c)
		}
		if f := def.Flow; f.PrepareTimeMS != tc.prepareMS || f.HitTimeMS != tc.hitTimeMS || f.LeadTimeMS != tc.leadMS || f.LeadSepTimeMS != tc.leadSepMS {
			t.Errorf("%s L%d: 流程包时间不符 prepare=%d hit=%d lead=%d leadSep=%d", tc.id, tc.level,
				f.PrepareTimeMS, f.HitTimeMS, f.LeadTimeMS, f.LeadSepTimeMS)
		}
	}
}

// TestDefinitionStillRejectsInactiveClass RowDefinition 不限逻辑类，但施放面的 Definition 对非主动
// 技能仍返回 ErrUnsupported（既有契约）。
func TestDefinitionStillRejectsInactiveClass(t *testing.T) {
	catalog := loadFixture(t)
	if _, err := catalog.Definition("mind_ng_cf_001", 1); !errors.Is(err, ErrUnsupported) {
		t.Errorf("内功应 ErrUnsupported, got %v", err)
	}
	if def, err := catalog.RowDefinition("mind_ng_cf_001", 1); errors.Is(err, ErrUnsupported) || (err == nil && def.Script != "NeiGong") {
		t.Errorf("RowDefinition 应不限逻辑类（不再 ErrUnsupported）: def=%+v err=%v", def, err)
	}
	if _, err := catalog.RowDefinition("no_such_skill", 1); !errors.Is(err, ErrNotFound) {
		t.Errorf("未入库技能应 ErrNotFound, got %v", err)
	}
}
