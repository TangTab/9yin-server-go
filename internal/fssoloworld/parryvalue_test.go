package fssoloworld

// parryvalue_test.go 格挡值的闸门、持架消耗与耗尽松架（用户 2026-12-02 裁决；parryvalue.go）：
// 格挡值 ≤ 0 不能进入格挡；释放可移动的招式（NoLimit 技，用户 2026-12-14 裁决）不能举架
//（按压回执簇见 parry.go sendManualParryAckDuringCast）；战斗中持架每秒扣上限的 1%（小数
// 累积）、招架中不回复；非战斗持架不消耗也不回复；耗尽自动松架（松开簇），松开后回复照常。

import (
	"strings"
	"testing"
)

// setParryLive 生存态已建，给定逻辑态与格挡值（上限走新号回落 72）。
func setParryLive(pl *Player, logic, parry int) {
	st := &pl.combat
	st.mu.Lock()
	st.live.ready, st.live.logic, st.live.parry, st.live.parryCredit = true, logic, parry, 0
	st.mu.Unlock()
}

func setParrying(pl *Player, on bool) {
	pl.parryMu.Lock()
	pl.parrying = on
	pl.parryMu.Unlock()
}

func isParrying(pl *Player) bool {
	pl.parryMu.Lock()
	defer pl.parryMu.Unlock()
	return pl.parrying
}

func parryValues(frames [][]byte) []int {
	var out []int
	for _, props := range sentProps(frames) {
		if v, ok := props["ParryValue"]; ok {
			out = append(out, int(v))
		}
	}
	return out
}

func TestParryGateWhileCastingMovableSkill(t *testing.T) {
	s, pl, frames := newParryTestServer(t)
	setParryLive(pl, logicFighting, 72)
	st := &pl.combat
	st.mu.Lock()
	st.canNoLimit = true // 正在施放可移动技（受理簇 CurSkillCanNoLimit=1）
	st.mu.Unlock()
	sendM54(s, pl, 2, 0) // 按下（二值方言）
	// 官服方言（挑战包 tjj07 457.615–457.704）：承认按键但不举架——ParryValue →
	// ParryRatio → ParryValue → InManualParry=1 四帧；不置 InParry、不挂 BuffInParry。
	if names := frameNames(*frames); strings.Join(names, ",") != "ParryValue,ParryRatio,ParryValue,InManualParry" {
		t.Fatalf("施放中按压应答帧序 %v", names)
	}
	if isParrying(pl) {
		t.Fatal("施放可移动技时按下不该举架")
	}
	// 长按重发（回执位已置）：零应答（官服对 458.564 起的重发同样零帧）。
	*frames = nil
	sendM54(s, pl, 2, 0)
	if len(*frames) != 0 {
		t.Fatalf("长按重发应零帧：帧 %d", len(*frames))
	}
	// 施放中松开：单帧 InManualParry=0（未举架，无松开簇）。
	sendM54(s, pl, 2, 1)
	if names := frameNames(*frames); strings.Join(names, ",") != "InManualParry" {
		t.Fatalf("施放中松开应单帧 InManualParry=0，得 %v", names)
	}
	// 再次按压：回执位已清，重新回四帧。
	*frames = nil
	sendM54(s, pl, 2, 0)
	if names := frameNames(*frames); len(names) != 4 || names[3] != "InManualParry" {
		t.Fatalf("回执位清后按压应重新回四帧，得 %v", names)
	}
	// 收招簇复位（takeCanNoLimit；breakFlow 打断同路）之后，长按重发的下一次按压照常举架（战斗簇 7 帧）。
	*frames = nil
	st.mu.Lock()
	st.takeCanNoLimit()
	st.mu.Unlock()
	sendM54(s, pl, 2, 0)
	if len(*frames) != 7 || !isParrying(pl) {
		t.Fatalf("收招后应能进入格挡：帧 %d（要 7）, parrying=%t", len(*frames), isParrying(pl))
	}
	// 格挡值耗尽＋施放中按压：照旧零帧（值闸方言不因施放改变）。
	sendM54(s, pl, 2, 1) // 先真路松架（七帧松开簇，清回执位）
	*frames = nil
	st.mu.Lock()
	st.canNoLimit, st.live.parry = true, 0
	st.mu.Unlock()
	sendM54(s, pl, 2, 0)
	if len(*frames) != 0 || isParrying(pl) {
		t.Fatalf("施放中且格挡值 0 应零帧：帧 %d, parrying=%t", len(*frames), isParrying(pl))
	}
}

// frameNames 逐属性单帧簇的帧名序列（每帧一个属性；sendParryProp 方言）。
func frameNames(frames [][]byte) []string {
	var out []string
	for _, props := range sentProps(frames) {
		for name := range props {
			out = append(out, name)
		}
	}
	return out
}

func TestParryGateOnEmptyValue(t *testing.T) {
	s, pl, frames := newParryTestServer(t)
	setParryLive(pl, logicFighting, 0)
	sendM54(s, pl, 2, 0) // 按下（二值方言）
	if len(*frames) != 0 || isParrying(pl) {
		t.Fatalf("格挡值 0 不该进入格挡：帧 %d, parrying=%t", len(*frames), isParrying(pl))
	}
	// 格挡值回到 0 以上：长按期间客户端重发的下一次按压照常受理（战斗簇 7 帧）。
	st := &pl.combat
	st.mu.Lock()
	st.live.parry = 1
	st.mu.Unlock()
	sendM54(s, pl, 2, 0)
	if len(*frames) != 7 || !isParrying(pl) {
		t.Fatalf("格挡值 1 应能进入格挡：帧 %d（要 7）, parrying=%t", len(*frames), isParrying(pl))
	}
	// 松开不受闸门影响（已在架中、值耗尽也要能松）。
	*frames = nil
	st.mu.Lock()
	st.live.parry = 0
	st.mu.Unlock()
	sendM54(s, pl, 2, 1)
	if isParrying(pl) || len(*frames) == 0 {
		t.Fatalf("松开应出松开簇并清格挡态：帧 %d, parrying=%t", len(*frames), isParrying(pl))
	}
}

func TestParryDrainWhileHoldingInCombat(t *testing.T) {
	s, pl, frames := newParryTestServer(t)
	setParryLive(pl, logicFighting, 72)
	setParrying(pl, true)
	// 每拍 72 × 1% = 0.72：第一拍不满 1 点不出帧，之后累计到整点才扣。
	var got []int
	for i := 0; i < 8; i++ {
		*frames = nil
		if drain := s.parryDrain(pl); len(drain) > 0 {
			got = append(got, parryValues(drain)...)
			if n := len(sentProps(drain)); n != 2 {
				t.Fatalf("第 %d 拍应出 ParryRatio / ParryValue 两帧, got %d", i+1, n)
			}
		}
		if regen := s.parryRegen(pl); len(regen) != 0 {
			t.Fatalf("招架中不该回复格挡值: %v", regen)
		}
	}
	want := []int{71, 70, 69, 68, 67}
	if len(got) != len(want) {
		t.Fatalf("8 拍推出的格挡值 = %v, want %v", got, want)
	}
	for i, v := range got {
		if v != want[i] {
			t.Fatalf("8 拍推出的格挡值 = %v, want %v", got, want)
		}
	}
	// 脱架：不消耗，回复照常（+1/s）。
	setParrying(pl, false)
	*frames = nil
	if drain := s.parryDrain(pl); len(drain) != 0 {
		t.Fatalf("脱架后不该消耗: %v", drain)
	}
	if regen := s.parryRegen(pl); len(regen) == 0 || parryValues(regen)[0] != 68 {
		t.Fatalf("脱架后应回复到 68: %v", parryValues(regen))
	}
	// 非战斗持架：不消耗也不回复。
	setParryLive(pl, logicNormal, 50)
	setParrying(pl, true)
	if drain, regen := s.parryDrain(pl), s.parryRegen(pl); len(drain) != 0 || len(regen) != 0 {
		t.Fatalf("非战斗持架不该消耗也不该回复: %v %v", drain, regen)
	}
	st := &pl.combat
	st.mu.Lock()
	value := st.live.parry
	st.mu.Unlock()
	if value != 50 {
		t.Fatalf("非战斗持架后格挡值 = %d, want 50", value)
	}
}

func TestParryExhaustedAutoRelease(t *testing.T) {
	s, pl, frames := newParryTestServer(t)
	setParryLive(pl, logicFighting, 2)
	setParrying(pl, true)
	var got []int
	for i := 0; i < 6; i++ {
		*frames = nil
		got = append(got, parryValues(s.parryDrain(pl))...)
	}
	if len(got) != 2 || got[0] != 1 || got[1] != 0 {
		t.Fatalf("格挡值 2 应依次推出 1、0 后停住: %v", got)
	}
	for i := 0; i < 3; i++ {
		if drain := s.parryDrain(pl); len(drain) != 0 {
			t.Fatalf("耗尽后不该再出帧: %v", drain)
		}
	}
	// 耗尽自动松架（用户 2026-12-02 裁决）：官服松开簇——m169(1) 在簇首，InParry 清零、
	// 减速族与 ParryUpSpeedAdd 回面板现值、InManualParry 清零。这里的架位是直设的（没经
	// 按压登记槽）→ 6 帧，不带 BufferInfoN 槽串帧。
	*frames = nil
	if !s.releaseParryIfExhausted(pl) || isParrying(pl) {
		t.Fatalf("格挡值耗尽应自动松架: parrying=%t", isParrying(pl))
	}
	if ops := opOf(*frames); len(ops) != 6 || ops[0] != 0x1E {
		t.Fatalf("松开簇应 6 帧且 m169 在簇首: ops=% x", ops)
	}
	cleared := map[string]float64{}
	for _, props := range sentProps(*frames) {
		for name, v := range props {
			cleared[name] = v
		}
	}
	for _, name := range []string{"InParry", "ParryUpSpeedAdd", "InManualParry"} {
		if v, ok := cleared[name]; !ok || v != 0 {
			t.Fatalf("松开簇应把 %s 清零, got %v（全部 %v）", name, v, cleared)
		}
	}
	if v := cleared["MoveSpeed"]; !nearF(v, 3.9) { // f32 槽
		t.Fatalf("松开簇应把 MoveSpeed 回到 3.9, got %v", v)
	}
	// 不重复松：零帧。
	*frames = nil
	if s.releaseParryIfExhausted(pl) || len(*frames) != 0 {
		t.Fatalf("已松架不该再发帧: %d", len(*frames))
	}
	// 松开后：不消耗，回复照常（0 → 1）。
	*frames = nil
	if drain := s.parryDrain(pl); len(drain) != 0 {
		t.Fatalf("松架后不该消耗: %v", drain)
	}
	if regen := s.parryRegen(pl); len(regen) == 0 || parryValues(regen)[0] != 1 {
		t.Fatalf("松架后格挡值应从 0 回复到 1: %v", parryValues(regen))
	}
	// 兜底：格挡值 0 却还在架中（比如被挡的一击打到 0、当拍没来得及松）→ 再调也松。
	setParryLive(pl, logicFighting, 0)
	setParrying(pl, true)
	*frames = nil
	if !s.releaseParryIfExhausted(pl) || len(*frames) != 6 || isParrying(pl) {
		t.Fatalf("格挡值 0 的架应被兜底松开: frames=%d parrying=%t", len(*frames), isParrying(pl))
	}
	// 格挡值 > 0 不松；没在架中不动作。
	setParryLive(pl, logicFighting, 5)
	setParrying(pl, true)
	*frames = nil
	if s.releaseParryIfExhausted(pl) || len(*frames) != 0 || !isParrying(pl) {
		t.Fatalf("格挡值 5 不该松架: frames=%d parrying=%t", len(*frames), isParrying(pl))
	}
	setParrying(pl, false)
	if s.releaseParryIfExhausted(pl) {
		t.Fatal("没在架中不该报松架")
	}
	// 非战斗上下文耗尽（值 0 还在架中）：松开簇与战斗同形（6 帧，无槽串）。
	setParryLive(pl, logicNormal, 0)
	setParrying(pl, true)
	*frames = nil
	if !s.releaseParryIfExhausted(pl) || len(*frames) != 6 || isParrying(pl) {
		t.Fatalf("非战斗耗尽应松架（6 帧）: frames=%d parrying=%t", len(*frames), isParrying(pl))
	}
}
