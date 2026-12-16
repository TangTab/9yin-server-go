package fssoloworld

// equipbuff_test.go 装备 buff 对账（equipbuff.go）：穿齐真挂、脱开摘、登录静默挂且不存档、
// 清除标志不摘、混品级也凑；生存态上限跟面板（登录建在挂完之后、穿脱挂 / 摘后同步）。真实
// share 树（套装 10004：5 品 6 件 → eqp_blink_2c，招架上限 +1000，静态号 7237＝0x1C45；
// 套装 10003：7 品 3 件 → eqp_zzcf_000，气血上限 +900）。

import (
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/equipdata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// equipSetMembers 套装 set 某品级的成员（ConfigID 序）。
func equipSetMembers(set string, grade int) []equipdata.Item {
	var out []equipdata.Item
	equipCatalogCached.Each(func(item equipdata.Item) bool {
		if item.TaozhuangID == set && item.Grade() == grade {
			out = append(out, item)
		}
		return true
	})
	sort.Slice(out, func(i, j int) bool { return out[i].ConfigID < out[j].ConfigID })
	return out
}

// equipWorn 把几件穿在身上（槽位随手给）。
func equipWorn(pl *Player, items []equipdata.Item) {
	pl.roleState.Equips = nil
	for i, it := range items {
		pl.roleState.Equips = append(pl.roleState.Equips, rolestate.EquipItem{Slot: 20 + i, ConfigID: it.ConfigID})
	}
}

// equipBuffOn 身上有没有这个 buff（战斗列表）。
func equipBuffOn(s *Server, pl *Player, id string) bool {
	for _, b := range s.buffsOf(playerHandle(pl)) {
		if b.id == id {
			return true
		}
	}
	return false
}

// equipVitals 生存态当前血、血上限与面板血上限（生存态要跟面板一致）。
func equipVitals(pl *Player) (hp, liveMax, panelMax int) {
	pl.combat.mu.Lock()
	hp, liveMax = pl.combat.live.hp, pl.combat.live.maxHP
	pl.combat.mu.Unlock()
	return hp, liveMax, int(entergen.DerivedMaxHP(pl.roleState, derefBookOrZero(runningBookOf(&pl.roleState))))
}

// TestEquipBuffsSync 穿齐 6 件：属性位 → 槽串 → m169 挂；再对账不重挂；脱到 5 件：m169 摘 →
// 槽串清空 → 属性位重推；清除标志不摘它；5 件 5 品＋1 件 6 品也凑 5 品档；凑齐带气血上限
// 的那套后生存态上限跟上。
func TestEquipBuffsSync(t *testing.T) {
	f := equipFixture(t)
	s, pl := f.s, f.pl
	five, six := equipSetMembers("10004", 5), equipSetMembers("10004", 6)
	if len(five) < 6 || len(six) < 1 {
		t.Skipf("套装 10004 的 5 品件不足 6 件或没有 6 品件（%d / %d）", len(five), len(six))
	}
	text := func() string { return strings.Join(buffText(f), " | ") }

	equipWorn(pl, five[:5])
	s.syncEquipBuffs(pl, true)
	text()
	if equipBuffOn(s, pl, "eqp_blink_2c") {
		t.Fatal("5 件没凑够，身上不该有 eqp_blink_2c")
	}
	equipWorn(pl, five[:6])
	s.syncEquipBuffs(pl, true)
	got := text()
	for _, want := range []string{"me:MaxParryAdd=1000", "=1C45,1,1,1,", "m169(i:0,s:eqp_blink_2c,me,me,"} {
		if !strings.Contains(got, want) {
			t.Errorf("凑齐应推 %q: %v", want, got)
		}
	}
	for _, ab := range pl.roleState.Buffs {
		if ab.ConfigID == "eqp_blink_2c" && (ab.Persistent || ab.Slot == 0) {
			t.Errorf("装备 buff 该占槽、不该跨登录保留: %+v", ab)
		}
	}
	// 清除标志（脱战 / 离场 / 重伤）不摘装备 buff。
	buffText(f)
	s.detachPlayerBuffsWhere(pl, func(combatBuff) bool { return true })
	if !equipBuffOn(s, pl, "eqp_blink_2c") {
		t.Fatal("清除标志不该摘装备 buff")
	}
	// 幂等：再对账不重挂、不发帧。
	s.syncEquipBuffs(pl, true)
	if got := text(); strings.Contains(got, "eqp_blink_2c") {
		t.Errorf("已挂着的不该重挂: %v", got)
	}
	// 脱到 5 件：摘除簇。
	equipWorn(pl, five[:5])
	s.syncEquipBuffs(pl, true)
	got = text()
	for _, want := range []string{"m169(i:1,s:eqp_blink_2c,me,me,", "me:MaxParryAdd=0"} {
		if !strings.Contains(got, want) {
			t.Errorf("脱一件应推 %q: %v", want, got)
		}
	}
	if equipBuffOn(s, pl, "eqp_blink_2c") {
		t.Error("脱一件后身上不该再有 eqp_blink_2c")
	}
	// 混品级：5 件 5 品＋1 件 6 品，不低于 5 品的够 6 件 → 5 品档。
	equipWorn(pl, append(append([]equipdata.Item{}, five[:5]...), six[0]))
	s.syncEquipBuffs(pl, true)
	text()
	if !equipBuffOn(s, pl, "eqp_blink_2c") {
		t.Error("5 件 5 品＋1 件 6 品应凑 5 品档")
	}
	// 凑齐带气血上限的那套（玉 10003 三件 +900）：挂 / 摘簇发完，生存态上限跟上并推血蓝帧。
	jade := equipSetMembers("10003", 7)
	if len(jade) < 3 {
		t.Skipf("套装 10003 的 7 品件不足 3 件（%d）", len(jade))
	}
	_, before, _ := equipVitals(pl)
	equipWorn(pl, jade[:3])
	buffText(f)
	s.pushEquipPanel(pl)
	got = text()
	if hp, live, panel := equipVitals(pl); live != panel || live <= before || hp > live {
		t.Errorf("穿齐后生存态上限应为面板值 %d（此前 %d）：当前血 %d 上限 %d", panel, before, hp, live)
	}
	if !strings.Contains(got, "me:HPRatio=") {
		t.Errorf("上限变了应推血蓝帧: %v", got)
	}
}

// TestEquipBuffsLogin 进场：登录对账静默挂上（enter.go），进场帧整推里带它的槽串与属性位；
// 生存态建在挂完之后（血上限含套装那部分、存档 0＝满值）；存档保留集里没有它（重登按装备重算）。
func TestEquipBuffsLogin(t *testing.T) {
	s, pl := newCustomTestServer(t)
	frames := captureFrames(t)
	s.equipCatalogOf()
	five, jade := equipSetMembers("10004", 5), equipSetMembers("10003", 7)
	if len(five) < 6 || len(jade) < 3 {
		t.Skipf("套装 10004 的 5 品件不足 6 件或套装 10003 的 7 品件不足 3 件（%d / %d）", len(five), len(jade))
	}
	pl.roleState.CurHP = 0 // 存档 0＝未持久化按满值
	equipWorn(pl, append(append([]equipdata.Item{}, five[:6]...), jade[:3]...))
	if !s.storeLoadEnter(0, storeEnterPayload(pl)) {
		t.Fatal("storeLoadEnter rejected")
	}
	me := pl.wireIdent().orFixed()
	text := strings.Join(framesText(func(obj, own uint32) string {
		if obj == me.objectID && own == me.ownerID {
			return "me"
		}
		return ""
	}, *frames), " | ")
	// 槽串在 0x0D 里、属性位在进场帧里；登录 m169（两值方言）跟别的跨登录 buff 一样排在
	// ClientReady 之后的就绪段（LoginBuffFrames 读同一份 State.Buffs），这里不走到那一步。
	for _, want := range []string{"1C45,", "me:MaxParryAdd=1000"} {
		if !strings.Contains(text, want) {
			t.Errorf("进场帧应带 %q", want)
		}
	}
	if !equipBuffOn(s, pl, "eqp_blink_2c") || !equipBuffOn(s, pl, "eqp_zzcf_000") {
		t.Error("进场后身上应有 eqp_blink_2c / eqp_zzcf_000")
	}
	// 生存态建在套装 buff 挂完之后：上限＝面板值（含 +900），当前血按存档口径取满。
	// （订正前建在挂之前：上限 97、进场帧 HP=97、血条 9%。）
	hp, live, panel := equipVitals(pl)
	if panel < 900 || live != panel || hp != panel {
		t.Errorf("登录血上限 / 当前血应为 %d：上限 %d 当前 %d", panel, live, hp)
	}
	if !strings.Contains(text, "me:HP="+strconv.Itoa(panel)) {
		t.Errorf("进场帧当前血应为 %d", panel)
	}
	for _, ab := range persistedBuffs(pl.roleState.Buffs, time.Now()) {
		if ab.ConfigID == "eqp_blink_2c" || ab.ConfigID == "eqp_zzcf_000" {
			t.Error("装备 buff 不该进存档保留集")
		}
	}
}
