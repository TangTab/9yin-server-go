package fssoloworld

// itemuse_test.go msg31 使用道具受理链测试：官服抓包逐字节对拍（武学书
// 读条流/行上锁/扣件帧）、钱袋入账与冷却、瞬时使用、堆叠扣件、拒绝面、
// 分发接线；以及入包堆叠上限。

import (
	"bytes"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/mpq/res"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

func useMsg(view, slot, count int32) entergen.CustomInbound {
	return entergen.CustomInbound{Values: []entergen.CustomInboundValue{
		{Type: 2, Int32: 31}, {Type: 2, Int32: view}, {Type: 2, Int32: slot}, {Type: 2, Int32: count},
	}}
}

func mustHex(t *testing.T, s string) []byte {
	t.Helper()
	raw, err := hex.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// 官服原始帧（资料\初始账号登陆-完整引导-女.pcapng，m31 #1，tools/pcapitem
// 解码）。玩家对象号官服为 350000f3/2a100010、本仓为 1/1——State 帧按本仓
// 口径现拼，其余（m25/m26/行锁/扣件）逐字节对拍。
const (
	officialUseFlow = "1e0400021900000002dc050000060d000000666c6f775f7072657061726500060d0000007573656974656d5f666c6f7700"
	officialLock    = "100102000000050000000100720701000000"
	officialUnlock  = "100102000000050000000100720700000000"
	officialFlowEnd = "1e0100021a000000"
	officialConsume = "1902000500"
)

func playerPropFrame(t *testing.T, name string, value entergen.PropertyValue) []byte {
	t.Helper()
	frame, err := entergen.ObjectPropertyFrame(forkPlayerObjectID, forkPlayerOwnerID, 0,
		[]entergen.IndexedProperty{entergen.NamedProperty(name, value)})
	if err != nil {
		t.Fatal(err)
	}
	return frame
}

type itemUseFixture struct {
	s   *Server
	pl  *Player
	out *[][]byte
}

func newItemUseFixture(t *testing.T) *itemUseFixture {
	t.Helper()
	s := newNpcTestServer(t)
	pl := s.players.AddPlayer(7, 0, "")
	pl.State, pl.haveRoleState = PlOnline, true
	var frames [][]byte
	prev := clientSendObserver
	clientSendObserver = func(got *Player, frame []byte) {
		if got == pl {
			frames = append(frames, frame)
		}
	}
	t.Cleanup(func() { clientSendObserver = prev })
	return &itemUseFixture{s: s, pl: pl, out: &frames}
}

func (f *itemUseFixture) take() [][]byte {
	frames := *f.out
	*f.out = nil
	return frames
}

// finish 手动驱动读条结束（定时器走真实时钟，测试直接触发；晚到的真实
// 定时器发现流已清除即空转）。
func (f *itemUseFixture) finish(t *testing.T) {
	t.Helper()
	f.pl.itemUseMu.Lock()
	flow := f.pl.itemUse
	f.pl.itemUseMu.Unlock()
	if flow == nil {
		t.Fatal("无进行中的读条流")
	}
	f.s.finishItemUse(f.pl, flow)
}

func (f *itemUseFixture) busy() bool {
	f.pl.itemUseMu.Lock()
	defer f.pl.itemUseMu.Unlock()
	return f.pl.itemUse != nil
}

// 武学书（官服 #1 对拍）：受理 = m25 读条流 + 行上锁 + stand/动作；读条中
// 再按静默；结束 = m26 → 清态 → 解锁 → View40 追加行 → MaxLevel/CanUse →
// m141/m1 → 扣件。已学的书再用：不动。
func TestUseItemSkillBookOfficialDialect(t *testing.T) {
	for _, path := range []string{
		filepath.Join("..", "..", "testdata", "ini", "Item", "path_config.xml"),
		filepath.Join("..", "..", "testdata", "ini", "Skill", "skill_static.xml"),
	} {
		if _, err := res.Stat(path); err != nil {
			t.Skipf("构建产物缺席（go run ./tools/datagen item / ./tools/datagen skill）: %v", err)
		}
	}
	f := newItemUseFixture(t)
	st := &f.pl.roleState
	// book_CS_base_pgd01 没有 SkillMaxLevel：上限取 share/skill/skill_maxlevel.ini 的概率表
	// （官服引导发 tbook_CS_jh_cqgf03、表值 1=3，学会帧正是 MaxLevel=3）。这本书是多行表
	// （0.6=3 … 0.005=7,8）——摇值缝钉在首行首等级 → 3。
	roll, rollInt := bookRoll, bookRollInt
	bookRoll, bookRollInt = func() float64 { return 0 }, func(n int) int { return 0 }
	t.Cleanup(func() { bookRoll, bookRollInt = roll, rollInt })
	// CS_base_pgd01「瞬劈直砍(单刀)」UseLimit=1「必须使用刀」：学会簇的 CanUse 只在可用时发
	// （官服新号抓包：没暗器时学会的五个暗器招式只有 MaxLevel 帧，#5407..#5429），夹具手持单刀。
	st.Equips = []rolestate.EquipItem{{Slot: 22, ConfigID: "blade_x", EquipType: "Weapon", ItemType: 101}}
	st.BagItems = []rolestate.BagItem{
		{Slot: 5, ConfigID: "book_CS_base_pgd01", ItemType: 23, ViewID: 1, Amount: 1, MaxAmount: 1, Seq: 1},
	}
	pinNoteClock(t)
	f.s.dispatchCustom(f.pl, useMsg(2, 5, 1))
	accept := f.take()
	if len(accept) != 4 {
		t.Fatalf("受理帧数 %d want 4: % x", len(accept), accept)
	}
	if !bytes.Equal(accept[0], mustHex(t, officialUseFlow)) {
		t.Errorf("m25 读条流不符官服: % x", accept[0])
	}
	if !bytes.Equal(accept[1], mustHex(t, officialLock)) {
		t.Errorf("行上锁帧不符官服: % x", accept[1])
	}
	if !bytes.Equal(accept[2], playerPropFrame(t, "State", entergen.StringValue("stand"))) ||
		!bytes.Equal(accept[3], playerPropFrame(t, "State", entergen.StringValue("life_ss_01"))) {
		t.Errorf("State 帧应 stand → life_ss_01（功能包 118）: % x | % x", accept[2], accept[3])
	}
	// 受理时只起读条：学会 / 扣件都还没落定（读完才落定），读条进行中。
	if len(st.Skills) != 0 || len(st.BagItems) != 1 || !f.busy() {
		t.Fatalf("受理时不应落定: skills=%+v bag=%+v busy=%t", st.Skills, st.BagItems, f.busy())
	}
	// 读条中再按：静默。
	f.s.dispatchCustom(f.pl, useMsg(2, 6, 1))
	if again := f.take(); len(again) != 0 {
		t.Fatalf("读条进行中应零应答: % x", again)
	}
	f.finish(t)
	tail := f.take()
	if len(tail) != 12 {
		t.Fatalf("尾段帧数 %d want 12: % x", len(tail), tail)
	}
	// 读完落定：学会招式、扣件。
	if len(st.Skills) != 1 || st.Skills[0].ConfigID != "CS_base_pgd01" || st.Skills[0].StaticData != 5459 ||
		st.Skills[0].ItemType != 1000 || st.Skills[0].Level != 1 {
		t.Fatalf("武学书应学会 CS_base_pgd01: %+v", st.Skills)
	}
	if len(st.BagItems) != 0 || f.busy() {
		t.Fatalf("读完应扣件并清读条态: bag=%+v busy=%t", st.BagItems, f.busy())
	}
	if !bytes.Equal(tail[0], mustHex(t, officialFlowEnd)) {
		t.Errorf("m26 不符官服: % x", tail[0])
	}
	if !bytes.Equal(tail[1], playerPropFrame(t, "State", entergen.StringValue(""))) {
		t.Errorf("清态帧异常: % x", tail[1])
	}
	if !bytes.Equal(tail[2], mustHex(t, officialUnlock)) {
		t.Errorf("行解锁帧不符官服: % x", tail[2])
	}
	// View40 追加行 idx=1 携 ConfigID；随后 MaxLevel（逐级行数）/ CanUse
	// 视图对象帧。
	row := tail[3]
	if row[0] != 0x18 || uint16(row[1])|uint16(row[2])<<8 != entergen.ViewportSkill ||
		uint16(row[3])|uint16(row[4])<<8 != 1 || !frameContains([][]byte{row}, []byte("CS_base_pgd01")) {
		t.Errorf("View40 追加行异常: % x", row)
	}
	learned, err := f.s.skillCatalog().Definition("CS_base_pgd01", 1)
	if err != nil {
		t.Fatal(err)
	}
	// MaxLevel＝书的生效上限（概率表摇值 3）；概率表缺席的环境回落目录满层。
	wantMax := 3
	if len(f.s.bookOrderOf().maxLevels["book_CS_base_pgd01"]) == 0 {
		wantMax = max(learned.Levels, 1)
	}
	if st.Skills[0].MaxLevel != wantMax {
		t.Errorf("武学书生效上限 = %d, want %d", st.Skills[0].MaxLevel, wantMax)
	}
	for i, want := range []entergen.PropertyValue{
		entergen.Int32Value(int32(wantMax)), entergen.ByteValue(1),
	} {
		frame, err := entergen.ObjectPropertyFrame(uint32(entergen.ViewportSkill), 1, 1,
			[]entergen.IndexedProperty{entergen.NamedProperty([]string{"MaxLevel", "CanUse"}[i], want)})
		if err != nil || !bytes.Equal(tail[4+i], frame) {
			t.Errorf("视图对象帧 %d 异常: % x (err=%v)", i, tail[4+i], err)
		}
	}
	if !frameContains([][]byte{tail[6]}, []byte("CS_base_pgd01")) || tail[6][4] != 141 {
		t.Errorf("m141 学会通知异常: % x", tail[6])
	}
	if !frameContains([][]byte{tail[7]}, []byte("9491")) || !frameContains([][]byte{tail[7]}, []byte("CS_base_pgd01")) {
		t.Errorf("m1 系统提示异常: % x", tail[7])
	}
	// 九阴志来历行 → m98 860（官服 初始账号登陆-任务-入门3 #8825..#8827 同位；wuxuenote.go）。
	if !bytes.Equal(tail[8], wantNote(t, f.pl, 0, wuxueNoteSkill, "CS_base_pgd01")) || !bytes.Equal(tail[9], enterCustom98()) {
		t.Errorf("学会后应跟九阴志笔记行 → m98 860: % x | % x", tail[8], tail[9])
	}
	if !bytes.Equal(tail[10], mustHex(t, officialConsume)) {
		t.Errorf("扣件帧不符官服: % x", tail[10])
	}
	// 镜像页清位（ViewID 1 → 镜像页 174=0xAE 同槽位）。
	if !bytes.Equal(tail[11], mustHex(t, "19ae000500")) {
		t.Errorf("扣件镜像清位帧异常: % x", tail[11])
	}
	if f.busy() {
		t.Error("读条结束后应清读条态")
	}
	// 晚到的真实定时器：流已清，空转。
	f.s.finishItemUse(f.pl, &itemUseFlow{})
	if extra := f.take(); len(extra) != 0 {
		t.Fatalf("已结束的流不应再发帧: % x", extra)
	}

	// 已学的书再用：整本摇值书只管新学（bookorder.go）→ 零应答、不扣件。
	st.BagItems = []rolestate.BagItem{{Slot: 5, ConfigID: "book_CS_base_pgd01", ItemType: 23, ViewID: 1, Amount: 1, Seq: 2}}
	f.s.dispatchCustom(f.pl, useMsg(2, 5, 1))
	if extra := f.take(); len(extra) != 0 || len(st.BagItems) != 1 || len(st.Skills) != 1 || f.busy() {
		t.Fatalf("已学书应拒且不扣件: frames=%d bag=%d skills=%d busy=%t", len(extra), len(st.BagItems), len(st.Skills), f.busy())
	}
}

// 微型构建产物夹具（NINEYIN_ITEM_XML 显式覆盖目录）。
func useItemProduct(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("path_config.xml", `<Object><Property ID="1" Type="ItemUse" Path="ItemUse.xml"/></Object>`)
	write("ItemUse.xml", `<Object>
	<Property ID="money_bag" script="CapitalItem" ItemType="37" ViewID="1" Name="钱袋" FuncPack="1" CapitalType="1" CapitalValue="500" CoolDownCategory="24001" CoolDownTime="1000" MaxAmount="1"/>
	<Property ID="inst_money" script="CapitalItem" ItemType="37" ViewID="1" Name="散碎银两" FuncPack="2" CapitalType="1" CapitalValue="50"/>
	<Property ID="slow_money" script="CapitalItem" ItemType="37" ViewID="1" Name="慢钱袋" FuncPack="1" CapitalType="1" CapitalValue="50"/>
	<Property ID="gold_bag" script="CapitalItem" ItemType="37" ViewID="1" Name="金袋" FuncPack="1" CapitalType="2" CapitalValue="10"/>
	<Property ID="box_x" script="BoxItem" ItemType="2102" ViewID="1" Name="礼盒" FuncPack="1" DropID="drop_x"/>
	<Property ID="task_mark" script="ToolItem" ItemType="1200" ViewID="4" Name="星图"/>
	<Property ID="long_money" script="CapitalItem" ItemType="37" ViewID="1" Name="慢读条钱袋" FuncPack="5" CapitalType="1" CapitalValue="500" CoolDownCategory="24001" CoolDownTime="1000" MaxAmount="5"/>
	<Property ID="long_slow" script="CapitalItem" ItemType="37" ViewID="1" Name="慢读条小钱袋" FuncPack="5" CapitalType="1" CapitalValue="50" MaxAmount="10"/>
</Object>`)
	// 功能包 5＝一小时的长读条：读条中途要多走几步的用例用（真实定时器在这期间不会到点）。
	write("item_func_static.xml", `<Object><Property ID="1" PrepareTime="1000"/><Property ID="2"/><Property ID="5" PrepareTime="3600000"/></Object>`)
	t.Setenv("NINEYIN_ITEM_XML", dir)
	resetItemCatalog()
	return dir
}

// 钱袋：读条受理 → 入账 + 冷却行 + 扣件；冷却中再按静默；金袋（未建模
// 币种）/礼盒/不可用物零应答不动状态。
func TestUseItemMoneyBagAndCooldown(t *testing.T) {
	useItemProduct(t)
	f := newItemUseFixture(t)
	st := &f.pl.roleState
	bag := func() []rolestate.BagItem {
		return []rolestate.BagItem{
			{Slot: 3, ConfigID: "money_bag", ItemType: 37, ViewID: 1, Amount: 1, MaxAmount: 1, Seq: 1},
			{Slot: 4, ConfigID: "money_bag", ItemType: 37, ViewID: 1, Amount: 1, MaxAmount: 1, Seq: 2},
			{Slot: 5, ConfigID: "gold_bag", ItemType: 37, ViewID: 1, Amount: 1, Seq: 3},
			{Slot: 6, ConfigID: "box_x", ItemType: 2102, ViewID: 1, Amount: 1, Seq: 4},
		}
	}
	st.BagItems = bag()

	// 受理：m25(1000ms) + 行上锁 + stand（功能包无动作）。
	f.s.dispatchCustom(f.pl, useMsg(2, 3, 1))
	accept := f.take()
	flow := mustHex(t, "1e0400021900000002e8030000060d000000666c6f775f7072657061726500060d0000007573656974656d5f666c6f7700")
	lock3 := mustHex(t, "100102000000030000000100720701000000")
	if len(accept) != 3 || !bytes.Equal(accept[0], flow) || !bytes.Equal(accept[1], lock3) ||
		!bytes.Equal(accept[2], playerPropFrame(t, "State", entergen.StringValue("stand"))) {
		t.Fatalf("钱袋受理帧异常（%d 帧）: % x", len(accept), accept)
	}
	// 受理时只起读条：入账 / 冷却 / 扣件都还没落定（读完才落定）。
	if st.Money != 0 || len(st.BagItems) != 4 || !f.busy() {
		t.Fatalf("受理后状态异常: money=%d bag=%+v busy=%t", st.Money, st.BagItems, f.busy())
	}
	f.pl.combat.mu.Lock()
	rows := len(f.pl.combat.cooldowns)
	f.pl.combat.mu.Unlock()
	if rows != 0 {
		t.Fatalf("受理时不应写冷却，得 %d 行", rows)
	}
	f.finish(t)
	tail := f.take()
	// 尾段：m26 → 清态 → 解锁 → 碎银帧 → 冷却行（0x11 空行 + 4×0x13 逐格）
	// → 扣件对（页清位 + 镜像页清位）。
	if len(tail) != 11 || !bytes.Equal(tail[0], mustHex(t, officialFlowEnd)) ||
		!bytes.Equal(tail[2], mustHex(t, "100102000000030000000100720700000000")) ||
		tail[3][0] != 0x10 || !bytes.Equal(tail[3], playerPropFrame(t, "CapitalType1", entergen.Int64Value(500))) ||
		tail[4][0] != 0x11 || tail[5][0] != 0x13 || tail[8][0] != 0x13 ||
		!bytes.Equal(tail[9], mustHex(t, "1902000300")) || !bytes.Equal(tail[10], mustHex(t, "19ae000300")) {
		t.Fatalf("钱袋尾段帧异常（%d 帧）: % x", len(tail), tail)
	}
	if st.Money != 500 || len(st.BagItems) != 3 || f.busy() {
		t.Fatalf("读条结束后应入账扣件: money=%d bag=%+v busy=%t", st.Money, st.BagItems, f.busy())
	}
	f.pl.combat.mu.Lock()
	rows = len(f.pl.combat.cooldowns)
	f.pl.combat.mu.Unlock()
	if rows != 1 {
		t.Fatalf("读条结束应写 1 行冷却，得 %d", rows)
	}
	// 冷却行四格：类别 24001（int 格）→ 起 → 止（i64）→ 队 0xFFFF。
	if !bytes.Contains(tail[5], mustHex(t, "c15d0000")) || !bytes.Contains(tail[8], mustHex(t, "ffff")) {
		t.Errorf("冷却行格值异常: % x | % x", tail[5], tail[8])
	}

	// 冷却中再按同类别：静默、不扣件。
	f.s.dispatchCustom(f.pl, useMsg(2, 4, 1))
	if extra := f.take(); len(extra) != 0 || st.Money != 500 || len(st.BagItems) != 3 || f.busy() {
		t.Fatalf("冷却中应零应答: frames=%d money=%d bag=%d busy=%t", len(extra), st.Money, len(st.BagItems), f.busy())
	}
	// 冷却过期后放行。
	f.pl.combat.mu.Lock()
	for i := range f.pl.combat.cooldowns {
		f.pl.combat.cooldowns[i].end = 0
	}
	f.pl.combat.mu.Unlock()
	f.s.dispatchCustom(f.pl, useMsg(2, 4, 1))
	if extra := f.take(); len(extra) != 3 || st.Money != 500 || len(st.BagItems) != 3 || !f.busy() {
		t.Fatalf("冷却过期应放行（先起读条）: frames=%d money=%d bag=%d busy=%t", len(extra), st.Money, len(st.BagItems), f.busy())
	}
	f.finish(t)
	f.take()
	if st.Money != 1000 || len(st.BagItems) != 2 || f.busy() {
		t.Fatalf("冷却过期那一袋读完应入账扣件: money=%d bag=%d busy=%t", st.Money, len(st.BagItems), f.busy())
	}

	// 拒绝面：金袋（币种未建模）/礼盒（开出物不在目录）/无行/畸形——零应答。
	for _, msg := range []entergen.CustomInbound{useMsg(2, 5, 1), useMsg(2, 6, 1), useMsg(2, 9, 1),
		useMsg(999, 3, 1), useMsg(2, 0, 1), useMsg(2, 3, 0)} {
		f.s.dispatchCustom(f.pl, msg)
	}
	if extra := f.take(); len(extra) != 0 || st.Money != 1000 || len(st.BagItems) != 2 || f.busy() {
		t.Fatalf("拒绝面应零应答不动状态: frames=%d money=%d bag=%d busy=%t", len(extra), st.Money, len(st.BagItems), f.busy())
	}

	// 瞬时使用（功能包无 PrepareTime）：无读条流，入账帧 + 扣件对即发。
	st.BagItems = append(st.BagItems, rolestate.BagItem{Slot: 7, ConfigID: "inst_money", ItemType: 37, ViewID: 1, Amount: 1, Seq: 9})
	f.s.dispatchCustom(f.pl, useMsg(2, 7, 1))
	instant := f.take()
	if len(instant) != 3 || !bytes.Equal(instant[0], playerPropFrame(t, "CapitalType1", entergen.Int64Value(1050))) ||
		!bytes.Equal(instant[1], mustHex(t, "1902000700")) || !bytes.Equal(instant[2], mustHex(t, "19ae000700")) ||
		st.Money != 1050 || f.busy() {
		t.Fatalf("瞬时使用异常（%d 帧）: % x money=%d busy=%t", len(instant), instant, st.Money, f.busy())
	}
}

// 空中不能使用带读条的物品（useItemOnce 的空中闸）：钱袋（PrepareTime=1000）
// 起跳后右键 → 零应答、不读条、不扣件、不写冷却；停步落地后放行。瞬时物品
// （inst_money，功能包无 PrepareTime）空中照常受理。
func TestUseItemAirborneGate(t *testing.T) {
	useItemProduct(t)
	f := newItemUseFixture(t)
	st := &f.pl.roleState
	st.BagItems = []rolestate.BagItem{
		{Slot: 3, ConfigID: "money_bag", ItemType: 37, ViewID: 1, Amount: 1, MaxAmount: 1, Seq: 1},
		{Slot: 7, ConfigID: "inst_money", ItemType: 37, ViewID: 1, Amount: 1, Seq: 9},
	}
	// 起跳（位移镜像置空中态）：带读条的被拦下。
	f.s.notePlayerMotion(f.pl, moveStateTakeoff)
	f.s.dispatchCustom(f.pl, useMsg(2, 3, 1))
	if frames := f.take(); len(frames) != 0 || f.busy() || len(st.BagItems) != 2 || st.Money != 0 {
		t.Fatalf("空中使用带读条物品应零应答不动状态: frames=%d busy=%t bag=%d money=%d",
			len(frames), f.busy(), len(st.BagItems), st.Money)
	}
	f.pl.combat.mu.Lock()
	rows := len(f.pl.combat.cooldowns)
	f.pl.combat.mu.Unlock()
	if rows != 0 {
		t.Fatalf("空中拒绝不应写冷却: %d 行", rows)
	}
	// 同是空中，瞬时物品不受限：入账 + 扣件对即发、无读条流。
	f.s.dispatchCustom(f.pl, useMsg(2, 7, 1))
	instant := f.take()
	if len(instant) != 3 || st.Money != 50 || f.busy() {
		t.Fatalf("空中瞬时使用应受理（3 帧入账＋扣件对）: %d 帧 % x money=%d", len(instant), instant, st.Money)
	}
	// 停步落地：带读条的放行，读条结束入账扣件。
	f.s.notePlayerStop(f.pl, [4]float64{1, 2, 3, 0})
	f.s.dispatchCustom(f.pl, useMsg(2, 3, 1))
	if accept := f.take(); len(accept) != 3 || !f.busy() {
		t.Fatalf("落地后应受理（m25＋行锁＋State 三帧）: %d 帧 % x busy=%t", len(accept), accept, f.busy())
	}
	f.finish(t)
	f.take()
	if st.Money != 550 || len(st.BagItems) != 0 {
		t.Fatalf("落地受理后应入账扣件: money=%d bag=%+v", st.Money, st.BagItems)
	}
}

// 移动中不能使用带读条的物品（useItemOnce 的移动闸；2026-12-17 用户口径「移动和在空中
// （跳跃等）不能使用任何需要走进度的物品」）。地面走上报（官服 659.368 之前的上报形）之后
// 右键 → 零应答、不读条、不扣件、不写冷却；连走中夹着的静止心跳不算停；停步上报之后放行；
// 同在走动瞬时物品不受限；行走上报过了时效还没停步按已停（切图 / 传送吞了停步的兜底）；
// 位置没被收编的停步上报照样清走动中、行走上报不记。读条中途走动的打断见
// TestUseItemReadInterrupt。
func TestUseItemMovingGate(t *testing.T) {
	useItemProduct(t)
	f := newItemUseFixture(t)
	st := &f.pl.roleState
	st.BagItems = []rolestate.BagItem{
		{Slot: 3, ConfigID: "money_bag", ItemType: 37, ViewID: 1, Amount: 1, MaxAmount: 1, Seq: 1},
		{Slot: 5, ConfigID: "slow_money", ItemType: 37, ViewID: 1, Amount: 3, MaxAmount: 10, Seq: 5},
		{Slot: 7, ConfigID: "inst_money", ItemType: 37, ViewID: 1, Amount: 1, Seq: 9},
	}
	cooldownRows := func() int {
		f.pl.combat.mu.Lock()
		defer f.pl.combat.mu.Unlock()
		return len(f.pl.combat.cooldowns)
	}
	// 地面走：带读条的被拦下。
	f.s.handleMovementUpload(f.pl, rushWalkUpload(0x00000F01, 10, 2, 3, 12, 3, 4.1, 1.57))
	f.take()
	if !f.s.playerMoving(f.pl) || !f.s.playerInMotion(f.pl) || f.s.playerAirState(f.pl) {
		t.Fatalf("地面走上报后应记走动中: moving=%t air=%t", f.s.playerMoving(f.pl), f.s.playerAirState(f.pl))
	}
	f.s.dispatchCustom(f.pl, useMsg(2, 3, 1))
	if frames := f.take(); len(frames) != 0 || f.busy() || st.Money != 0 {
		t.Fatalf("走动中使用带读条物品应零应答不动状态: frames=%d busy=%t money=%d", len(frames), f.busy(), st.Money)
	}
	if rows := cooldownRows(); rows != 0 {
		t.Fatalf("走动中拒绝不应写冷却: %d 行", rows)
	}
	// 连走中夹着的静止心跳（state 5）不算停：仍拒。
	f.s.handleMovementUpload(f.pl, rushIdleUpload(0x00005000, 10.5, 2, 3))
	f.take()
	f.s.dispatchCustom(f.pl, useMsg(2, 3, 1))
	if frames := f.take(); len(frames) != 0 || f.busy() || st.Money != 0 || !f.s.playerMoving(f.pl) {
		t.Fatalf("心跳不改走动中，仍应拒绝: frames=%d busy=%t money=%d moving=%t", len(frames), f.busy(), st.Money, f.s.playerMoving(f.pl))
	}
	// 同在走动，瞬时物品不受限：入账 + 扣件对即发。
	f.s.dispatchCustom(f.pl, useMsg(2, 7, 1))
	if instant := f.take(); len(instant) != 3 || st.Money != 50 || f.busy() {
		t.Fatalf("走动中瞬时使用应受理（3 帧入账＋扣件对）: %d 帧 money=%d", len(instant), st.Money)
	}
	// 停步：放行，读条结束入账扣件。
	f.s.handleMovementUpload(f.pl, rushStopUpload(0x00000700, 12, 2, 3, 1.2))
	f.take()
	if f.s.playerMoving(f.pl) || f.s.playerInMotion(f.pl) {
		t.Fatal("停步上报后不应再判在动")
	}
	f.s.dispatchCustom(f.pl, useMsg(2, 3, 1))
	if accept := f.take(); len(accept) != 3 || !f.busy() {
		t.Fatalf("停步后应受理（m25＋行锁＋State 三帧）: %d 帧 busy=%t", len(accept), f.busy())
	}
	f.finish(t)
	f.take()
	if st.Money != 550 || len(st.BagItems) != 1 {
		t.Fatalf("停步受理后应入账扣件: money=%d bag=%+v", st.Money, st.BagItems)
	}

	// 行走上报过了时效还没停步：按已停放行（先走起来，再把上报时间拨旧）。
	f.s.handleMovementUpload(f.pl, rushWalkUpload(0x00000F01, 12, 2, 3, 20, 3, 4.1, 1.57))
	f.take()
	if !f.s.playerMoving(f.pl) || !f.s.playerInMotion(f.pl) {
		t.Fatal("行走上报后应记走动中")
	}
	f.pl.move.moveAt = time.Now().Add(-movingStaleWindow - time.Second)
	if f.s.playerMoving(f.pl) || f.s.playerInMotion(f.pl) {
		t.Fatal("行走上报过了时效应按已停")
	}
	f.s.dispatchCustom(f.pl, useMsg(2, 5, 1))
	if accept := f.take(); len(accept) != 3 || !f.busy() {
		t.Fatalf("过了时效应受理: %d 帧 busy=%t", len(accept), f.busy())
	}
	f.finish(t)
	f.take()
	if st.Money != 600 || st.BagItems[0].Amount != 2 {
		t.Fatalf("过了时效受理后应入账扣件: money=%d bag=%+v", st.Money, st.BagItems)
	}

	// 位置没被收编的停步上报（越界；定身 / 切图在途走同一分支）照样清走动中；位置没被收编
	// 的行走上报不记。
	f.s.handleMovementUpload(f.pl, rushWalkUpload(0x00000F01, 12, 2, 3, 20, 3, 4.1, 1.57))
	f.take()
	if !f.s.playerMoving(f.pl) {
		t.Fatal("行走上报后应记走动中")
	}
	f.s.handleMovementUpload(f.pl, rushStopUpload(0x00000700, 99999, 2, 3, 1.2))
	f.take()
	if f.s.playerMoving(f.pl) || f.s.playerInMotion(f.pl) {
		t.Fatal("位置没被收编的停步上报也应清走动中")
	}
	f.s.handleMovementUpload(f.pl, rushWalkUpload(0x00000F01, 99999, 2, 3, 20, 3, 4.1, 1.57))
	f.take()
	if f.s.playerMoving(f.pl) {
		t.Fatal("位置没被收编的行走上报不应记走动中")
	}
	f.s.dispatchCustom(f.pl, useMsg(2, 5, 1))
	if accept := f.take(); len(accept) != 3 || !f.busy() {
		t.Fatalf("停步后应受理: %d 帧 busy=%t", len(accept), f.busy())
	}
	f.finish(t)
	f.take()
	if st.Money != 650 || len(st.BagItems) != 1 || st.BagItems[0].Amount != 1 {
		t.Fatalf("末件应入账扣件: money=%d bag=%+v", st.Money, st.BagItems)
	}
}

// 读条中途走动 / 腾空打断（2026-12-17 用户裁决「打断」）：读条物品的效果读完才落定，受理时只发
// m25 / 行锁 / State。读条中人走动（m15 地面走 / 起跳 / 67B 行走包）→ 只补收尾三帧（m26 →
// State="" → 行解锁），效果 / 冷却 / 扣件都不发生，连用的后几件不作；停步、静止心跳、位置没被
// 收编的行走上报（定身 / 切图在途 / 越界）不打断，读完照常落定。
func TestUseItemReadInterrupt(t *testing.T) {
	useItemProduct(t)
	f := newItemUseFixture(t)
	st := &f.pl.roleState
	// 一小时的长读条（功能包 5）：这条用例每一步之间要走好几拍位移上报，真实定时器不能在这期间到点。
	st.BagItems = []rolestate.BagItem{
		{Slot: 3, ConfigID: "long_money", ItemType: 37, ViewID: 1, Amount: 2, MaxAmount: 5, Seq: 1},
		{Slot: 5, ConfigID: "long_slow", ItemType: 37, ViewID: 1, Amount: 3, MaxAmount: 10, Seq: 5},
	}
	cooldownRows := func() int {
		f.pl.combat.mu.Lock()
		defer f.pl.combat.mu.Unlock()
		return len(f.pl.combat.cooldowns)
	}
	// 受理：只起读条（m25＋行锁＋State 三帧），效果 / 冷却 / 扣件 / 连用申报都还没落定。
	start := func(slot, count int32, wantMoney int64, wantSlow, wantRows int) {
		t.Helper()
		f.s.dispatchCustom(f.pl, useMsg(2, slot, count))
		accept := f.take()
		if len(accept) != 3 || accept[0][0] != 0x1E || !f.busy() {
			t.Fatalf("受理应只起读条三帧: %d 帧 busy=%t", len(accept), f.busy())
		}
		if st.Money != wantMoney || len(st.BagItems) != 2 || st.BagItems[1].Amount != wantSlow || cooldownRows() != wantRows {
			t.Fatalf("受理时不应落定: money=%d bag=%+v 冷却=%d 行", st.Money, st.BagItems, cooldownRows())
		}
	}
	// 打断：这一拍只多出收尾三帧（位移回显 0x21 之后），读条态清掉、什么都没落定。
	interrupted := func(slot int32, wantMoney int64, wantSlow, wantRows int) {
		t.Helper()
		frames := f.take()
		want := [][]byte{mustHex(t, officialFlowEnd), playerPropFrame(t, "State", entergen.StringValue(""))}
		if unlock, err := useItemLockFrame(2, slot, 0); err == nil {
			want = append(want, unlock)
		}
		if got := frameSequenceIndex(frames, want); got < 0 {
			t.Fatalf("打断应补收尾三帧（m26 → State=\"\" → 行解锁）: % x", frames)
		}
		if f.busy() || st.Money != wantMoney || len(st.BagItems) != 2 || st.BagItems[1].Amount != wantSlow || cooldownRows() != wantRows {
			t.Fatalf("打断后什么都不能落定: busy=%t money=%d bag=%+v 冷却=%d 行", f.busy(), st.Money, st.BagItems, cooldownRows())
		}
	}
	stop := func() {
		t.Helper()
		f.s.handleMovementUpload(f.pl, rushStopUpload(0x00000700, 2, 2, 3, 0))
		f.take()
		if f.s.playerInMotion(f.pl) {
			t.Fatal("停步上报后不应再判在动")
		}
	}

	// 停步 / 静止心跳不打断：读完落定（入账 + 冷却 + 扣件）。
	start(3, 1, 0, 3, 0)
	stop()
	f.s.handleMovementUpload(f.pl, rushIdleUpload(0x00005000, 2, 2, 3))
	f.take()
	if !f.busy() {
		t.Fatal("停步 / 心跳不应打断读条")
	}
	f.finish(t)
	f.take()
	if st.Money != 500 || st.BagItems[0].Amount != 1 || cooldownRows() != 1 {
		t.Fatalf("读完应落定: money=%d bag=%+v 冷却=%d 行", st.Money, st.BagItems, cooldownRows())
	}

	// 连用 3 件，第 1 条读条中途地面走：打断，这一件与后两件都不作。
	start(5, 3, 500, 3, 1)
	f.s.handleMovementUpload(f.pl, rushWalkUpload(0x00000F01, 2, 2, 3, 12, 3, 4.1, 1.57))
	interrupted(5, 500, 3, 1)

	// 起跳打断。
	stop()
	start(5, 1, 500, 3, 1)
	f.s.handleMovementUpload(f.pl, rushTakeoffUpload(0xA0002A03, 2, 2.5, 3, 12, 3, 4))
	interrupted(5, 500, 3, 1)

	// 67B 位移包的行走上报同样打断。
	f.s.handleMovementUpload(f.pl, rushStopUpload(0x00000700, 2, 2, 3, 0))
	f.take()
	start(5, 1, 500, 3, 1)
	f.s.clientActivity(f.pl, motionPacketOf(moveStateMove, 2.5, 2, 3, 0))
	interrupted(5, 500, 3, 1)

	// 位置没被收编的行走上报（越界；定身 / 切图在途走同一分支）不打断：读完照常落定。
	stop()
	start(5, 1, 500, 3, 1)
	f.s.handleMovementUpload(f.pl, rushWalkUpload(0x00000F01, 99999, 2, 3, 20, 3, 4.1, 1.57))
	f.take()
	if !f.busy() {
		t.Fatal("位置没被收编的行走上报不应打断读条")
	}
	f.finish(t)
	f.take()
	if st.Money != 550 || st.BagItems[1].Amount != 2 {
		t.Fatalf("没被打断的读条读完应落定: money=%d bag=%+v", st.Money, st.BagItems)
	}
}

// frameSequenceIndex frames 里 want 这一段连续帧首次出现的下标（没有 -1）。
func frameSequenceIndex(frames, want [][]byte) int {
outer:
	for i := 0; i+len(want) <= len(frames); i++ {
		for j, frame := range want {
			if !bytes.Equal(frames[i+j], frame) {
				continue outer
			}
		}
		return i
	}
	return -1
}

// 堆叠余量：扣 1 件 = 0x19 + 0x18（减堆），行保留。
func TestUseItemStackConsume(t *testing.T) {
	useItemProduct(t)
	f := newItemUseFixture(t)
	st := &f.pl.roleState
	st.BagItems = []rolestate.BagItem{{Slot: 2, ConfigID: "inst_money", ItemType: 37, ViewID: 1, Amount: 3, MaxAmount: 99, Seq: 1}}
	f.s.dispatchCustom(f.pl, useMsg(2, 2, 1))
	frames := f.take()
	// 瞬时使用：碎银帧 → 减堆入包三元组（0x19 预清 + 0x18 行 + 0x19 镜像
	// 清位，购销同方言）。
	if len(frames) != 4 || frames[0][0] != 0x10 || frames[1][0] != 0x19 || frames[2][0] != 0x18 ||
		frames[3][0] != 0x19 {
		t.Fatalf("减堆帧序异常: % x", frames)
	}
	if !bytes.Equal(frames[3], mustHex(t, "19ae000200")) {
		t.Fatalf("减堆镜像清位帧异常: % x", frames[3])
	}
	row := frames[2]
	if !frameContains([][]byte{row}, []byte("inst_money")) || uint16(row[3])|uint16(row[4])<<8 != 2 {
		t.Fatalf("减堆行帧异常: % x", row)
	}
	// Amount=2（属性 idx 1901=0x076D，int32）。
	if !bytes.Contains(row, mustHex(t, "6d0702000000")) {
		t.Errorf("减堆行应携 Amount=2: % x", row)
	}
	if len(st.BagItems) != 1 || st.BagItems[0].Amount != 2 || st.Money != 50 {
		t.Fatalf("减堆后状态异常: %+v money=%d", st.BagItems, st.Money)
	}
}

// 入包堆叠上限：按模板行 MaxAmount 叠堆/开新行；放不下整单一件不发。
func TestGrantItemUnitsStackLimit(t *testing.T) {
	useItemProduct(t)
	f := newItemUseFixture(t)
	st := &f.pl.roleState
	if ok := f.s.grantShopItemUnits(f.pl, "money_bag", 3); !ok {
		t.Fatal("发放 3 件不可堆叠钱袋应成功")
	}
	if len(st.BagItems) != 3 || st.BagItems[0].Amount != 1 || st.BagItems[0].MaxAmount != 1 ||
		st.BagItems[2].Slot != 3 {
		t.Fatalf("不可堆叠物应逐件成行: %+v", st.BagItems)
	}
	// 目录未标 MaxAmount（inst_money）：不设限，单行承载。
	f.take()
	if ok := f.s.grantShopItemUnits(f.pl, "inst_money", 5); !ok {
		t.Fatal("发放散碎银两应成功")
	}
	if len(st.BagItems) != 4 || st.BagItems[3].Amount != 5 || st.BagItems[3].MaxAmount != 0 {
		t.Fatalf("未标上限应单行承载: %+v", st.BagItems)
	}
	// 同 configID 再发：补进行内。
	f.s.grantShopItemUnits(f.pl, "inst_money", 2)
	if st.BagItems[3].Amount != 7 || len(st.BagItems) != 4 {
		t.Fatalf("应叠入既有行: %+v", st.BagItems[3])
	}
	// 页满：90 格占满后整单拒。
	f.take()
	for len(st.BagItems) < 90 {
		if !f.s.grantShopItemUnits(f.pl, "money_bag", 1) {
			t.Fatalf("第 %d 行发放失败", len(st.BagItems)+1)
		}
	}
	f.take()
	if f.s.grantShopItemUnits(f.pl, "money_bag", 1) || len(st.BagItems) != 90 {
		t.Fatalf("页满应拒且不动状态: rows=%d", len(st.BagItems))
	}
	if extra := f.take(); len(extra) != 0 {
		t.Fatalf("页满拒不应发帧: %d", len(extra))
	}
	if _, ok := f.s.itemCatalogOf().Lookup("absent"); ok {
		t.Error("未知物品不应有目录条目")
	}
	if f.s.grantShopItemUnits(f.pl, "absent", 1) {
		t.Error("未知物品不应发放")
	}
}

// gm item / 邮件领附件的单件入包：模板行数据（ItemType/MaxAmount）随
// 目录入档；目录不认识的物品保持裸行。
func TestGrantBagItemCarriesTemplate(t *testing.T) {
	useItemProduct(t)
	f := newItemUseFixture(t)
	st := &f.pl.roleState
	item, push, err := f.s.grantBagItem(f.pl, "money_bag", 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	if item.ItemType != 37 || item.MaxAmount != 1 || st.BagItems[0].ItemType != 37 || len(push) != 3 {
		t.Fatalf("入包行应携模板行数据: %+v push=%d", item, len(push))
	}
	bare, _, err := f.s.grantBagItem(f.pl, "unknown_item", 2, 4)
	if err != nil || bare.ItemType != 0 || bare.MaxAmount != 0 || bare.Amount != 2 || bare.ViewID != 4 {
		t.Fatalf("目录外物品应保持裸行: %+v err=%v", bare, err)
	}
}
