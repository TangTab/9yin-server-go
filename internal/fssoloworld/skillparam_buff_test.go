package fssoloworld

// skillparam_buff_test.go buff 来源的技能参数包（buff_new / buff_varprop 两层的 @SkillModifyPackRec）进出招
// 结算与技能行参数下发——同一个 buff 两层同指一个包按包号去重（客户端树 72 个两层都带包的 buff 里
// 70 个如此）；不同 buff 各算各的。

import (
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/buffdata"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// installBuffCatalog buff 目录夹具（share/skill 三张表的散文件），直接写进进程级缓存、测试结束还原。
func installBuffCatalog(t *testing.T, files map[string]string) {
	t.Helper()
	root := t.TempDir()
	for name, body := range files {
		path := filepath.Join(root, "share", "skill", name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	catalog, err := buffdata.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	buffCatalogMu.Lock()
	prevTried, prevCached := buffCatalogTried, buffCatalogCached
	buffCatalogTried, buffCatalogCached = strings.Join(skillDataRoots(), "\x00"), catalog
	buffCatalogMu.Unlock()
	t.Cleanup(func() {
		buffCatalogMu.Lock()
		buffCatalogTried, buffCatalogCached = prevTried, prevCached
		buffCatalogMu.Unlock()
	})
}

// TestBuffSkillPacksFeedSettlement 招式威力行挂在 buff 上：身上有这个 buff 时出招吃 +25%，技能行参数
// 面＝1.25；两层同指 91005 只算一份；摘掉后参数回基值。
func TestBuffSkillPacksFeedSettlement(t *testing.T) {
	f := newCombatFixture(t, 1, map[string]string{"PhysicsShieldBase": "5000", "MaxLife": "100000"})
	s, pl := f.s, f.pl
	def, _, _ := f.hookCast(t, `skill\none`)
	installSkillPacks(t, s, "[91005]\nr="+def.ID+",PhyDamageMul,0.25,0\n")
	installBuffCatalog(t, map[string]string{
		"buff_new.ini": "[buf_x]\nStaticData=7\n@SkillModifyPackRec=91005\n" +
			"[buf_y]\nStaticData=8\n@SkillModifyPackRec=91005\n",
		"buff_static.ini": "[7]\nMinVarPropNo=701\nMaxVarPropNo=702\n[8]\nMinVarPropNo=801\nMaxVarPropNo=801\n",
		"buff_varprop.ini": "[701]\nLevel=1\n@SkillModifyPackRec=91005\n" +
			"[702]\nLevel=2\n@SkillModifyPackRec=91005\n" +
			"[801]\nLevel=1\n@SkillModifyPackRec=91005\n",
	})
	pl.roleState.Skills = skillRows(def.ID)
	pl.roleState.Str = 300
	pl.panel = nil
	s.markSkillParamsSynced(pl)

	hit := func() float64 {
		t.Helper()
		def, cast, seq := f.hookCast(t, `skill\none`)
		pl.panel = nil
		s.resolveSkillHit(pl, def, cast, hitPlan{times: []time.Duration{0}, hurt: 1}, 1, seq)
		for _, item := range combatText(s, pl, f.monster, f.take()) {
			if m := hitDamageRe.FindStringSubmatch(item); m != nil {
				dmg, _ := strconv.ParseFloat(m[1], 64)
				return dmg
			}
		}
		t.Fatalf("没有伤害帧")
		return 0
	}
	red := 1 - curveReduction(5000)
	if got := hit(); got != math.Floor(35*red+1e-9) {
		t.Fatalf("没有 buff：伤害 = %g, want %g", got, math.Floor(35*red+1e-9))
	}
	pl.roleState.Buffs = []rolestate.ActiveBuff{{ConfigID: "buf_x", Level: 2}}
	sameParams(t, s.skillParamValues(&pl.roleState), []entergen.SkillParam{{Row: 1, Param: "PhyDamageMul", Value: 1.25}})
	if got, want := hit(), math.Floor(35*1.25*red+1e-9); got != want {
		t.Errorf("有 buff：伤害 = %g, want %g（+25%% 只算一份）", got, want)
	}
	// 两个不同的 buff 同指一个包：各算一份（不同来源累加，与装备按引用次数同理）。
	pl.roleState.Buffs = []rolestate.ActiveBuff{{ConfigID: "buf_x", Level: 2}, {ConfigID: "buf_y", Level: 1}}
	sameParams(t, s.skillParamValues(&pl.roleState), []entergen.SkillParam{{Row: 1, Param: "PhyDamageMul", Value: 1.5}})
	if got, want := hit(), math.Floor(35*1.5*red+1e-9); got != want {
		t.Errorf("两个 buff：伤害 = %g, want %g", got, want)
	}
	// 挂 buff 的差分：倍率 1 → 1.25；摘掉：复位 1。
	pl.roleState.Buffs = nil
	s.markSkillParamsSynced(pl)
	pl.roleState.Buffs = []rolestate.ActiveBuff{{ConfigID: "buf_x", Level: 1}}
	want, _ := entergen.SkillParamFrames([]entergen.SkillParam{{Row: 1, Param: "PhyDamageMul", Value: 1.25}})
	if got := s.skillParamDeltaFrames(pl); len(got) != 1 || string(got[0]) != string(want[0]) {
		t.Errorf("挂 buff 后的差分 = % x, want % x", got, want[0])
	}
	pl.roleState.Buffs = nil
	want, _ = entergen.SkillParamFrames([]entergen.SkillParam{{Row: 1, Param: "PhyDamageMul", Value: 1}})
	if got := s.skillParamDeltaFrames(pl); len(got) != 1 || string(got[0]) != string(want[0]) {
		t.Errorf("摘 buff 后的差分 = % x, want % x（复位）", got, want[0])
	}
	// 目录里没有的 buff 不给参数。
	pl.roleState.Buffs = []rolestate.ActiveBuff{{ConfigID: "buf_unknown", Level: 1}}
	sameParams(t, s.skillParamValues(&pl.roleState), nil)
}
