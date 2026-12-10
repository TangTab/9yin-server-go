package fssoloworld

// worldchest_test.go 野外开箱（worldchest.go）：点击即开（选中双帧 → 死亡帧
// Dead=1 → 摸尸开窗组）、箱内物走掉落链且归开箱者、宝箱不锁输入（m431 无 m25）、
// 全部拾取后 DestroyTime1 清尸、隔刷新间隔回场、没给刷新时间的不回；开不出
// 东西的箱子不消耗；兜底档连掷；GM chest。

import (
	"encoding/binary"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/npcfeed"
)

// newChestFixture 把掉落夹具那只怪改造成镀银宝箱（BoxNpc 模板行，DestroyTime1=3），
// 玩家站它西边 1 米。template 叠在模板行上（WorldDropID 等）。
func newChestFixture(t *testing.T, template map[string]string, refresh time.Duration) *combatFixture {
	t.Helper()
	f := newLootFixture(t, "5", nil, false, false)
	spawn := &f.monster.spawn
	spawn.Script, spawn.Chest, spawn.Refresh = "BoxNpc", true, refresh
	spawn.Template = map[string]string{"Resource": `npc\itemnpc588`, "Name": "镀银宝箱", "NpcType": "161", "DestroyTime1": "3"}
	for name, value := range template {
		spawn.Template[name] = value
	}
	catalog := f.s.sceneNPCCatalog(f.scene)
	catalog.combatMu.Lock()
	for i := range catalog.spawns {
		if catalog.spawns[i].ObjectID == spawn.ObjectID {
			catalog.spawns[i] = *spawn
		}
	}
	catalog.combatMu.Unlock()
	return f
}

// chestDrops 掉落包 ChestPack：一件布衣 + 两格红药 + 500 碎银（概率全 1）。
func chestDrops(t *testing.T) {
	t.Helper()
	xmlPath := filepath.Join(t.TempDir(), "drops.xml")
	body := `<MonsterDrops><Package id="ChestPack">
  <Item id="cloth_b0001" min="1" max="1" prob="1.0" />
  <Item id="yaopin_00100" min="2" max="2" prob="1.0" />
  <Item id="yaopin_00100" min="3" max="3" prob="1.0" />
  <Item id="add_money_item00001" min="500" max="500" prob="1.0" />
</Package></MonsterDrops>`
	if err := os.WriteFile(xmlPath, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("NINEYIN_MONSTER_DROPS", xmlPath)
}

// chestClick 点箱子（op 0x07 FuncID=0）。
func (f *combatFixture) chestClick() {
	f.s.handleNPCObjectRequest(f.pl, npcObjectRequest{ObjectID: f.monster.spawn.ObjectID, OwnerID: f.monster.spawn.OwnerID})
}

func TestWorldChestOpenPickRespawn(t *testing.T) {
	resetLootTestGlobals(t)
	chestDrops(t)
	f := newChestFixture(t, map[string]string{"WorldDropID": "ChestPack"}, 10*time.Second)
	t.Setenv("NINEYIN_LOOT_MODE", "always")
	obj, own := f.monster.spawn.ObjectID, f.monster.spawn.OwnerID
	catalog := f.s.sceneNPCCatalog(f.scene)

	// 超距：m1[1,"8932"]，箱子不动。
	f.pl.roleState.Position[0] += 10
	f.chestClick()
	if far := f.take(); !hasCustomM1Code(far, 1, "8932") || len(findOpFrames(far, 0x2D)) != 0 {
		t.Fatalf("超距应只回 m1[1,\"8932\"]: %d 帧", len(far))
	}
	if f := f.s.existingFighter(f.scene, obj); f != nil && f.isDead() {
		t.Fatal("超距不该把箱子打开")
	}
	f.pl.roleState.Position = [4]float64{100, 5, 200, math.Pi / 2}

	// 点击开箱：选中双帧 → 死亡帧（Dead=1，客户端开盖）→ 摸尸开窗组。
	f.chestClick()
	frames := f.take()
	ops := opOf(frames)
	if len(ops) < 6 || string(ops[:6]) != string([]byte{0x10, 0x10, 0x2D, 0x10, 0x1E, 0x15}) {
		t.Fatalf("开箱帧序异常: % x", ops)
	}
	dead := decodePropBlock(t, frames[2], 11, 13)
	if dead["Dead"] != "1" || dead["HPRatio"] != "0" || dead["HitHPRatio"] != "0" || dead["CanPick"] != "1" ||
		dead["PickMember"] != f.pl.Name {
		t.Fatalf("死亡帧异常: %v", dead)
	}
	if got := binary.LittleEndian.Uint32(frames[2][3:7]); got != obj {
		t.Fatalf("死亡帧对象 = %X，应为箱子 %X", got, obj)
	}
	if v15 := findOpFrames(frames, 0x15); len(v15) != 1 || binary.LittleEndian.Uint16(v15[0][1:3]) != 80 || binary.LittleEndian.Uint16(v15[0][3:5]) != 16 {
		t.Fatalf("应建一个视图 80（容量 16）: %d 张", len(v15))
	}
	if len(findOpFrames(frames, 0x18)) != 4 || len(findOpFrames(frames, 0x16)) != 0 {
		t.Fatalf("视图行应 4 张、不该关窗: 0x18=%d 0x16=%d", len(findOpFrames(frames, 0x18)), len(findOpFrames(frames, 0x16)))
	}
	if !f.monster.isDead() || f.monster.loot.itemCount() != 4 || f.pl.openLoot != f.monster.loot || !catalog.isDead(obj) {
		t.Fatalf("开箱后状态异常: dead=%t loot=%d open=%t catalogDead=%t",
			f.monster.isDead(), f.monster.loot.itemCount(), f.pl.openLoot == f.monster.loot, catalog.isDead(obj))
	}
	if f.pl.npcVisible == nil || !f.pl.npcVisible[obj] {
		t.Fatal("开着的箱子该还在眼前")
	}

	// m431 紧随点击：宝箱不是可攻击目标，不发 m25 锁输入。
	f.s.handleNPCSelectTarget(f.pl, makeSelectTargetCustom(obj, own))
	for _, msg := range parseCustomFrames(f.take()) {
		if len(msg.Values) >= 2 && msg.Values[0].Int32 == 25 {
			t.Fatal("点宝箱不该发 m25 skill_pause")
		}
	}
	// 非归属玩家点已开的箱：拒收。
	other := &Player{Conn1: 99, Conn2: 1, Name: "路人甲", State: PlOnline, haveRoleState: true}
	other.roleState.Position = f.pl.roleState.Position
	other.npcScene = f.scene
	f.s.handleNPCObjectRequest(other, npcObjectRequest{ObjectID: obj, OwnerID: own})
	if other.openLoot != nil {
		t.Fatal("非归属玩家不应能打开宝箱")
	}
	// 开箱者再点：窗口已开着，幂等（不重复死亡帧、不重复建视图）。
	f.chestClick()
	if again := f.take(); len(findOpFrames(again, 0x2D)) != 0 || len(findOpFrames(again, 0x15)) != 0 {
		t.Fatalf("已开窗再点应零应答: %d 帧", len(again))
	}

	// 全部拾取（客户端倒序连发）：末格关窗，箱内物入包、碎银入账。
	money := f.pl.roleState.Money
	for slot := int32(4); slot >= 1; slot-- {
		f.s.dispatchCustom(f.pl, makePickupCustom(slot))
	}
	if len(findOpFrames(f.take(), 0x16)) != 1 {
		t.Fatal("拾空应发一张 0x16 关窗")
	}
	got := map[string]int{}
	for _, item := range f.pl.roleState.BagItems {
		got[item.ConfigID] += item.Amount
	}
	if got["cloth_b0001"] != 1 || got["yaopin_00100"] != 5 || f.pl.roleState.Money != money+500 {
		t.Fatalf("拾取入包异常: %v money=%d→%d", got, money, f.pl.roleState.Money)
	}
	if f.pl.openLoot != nil || f.monster.loot != nil {
		t.Fatal("拾空后箱与窗都该收掉")
	}

	// 拾空后 DestroyTime1（3s）清尸；隔刷新间隔回场（带掉落开的箱按 60s 停留计，
	// 重生恒在停留之后）。
	f.advance(3 * time.Second)
	f.s.CombatPump()
	removed := f.take()
	if len(findOpFrames(removed, 0x0E)) != 1 || f.pl.npcVisible[obj] {
		t.Fatalf("拾空 3s 后应发 0x0E 清尸: %d 帧", len(removed))
	}
	f.advance(30 * time.Second)
	f.s.CombatPump()
	f.take()
	if !f.monster.isDead() {
		t.Fatal("停留期没到不该回场")
	}
	f.advance(31 * time.Second)
	f.s.CombatPump()
	back := findOpFrames(f.take(), 0x28)
	if f.monster.isDead() || catalog.isDead(obj) || len(back) != 1 || f.pl.npcVisible == nil || !f.pl.npcVisible[obj] {
		t.Fatalf("宝箱应回场: dead=%t catalogDead=%t 0x28=%d visible=%t",
			f.monster.isDead(), catalog.isDead(obj), len(back), f.pl.npcVisible[obj])
	}
}

// TestWorldChestNoLootKeepsChest 开不出东西的箱子不消耗：gm loot off 时点击只有
// 选中双帧，箱子不进死亡态、没有战斗体上的箱。
func TestWorldChestNoLootKeepsChest(t *testing.T) {
	resetLootTestGlobals(t)
	chestDrops(t)
	f := newChestFixture(t, map[string]string{"WorldDropID": "ChestPack"}, 10*time.Second)
	t.Setenv("NINEYIN_LOOT_MODE", "off")
	resetLootModeHot()
	f.chestClick()
	frames := f.take()
	if ops := opOf(frames); string(ops) != string([]byte{0x10, 0x10}) {
		t.Fatalf("空手的箱子应只回选中双帧: % x", ops)
	}
	if fighter := f.s.existingFighter(f.scene, f.monster.spawn.ObjectID); fighter != nil && fighter.isDead() {
		t.Fatal("开不出东西不该消耗箱子")
	}
}

// TestRollChestLootAttempts 兜底档连掷：空手就再来，至多 3 次；loot off 一次即停。
func TestRollChestLootAttempts(t *testing.T) {
	calls := 0
	box := &npcLootBox{}
	roll := func() *npcLootBox {
		calls++
		if calls < 3 {
			return nil
		}
		return box
	}
	if got := rollChestLoot(chestLootAttempts, roll, false); got != box || calls != 3 {
		t.Fatalf("第 3 掷应拿到箱: got=%v calls=%d", got != nil, calls)
	}
	calls = 0
	if got := rollChestLoot(chestLootAttempts, func() *npcLootBox { calls++; return nil }, false); got != nil || calls != chestLootAttempts {
		t.Fatalf("全空手应恰掷 %d 次: got=%v calls=%d", chestLootAttempts, got != nil, calls)
	}
	calls = 0
	if got := rollChestLoot(chestLootAttempts, roll, true); got != nil || calls != 1 {
		t.Fatalf("loot off 应一次即停: got=%v calls=%d", got != nil, calls)
	}
}

// TestWorldChestNoRefreshStaysGone 没给刷新时间的箱子开完不回（兜底档的箱子
// 不该每半分钟白刷一回）。
func TestWorldChestNoRefreshStaysGone(t *testing.T) {
	resetLootTestGlobals(t)
	chestDrops(t)
	f := newChestFixture(t, map[string]string{"WorldDropID": "ChestPack"}, 0)
	t.Setenv("NINEYIN_LOOT_MODE", "always")
	obj := f.monster.spawn.ObjectID
	f.chestClick()
	f.take()
	for slot := int32(4); slot >= 1; slot-- {
		f.s.dispatchCustom(f.pl, makePickupCustom(slot))
	}
	f.take()
	f.advance(10 * time.Minute)
	f.s.CombatPump()
	f.take()
	if !f.monster.isDead() || !f.s.sceneNPCCatalog(f.scene).isDead(obj) {
		t.Fatal("没给刷新时间的宝箱不该回场")
	}
	if f.pl.npcVisible[obj] {
		t.Fatal("清尸后不该再在眼前")
	}
}

// TestGmChestCommand gm chest：面前生成（缺省镀银宝箱）、列附近、报错面。
func TestGmChestCommand(t *testing.T) {
	_, pl, frames, gm := newGmDebugFixture(t)
	root := npcfeed.ResolveRoot()
	if root == "" {
		t.Skip("NPC 数据根缺席")
	}
	templates, _, err := npcfeed.LoadStore(root)
	if err != nil {
		t.Skipf("NPC 模板树缺席: %v", err)
	}
	if _, ok := templates[chestGMTemplate]; !ok {
		t.Skipf("模板 %s 不在树里", chestGMTemplate)
	}
	var plain string
	for id, row := range templates {
		if row.Script == "CommonNpc" && row.Attrs["Resource"] != "" {
			plain = id
			break
		}
	}
	pl.npcMu.Lock()
	pl.npcScene = "chest_gm_test"
	pl.npcVisible = map[uint32]bool{}
	pl.npcMu.Unlock()
	pl.roleState.Position = [4]float64{100, 5, 200, 0}

	if out := gm("chest", "acct"); !strings.Contains(out, "usage") {
		t.Fatalf("裸命令 = %q", out)
	}
	out := gm("chest", "acct", "spawn")
	if !strings.Contains(out, "已生成在面前") || !strings.Contains(out, chestGMTemplate) {
		t.Fatalf("spawn = %q", out)
	}
	if len(findOpFrames(*frames, 0x28)) != 1 {
		t.Fatalf("spawn 应发一张物化帧: %d", len(*frames))
	}
	var spawned uint32
	for id := range pl.npcVisible {
		spawned = id
	}
	if spawned == 0 {
		t.Fatal("生成的宝箱应登记进视口")
	}
	out = gm("chest", "acct", "near")
	if !strings.Contains(out, "1 只宝箱") || !strings.Contains(out, chestGMTemplate) || !strings.Contains(out, "未开") {
		t.Fatalf("near = %q", out)
	}
	if out := gm("chest", "acct", "near", "abc"); !strings.Contains(out, "不是正数") {
		t.Fatalf("near 半径非法 = %q", out)
	}
	if out := gm("chest", "acct", "spawn", "NoSuchChest"); !strings.Contains(out, "缺席") {
		t.Fatalf("不存在的模板 = %q", out)
	}
	if plain != "" {
		if out := gm("chest", "acct", "spawn", plain); !strings.Contains(out, "不是宝箱") {
			t.Fatalf("非宝箱模板 = %q", out)
		}
	}
}
