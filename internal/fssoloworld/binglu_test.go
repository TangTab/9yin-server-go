package fssoloworld

// binglu_test.go 兵录链单测：击杀累计按手持武器行记进度并升级、943 扩充
// 上限闸（等级须到上限 / 未知兵器 / 无扩充档）、GM list/set/max、运行期帧
// = 0x13 单行三列（整表帧的官服逐字节对拍在 entergen/binglurec_test.go）。

import (
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/bingludata"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// bingluFirstKillDesc 空手首杀后兵录行的 0x13 帧在 describeFrames 里的样子
// （unarmed 0→1 级：真表需求 1）。参考服形态的增量帧——官服击杀抓包无此帧；
// 击杀簇帧序锚（combat_flow_test / combatreact_test）显式带上它。
func bingluFirstKillDesc() string {
	rec := entergen.RecordBingLuRank
	return fmt.Sprintf("me:rec%d[0.0]=1 | me:rec%d[0.1]=0 | me:rec%d[0.2]=0", rec, rec, rec)
}

// installBingLuFixture 装一套小号配置：unarmed 0→1 需 1、1→2 需 2、基础
// 上限 2；blade 0→1 需 2、基础上限 1、可扩充 1→3；其余行无配置。
func installBingLuFixture(t *testing.T) *bingludata.Catalog {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, "share", "skill", "binglu")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"binglubaseinfo.ini":   "[unarmed]\nMaxLevel=2\n[blade]\nMaxLevel=1\n",
		"binglulevelinfo.ini":  "[unarmed]\nLevel=0,1,0\nLevel=1,2,5\nLevel=2,0,8\n[blade]\nLevel=0,2,0\nLevel=1,0,5\n",
		"bingluexpandinfo.ini": "[1]\nuse_faculty=1000\nnew_max_level=3\ncondition_id=42\n",
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	catalog, err := bingludata.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	bingluCatalogCache.mu.Lock()
	prevCatalog, prevLoaded := bingluCatalogCache.catalog, bingluCatalogCache.loaded
	bingluCatalogCache.catalog, bingluCatalogCache.loaded = catalog, true
	bingluCatalogCache.mu.Unlock()
	t.Cleanup(func() {
		bingluCatalogCache.mu.Lock()
		bingluCatalogCache.catalog, bingluCatalogCache.loaded = prevCatalog, prevLoaded
		bingluCatalogCache.mu.Unlock()
	})
	return catalog
}

// bingluGridFrames 已发帧里的 binglu_rank_rec 0x13 单行帧 → (行, 等级, 进度, 上限)。
func bingluGridFrames(frames [][]byte) [][4]int {
	var out [][4]int
	for _, f := range frames {
		if len(f) < 16+9 || f[0] != 0x13 || recordIndexOf(f) != entergen.RecordBingLuRank {
			continue
		}
		if binary.LittleEndian.Uint16(f[12:]) != 3 {
			continue
		}
		row := int(binary.LittleEndian.Uint16(f[14:]))
		cells := [4]int{row, 0, 0, 0}
		for i := 0; i < 3; i++ {
			pos := 16 + i*3
			cells[int(f[pos])+1] = int(binary.LittleEndian.Uint16(f[pos+1:]))
		}
		out = append(out, cells)
	}
	return out
}

// TestBingluKillProgressLevelsUp 徒手击杀记 unarmed 行：需求 1 → 一击升 1
// 级进度清零；再两击升 2 级；到上限后零动作零帧。
func TestBingluKillProgressLevelsUp(t *testing.T) {
	s, pl := newCustomTestServer(t)
	installBingLuFixture(t)
	steps := []rolestate.BingLuRow{
		{Level: 1}, {Level: 1, Fill: 1}, {Level: 2}, {Level: 2},
	}
	for i, want := range steps {
		sink := s.sinkFor(pl)
		// 前三击记进度（返回 true），第四击到上限零动作。
		if got := s.bingluKillProgress(pl, sink); got != (i < 3) {
			t.Fatalf("第 %d 击：bingluKillProgress = %t, want %t", i+1, got, i < 3)
		}
		if got := pl.roleState.BingLuRowAt(bingludata.RowUnarmed); got != want {
			t.Fatalf("第 %d 击后 unarmed = %+v, want %+v", i+1, got, want)
		}
		grids := bingluGridFrames(sinkFrames(sink))
		if i < 3 && (len(grids) != 1 || grids[0] != [4]int{bingludata.RowUnarmed, want.Level, want.Fill, 0}) {
			t.Fatalf("第 %d 击应发一张 0x13 三列帧（行/等级/进度/上限），得 %+v", i+1, grids)
		}
		if i == 3 && len(sinkFrames(sink)) != 0 {
			t.Fatalf("到上限后应零帧，得 %d 帧", len(sinkFrames(sink)))
		}
	}
}

func sinkFrames(sink *frameSink) [][]byte {
	out := make([][]byte, 0, len(sink.frames))
	for _, f := range sink.frames {
		out = append(out, f.data)
	}
	return out
}

// TestBingluKillProgressByWeapon 手持单刀（ItemType 101）击杀记 blade 行；
// 拆下武器回 unarmed；笛子（109）不记。
func TestBingluKillProgressByWeapon(t *testing.T) {
	s, pl := newCustomTestServer(t)
	installBingLuFixture(t)
	pl.roleState.Equips = []rolestate.EquipItem{{Slot: entergen.EquipSlotWeapon, ConfigID: "blade_x", ItemType: 101}}
	for i := 0; i < 3; i++ {
		s.bingluKillProgress(pl, s.sinkFor(pl))
	}
	// blade：需求 2 → 两击升 1 级（=上限）；第三击零动作。
	if got := pl.roleState.BingLuRowAt(bingludata.RowBlade); got != (rolestate.BingLuRow{Level: 1}) {
		t.Fatalf("blade = %+v, want level 1", got)
	}
	if got := pl.roleState.BingLuRowAt(bingludata.RowUnarmed); got != (rolestate.BingLuRow{}) {
		t.Fatalf("持武器时不应记 unarmed，得 %+v", got)
	}
	// 换笛子：无兵录。
	pl.roleState.Equips[0].ItemType = 109
	if s.bingluKillProgress(pl, s.sinkFor(pl)) {
		t.Fatal("笛子不应记兵录")
	}
	// 空手。
	pl.roleState.Equips = nil
	if !s.bingluKillProgress(pl, s.sinkFor(pl)) || pl.roleState.BingLuRowAt(bingludata.RowUnarmed).Level != 1 {
		t.Fatal("空手击杀应记 unarmed 并升到 1 级")
	}
}

// TestBingluExpandMaxLevel 943 子消息 0：等级未到上限拒、到上限后上限列
// 1→3、推 0x13；再扩（3 无档）拒；未知兵器 / 其它子消息零帧。
func TestBingluExpandMaxLevel(t *testing.T) {
	s, pl := newCustomTestServer(t)
	installBingLuFixture(t)
	frames := captureFrames(t)
	expand := func(values ...entergen.CustomInboundValue) {
		t.Helper()
		before := len(*frames)
		s.dispatchCustom(pl, customMsg(943, values...))
		if len(*frames) != before+1 {
			t.Fatalf("扩充应发一张 0x13，实发 %d 帧", len(*frames)-before)
		}
	}
	// 等级 0 < 上限 1：拒（零帧）。
	s.dispatchCustom(pl, customMsg(943, customInt(0), customStr(""), customStr("blade"), customInt(0)))
	if len(*frames) != 0 || pl.roleState.BingLuRowAt(bingludata.RowBlade) != (rolestate.BingLuRow{}) {
		t.Fatalf("未到上限的扩充应拒，frames=%d row=%+v", len(*frames), pl.roleState.BingLuRowAt(bingludata.RowBlade))
	}
	pl.roleState.SetBingLuRow(bingludata.RowBlade, rolestate.BingLuRow{Level: 1})
	expand(customInt(0), customStr(""), customStr("blade"), customInt(0))
	if got := pl.roleState.BingLuRowAt(bingludata.RowBlade); got != (rolestate.BingLuRow{Level: 1, Max: 3}) {
		t.Fatalf("扩充后 blade = %+v, want level 1 max 3", got)
	}
	if grids := bingluGridFrames(*frames); len(grids) != 1 || grids[0] != [4]int{bingludata.RowBlade, 1, 0, 3} {
		t.Fatalf("扩充帧 = %+v, want [1 1 0 3]", grids)
	}
	// 上限 3 无扩充档：拒。
	s.dispatchCustom(pl, customMsg(943, customInt(0), customStr(""), customStr("blade"), customInt(0)))
	// 未知兵器 / 笛子 / 子消息 1：零帧。
	for _, values := range [][]entergen.CustomInboundValue{
		{customInt(0), customStr(""), customStr("gloves"), customInt(0)},
		{customInt(0), customStr(""), customStr("ditze"), customInt(0)},
		{customInt(1), customStr("item_1"), customStr("blade"), customInt(1)},
	} {
		s.dispatchCustom(pl, customMsg(943, values...))
	}
	if got := len(*frames); got != 1 {
		t.Fatalf("拒绝 / 未接的 943 应零帧，累计 %d", got)
	}
	if got := pl.roleState.BingLuRowAt(bingludata.RowBlade); got.Max != 3 {
		t.Fatalf("被拒的扩充不应改档: %+v", got)
	}
}

// TestGmBingluCommand GM：list 读数、set 单行、max 单行/全部（笛子占位不动）、
// 非法目标报错。
func TestGmBingluCommand(t *testing.T) {
	_, pl, frames, gm := newGmDebugFixture(t)
	installBingLuFixture(t)
	if got := gm("binglu", "acct", "list"); !strings.Contains(got, "[1] blade     level=0 fill=0/2 max=1") ||
		!strings.Contains(got, "weapon itemtype=0 row=unarmed") {
		t.Fatalf("list 应答: %q", got)
	}
	before := len(*frames)
	got := gm("binglu", "acct", "set", "blade", "1", "0", "3")
	if !strings.Contains(got, "level=1 fill=0 max=3") || len(*frames) != before+1 {
		t.Fatalf("set blade: %q frames+%d", got, len(*frames)-before)
	}
	if grids := bingluGridFrames((*frames)[before:]); len(grids) != 1 || grids[0] != [4]int{1, 1, 0, 3} {
		t.Fatalf("set 帧 = %+v", grids)
	}
	before = len(*frames)
	got = gm("binglu", "acct", "set", "unarmed", "1", "1")
	if pl.roleState.BingLuRowAt(0) != (rolestate.BingLuRow{Level: 1, Fill: 1}) || len(*frames) != before+1 {
		t.Fatalf("set unarmed: %q row=%+v", got, pl.roleState.BingLuRowAt(0))
	}
	// max 单行：unarmed 等级=有效上限 2、进度清零。
	gm("binglu", "acct", "max", "0")
	if pl.roleState.BingLuRowAt(0) != (rolestate.BingLuRow{Level: 2}) {
		t.Fatalf("max unarmed: %+v", pl.roleState.BingLuRowAt(0))
	}
	// max 全部：有配置的行到上限；无配置行等级 0（有效上限 0）；笛子占位全零。
	got = gm("binglu", "acct", "max")
	if !strings.Contains(got, "[1] blade level=3") || !strings.Contains(got, "[0] unarmed level=2") {
		t.Fatalf("max 全部应答: %q", got)
	}
	if pl.roleState.BingLuRowAt(1) != (rolestate.BingLuRow{Level: 3, Max: 3}) || pl.roleState.BingLuRowAt(9) != (rolestate.BingLuRow{}) {
		t.Fatalf("max 全部后 blade=%+v ditze=%+v", pl.roleState.BingLuRowAt(1), pl.roleState.BingLuRowAt(9))
	}
	for _, bad := range []struct {
		args []string
		want string
	}{
		{[]string{"binglu", "acct", "set", "ditze", "1", "0"}, "未知兵器名"},
		{[]string{"binglu", "acct", "set", "gloves", "1", "0"}, "未知兵器名"},
		{[]string{"binglu", "acct", "set", "12", "1", "0"}, "不存在"},
		{[]string{"binglu", "acct", "set", "blade", "x", "0"}, "整数"},
		{[]string{"binglu", "acct", "set", "blade", "1", "0", "-1"}, "上限"},
		{[]string{"binglu", "acct", "max", "flute"}, "未知兵器名"},
		{[]string{"binglu", "acct", "frobnicate"}, "unknown action"},
	} {
		if got := gm(bad.args...); !strings.Contains(got, bad.want) {
			t.Fatalf("gm %s 应报「%s」，得 %q", strings.Join(bad.args, " "), bad.want, got)
		}
	}
	if pl.roleState.BingLuRowAt(bingludata.RowBlade) != (rolestate.BingLuRow{Level: 3, Max: 3}) {
		t.Fatalf("非法命令不应改档: %+v", pl.roleState.BingLuRowAt(bingludata.RowBlade))
	}
}
