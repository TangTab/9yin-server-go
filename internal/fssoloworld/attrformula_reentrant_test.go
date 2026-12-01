package fssoloworld

// attrformula_reentrant_test.go 属性公式行（mode 2）的求值在宿主回调里不自锁。
//
// 2026-12-01 全量验证出的死锁：脚本持 VM 锁 → nx_query_property → playerObject.Query
// → playerPanel 缓存冷 → CombatPanel → PanelOf → 公式行 → EvalFormula 再向 VM 加锁
// （锁不可重入）→ 同协程自锁；持锁的是事件循环，整服挂死。proppack 里带公式行的包
// 124 个、玩家可达 102 个（buff 两层），所以这不是只存在于夹具里的路径。
// 修法：公式行改在独立的求值引擎上算（script.NewEvalEngine，自己的 Lua 状态与锁）。
//
// 探针在脚本里走两条回到宿主的路：查面板位（重建面板缓存）、写 HP（生存态未建时
// 经 DerivedMaxHP 取面板）。两条都会触发带公式行的面板重算。

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/modifypack"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
	"github.com/lizhanyin/9yin-server-go/internal/script"
)

func TestAttrFormulaEvalInsideHostCallback(t *testing.T) {
	s, pl := newCustomTestServer(t)
	resetNeiGongCatalog()
	t.Cleanup(resetNeiGongCatalog)
	if !s.storeLoadEnter(0, storeEnterPayload(pl)) {
		t.Fatal("storeLoadEnter rejected")
	}
	lua := s.combatLua()
	if lua.skills == nil || !lua.attrEngine.Enabled() {
		t.Skip("数据根没有技能公式产物（公式引擎不可用）")
	}
	if len(lua.skills.DamageCalculate(30060)) == 0 {
		t.Skip("技能公式产物没有 damage_calculate 30060")
	}
	if !entergen.Registered().FormulaEval {
		t.Skip("公式行求值回调未登记")
	}
	if lua.attrEngine == lua.engine {
		t.Fatal("公式行求值必须用独立的引擎：建在宿主 VM 上的引擎从回调里调到会自锁")
	}

	// 夹具包 90001：一条 mode 2 公式行（damage_calculate 30060 → formula 1039 →
	// 常数 35，K25 的对位口径）挂在一件已穿装备上。
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "share", "modifypack"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "share", "modifypack", "proppack.ini"),
		[]byte("[90001]\nr=,MeleePowerAdd,30060,2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	packs, err := modifypack.Load(root, modifypack.Prop)
	if err != nil {
		t.Fatal(err)
	}
	prevSet := modifypack.Default()
	t.Cleanup(func() { modifypack.SetDefault(prevSet) })
	modifypack.SetDefault(packs)
	book := derefBookOrZero(runningBookOf(&pl.roleState))
	base := entergen.PanelOf(pl.roleState, book).Snapshot().Slot("MeleePowerAdd")
	pl.roleState.Equips = append(pl.roleState.Equips, rolestate.EquipItem{Slot: 3, ConfigID: "zz_formula", Props: []string{"90001"}})

	// Go 侧（不持 VM 锁）：公式行照常求值。
	sn := entergen.PanelOf(pl.roleState, book).Snapshot()
	if got, st := sn.Slot("MeleePowerAdd"), sn.Stats(); got != base+35 || st.Deferred != 0 {
		t.Fatalf("Go 侧 MeleePowerAdd = %g（基线 %g），Deferred = %d；要 %g / 0", got, base, st.Deferred, base+35)
	}
	want := base + 35

	// 脚本侧：探针正持 VM 锁，经两条路回到宿主触发面板重算。
	if err := lua.vm.RunFileSource("attrformula_reentrant_probe", `function probe(self)
	local v = nx_query_property(self, "MeleePowerAdd")
	nx_set_property(self, "HP", 50)
	return v
end`); err != nil {
		t.Fatal(err)
	}
	pl.panel = nil // 面板缓存冷：查面板位要重建
	st := &pl.combat
	st.mu.Lock()
	st.live.ready = false // 生存态未建：写 HP 要经 DerivedMaxHP 取面板
	st.mu.Unlock()

	done := make(chan []script.Value, 1)
	go func() {
		out, _, _ := lua.vm.Call("attrformula_reentrant_probe", "probe", script.Ref(playerHandle(pl)))
		done <- out
	}()
	select {
	case out := <-done:
		if len(out) != 1 || out[0].Number() != want {
			t.Errorf("脚本里查到的 MeleePowerAdd = %v，要 %g（与 Go 侧同一份面板）", out, want)
		}
		if pl.panel == nil {
			t.Errorf("查询后面板缓存应已重建")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("宿主回调里的面板重算 10 秒未返回：公式行求值向已持有的 VM 锁再加锁（自锁）")
	}
}
