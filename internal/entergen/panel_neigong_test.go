package entergen

// panel_neigong_test.go 内功三层来源在真实 share 树上的锚点（设计书 §4.1、M2）：
// 档行五维直写、档行属性包、常驻 buff 档的属性包。资源四件与目录合成值逐值对照
// （neigongdata.VarPropRow），常驻 buff 层的特色效果逐值锚定（2026-11-29 审计
// tmp/attraudit/m2_buff2.py / m2_owners.py）。公式行（mode 2）在这里用一个假回调
// 验证「回调的结果进槽」；真公式引擎的端到端在 fssoloworld 包。

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/modifypack"
	"github.com/lizhanyin/9yin-server-go/internal/mpq/res"
	"github.com/lizhanyin/9yin-server-go/internal/neigongdata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// realNeiGongHost 真实数据根上的内功目录 + 属性包集 + 两个登记面。探不到数据跳过。
type realNeiGongHost struct {
	t    *testing.T
	cat  *neigongdata.Catalog
	root string // 数据根（buffdata 等同根目录共用）
}

func newRealNeiGongHost(t *testing.T) *realNeiGongHost {
	t.Helper()
	root := strings.TrimSpace(os.Getenv("NINEYIN_DATA_ROOT"))
	if root == "" {
		root = filepath.Join("..", "..", "testdata")
	}
	if _, err := res.Stat(filepath.Join(root, "share", "skill", "buff_varprop.ini")); err != nil {
		t.Skipf("数据根没有 share/skill/buff_varprop.ini（%v）；设 NINEYIN_DATA_ROOT 指向带 share 的数据根", err)
	}
	cat, err := neigongdata.Load(root)
	if err != nil {
		t.Fatalf("装载内功目录: %v", err)
	}
	packs, err := modifypack.Load(root, modifypack.Prop, modifypack.Equip) // 条件属性包一并
	if err != nil {
		t.Fatalf("装载属性包: %v", err)
	}
	prevPacks, prevPackSet := neiGongPacks.Load(), modifypack.Default()
	prevRes, prevEval := neiGongResources.Load(), formulaEval.Load()
	prevEquipPacks := neiGongEquipPacks.Load()
	t.Cleanup(func() {
		neiGongPacks.Store(prevPacks)
		modifypack.SetDefault(prevPackSet)
		neiGongResources.Store(prevRes)
		formulaEval.Store(prevEval)
		neiGongEquipPacks.Store(prevEquipPacks)
	})
	modifypack.SetDefault(packs)
	SetNeiGongResources(nil) // 目录取值面缺席：走行通路，不回退书档
	h := &realNeiGongHost{t: t, cat: cat, root: root}
	SetNeiGongPacks(h.packsOf)
	return h
}

// packsOf 运行书当前层的属性包（档行包＋常驻 buff 档包）。
func (h *realNeiGongHost) packsOf(book rolestate.NeiGongBook) ([]string, []string, bool) {
	staticData := int32(book.StaticData)
	if staticData == 0 {
		if meta, found := h.cat.BookMetaOf(book.ConfigID); found {
			staticData = meta.StaticData
		}
	}
	return h.cat.RunningPacks(staticData, int32(book.Level))
}

// book 某书某层的运行书档（五维 / 资源取目录档行）与其档行。
func (h *realNeiGongHost) book(qname string, level int32) (rolestate.NeiGongBook, neigongdata.VarProp) {
	h.t.Helper()
	meta, ok := h.cat.BookMetaOf(qname)
	if !ok {
		h.t.Fatalf("BookMetaOf(%s) 未命中", qname)
	}
	row, ok := h.cat.VarPropRow(meta.StaticData, level)
	if !ok {
		h.t.Fatalf("%s L%d 档行查不到", qname, level)
	}
	return rolestate.NeiGongBook{ConfigID: qname, StaticData: int(meta.StaticData), ItemType: 1002, Level: int(level), MaxLevel: 42,
		StrAdd: int(row.StrAdd), StaAdd: int(row.StaAdd), DexAdd: int(row.DexAdd), IngAdd: int(row.IngAdd), SpiAdd: int(row.SpiAdd),
		BuffID: row.BufferID, BuffLevel: int(row.BufferLevel)}, row
}

// state 白板号（五维 3、HP 70、MP 40）运行指定书。
func (h *realNeiGongHost) state(qname string, level int32) (rolestate.RoleState, rolestate.NeiGongBook) {
	book, _ := h.book(qname, level)
	st := testContext(h.t).State
	st.NeiGong = []rolestate.NeiGongBook{book}
	st.CurNeiGong = book.ConfigID
	return st, book
}

// TestNeiGongPacksRowsMatchCatalog 常规宗派内功：行通路的资源四件与目录合成值逐值
// 相等（两条路径同一份数据）；常驻 buff 档不带属性包时其它位不变。
func TestNeiGongPacksRowsMatchCatalog(t *testing.T) {
	h := newRealNeiGongHost(t)
	for _, tc := range []struct {
		qname  string
		level  int32
		buffHP float64 // 常驻 buff 层的额外气血 / 内力（气桩功等）；常规内功 0
		buffMP float64
		// defPct 坐忘功 5 级的包 1511「外功与内功防御提升 80%」：mode 1 单写在加成位
		// 上，取该位 X 值的 80%（容器 K27）。
		defPct float64
	}{
		{"ng_jh_001", 1, 0, 0, 0},
		{"ng_jh_001", 5, 0, 0, 0.8},
		{"ng_jh_001", 6, 0, 0, 0},
		{"ng_wd_001", 6, 0, 0, 0},
		{"ng_tm_001", 36, 0, 0, 0},
		{"ng_jz_006", 6, 0, 0, 0},
		{"ng_jz_006", 49, 0, 0, 0},
		{"ng_em_001", 36, 0, 100, 0}, // 气桩功 36 级：内力 +100（罡气 +5 在五维里另算）
	} {
		st, book := h.state(tc.qname, tc.level)
		_, row := h.book(tc.qname, tc.level)
		panel := PanelOf(st, book)
		for name, want := range map[string]float64{
			"MaxHPAdd":    float64(row.MaxHPAdd) + tc.buffHP,
			"MaxMPAdd":    float64(row.MaxMPAdd) + tc.buffMP,
			"MaxParryAdd": float64(row.MaxParryAdd),
			"MinMagicDefAdd": math.Round(float64(row.MinMagicDefAdd) +
				tc.defPct*float64(panel.X("MinMagicDef"))),
		} {
			if got := panel.Add(name); float64(got) != want {
				t.Errorf("%s L%d %s = %d, want %g（目录合成值＋常驻 buff 层）", tc.qname, tc.level, name, got, want)
			}
		}
	}
}

// TestNeiGongBuffLayerAnchors 特色内功的常驻 buff 层：从首个带 buff 的层起，buff 档
// 的属性包进快照（逐值）。
func TestNeiGongBuffLayerAnchors(t *testing.T) {
	h := newRealNeiGongHost(t)
	for _, tc := range []struct {
		name  string
		qname string
		level int32
		check func(t *testing.T, p Panel)
	}{
		{"气桩功 36 级：罡气 +5 进五维加成位", "ng_em_001", 36, func(t *testing.T, p Panel) {
			_, row := h.book("ng_em_001", 36)
			if got := p.Add("Spi"); got != row.SpiAdd+5 {
				t.Errorf("SpiAdd = %d, want %d（档行 %d ＋ 常驻 buff 5）", got, row.SpiAdd+5, row.SpiAdd)
			}
			if five := p.Snapshot().Five(); five.Spi != float64(3+row.SpiAdd+5) {
				t.Errorf("罡气总量 = %g, want %d", five.Spi, 3+row.SpiAdd+5)
			}
		}},
		{"五符经 36 级：罡气 +15", "ng_em_002", 36, func(t *testing.T, p Panel) {
			_, row := h.book("ng_em_002", 36)
			if got := p.Add("Spi"); got != row.SpiAdd+15 {
				t.Errorf("SpiAdd = %d, want %d", got, row.SpiAdd+15)
			}
		}},
		{"明玉功 6 级：移速 +0.7", "ng_jz_002", 6, func(t *testing.T, p Panel) {
			if got := p.Snapshot().Slot("RunSpeedAdd"); got != 0.7 {
				t.Errorf("RunSpeedAdd = %g, want 0.7", got)
			}
		}},
		{"明玉功 36 级：移速 +1.3", "ng_jz_002", 36, func(t *testing.T, p Panel) {
			if got := p.Snapshot().Slot("RunSpeedAdd"); got != 1.3 {
				t.Errorf("RunSpeedAdd = %g, want 1.3", got)
			}
		}},
		{"六合经 6 级：暴击伤害 +20%", "ng_tm_002", 6, func(t *testing.T, p Panel) {
			if got := p.Snapshot().Slot("PhyVaDamageAdd"); got != 20 {
				t.Errorf("PhyVaDamageAdd = %g, want 20", got)
			}
			if got := p.Snapshot().Slot("MagicVaDamageAdd"); got != 20 {
				t.Errorf("MagicVaDamageAdd = %g, want 20", got)
			}
		}},
		{"六合经 36 级：暴击伤害 +60%", "ng_tm_002", 36, func(t *testing.T, p Panel) {
			if got := p.Snapshot().Slot("MagicVaDamageAdd"); got != 60 {
				t.Errorf("MagicVaDamageAdd = %g, want 60", got)
			}
		}},
		{"上清无极功 6 级：三段跳速度 +3", "ng_wd_003", 6, func(t *testing.T, p Panel) {
			if got := p.Snapshot().Slot("ThdJumpSpeedAdd"); got != 3 {
				t.Errorf("ThdJumpSpeedAdd = %g, want 3", got)
			}
		}},
		{"炽日心经 6 级：怒气消耗 −20%（内部属性，只入快照）", "ng_mj_003", 6, func(t *testing.T, p Panel) {
			if got := p.Snapshot().Slot("SPConsumeMul"); got != -0.2 {
				t.Errorf("SPConsumeMul = %g, want -0.2", got)
			}
		}},
		{"灵雁录 6 级：招式内力消耗 −10%", "ng_ts_003", 6, func(t *testing.T, p Panel) {
			if got := p.Snapshot().Slot("MPConsumeMul"); got != -0.1 {
				t.Errorf("MPConsumeMul = %g, want -0.1", got)
			}
		}},
		{"坐忘功 5 级：mode 1 单写在加成位（防御 +80%）取两位 X 值的 80%", "ng_jh_001", 5, func(t *testing.T, p Panel) {
			// 包 1511：PhyDefAdd,80,1 / MinMagicDefAdd,80,1——官服 BuffInParry 的
			// ParryUpSpeedAdd,-100,1 推出 −3（X 位 3）坐实「取 X 位的百分比」。
			for _, name := range []string{"PhyDef", "MinMagicDef"} {
				want := int32(math.Round(0.8 * float64(p.X(name))))
				if got := p.Add(name); got != want {
					t.Errorf("%sAdd = %d, want %d（X 位 %d × 80%%）", name, got, want, p.X(name))
				}
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st, book := h.state(tc.qname, tc.level)
			tc.check(t, PanelOf(st, book))
		})
	}
}

// TestNeiGongFormulaRows 公式行（mode 2）。擒龙功常驻 buff 上那组公式行包是废弃数据
// （用户 2026-11-30 裁决：擒龙功是内功、不带伤害数据），数据层已滤掉——真实数据里
// 运行擒龙功不再有公式行。公式行的机制改用夹具包验证：没有求值回调时不计入
// （Deferred）；回调以自身属性为输入，结果进槽。
func TestNeiGongFormulaRows(t *testing.T) {
	h := newRealNeiGongHost(t)
	defer SetFormulaEval(nil)

	// 真实数据：擒龙功 6 级 / 会意功（丐帮）4 级——废弃包滤掉，公式回调不会被调用。
	var asked []string
	SetFormulaEval(func(id string, self func(string) float64) (float64, bool) {
		asked = append(asked, id)
		return 35, true
	})
	for _, tc := range []struct {
		qname string
		level int32
	}{{"ng_gb_005", 6}, {"ng_gb_005", 36}, {"ng_gb_101", 4}} {
		st, book := h.state(tc.qname, tc.level)
		panel := PanelOf(st, book)
		for _, name := range []string{"PhyDamageAdd", "StiDamageAdd", "JujDamageAdd", "NegDamageAdd", "MasDamageAdd"} {
			if got := panel.Snapshot().Slot(name); got != 0 {
				t.Errorf("%s L%d %s = %g, want 0（废弃数据不生效）", tc.qname, tc.level, name, got)
			}
		}
		if st := panel.Snapshot().Stats(); st.Deferred != 0 {
			t.Errorf("%s L%d Deferred = %d, want 0", tc.qname, tc.level, st.Deferred)
		}
	}
	if len(asked) != 0 {
		t.Fatalf("废弃包的公式行不该进求值回调: %v", asked)
	}

	// 夹具：一个带五条公式行的包，挂在运行书上。
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "share", "modifypack"), 0o755); err != nil {
		t.Fatal(err)
	}
	pack := "[90001]\n" + strings.Join([]string{
		"r=,PhyDamageAdd,30060,2", "r=,StiDamageAdd,30060,2", "r=,JujDamageAdd,30060,2",
		"r=,NegDamageAdd,30060,2", "r=,MasDamageAdd,30060,2",
	}, "\n") + "\n"
	if err := os.WriteFile(filepath.Join(root, "share", "modifypack", "proppack.ini"), []byte(pack), 0o644); err != nil {
		t.Fatal(err)
	}
	packs, err := modifypack.Load(root, modifypack.Prop)
	if err != nil {
		t.Fatal(err)
	}
	prevPacks, prevSet := neiGongPacks.Load(), modifypack.Default()
	t.Cleanup(func() {
		neiGongPacks.Store(prevPacks)
		modifypack.SetDefault(prevSet)
	})
	modifypack.SetDefault(packs)
	st, book := h.state("ng_jh_001", 1) // 五维 2/3/2/2/2 → 外功强度 5
	SetNeiGongPacks(func(rolestate.NeiGongBook) ([]string, []string, bool) { return []string{"90001"}, nil, true })

	SetFormulaEval(nil)
	panel := PanelOf(st, book)
	if st := panel.Snapshot().Stats(); st.Deferred != 5 {
		t.Errorf("没有求值回调 Deferred = %d, want 5（五系各一条公式行）", st.Deferred)
	}
	for _, name := range []string{"PhyDamageAdd", "MasDamageAdd"} {
		if got := panel.Snapshot().Slot(name); got != 0 {
			t.Errorf("没有求值回调时 %s = %g, want 0", name, got)
		}
	}

	asked = nil
	SetFormulaEval(func(id string, self func(string) float64) (float64, bool) {
		asked = append(asked, id)
		// 公式以自身属性为输入：外功强度＝五维臂力总量 5。
		if id != "30060" || self("MeleePower") != 5 {
			return 0, false
		}
		return 35, true
	})
	panel = PanelOf(st, book)
	if len(asked) != 5 {
		t.Fatalf("公式回调被调用 %d 次, want 5: %v", len(asked), asked)
	}
	for _, name := range []string{"PhyDamageAdd", "StiDamageAdd", "JujDamageAdd", "NegDamageAdd", "MasDamageAdd"} {
		if got := panel.Snapshot().Slot(name); got != 35 {
			t.Errorf("%s = %g, want 35（回调的结果）", name, got)
		}
	}
	if st := panel.Snapshot().Stats(); st.Deferred != 0 {
		t.Errorf("Deferred = %d, want 0", st.Deferred)
	}
}

// TestNeiGongValueExpressionRows 值表达式行：万影镜天副本内功的「影币增加伤害」
// （PhyDamageMul = ShmTempPoint$ × 0.001）——引用的不是自己所在的槽，开关打开即
// 求值；ShmTempPoint 为 0 时贡献 0，倍率槽仍是基值 1.0（白板给）。倍率槽是 f32，
// 不取整——同一层若另有「伤害提升 20%」的直加行（PhyDamageMul,0.2,0），叠加后
// 是 1.2。
func TestNeiGongValueExpressionRows(t *testing.T) {
	h := newRealNeiGongHost(t)
	meta, ok := h.cat.BookMetaOf("buff_wyjts2_009")
	if !ok {
		t.Skip("neigong.ini 没有万影镜天 buff_wyjts2_009（数据版本不同）")
	}
	row, ok := h.cat.VarPropRow(meta.StaticData, 6)
	if !ok {
		t.Skipf("buff_wyjts2_009 L6 档行查不到")
	}
	book := rolestate.NeiGongBook{ConfigID: "buff_wyjts2_009", StaticData: int(meta.StaticData), Level: 6,
		StrAdd: int(row.StrAdd), StaAdd: int(row.StaAdd), DexAdd: int(row.DexAdd), IngAdd: int(row.IngAdd), SpiAdd: int(row.SpiAdd)}
	st := testContext(t).State
	st.NeiGong = []rolestate.NeiGongBook{book}
	st.CurNeiGong = book.ConfigID
	sn := PanelOf(st, book).Snapshot()
	for _, name := range []string{"PhyDamageMul", "StiDamageMul", "JujDamageMul", "NegDamageMul", "MasDamageMul"} {
		if got := sn.Slot(name); got != 1 {
			t.Errorf("%s = %g, want 1（基值 1.0 ＋ ShmTempPoint 0 × 0.001）", name, got)
		}
	}
	// 没有滞留的延后行（33 行表达式全部求值）。
	if st := sn.Stats(); st.Deferred != 0 {
		t.Errorf("Deferred = %d, want 0", st.Deferred)
	}
}
