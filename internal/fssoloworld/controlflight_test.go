package fssoloworld

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

// 2026-12-15 订正「第 2 拍拉向自身提前落地」：受控位移的落定不早于记录的滞空时间（control.go knockMS，
// 拉进 / 击退带 4 / 8 是 1 秒 + 200ms，原先按 MoveMS 850 / 500ms 落定）。落定晚了之后，载体到期到落定
// 之间受击者还在半空——NPC 的决策、AI 玩家的导航与出招都停到落定（这一份用例）。

// knockRecordRe 受控帧簇里那条位移记录（速度 2、标志 0x2602；击退 / 拉进产物行的形）在用例文本里的样子。
var knockRecordRe = regexp.MustCompile(`alldest\((?:npc|bot|a),(-?[\d.]+),(-?[\d.]+),(-?[\d.]+),o=(-?[\d.]+),spd=2\.0,m2=([\d.]+),m3=([\d.]+),f=0x2602\)`)

// knockRecordText got 里那条位移记录，连同它到点的那条停止记录（只差速度、标志两个字段；stopFlag 是
// 这个受击者到点记录的标志——NPC 0x0、AI 玩家 0xa）与终点（x / y / z）。没有记录返回空串。
func knockRecordText(got, stopFlag string) (record, settle string, dest [4]float64) {
	m := knockRecordRe.FindStringSubmatch(got)
	if m == nil {
		return "", "", [4]float64{}
	}
	record = m[0]
	settle = strings.NewReplacer("spd=2.0", "spd=0.0", "f=0x2602", "f="+stopFlag).Replace(record)
	for i, v := range m[1:4] {
		dest[i], _ = strconv.ParseFloat(v, 64)
	}
	return record, settle, dest
}

// 追击中的 NPC 被击退（载体 500ms、记录滞空 1 秒）：载体到期到落定（滞空 + 200ms）之间决策停着——
// 到期接回的 npcThink、追击节拍的 npcThink 一到就返回，不追、不出招、服务端位置不动；落定才接着追。
// 原先落定按 MoveMS 与载体同刻（500ms）；落定改到滞空之后，这条决策不跟着停的话，载体一到期它就从
// 原地（服务端位置还没落）接着追，到点又被拉回记录终点——而客户端照记录演的弧线要到 1 秒才落地。
func TestControlNpcHeldWhileKnockInFlight(t *testing.T) {
	f := newCombatFixture(t, 1, map[string]string{"MaxLife": "900000"})
	fullHitEffects(t)
	if chase := startChase(t, f); !strings.Contains(chase, "npc:State=run") {
		t.Fatalf("前提，NPC 应进入追击: %s", chase)
	}
	got := strings.Join(hitOne(t, f, "CS_jh_dldm07", 1, 1), " | ")
	record, settle, dest := knockRecordText(got, "0x0")
	if record == "" {
		t.Fatalf("击退应有位移记录: %s", from(got, "me:MaxHits=1"))
	}
	start := f.npcPos()
	held := func(at string, quiet []string) {
		t.Helper()
		if len(quiet) != 0 {
			t.Fatalf("%s：受控位移在途不该有帧: %v", at, quiet)
		}
		f.s.npcThink(f.monster)
		if extra := combatText(f.s, f.pl, f.monster, f.take()); len(extra) != 0 {
			t.Fatalf("%s：受控位移在途，决策应停着（不追、不出招）: %v", at, extra)
		}
		if pos := f.npcPos(); pos != start {
			t.Fatalf("%s：在途服务端位置不该动: %v → %v", at, start, pos)
		}
	}
	// 追击节拍的定时器在载体期限内照常到：什么都不做。
	held("载体在身（400ms）", f.pump(400*time.Millisecond))
	// 载体到期（500ms）：摘载体、复位成跑（它受控前在追击）。落定之前决策仍停着。
	end := strings.Join(f.pump(150*time.Millisecond), " | ")
	if tail := from(end, "m169(i:1,s:buf_CantMove,"); !strings.Contains(tail, ") | npc:State=run") {
		t.Fatalf("载体到期应摘载体并复位成跑: %s", end)
	}
	held("载体已到期、落定之前（550ms）", nil)
	// 到期接回的决策（600ms 后）到了也停着。
	held("载体已到期、落定之前（1150ms）", f.pump(600*time.Millisecond))
	// 到点（1200ms）：一条停止记录（位置、朝向同移动记录），服务端位置落在终点。
	if got := strings.Join(f.pump(50*time.Millisecond), " | "); got != settle {
		t.Fatalf("到点应是一条停止记录:\n got: %s\nwant: %s", got, settle)
	}
	if pos := f.npcPos(); math.Abs(pos[0]-dest[0]) > 0.001 || math.Abs(pos[2]-dest[2]) > 0.001 {
		t.Fatalf("到点后服务端位置应落在记录终点 %v: %v", dest, pos)
	}
	// 落定后决策接回：反应 0.6 秒后不用人催，自己朝玩家追一步（追击节拍的循环在途时停掉过）。
	landed := f.npcPos()
	resumed := strings.Join(f.pump(700*time.Millisecond), " | ")
	if !strings.Contains(resumed, "alldest(npc,") || f.npcPos() == landed {
		t.Fatalf("落定后决策应接回（朝玩家追一步）: %s", resumed)
	}
}

// 同一段在途里客户端上报了落点（C2S m914；女号包拉进之后 0.8～1.1 秒上报）：以它为准、回停止记录对，
// 决策当即接回——载体已到期、到期接回的那次决策也到过了，之后接回全靠它；到点不再落服务端算的终点。
func TestControlNpcAdoptInFlightResumes(t *testing.T) {
	f := newCombatFixture(t, 1, map[string]string{"MaxLife": "900000"})
	fullHitEffects(t)
	startChase(t, f)
	// 直接调落控入口，不经 hitOne：它给出招人留着在途的招，m914 进来会被当成那一招收尾、另给 NPC 排一次
	// 还手决策——认下落点自己那次接回就看不出来。
	sink := f.s.sinkFor(f.pl)
	sink.subject(f.monster)
	f.s.applyHitControl(sink, npcVictim(f.monster), f.s.controlAt("CS_jh_dldm07", 1, hitBeat{1, 1}, f.pl),
		playerHandle(f.pl), f.pl, f.pl.roleState.Position, playerValue(f.pl), hitBeat{1, 1}, false)
	sink.flush()
	got := strings.Join(combatText(f.s, f.pl, f.monster, f.take()), " | ")
	record, settle, dest := knockRecordText(got, "0x0")
	if record == "" {
		t.Fatalf("击退应有位移记录: %s", got)
	}
	// 载体 500ms 到期（夹具每次泵的末尾清一次到期 buff）：摘载体、复位成跑，到期接回的决策排在 600ms 后。
	end := strings.Join(f.pump(560*time.Millisecond), " | ")
	if tail := from(end, "m169(i:1,s:buf_CantMove,"); !strings.Contains(tail, ") | npc:State=run") || strings.Contains(end, "alldest(") {
		t.Fatalf("载体到期应摘载体并复位成跑、没有位移 / 停止记录: %s", end)
	}
	// 那一次决策（1160ms）到过了、停着；落定（1200ms）还没到（拨到 1190ms）。
	if got := strings.Join(f.pump(630*time.Millisecond), " | "); got != "" {
		t.Fatalf("在途不该有帧: %s", got)
	}
	f.s.npcThink(f.monster)
	if extra := f.take(); len(extra) != 0 {
		t.Fatalf("在途决策应停着: %v", extra)
	}
	start := f.npcPos()
	// 客户端演到行程四成的地方就报了落点（取两位小数：上传是 float32，回显按 %.3f 对得上）。
	up := [4]float64{math.Round((start[0]+(dest[0]-start[0])*0.4)*100) / 100, 5,
		math.Round((start[2]+(dest[2]-start[2])*0.4)*100) / 100, 0.6}
	id, owner := f.monster.spawn.ObjectID, f.monster.spawn.OwnerID
	f.s.handleZhaoshiEnd(f.pl, objectPositionUpload(float32(up[0]), 5, float32(up[2]), 0.6, 2, id, owner))
	want := stopPair(up[0], 5, up[2], 0.6, 4, 8)
	if got := strings.Join(combatText(f.s, f.pl, f.monster, f.take()), " | "); got != want {
		t.Fatalf("在途上报的落点应认下并回停止记录对:\n got: %s\nwant: %s", got, want)
	}
	if pos := f.npcPos(); math.Abs(pos[0]-up[0]) > 0.001 || math.Abs(pos[2]-up[2]) > 0.001 {
		t.Fatalf("服务端位置应是上报的落点: %v", pos)
	}
	// 认下就不在途了：决策当即接回（反应 0.6 秒后朝玩家追一步），不等到点。
	resumed := strings.Join(f.pump(650*time.Millisecond), " | ")
	if !strings.Contains(resumed, "alldest(npc,") || strings.Contains(resumed, settle) {
		t.Fatalf("认下落点之后决策应接回、到点不该落服务端算的终点: %s", resumed)
	}
	// 之后到点（1200ms，上一步已拨过；再拨 700ms 看尾）：不落服务端算的终点、没有停止记录。
	if after := strings.Join(f.pump(700*time.Millisecond), " | "); strings.Contains(after, settle) {
		t.Fatalf("认过落点之后到点不该再落终点: %s", after)
	}
}

// AI 玩家被击退（载体 500ms、记录滞空 1 秒）：载体到期到落定之间它的导航一拍不推进、出招闸关着——
// 没有客户端替它演，落定前挪了位置 / 起了手，到点又被落回记录终点；落定之后照走、照出招。
// 直接调这两处的判定（botNavTick / brCastReady）：夹具里机器人登场后头一拍在 1 秒之后，走行为树
// 等不到在途那几拍。前提先立住：怪摆在它身边够得着的地方、选成目标，落定之后出招闸是开的。
func TestControlBotHeldWhileKnockInFlight(t *testing.T) {
	bf := newBotVictimFixture(t)
	start := bf.bot.roleState.Position
	record, settle, _ := knockRecordText(botControl(t, bf, "CS_jh_dldm07"), "0xa")
	if record == "" {
		t.Fatal("机器人被击退应有位移记录")
	}
	b, brain := bf.bot.bot, &botBrain{s: bf.s, bot: bf.bot, b: bf.bot.bot}
	bf.monster.mu.Lock()
	bf.monster.pos = [4]float64{start[0] + 1.5, 5, start[2], 0} // 怪：离它 1.5 米，够得着
	bf.monster.mu.Unlock()
	brain.botSetTarget(*bf.target())
	owner := bf.pl.roleState.Position
	botWalkTo(b, owner[0], owner[2], botFollowStop) // 导航目的地：朝主人走
	// 载体到期（500ms）之后、落定（1200ms）之前：身上已没有受控，导航不推进（不出行走上报）、出招闸关着。
	botPump(bf, 600*time.Millisecond)
	if bf.s.playerControlled(bf.bot) != 0 {
		t.Fatal("前提：500ms 载体到期，身上该没有受控了")
	}
	if !b.nav.lastRep.IsZero() || bf.bot.roleState.Position != start {
		t.Fatalf("在途导航不该推进: lastRep=%v pos=%v", b.nav.lastRep, bf.bot.roleState.Position)
	}
	bf.s.botNavTick(bf.bot, b, combatNow(), false)
	if !b.nav.lastRep.IsZero() || bf.bot.roleState.Position != start {
		t.Fatalf("受控位移在途，导航一拍不该推进: lastRep=%v pos=%v", b.nav.lastRep, bf.bot.roleState.Position)
	}
	if brCastReady(brain) {
		t.Fatal("受控位移在途，出招闸不该开")
	}
	// 到点（1200ms）：一条停止记录。
	if got := botPump(bf, 650*time.Millisecond); !strings.Contains(got, settle) {
		t.Fatalf("到点应是一条停止记录:\n got: %s\nwant 含: %s", got, settle)
	}
	// 落定之后：导航照走（出行走上报）、出招闸开着。
	bf.s.botNavTick(bf.bot, b, combatNow(), false)
	if b.nav.lastRep.IsZero() {
		t.Fatal("落定之后导航该照走")
	}
	if !brCastReady(brain) {
		t.Fatal("落定之后出招闸该开着（目标在身边、出招间隔早过了）")
	}
}

// NPC 对打（对手是 NPC）的一方被玩家击退：受控位移在途（含载体到期之后、落定之前）它的对打决策也停着
// ——不追、不起手；落定才接回。原先落定按 MoveMS 与载体同刻；落定改到滞空之后，这条决策不跟着停，
// 载体一到期它就从原地（服务端位置还没落）接着追，到点又被拉回记录终点。
func TestControlDuelNpcHeldWhileKnockInFlight(t *testing.T) {
	f, a, b := newDuelFixture(t, 0, 108, 1000)
	fullHitEffects(t)
	if !f.s.npcEngage(a, b, false, true) {
		t.Fatal("结仇失败")
	}
	f.take()
	d := newDuelStepper(t, f, a, b)
	chase := ""
	for i := 0; i < 30 && !strings.Contains(chase, "a:State=run"); i++ {
		chase = strings.Join(d.step(), " | ") // 反应 0.6 秒后动身：a 追 b
	}
	if !strings.Contains(chase, "a:State=run") {
		t.Fatalf("前提，a 应进入追击: %s", chase)
	}
	// 直接调落控入口（命中管线有射程；a 已经离开玩家身边）。
	sink := f.s.sinkFor(f.pl)
	sink.subject(a)
	f.s.applyHitControl(sink, npcVictim(a), f.s.controlAt("CS_jh_dldm07", 1, hitBeat{1, 1}, f.pl),
		playerHandle(f.pl), f.pl, f.pl.roleState.Position, playerValue(f.pl), hitBeat{1, 1}, false)
	sink.flush()
	record, settle, _ := knockRecordText(strings.Join(combatText(f.s, f.pl, a, f.take()), " | "), "0x0")
	if record == "" {
		t.Fatal("击退应有位移记录")
	}
	settle = strings.Replace(settle, "alldest(npc,", "alldest(a,", 1)
	start := f.npcPos()
	// 到点（1200ms）之前：a 不挪窝、不起手（载体 500ms 到期之后的 600ms 也在内）。
	flight := d.pump(1100 * time.Millisecond)
	if strings.Contains(flight, "alldest(a,") || strings.Contains(flight, "a:CurSkillID=") || f.npcPos() != start {
		t.Fatalf("受控位移在途：对打决策应停着（不追、不起手）:\n%s\n位置 %v → %v", flight, start, f.npcPos())
	}
	if got := d.pump(200 * time.Millisecond); !strings.Contains(got, settle) {
		t.Fatalf("到点应是一条停止记录:\n got: %s\nwant 含: %s", got, settle)
	}
	// 落定之后决策接回：1 秒内接着追、起手。
	resumed := d.pump(time.Second)
	if !strings.Contains(resumed, "alldest(a,") && !strings.Contains(resumed, "a:CurSkillID=") {
		t.Fatalf("落定之后对打决策应接回:\n%s", resumed)
	}
}
