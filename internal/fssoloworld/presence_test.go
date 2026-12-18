package fssoloworld

// presence_test.go 玩家互见（最小互见，用户 2026-12-04 晚裁决；官服形态见 docs/official/
// 群战包解码定版与受控机制勘误.md §九）：同场景两个玩家的进场建档（0x28 Type=2，0x46 明文）、
// 离场拆除（0x0E）、位移转发（0x21 记录：行走 / 停止两种，官服不给玩家发 State）、外观增量
//（0x2D 只带变化项，撤掉显式回空）、不同场景互不可见、关停开关、下线 / 切图重入重建、上下马。
// 外观数据树复用 displaymode_test.go 的 displayFixture；上下马用 mount_test.go 的夹具。

import (
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

const presenceScene = "born03"

// 三个测试玩家的进场 ident（甲 9 / 乙 10 / 丙 11）。
var (
	presenceIDA = wireIdent{objectID: 0x0E000101, ownerID: 0x1001}
	presenceIDB = wireIdent{objectID: 0x0E000102, ownerID: 0x1002}
	presenceIDC = wireIdent{objectID: 0x0E000103, ownerID: 0x1003}
)

// presenceJoin 再添一个同场景的在线玩家（已进场态：场景目录名、ident、位置、名字）。
func presenceJoin(s *Server, conn uint32, name string, id wireIdent, pos [4]float64) *Player {
	pl := s.players.AddPlayer(conn, 0, "")
	pl.State, pl.haveRoleState = PlOnline, true
	pl.posSaveAt = time.Now().Add(time.Hour)
	pl.roleState.Sex = 1
	pl.roleState.Position = pos
	s.players.SetupPlayerName(conn, 0, name)
	pl.npcScene = presenceScene
	pl.setWireIdent(id)
	return pl
}

// presencePair 同场景两个玩家：甲 9（displayFixture 那一身：真装备衣裤鞋帽 + 身份装整套 + 时装
// 三件 + 衣帽卡 / 剑卡 / 披风卡 / 面具卡）叫 Alpha、乙 10（只穿剑 + 布衣）叫 Beta。
func presencePair(t *testing.T) (*Server, *Player, *Player) {
	t.Helper()
	s, a := displayFixture(t)
	a.roleState.Position = [4]float64{10, 0, 20, 1}
	s.players.SetupPlayerName(9, 0, "Alpha")
	a.npcScene = presenceScene
	a.setWireIdent(presenceIDA)
	b := presenceJoin(s, 10, "Beta", presenceIDB, [4]float64{30, 0, 40, 2})
	b.roleState.Equips = []rolestate.EquipItem{
		{Slot: 22, ConfigID: "sword_b0001", EquipType: "Weapon", ItemType: 102, Seq: 100, UID: "u-sword"},
		{Slot: 3, ConfigID: "cloth_b0001", EquipType: "Cloth", ItemType: 141, Seq: 101, UID: "u-cloth"},
	}
	return s, a, b
}

// presenceObject 帧里的对象号要对上（obj / own 在 off / off+4）。
func presenceObject(t *testing.T, frame []byte, off int, id wireIdent) {
	t.Helper()
	if len(frame) < off+8 {
		t.Fatalf("帧截断: %x", frame)
	}
	if obj, own := binary.LittleEndian.Uint32(frame[off:]), binary.LittleEndian.Uint32(frame[off+4:]); obj != id.objectID || own != id.ownerID {
		t.Fatalf("obj/own=%08X/%08X want %08X/%08X（帧 %x）", obj, own, id.objectID, id.ownerID, frame[:min(len(frame), 16)])
	}
}

func presenceFloat32(frame []byte, off int) float32 {
	return math.Float32frombits(binary.LittleEndian.Uint32(frame[off:]))
}

// presenceBuild 解一帧玩家建档（0x28 0x46）：头部长度自洽、对象号、变换块 = 当前位、站立标志 0；
// 返回属性表。
func presenceBuild(t *testing.T, frame []byte, id wireIdent, pos [4]float32) map[string]string {
	t.Helper()
	if len(frame) < 72 || frame[0] != 0x28 || frame[1] != 0x46 {
		t.Fatalf("不是玩家建档帧: %x", frame[:min(len(frame), 16)])
	}
	if got := binary.LittleEndian.Uint32(frame[2:]); int(got) != len(frame)-1 {
		t.Fatalf("帧长-1=%d want %d", got, len(frame)-1)
	}
	if got := binary.LittleEndian.Uint32(frame[6:]); int(got) != len(frame)-10 {
		t.Fatalf("体长=%d want %d", got, len(frame)-10)
	}
	presenceObject(t, frame, 10, id)
	for _, base := range []int{18, 34} { // posA / posB
		at := [4]float32{presenceFloat32(frame, base), presenceFloat32(frame, base+4), presenceFloat32(frame, base+8), presenceFloat32(frame, base+12)}
		if at != pos {
			t.Fatalf("变换块位置=%v want %v", at, pos)
		}
	}
	for _, off := range []int{50, 54, 58, 62, 66} { // 比例组 / 标志
		if raw := binary.LittleEndian.Uint32(frame[off:]); raw != 0 {
			t.Fatalf("偏移 %d 应为 0，得 %#x", off, raw)
		}
	}
	return decodePropsAt(t, frame, 70, 72)
}

// presenceBuildsOf 帧序里某个玩家的建档帧（按对象号挑——走真实入口的用例里还会夹着 NPC 建档）。
func presenceBuildsOf(frames [][]byte, id wireIdent) [][]byte {
	var out [][]byte
	for _, frame := range frames {
		if len(frame) >= 72 && frame[0] == 0x28 &&
			binary.LittleEndian.Uint32(frame[10:]) == id.objectID && binary.LittleEndian.Uint32(frame[14:]) == id.ownerID {
			out = append(out, frame)
		}
	}
	return out
}

// presenceDelta 解一帧单对象外观增量（0x2D）：只有这一个对象、对象号对得上。
func presenceDelta(t *testing.T, frame []byte, id wireIdent) map[string]string {
	t.Helper()
	if len(frame) < 13 || frame[0] != 0x2D || binary.LittleEndian.Uint16(frame[1:]) != 1 {
		t.Fatalf("不是单对象外观增量帧: %x", frame[:min(len(frame), 16)])
	}
	presenceObject(t, frame, 3, id)
	return decodePropsAt(t, frame, 11, 13)
}

func presenceRemoved(frame []byte, id wireIdent) bool {
	return len(frame) == 9 && frame[0] == 0x0E &&
		binary.LittleEndian.Uint32(frame[1:]) == id.objectID && binary.LittleEndian.Uint32(frame[5:]) == id.ownerID
}

// presenceRec 一条 0x21 位移记录的全部字段（官服 44 字节条目：目的地 x/y/z/朝向、速度、rotate、
// Motion2 / 3、标志位）。
type presenceRec struct {
	dest                  [4]float32
	speed, rotate, m2, m3 float32
	flags                 uint32
}

// presenceEntry 解一帧单条 0x21：只有这一个对象、对象号对得上。
func presenceEntry(t *testing.T, frame []byte, id wireIdent) presenceRec {
	t.Helper()
	if len(frame) != 47 || frame[0] != 0x21 || binary.LittleEndian.Uint16(frame[1:]) != 1 {
		t.Fatalf("不是单条 0x21: %x", frame[:min(len(frame), 16)])
	}
	presenceObject(t, frame, 3, id)
	return presenceRec{
		dest:  [4]float32{presenceFloat32(frame, 11), presenceFloat32(frame, 15), presenceFloat32(frame, 19), presenceFloat32(frame, 23)},
		speed: presenceFloat32(frame, 27), rotate: presenceFloat32(frame, 31),
		m2: presenceFloat32(frame, 35), m3: presenceFloat32(frame, 39),
		flags: binary.LittleEndian.Uint32(frame[43:]),
	}
}

// presenceLocation 解一帧 0x1F 位置帧（25B）：对象号对得上，返回位置四元组。
func presenceLocation(t *testing.T, frame []byte, id wireIdent) [4]float32 {
	t.Helper()
	if len(frame) != 25 || frame[0] != 0x1F {
		t.Fatalf("不是 0x1F 位置帧: %x", frame[:min(len(frame), 16)])
	}
	presenceObject(t, frame, 1, id)
	return [4]float32{presenceFloat32(frame, 9), presenceFloat32(frame, 13), presenceFloat32(frame, 17), presenceFloat32(frame, 21)}
}

// presenceWalkReport 甲给服务端报一条行走（C2S 15 state 7 长式：x / y / z、目的地、速度；idx9
// 官服恒 3.14 不是朝向），返回乙收到的帧。
func presenceWalkReport(s *Server, t *testing.T, a, b *Player, x, y, z, destX, destZ, speed float32) [][]byte {
	t.Helper()
	return cardCapture(t, b, func() {
		s.handleMovementUpload(a, customMsg(15, customInt(0xA000), customInt(7),
			customFloat32(x), customFloat32(y), customFloat32(z),
			customFloat32(destX), customFloat32(destZ), customFloat32(speed), customFloat32(3.14), customInt(1)))
	})
}

// motionPacket 67B 位移包（C2S 15 短式：停步 / 原地转向上报）：21 字节头之后 [u16 n] 与
// TVarList 值 [15, intent, state=4, x, y, z, 朝向, i64 clock]。
func motionPacket(x, y, z, orient float32) []byte {
	return motionPacketOf(4, x, y, z, orient)
}

// motionPacketOf 任意 state 的 67B 位移包（线形同上）。
func motionPacketOf(state int32, x, y, z, orient float32) []byte {
	frame := make([]byte, 67)
	frame[0] = 0x0A
	binary.LittleEndian.PutUint16(frame[0x15:], 8)
	at := 0x17
	for _, v := range [][2]uint32{{2, 15}, {2, 0xA0000000}, {2, uint32(state)}, {4, math.Float32bits(x)}, {4, math.Float32bits(y)},
		{4, math.Float32bits(z)}, {4, math.Float32bits(orient)}} {
		frame[at] = byte(v[0])
		binary.LittleEndian.PutUint32(frame[at+1:], v[1])
		at += 5
	}
	frame[at] = 3
	binary.LittleEndian.PutUint64(frame[at+1:], 10303774)
	return frame
}

func presenceHas(props map[string]string, want map[string]string) bool {
	for name, value := range want {
		if props[name] != value {
			return false
		}
	}
	return len(props) == len(want)
}

// 进场：先来的收后来者的建档、后来者收先来者的（0x46 明文：对象号、变换块 = 当前位、站立
// 标志 0、属性与自己的 0x0D 同源）；第三个进来一次收两份；离场：看得到他的人收 0x0E；重进
// 重新建档。
func TestPresenceEnterLeave(t *testing.T) {
	s, a, b := presencePair(t)
	if got := cardCapture(t, a, func() { s.presenceEnter(a) }); len(got) != 0 {
		t.Fatalf("场景里没人时进场不应发帧：%x", got)
	}
	var toA, toB [][]byte
	toA = cardCapture(t, a, func() {
		toB = cardCapture(t, b, func() { s.presenceEnter(b) })
	})
	// 乙看甲：江湖装档——卡衣帽顶在真装备上、裤鞋是真装备、剑卡 / 披风卡 / 面具卡都在（官服
	// 2026-12-06 服装切换包：风物志跟江湖装档）；不带档位、不带时装 / 身份装件。
	if len(toB) != 1 {
		t.Fatalf("乙应只收甲的一份建档，得 %d 帧：%x", len(toB), opOf(toB))
	}
	// 卡帽（卡牌头模）在位 Hair 照带——官服形：戴卡牌 / 整套头模的玩家建档同样带 Hair=g_hairX
	// （群战包 541 人全带）；此前这里清空，2026-12-09 订正。
	got := presenceBuild(t, toB[0], presenceIDA, [4]float32{10, 0, 20, 1})
	for name, want := range map[string]string{
		"Name": "Alpha", "Type": "2", "BodyType": "2", "Cloth": cardTestCloth, "Pants": equipPants,
		"Shoes": equipShoes, "Hat": cardTestHat, "Weapon": cardTestSword, "ActionSet": "2h",
		"Hair": entergen.HairModel(&a.roleState), "Cloak": cardTestCloak, "CurMaskCard": "310",
	} {
		if got[name] != want {
			t.Fatalf("乙看甲 %s=%q want %q（%v）", name, got[name], want, got)
		}
	}
	// WeaponMode 不进建档。
	for _, name := range []string{"ShowEquipType", "WeaponMode", "WeaponName", "Mount", "CurRiderType", "ShotWeapon"} {
		if _, has := got[name]; has {
			t.Fatalf("乙看甲不应带 %s：%v", name, got)
		}
	}
	// 甲看乙：没帽——帽位回填发型、**照发 Hat＝发型**（官服无帽玩家的旁观者建档就是这个形；
	// 只带 Hair 是光头，TestPresenceHatBackfillsHair）、没穿裤鞋（空槽基线）、同样的剑。
	if len(toA) != 1 {
		t.Fatalf("甲应只收乙的一份建档，得 %d 帧：%x", len(toA), opOf(toA))
	}
	got = presenceBuild(t, toA[0], presenceIDB, [4]float32{30, 0, 40, 2})
	for name, want := range map[string]string{
		"Name": "Beta", "Type": "2", "Cloth": equipCloth, "Pants": barePants, "Shoes": bareShoes,
		"Weapon": cardTestWeapon, "ActionSet": "2h", "Hair": entergen.HairModel(&b.roleState),
		"Hat": entergen.HairModel(&b.roleState),
	} {
		if got[name] != want {
			t.Fatalf("甲看乙 %s=%q want %q（%v）", name, got[name], want, got)
		}
	}
	for _, name := range []string{"ShowEquipType"} {
		if _, has := got[name]; has {
			t.Fatalf("甲看乙不应带 %s：%v", name, got)
		}
	}

	// 丙进场：甲 / 乙各收丙一份；丙一次收甲乙两份。（丙离甲 42 米、离乙 14 米，都在视口内。）
	c := presenceJoin(s, 11, "Gamma", presenceIDC, [4]float64{40, 0, 50, 3})
	var toC [][]byte
	toA = cardCapture(t, a, func() {
		toB = cardCapture(t, b, func() {
			toC = cardCapture(t, c, func() { s.presenceEnter(c) })
		})
	})
	if len(toA) != 1 || len(toB) != 1 || len(toC) != 2 {
		t.Fatalf("丙进场：甲 %d 乙 %d 丙 %d 帧，want 1/1/2", len(toA), len(toB), len(toC))
	}
	if got = presenceBuild(t, toA[0], presenceIDC, [4]float32{40, 0, 50, 3}); got["Name"] != "Gamma" {
		t.Fatalf("甲看丙=%v", got)
	}
	if got = presenceBuild(t, toC[0], presenceIDA, [4]float32{10, 0, 20, 1}); got["Name"] != "Alpha" {
		t.Fatalf("丙第一份应是甲：%v", got)
	}
	if got = presenceBuild(t, toC[1], presenceIDB, [4]float32{30, 0, 40, 2}); got["Name"] != "Beta" {
		t.Fatalf("丙第二份应是乙：%v", got)
	}

	// 乙离场：甲 / 丙收乙的 0x0E；乙自己零帧（拆除帧只发给看得到他的人）。
	toC = nil
	toA = cardCapture(t, a, func() {
		toB = cardCapture(t, b, func() {
			toC = cardCapture(t, c, func() { s.presenceLeave(b) })
		})
	})
	if len(toA) != 1 || !presenceRemoved(toA[0], presenceIDB) || len(toC) != 1 || !presenceRemoved(toC[0], presenceIDB) || len(toB) != 0 {
		t.Fatalf("乙离场：甲 %x 乙 %x 丙 %x", toA, toB, toC)
	}
	// 不在场景里再离场：零帧。
	if toC = cardCapture(t, c, func() { s.presenceLeave(b) }); len(toC) != 0 {
		t.Fatalf("不在场景里离场应零帧：%x", toC)
	}
	// 乙重进：甲 / 丙重新收乙的建档，乙收甲 / 丙的。
	toA = cardCapture(t, a, func() {
		toC = cardCapture(t, c, func() {
			toB = cardCapture(t, b, func() { s.presenceEnter(b) })
		})
	})
	if len(toA) != 1 || len(toC) != 1 || len(toB) != 2 {
		t.Fatalf("乙重进：甲 %d 丙 %d 乙 %d 帧，want 1/1/2", len(toA), len(toC), len(toB))
	}
	if got = presenceBuild(t, toB[1], presenceIDC, [4]float32{40, 0, 50, 3}); got["Name"] != "Gamma" {
		t.Fatalf("乙重进第二份应是丙：%v", got)
	}
}

// 外观增量：只带变化项、不带 ShowEquipType；整体装盖住的部位与撤掉的装饰显式清空串（官服
// 服装切换包切整套：Pants / Shoes 推空串；披风卡只在江湖装档，切走时 Cloak 推空串）；武器卡 /
// 面具卡三档都在，切档不带；没变不重发。
func TestPresenceAppearanceDelta(t *testing.T) {
	s, a, b := presencePair(t)
	s.presenceEnter(a)
	s.presenceEnter(b)
	if got := cardCapture(t, b, func() { s.pushEquipAppearance(a) }); len(got) != 0 {
		t.Fatalf("外观没变不应重发：%x", got)
	}
	switchTo := func(show int32) map[string]string {
		t.Helper()
		frames := cardCapture(t, b, func() { s.handleShowEquipType(a, attireMsg(61, show, "")) })
		if len(frames) != 1 {
			t.Fatalf("61 → %d：旁观者应只收一帧 0x2D，得 %d 帧：%x", show, len(frames), opOf(frames))
		}
		return presenceDelta(t, frames[0], presenceIDA)
	}
	// 江湖装 → 身份装：衣帽换成整套的；suit_a 是整体装，被盖住的裤 / 鞋显式推空串（官服切整套
	// Pants / Shoes=''，不是不渲染的占位模型，也不是空槽的裸身 000 族）；披风卡不在这一档 → 清；
	// 武器卡 / 面具卡两档都在，没变不带。
	got := switchTo(1)
	if want := map[string]string{"Cloth": cardTestSuitACloth, "Hat": cardTestSuitAHat,
		"Pants": "", "Shoes": "", "Cloak": ""}; !presenceHas(got, want) {
		t.Fatalf("切身份装旁观者收=%v want %v", got, want)
	}
	// 身份装 → 时装：分件的衣帽鞋；卡衣帽不显示。外套 fashion_coat_a 声明裤不渲染、整套也盖着
	// 裤 → 裤两档都是空串，没变不带。武器卡 / 面具卡没变不带。
	got = switchTo(2)
	if want := map[string]string{
		"Cloth": fashionTestCoatCloth, "Hat": fashionTestHat, "Shoes": fashionTestShoes,
	}; !presenceHas(got, want) {
		t.Fatalf("切时装旁观者收=%v want %v", got, want)
	}
	// 时装 → 江湖装：衣帽换成卡牌的、裤鞋回真实装备（外套不再盖着裤）；披风卡回到这一档。
	got = switchTo(0)
	if want := map[string]string{
		"Cloth": cardTestCloth, "Hat": cardTestHat, "Pants": equipPants, "Shoes": equipShoes, "Cloak": cardTestCloak,
	}; !presenceHas(got, want) {
		t.Fatalf("切回江湖装旁观者收=%v want %v", got, want)
	}
	// 同档再按：零帧。
	if again := cardCapture(t, b, func() { s.handleShowEquipType(a, attireMsg(61, 0, "")) }); len(again) != 0 {
		t.Fatalf("档位没变不应重发：%x", again)
	}
	// 没人看（乙已离场）：外观变了也零帧。
	s.presenceLeave(b)
	if got := cardCapture(t, b, func() { s.handleShowEquipType(a, attireMsg(61, 1, "")) }); len(got) != 0 {
		t.Fatalf("没人看时不应发：%x", got)
	}
	// 乙回场收到的建档就是此刻的外观（整体装：裤鞋盖住、帽是整套的）。
	fresh := cardCapture(t, b, func() { s.presenceEnter(b) })
	found := false
	for _, f := range fresh {
		if f[0] == 0x28 && binary.LittleEndian.Uint32(f[10:]) == presenceIDA.objectID {
			found = true
			if props := presenceBuild(t, f, presenceIDA, [4]float32{10, 0, 20, 1}); props["Cloth"] != cardTestSuitACloth || props["Hat"] != cardTestSuitAHat {
				t.Fatalf("乙回场看甲=%v", props)
			} else if _, has := props["Pants"]; has {
				t.Fatalf("整体装盖住的裤不应进建档：%v", props)
			}
		}
	}
	if !found {
		t.Fatalf("乙回场应收甲的建档：%x", fresh)
	}
}

// 帽位回填发型走通到帧上：没帽的玩家在别人眼里带 Hat＝发型（官服无帽玩家的旁观者建档就是这个
// 形；只带 Hair 是光头——2026-12-08 真机「AI 玩家模型没有头发」，entergen/bystander.go）。戴上
// 真帽 → 旁观者收 Hat＝帽模型、Hair 不动；脱帽 → 收 Hat＝发型（非空，不是清空值——清空值只给
// 被服装盖住的帽位）；没变不重发；脱帽后进视口的人收到的建档同样带 Hat＝发型。
func TestPresenceHatBackfillsHair(t *testing.T) {
	s, a, b := presencePair(t)
	s.presenceEnter(a)
	toA := cardCapture(t, a, func() { s.presenceEnter(b) })
	if len(toA) != 1 {
		t.Fatalf("甲应只收乙的一份建档，得 %d 帧：%x", len(toA), opOf(toA))
	}
	hair := entergen.HairModel(&b.roleState)
	if got := presenceBuild(t, toA[0], presenceIDB, [4]float32{30, 0, 40, 2}); hair == "" || got["Hat"] != hair || got["Hair"] != hair {
		t.Fatalf("没帽的乙在甲眼里应带 Hat＝发型 %q：%v", hair, got)
	}
	delta := func(where string, run func()) map[string]string {
		t.Helper()
		frames := cardCapture(t, a, run)
		if len(frames) != 1 || frames[0][0] != 0x2D {
			t.Fatalf("%s：甲应只收一帧 0x2D，得 %d 帧：%x", where, len(frames), opOf(frames))
		}
		return presenceDelta(t, frames[0], presenceIDB)
	}
	// 戴上真帽（夹具里 helmet_daxia_30301 有外观数据）：只推 Hat＝帽模型，Hair 不动。
	b.roleState.Equips = append(b.roleState.Equips, rolestate.EquipItem{
		Slot: entergen.EquipSlotHat, ConfigID: "helmet_daxia_30301", EquipType: "Hat", ItemType: 140, Seq: 103, UID: "u-hat",
	})
	hat := entergen.EquipSlotModel(&b.roleState, entergen.EquipSlotHat)
	if hat == "" || hat == hair || hat != attireHatModel {
		t.Fatalf("夹具的真帽应有帽模型：%q", hat)
	}
	if got := delta("戴帽", func() { s.pushEquipAppearance(b) }); !presenceHas(got, map[string]string{"Hat": hat}) || len(got) != 1 {
		t.Fatalf("戴帽后甲收=%v want 只有 Hat=%q", got, hat)
	}
	// 脱帽：只推 Hat＝发型（非空）。
	b.roleState.Equips = b.roleState.Equips[:len(b.roleState.Equips)-1]
	if got := delta("脱帽", func() { s.pushEquipAppearance(b) }); !presenceHas(got, map[string]string{"Hat": hair}) || len(got) != 1 {
		t.Fatalf("脱帽后甲收=%v want 只有 Hat＝发型 %q（不是空串）", got, hair)
	}
	if again := cardCapture(t, a, func() { s.pushEquipAppearance(b) }); len(again) != 0 {
		t.Fatalf("外观没变不应重发：%x", again)
	}
	// 脱帽后进视口的人：建档同样带 Hat＝发型。
	c := presenceJoin(s, 11, "Gamma", presenceIDC, [4]float64{50, 0, 60, 3})
	found := false
	for _, f := range cardCapture(t, c, func() { s.presenceEnter(c) }) {
		if f[0] == 0x28 && binary.LittleEndian.Uint32(f[10:]) == presenceIDB.objectID {
			found = true
			if got := presenceBuild(t, f, presenceIDB, [4]float32{30, 0, 40, 2}); got["Hat"] != hair || got["Hair"] != hair {
				t.Fatalf("丙看乙（脱帽后）=%v want Hat＝Hair＝%q", got, hair)
			}
		}
	}
	if !found {
		t.Fatal("丙进场应收乙的建档")
	}
}

// presenceLookValue 外观属性的比较值：建档 / 物化里缺省的串按空串、CurMaskCard 按 0。被整体
// 装盖住的裤 / 鞋两条通道说法相同：建档不带，0x2D 推空串。
func presenceLookValue(props map[string]string, name string) string {
	if value, has := props[name]; has {
		return value
	}
	if name == "CurMaskCard" {
		return "0"
	}
	return ""
}

// 旁观者手里的外观 ≡ 此刻重新建档：61 切档、180 穿脱卡、19 穿卸 / 互换身份装、脱穿真裤之后，
// 乙依次落到 0x2D 增量上的外观属性都等于甲此刻重新建档会带的（漏一处接线 / 清空值不对
// 都会在这里露出来）。
func TestPresenceViewMatchesFreshFrame(t *testing.T) {
	s, a, b := presencePair(t)
	s.presenceEnter(a)
	s.presenceEnter(b)
	view := map[string]string{} // 乙手里甲的外观（建档 + 0x2D 增量依次落到客户端）
	apply := func(frames [][]byte) {
		t.Helper()
		for _, f := range frames {
			switch f[0] {
			case 0x28:
				for name, value := range presenceBuild(t, f, presenceIDA, [4]float32{10, 0, 20, 1}) {
					view[name] = value
				}
			case 0x2D:
				for name, value := range presenceDelta(t, f, presenceIDA) {
					view[name] = value
				}
			}
		}
	}
	apply(cardCapture(t, b, func() { s.presenceEnter(b) }))
	check := func(where string) {
		t.Helper()
		frame, err := s.bystanderFrame(a)
		if err != nil {
			t.Fatal(err)
		}
		fresh := presenceBuild(t, frame, presenceIDA, [4]float32{10, 0, 20, 1})
		for _, name := range entergen.BystanderLookNames() {
			if got, want := presenceLookValue(view, name), presenceLookValue(fresh, name); got != want {
				t.Fatalf("%s 后旁观者 %s=%q，重新建档=%q\n旁观者=%v\n建档=%v", where, name, got, want, view, fresh)
			}
		}
	}
	act := func(where string, run func()) {
		t.Helper()
		frames := cardCapture(t, b, run)
		for _, f := range frames {
			if f[0] != 0x2D {
				t.Fatalf("%s：旁观者只应收外观增量，得 %x", where, f[0])
			}
		}
		apply(frames)
		check(where)
	}
	switchTo := func(show int32) {
		act(fmt.Sprintf("61 → %d", show), func() { s.handleShowEquipType(a, attireMsg(61, show, "")) })
	}
	wire := int32(entergen.BagWireViewOf(2))

	for _, next := range []int32{2, 1, 0, 1, 2} {
		switchTo(next)
	}
	// 时装档运行期穿脱卡：全脱 → 逐张穿回 → 保存形象去掉披风卡。
	act("时装档全脱卡", func() { s.handleCard(a, cardMsg(cardInt(180), cardInt(1))) })
	for _, id := range []string{"9", "5", "310", "300"} {
		act("时装档穿卡 "+id, func() { s.handleCard(a, cardMsg(cardInt(180), cardInt(0), cardText(id))) })
	}
	act("时装档保存形象去掉披风卡", func() { s.cardSave(a, []int32{9, 5, 310}) })

	// 身份装档：卸整套回装备外观、再造件穿上；真裤脱了（空槽）再穿回。
	switchTo(1)
	act("身份装档卸整套", func() { s.handleFashionSuit(a, cardMsg(cardInt(19), cardInt(2), cardText("Suit"))) })
	act("身份装档穿整套", func() { s.handleFashionSuit(a, cardMsg(cardInt(19), cardInt(1), cardText("suit_a"))) })
	act("身份装档脱真裤", func() { s.moveUnequip(a, entergen.EquipSlotPants, wire, 0) })
	bagView, slot, found := s.fashionBagIndexOf(a, "pants_b0002")
	if !found {
		t.Fatal("脱下的裤应在装备页")
	}
	act("身份装档穿回真裤", func() {
		s.moveEquip(a, int32(entergen.BagWireViewOf(bagView)), int32(slot), entergen.EquipSlotPants)
	})
	// 整体装 ↔ 分件装互换：盖住的裤鞋 ↔ 真实装备的裤 / 裤包的裤。
	act("身份装档整体换分件", func() { s.handleFashionSuit(a, cardMsg(cardInt(19), cardInt(1), cardText("suit_parts"))) })
	act("身份装档分件换整体", func() { s.handleFashionSuit(a, cardMsg(cardInt(19), cardInt(1), cardText("suit_a"))) })
	switchTo(2)
	act("时装档整体外套换分件", func() { s.handleFashionSuit(a, cardMsg(cardInt(19), cardInt(1), cardText("fashion_coat_p"))) })
	act("时装档分件外套换整体", func() { s.handleFashionSuit(a, cardMsg(cardInt(19), cardInt(1), cardText("fashion_coat_a"))) })
}

// 位移转发（官服群战包 §9.7：客户端位移上报逐条转发，不给玩家发 State）。行走上报（msg15
// state 7 长式）→ 一条行走记录：目的地＝上报的目的地（Y 取当前 Y）、朝向＝当前位置到目的地
// 的方向、速度＝上报速度、rotate＝±π（号＝最短转向的方向）、标志 0x0f01；停步 /
// 原地转向（67B 位移包）→ 一条停止记录：目的地＝当前位、朝向＝上报朝向、速度 0、标志 0；停着
// 没动零帧；腾空各态（起跳 8 / 空中 6）转本人回显的那一条物理记录（2026-12-18 补；静止心跳不
// 转）；起跳上报带的跳跃速度 / 重力记下来，之后记录的 Motion2 / 3 带着，首跳前 0 / 0；骑乘标志
// 0x3104、rotate 0；没人看零帧。
func TestPresenceMove(t *testing.T) {
	s, a, b := presencePair(t)
	s.presenceEnter(a)
	s.presenceEnter(b)
	// 刚建档、位置朝向都没变再报停步：零帧（对象已经在那儿）。
	if got := cardCapture(t, a, func() { s.clientActivity(b, motionPacket(30, 0, 40, 2)) }); len(got) != 0 {
		t.Fatalf("与建档同位同向的停步不应发帧：%x", got)
	}
	// 走：只有一条 0x21 行走记录。目的地在朝向 atan2(2, 3) ≈ 0.59 的方向，比建档朝向 1 往小了转
	// → rotate = −π。
	got := presenceWalkReport(s, t, a, b, 10, 0.5, 20, 12, 23, 4.5)
	if len(got) != 1 || got[0][0] != 0x21 {
		t.Fatalf("行走应只发一条 0x21 记录：%x", opOf(got))
	}
	if e := presenceEntry(t, got[0], presenceIDA); e != (presenceRec{dest: [4]float32{12, 0.5, 23, float32(math.Atan2(2, 3))},
		speed: 4.5, rotate: float32(-math.Pi), flags: 0x0f01}) {
		t.Fatalf("行走记录=%+v", e)
	}
	// 紧接着再报（官服客户端每次点地连报两条）：逐条转发，不节流。
	got = presenceWalkReport(s, t, a, b, 10, 0.5, 20, 11.5, 23, 4.5)
	if len(got) != 1 {
		t.Fatalf("每条行走上报都应转发：%x", opOf(got))
	}
	if e := presenceEntry(t, got[0], presenceIDA); e.dest != [4]float32{11.5, 0.5, 23, float32(math.Atan2(1.5, 3))} {
		t.Fatalf("第二条行走记录=%+v", e)
	}
	// 掉头：从 (11, 21.5) 往 atan2(1, −1) ≈ 2.36 走，比上次的 0.46 往大了转 → rotate = +π。
	got = presenceWalkReport(s, t, a, b, 11, 0.5, 21.5, 12, 20.5, 1.77)
	if len(got) != 1 {
		t.Fatalf("掉头应转发一条：%x", opOf(got))
	}
	if e := presenceEntry(t, got[0], presenceIDA); e != (presenceRec{dest: [4]float32{12, 0.5, 20.5, float32(math.Atan2(1, -1))},
		speed: 1.77, rotate: float32(math.Pi), flags: 0x0f01}) {
		t.Fatalf("掉头行走记录=%+v", e)
	}
	// 往回走（dx < 0）：atan2(−2, 1) 是负的，朝向折到 [0, 2π)。
	got = presenceWalkReport(s, t, a, b, 12, 0.5, 20.5, 10, 21.5, 4.5)
	if len(got) != 1 {
		t.Fatalf("往回走应转发一条：%x", opOf(got))
	}
	if e := presenceEntry(t, got[0], presenceIDA); e.dest != [4]float32{10, 0.5, 21.5, float32(math.Atan2(-2, 1) + 2*math.Pi)} || e.speed != 4.5 {
		t.Fatalf("往回走的记录=%+v", e)
	}
	// 停（67B 位移包）：一条停止记录——目的地＝上报位、朝向＝上报朝向、速度 0、rotate 0、标志 0。
	stop := func(x, y, z, orient float32) [][]byte {
		t.Helper()
		return cardCapture(t, b, func() { s.clientActivity(a, motionPacket(x, y, z, orient)) })
	}
	got = stop(12, 0.5, 20.5, 2.5)
	if len(got) != 1 || got[0][0] != 0x21 {
		t.Fatalf("停步应只发一条 0x21 停止记录：%x", opOf(got))
	}
	if e := presenceEntry(t, got[0], presenceIDA); e != (presenceRec{dest: [4]float32{12, 0.5, 20.5, 2.5}}) {
		t.Fatalf("停止记录=%+v", e)
	}
	// 停着没动（同一包再报）：零帧。
	if again := stop(12, 0.5, 20.5, 2.5); len(again) != 0 {
		t.Fatalf("停着没动不应发帧：%x", again)
	}
	// 原地转向：朝向变了就发一条停止记录带新朝向。
	got = stop(12, 0.5, 20.5, 1.25)
	if len(got) != 1 {
		t.Fatalf("原地转向应转发一条：%x", opOf(got))
	}
	if e := presenceEntry(t, got[0], presenceIDA); e != (presenceRec{dest: [4]float32{12, 0.5, 20.5, 1.25}}) {
		t.Fatalf("原地转向记录=%+v", e)
	}
	// 起转方向以上一次停止记录的朝向（1.25）起算：往正前（−z，朝向 π）走是往大了转 → rotate = +π
	//（若还按上一条行走记录的 5.18 起算，就成了 −π）。
	got = presenceWalkReport(s, t, a, b, 12, 0.5, 20.5, 12, 19.5, 4.5)
	if len(got) != 1 {
		t.Fatalf("停止后再走应转发一条：%x", opOf(got))
	}
	if e := presenceEntry(t, got[0], presenceIDA); e != (presenceRec{dest: [4]float32{12, 0.5, 19.5, float32(math.Pi)},
		speed: 4.5, rotate: float32(math.Pi), flags: 0x0f01}) {
		t.Fatalf("停止后再走的记录=%+v", e)
	}
	// 行走后停在刚才停过的位置（同位同向）：照样发——上一条是行走记录，旁观者那头的对象还在走。
	got = stop(12, 0.5, 20.5, 1.25)
	if len(got) != 1 {
		t.Fatalf("行走后停步应发停止记录：%x", opOf(got))
	}
	// TVarList 形态的停步上报（state 4）也转停止记录（这里只认位置）。
	got = cardCapture(t, b, func() {
		s.handleMovementUpload(a, customMsg(15, customInt(0xA000), customInt(4),
			customFloat32(13), customFloat32(0.5), customFloat32(20.5), customFloat32(9), customInt(1)))
	})
	if len(got) != 1 || got[0][0] != 0x21 {
		t.Fatalf("TVarList 停步应只发一条 0x21 停止记录：%x", opOf(got))
	}
	if e := presenceEntry(t, got[0], presenceIDA); [3]float32(e.dest[:3]) != [3]float32{13, 0.5, 20.5} {
		t.Fatalf("TVarList 停步记录=%+v", e)
	}
	// 骑乘：标志 0x3104、rotate 0。
	a.ride.mounted = true
	got = presenceWalkReport(s, t, a, b, 12, 0.5, 20.5, 14, 22.5, 15)
	a.ride.mounted = false
	if len(got) != 1 {
		t.Fatalf("骑乘行走应转发一条：%x", opOf(got))
	}
	if e := presenceEntry(t, got[0], presenceIDA); e != (presenceRec{dest: [4]float32{14, 0.5, 22.5, float32(math.Atan2(2, 2))},
		speed: 15, flags: 0x3104}) {
		t.Fatalf("骑乘行走记录=%+v", e)
	}
	// 起跳（state 8）/ 空中（state 6）：转本人回显的那一条物理记录（官服旁观者收的就是它，群战包
	// §9.7；2026-12-18 补，此前不转）——标志位＝客户端的移动 id、Motion2 / 3＝上报的（跳跃速度,
	// 重力）、rotate 0、角度取玩家朝向；目的地＝上报的目的地，但 Y 取最近一次地面态上报的 Y（官服
	// 取服务端记的地面高度，空中上报的 y 不用）。
	face := float32(math.Atan2(2, 2)) // 上一条（骑乘行走）的方向
	got = cardCapture(t, b, func() {
		s.handleMovementUpload(a, customMsg(15, customInt(0xA000), customInt(8), customFloat32(12), customFloat32(0.5), customFloat32(20.5),
			customFloat32(14), customFloat32(22.5), customFloat32(4.5), customFloat32(5.5), customFloat32(9.8), customInt(1)))
	})
	if len(got) != 1 || got[0][0] != 0x21 {
		t.Fatalf("起跳应转一条 0x21 物理记录：%x", opOf(got))
	}
	if e := presenceEntry(t, got[0], presenceIDA); e != (presenceRec{dest: [4]float32{14, 0.5, 22.5, face},
		speed: 4.5, m2: 5.5, m3: 9.8, flags: 0xA000}) {
		t.Fatalf("起跳记录=%+v", e)
	}
	// 空中（state 6）：目的地 Y 不取上报的空中 y（1.5），取地面 0.5。
	got = cardCapture(t, b, func() {
		s.handleMovementUpload(a, customMsg(15, customInt(0xA000), customInt(6), customFloat32(12), customFloat32(1.5), customFloat32(20.5),
			customFloat32(14), customFloat32(22.5), customFloat32(4.5), customInt(1)))
	})
	if len(got) != 1 || got[0][0] != 0x21 {
		t.Fatalf("空中应转一条 0x21 物理记录：%x", opOf(got))
	}
	if e := presenceEntry(t, got[0], presenceIDA); e != (presenceRec{dest: [4]float32{14, 0.5, 22.5, face},
		speed: 4.5, m2: 5.5, m3: 9.8, flags: 0xA000}) {
		t.Fatalf("空中记录=%+v", e)
	}
	// 静止心跳（state 5）：零帧。
	if got = cardCapture(t, b, func() {
		s.handleMovementUpload(a, customMsg(15, customInt(0xA000), customInt(5), customFloat32(12), customFloat32(1.5), customFloat32(20.5),
			customFloat32(4.5), customInt(1)))
	}); len(got) != 0 {
		t.Fatalf("静止心跳不应转发：%x", got)
	}
	// 起跳上报（第一条：跳跃速度 5.5、重力 9.8）带的这两个值：之后的行走 / 停止记录 Motion2 / 3
	// 带着它（上面首跳前的记录都是 0 / 0）。
	got = presenceWalkReport(s, t, a, b, 12, 0.5, 20.5, 14, 22.5, 4.5)
	if len(got) != 1 {
		t.Fatalf("起跳后再走应转发一条：%x", opOf(got))
	}
	if e := presenceEntry(t, got[0], presenceIDA); e.m2 != 5.5 || e.m3 != 9.8 {
		t.Fatalf("起跳后的记录应带 (5.5, 9.8)：%+v", e)
	}
	got = stop(12, 0.5, 20.5, 2.5)
	if len(got) != 1 {
		t.Fatalf("起跳后停步应发停止记录：%x", opOf(got))
	}
	if e := presenceEntry(t, got[0], presenceIDA); e.m2 != 5.5 || e.m3 != 9.8 || e.flags != 0 {
		t.Fatalf("起跳后的停止记录应带 (5.5, 9.8)：%+v", e)
	}
	if got = cardCapture(t, b, func() { s.clientActivity(a, motionPacketOf(6, 12, 1.5, 20.5, 1.25)) }); len(got) != 0 {
		t.Fatalf("非 state 4 的 67B 包不应转发：%x", got)
	}
	// 没人看：零帧。
	s.presenceLeave(b)
	if again := presenceWalkReport(s, t, a, b, 60, 0, 70, 62, 73, 4.5); len(again) != 0 {
		t.Fatalf("没人看时不应转发：%x", again)
	}
	if again := stop(60, 0, 70, 1); len(again) != 0 {
		t.Fatalf("没人看时停步不应发帧：%x", again)
	}
}

// 登录物化入口（npcMaterializeSend）：NPC 建档之后做玩家互见——先来的零互见帧，后来者
// 进场两边各收对方的建档。场景目录名以物化时的解析结果为准（全量跑时进程级 NPC 目录
// 可能来自别的数据根，born03 解析出的目录名不一定是它自己），帧序里也可能夹着 NPC 建档。
func TestPresenceMaterializeHook(t *testing.T) {
	s, a, b := presencePair(t)
	a.roleState.Resource, b.roleState.Resource = presenceScene, presenceScene
	a.npcScene, b.npcScene = "", ""
	toA := cardCapture(t, a, func() { s.npcMaterializeSend(a, "test") })
	if a.npcScene == "" {
		t.Fatal("物化后应有场景目录名")
	}
	if len(presenceBuildsOf(toA, presenceIDB)) != 0 {
		t.Fatalf("场景里没人时物化不应有互见帧：%x", toA)
	}
	var toB [][]byte
	toA = cardCapture(t, a, func() {
		toB = cardCapture(t, b, func() { s.npcMaterializeSend(b, "test") })
	})
	if a.npcScene != b.npcScene {
		t.Fatalf("同一资源应解析到同一场景目录：%q / %q", a.npcScene, b.npcScene)
	}
	builds := presenceBuildsOf(toA, presenceIDB)
	if len(builds) != 1 {
		t.Fatalf("物化进场甲应只收乙的一份建档：%x", toA)
	}
	builds = presenceBuildsOf(toB, presenceIDA)
	if len(builds) != 1 {
		t.Fatalf("物化进场乙应只收甲的一份建档：%x", toB)
	}
	if got := presenceBuild(t, builds[0], presenceIDA, [4]float32{10, 0, 20, 1}); got["Name"] != "Alpha" {
		t.Fatalf("物化进场乙看甲=%v", got)
	}
	// 互见关系已建：甲换外观乙收得到。
	got := cardCapture(t, b, func() { s.handleShowEquipType(a, attireMsg(61, 1, "")) })
	if len(got) != 1 || got[0][0] != 0x2D {
		t.Fatalf("物化互见后外观增量应到乙：%x", got)
	}
}

// 同场景传送（transferPlayer 同资源分支）：自己收 0x1F 落位；看得到我的人先收 0x1F（把副本放到
// 落位处——停止记录挪不动它）再收落位处的停止记录；不拆对象。
func TestPresenceTeleport(t *testing.T) {
	s, a, b := presencePair(t)
	a.roleState.Resource = presenceScene
	s.presenceEnter(a)
	s.presenceEnter(b)
	dest, ok := resolveSceneDestination("born03")
	if !ok {
		t.Fatal("born03 应可解析")
	}
	dest.Position = [4]float64{40, 1.5, 50, 2} // 离乙 14 米：落位后仍在视口内
	var toB [][]byte
	toA := cardCapture(t, a, func() {
		toB = cardCapture(t, b, func() {
			if err := s.transferPlayer(a, dest, "test"); err != nil {
				t.Fatalf("teleport: %v", err)
			}
		})
	})
	if len(toA) != 1 || toA[0][0] != 0x1F {
		t.Fatalf("同场景传送自己应只收 0x1F：%x", toA)
	}
	if len(toB) != 2 || toB[0][0] != 0x1F || toB[1][0] != 0x21 {
		t.Fatalf("同场景传送旁观者应收 0x1F 与一条 0x21 停止记录（不拆对象）：%x", opOf(toB))
	}
	if at := presenceLocation(t, toB[0], presenceIDA); at != [4]float32{40, 1.5, 50, 2} {
		t.Fatalf("旁观者位置帧=%v", at)
	}
	if e := presenceEntry(t, toB[1], presenceIDA); e != (presenceRec{dest: [4]float32{40, 1.5, 50, 2}}) {
		t.Fatalf("旁观者停止记录=%+v", e)
	}
}

// 不同场景互不可见（建档 / 位移 / 外观都不发）；进到同一场景才互见。
func TestPresenceDifferentScene(t *testing.T) {
	s, a, b := presencePair(t)
	// 丙离甲 42 米、离乙 14 米（之后换到甲乙的场景时要在视口内）。
	c := presenceJoin(s, 11, "Gamma", presenceIDC, [4]float64{40, 0, 50, 3})
	c.npcScene = "born01"
	var toC [][]byte
	toA := cardCapture(t, a, func() {
		toB := cardCapture(t, b, func() {
			toC = cardCapture(t, c, func() { s.presenceEnter(c) })
		})
		if len(toB) != 0 {
			t.Fatalf("不同场景的丙进场，乙不应收帧：%x", toB)
		}
	})
	if len(toA) != 0 || len(toC) != 0 {
		t.Fatalf("不同场景互不可见：甲 %x 丙 %x", toA, toC)
	}
	s.presenceEnter(a)
	s.presenceEnter(b)
	// 丙在别的场景动 / 换外观：甲乙零帧；甲动：丙零帧。
	var toB [][]byte
	toA = cardCapture(t, a, func() {
		toB = cardCapture(t, b, func() {
			s.presenceStop(c, [4]float64{51, 0, 61, 3})
			s.presenceAppearance(c)
		})
	})
	if len(toA) != 0 || len(toB) != 0 {
		t.Fatalf("别的场景的丙动了，甲 %x 乙 %x 应零帧", toA, toB)
	}
	if toC = presenceWalkReport(s, t, a, c, 11, 0, 21, 13, 23, 4.5); len(toC) != 0 {
		t.Fatalf("甲动，别的场景的丙不应收帧：%x", toC)
	}
	// 丙换到甲乙的场景重进：三人互见。（甲动过之后战斗态已起：丙在甲的建档之后还会收一帧甲的
	// 生存值现值，vitalsCatchup。）
	c.npcScene = presenceScene
	toA = cardCapture(t, a, func() { toC = cardCapture(t, c, func() { s.presenceEnter(c) }) })
	if len(toA) != 1 || len(presenceBuildsOf(toC, presenceIDA)) != 1 || len(presenceBuildsOf(toC, presenceIDB)) != 1 {
		t.Fatalf("丙换场景重进：甲 %d 丙 %x 帧，want 甲 1 / 丙 甲乙各一份建档", len(toA), opOf(toC))
	}
	// 丙看甲用的是甲此刻的位置（上面甲已经挪过位）。
	at := a.roleState.Position
	pos := [4]float32{float32(at[0]), float32(at[1]), float32(at[2]), float32(at[3])}
	if got := presenceBuild(t, presenceBuildsOf(toC, presenceIDA)[0], presenceIDA, pos); got["Name"] != "Alpha" {
		t.Fatalf("丙看甲=%v", got)
	}
	// 丙一进来，先来的甲也把丙记成了互见：丙动，甲收得到。
	toA = cardCapture(t, a, func() { s.presenceStop(c, [4]float64{44, 0, 54, 3}) })
	if len(toA) != 1 || toA[0][0] != 0x21 {
		t.Fatalf("丙被挪位，甲应收一条 0x21 停止记录：%x", toA)
	}
}

// 挂账期下线（ClientReady 之后、首条活动消息之前掉线）：30s 兜底不能再给已移除的玩家物化——
// 物化会走玩家互见，同场景的人会被登记成看得到他，屏幕上留下拆不掉的对象。
func TestPresenceLogoutBeforeMaterialize(t *testing.T) {
	s, a, b := presencePair(t)
	scene := s.resolveSceneDir("", presenceScene)
	a.npcScene = scene
	s.presenceEnter(a)
	b.npcScene = "" // 乙还没物化（挂账中）
	b.roleState.Resource = presenceScene
	s.npcMaterializeArm(b)
	s.playerLeave(b)
	// 兜底到点（等不了 30s，直接调）：账已撤、人已不在册 → 零帧，甲的互见表不变。
	if got := cardCapture(t, a, func() { s.npcMaterializeFallback(b) }); len(got) != 0 {
		t.Fatalf("已下线的玩家不应再物化：%x", got)
	}
	npcPendingMu.Lock()
	_, pending := npcPendingSet[b.Conn1]
	npcPendingMu.Unlock()
	if pending {
		t.Fatalf("下线应撤销物化挂账（conn %d）", b.Conn1)
	}
	presenceMu.Lock()
	peers := len(a.presence.peers)
	presenceMu.Unlock()
	if peers != 0 {
		t.Fatalf("已下线的玩家不应留在互见表里：%d 人", peers)
	}
	// 对照：挂账中的在线玩家兜底照常物化、照常互见（离甲 42 米，视口内）。
	c := presenceJoin(s, 12, "Delta", presenceIDC, [4]float64{40, 0, 50, 3})
	c.roleState.Resource = presenceScene
	s.npcMaterializeArm(c)
	got := cardCapture(t, a, func() { s.npcMaterializeFallback(c) })
	if len(presenceBuildsOf(got, presenceIDC)) != 1 {
		t.Fatalf("挂账中的在线玩家兜底应物化并互见：%x", got)
	}
}

// 关停开关：NINEYIN_PLAYER_PRESENCE=off 时建档 / 位移 / 外观 / 离场一律零帧。
func TestPresenceDisabled(t *testing.T) {
	s, a, b := presencePair(t)
	t.Setenv("NINEYIN_PLAYER_PRESENCE", "off")
	var toB [][]byte
	toA := cardCapture(t, a, func() {
		toB = cardCapture(t, b, func() { s.presenceEnter(b) })
	})
	s.presenceEnter(a)
	if len(toA) != 0 || len(toB) != 0 {
		t.Fatalf("关停后不应建档：甲 %x 乙 %x", toA, toB)
	}
	if toB = presenceWalkReport(s, t, a, b, 11, 0, 21, 13, 23, 4.5); len(toB) != 0 {
		t.Fatalf("关停后不应转发行走：%x", toB)
	}
	if toB = cardCapture(t, b, func() { s.clientActivity(a, motionPacket(11, 0, 21, 1)) }); len(toB) != 0 {
		t.Fatalf("关停后不应转发停步：%x", toB)
	}
	if toB = cardCapture(t, b, func() { s.handleShowEquipType(a, attireMsg(61, 1, "")) }); len(toB) != 0 {
		t.Fatalf("关停后不应发外观增量：%x", toB)
	}
	if toA = cardCapture(t, a, func() { s.presenceLeave(b) }); len(toA) != 0 {
		t.Fatalf("关停后不应发拆除：%x", toA)
	}
}

// 下线即离场：playerLeave 给看得到他的人发 0x0E（拆除的是下线者当前的对象号）。
func TestPresenceLeaveOnLogout(t *testing.T) {
	s, a, b := presencePair(t)
	s.presenceEnter(a)
	s.presenceEnter(b)
	got := cardCapture(t, a, func() { s.playerLeave(b) })
	if len(got) != 1 || !presenceRemoved(got[0], presenceIDB) {
		t.Fatalf("乙下线甲应收 0x0E：%x", got)
	}
	// 乙的簿记已清：之后甲的外观变化 / 位移不会往已下线的连接发帧；甲也没留下对乙的引用。
	if again := cardCapture(t, b, func() { s.handleShowEquipType(a, attireMsg(61, 1, "")) }); len(again) != 0 {
		t.Fatalf("没人看时不应发：%x", again)
	}
	if again := presenceWalkReport(s, t, a, b, 11, 0, 21, 13, 23, 4.5); len(again) != 0 {
		t.Fatalf("没人看时不应转发位移：%x", again)
	}
	presenceMu.Lock()
	peers, scene := len(a.presence.peers), a.presence.scene
	presenceMu.Unlock()
	if peers != 0 || scene != presenceScene {
		t.Fatalf("乙下线后甲的互见表应清空、场景不变：%d 人 scene=%q", peers, scene)
	}
}

// 切图：0x0C 之后看得到他的人收我旧对象的 0x0E；目标场景没人时零帧；切回有人等的场景，
// 重入簇里对方收我的建档、我收对方的，互见关系重建后位移照常转发。
func TestPresenceSceneSwitch(t *testing.T) {
	s, a, b := presencePair(t)
	// 乙待在「born03 经切图解析出的目录」里（全量跑时进程级 NPC 目录可能来自别的数据根，
	// 重入后解析出的目录名不一定是 born03 自己）；甲的重入簇里还会夹着 NPC 建档，按对象号挑。
	back, ok := resolveSceneDestination("born03")
	if !ok {
		t.Fatal("born03 应可解析")
	}
	scene := s.resolveSceneDir(back.Config, back.Resource)
	a.npcScene, b.npcScene = scene, scene
	s.presenceEnter(a)
	s.presenceEnter(b)
	// clientReady 会挂 30s 兜底物化的账：用例收尾让两人下线撤账，定时器别活过用例往别的
	// 用例的全局帧观察器里灌帧。
	t.Cleanup(func() { s.playerLeave(a); s.playerLeave(b) })
	prevGap := sceneSwitchGap
	sceneSwitchGap = time.Millisecond
	t.Cleanup(func() { sceneSwitchGap = prevGap })
	reentry := func() {
		t.Helper()
		deadline := time.Now().Add(2 * time.Second)
		for s.pendingSceneSwitch(a) == nil && time.Now().Before(deadline) {
			time.Sleep(time.Millisecond)
		}
		if s.pendingSceneSwitch(a) == nil {
			t.Fatal("awaitReady not armed after gap")
		}
		s.clientReady(a)
	}
	// 甲 → born01：乙收甲旧对象的 0x0E（紧跟甲自己的 0x0C）。
	dest, ok := resolveSceneDestination("born01")
	if !ok {
		t.Fatal("born01 应可解析")
	}
	dest.Position = [4]float64{990, 6.66, 532, 4.7}
	var toB, toA [][]byte
	toB = cardCapture(t, b, func() {
		if err := s.transferPlayer(a, dest, "test"); err != nil {
			t.Fatalf("transfer: %v", err)
		}
	})
	if len(toB) != 1 || !presenceRemoved(toB[0], presenceIDA) {
		t.Fatalf("切图离场乙应收旧对象的 0x0E：%x", toB)
	}
	// 目标场景没人：重入簇不产生互见帧。
	toB = cardCapture(t, b, func() { toA = cardCapture(t, a, reentry) })
	if len(toB) != 0 {
		t.Fatalf("目标场景没人，乙不应收帧：%x", toB)
	}
	if len(presenceBuildsOf(toA, presenceIDB)) != 0 {
		t.Fatalf("目标场景没人，甲不应收乙的建档：%x", opOf(toA))
	}
	if a.npcScene == scene {
		t.Fatalf("切图后甲应在别的场景目录，得 %q", a.npcScene)
	}
	// 甲切回 born03（乙还在）：重入簇里乙收甲当前 ident 的建档（真数据下切图会换新 ident；夹具
	// 没有 scenes.ini，ident 回落不变——这里只认「当前 ident」），甲收乙的。
	back.Position = [4]float64{12, 3, 34, 1}
	toB = cardCapture(t, b, func() {
		if err := s.transferPlayer(a, back, "test"); err != nil {
			t.Fatalf("transfer back: %v", err)
		}
	})
	if len(toB) != 0 {
		t.Fatalf("甲不在 born03 的互见关系里，再切图乙不应再收 0x0E：%x", toB)
	}
	// 重入会按场景目录重新分配 ident：对拍用重入之后的 ident。
	toB = cardCapture(t, b, func() { toA = cardCapture(t, a, reentry) })
	current := a.wireIdent()
	builds := presenceBuildsOf(toB, current)
	if len(builds) != 1 {
		t.Fatalf("乙应收甲重入的一份建档：%d 份（帧 %x）", len(builds), toB)
	}
	pos := a.roleState.Position
	if got := presenceBuild(t, builds[0], current, [4]float32{float32(pos[0]), float32(pos[1]), float32(pos[2]), float32(pos[3])}); got["Name"] != "Alpha" {
		t.Fatalf("乙看甲=%v", got)
	}
	// 甲收乙的建档；之后乙动，甲收得到（互见关系已重建）。
	builds = presenceBuildsOf(toA, presenceIDB)
	if len(builds) != 1 {
		t.Fatalf("甲重入应收乙的一份建档：%d 份（帧 %x）", len(builds), opOf(toA))
	}
	if got := presenceBuild(t, builds[0], presenceIDB, [4]float32{30, 0, 40, 2}); got["Name"] != "Beta" {
		t.Fatalf("甲看乙=%v", got)
	}
	toA = cardCapture(t, a, func() { s.clientActivity(b, motionPacket(31, 0, 41, 2)) })
	if len(toA) != 1 || toA[0][0] != 0x21 {
		t.Fatalf("重入后乙停步，甲应收一条 0x21 停止记录：%x", opOf(toA))
	}
	if e := presenceEntry(t, toA[0], presenceIDB); e != (presenceRec{dest: [4]float32{31, 0, 41, 2}}) {
		t.Fatalf("乙的停止记录=%+v", e)
	}
}

// 上下马：旁观者收 0x2D（上马带 Mount=坐骑模型 + CurRiderType；下马 Mount 回空串，
// CurRiderType 不动——官服下马不清）；重建时不带 Mount、还带 CurRiderType。
func TestPresenceRide(t *testing.T) {
	s, a, timers := newMountFixture(t)
	// 夹具树没有坐骑外观表：补 9513 的模型，Mount 才有名字。
	root := os.Getenv("NINEYIN_DATA_ROOT")
	for rel, text := range map[string]string{
		"share/item/itemartstatic.ini": "[9513]\nMaleModel=mount_9513\nFemaleModel=mount_9513\n",
		"share/item/equipment.ini":     "[mount_ride]\nEquipType=Weapon\nItemType=102\nArtPack=9513\n",
	} {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	resetEquipCatalog()
	t.Cleanup(resetEquipCatalog)
	if _, ok := s.equipCatalogOf().Look(9513); !ok {
		t.Fatal("坐骑 9513 应有外观包")
	}
	a.roleState.Position = [4]float64{10, 0, 20, 1}
	s.players.SetupPlayerName(9, 0, "Alpha")
	a.npcScene = presenceScene
	a.setWireIdent(presenceIDA)
	b := presenceJoin(s, 10, "Beta", presenceIDB, [4]float64{30, 0, 40, 2})
	s.presenceEnter(a)
	s.presenceEnter(b)

	mountOwned(s, a, 9513, 6, true)
	s.rideStartRequest(a)
	// 上马帧组（1750ms 到点）：旁观者收本簇里的公开位 CurSkillCanNoLimit=0（peermirror.go
	// 本人镜像；官服对端线路上这一位是带对象号的 0x10），再收 0x2D 外观增量。
	got := cardCapture(t, b, func() { timers.fire() })
	if len(got) != 2 || got[0][0] != 0x10 || got[1][0] != 0x2D {
		t.Fatalf("上马旁观者应收 CurSkillCanNoLimit 清零与一帧 0x2D：%x", got)
	}
	if props := cardFrameProps(t, got[0]); len(props) != 1 || props["CurSkillCanNoLimit"] != "0" {
		t.Fatalf("上马旁观者首帧=%v", props)
	}
	if binary.LittleEndian.Uint32(got[0][2:]) != presenceIDA.objectID || binary.LittleEndian.Uint32(got[0][6:]) != presenceIDA.ownerID {
		t.Fatalf("CurSkillCanNoLimit 帧的对象应是骑手：%x", got[0])
	}
	if delta := presenceDelta(t, got[1], presenceIDA); !presenceHas(delta, map[string]string{"Mount": "mount_9513", "CurRiderType": "4"}) {
		t.Fatalf("上马旁观者收=%v", delta)
	}
	// 下马技：Mount 回空串，CurRiderType 不清。旁观者另收本人下马技的公共战斗帧
	//（peermirror.go 本人镜像：CurSkillTarget → m205 riding_dismount → CurSkillTarget=0；
	// 0x2D 在前——rideDismountFrames 先推外观增量）。
	got = cardCapture(t, b, func() { s.dispatchCustom(a, rideMsg(961, customStr("riding_dismount"))) })
	if len(got) == 0 || got[0][0] != 0x2D {
		t.Fatalf("下马旁观者首帧应是 0x2D：%x", got)
	}
	if delta := presenceDelta(t, got[0], presenceIDA); !presenceHas(delta, map[string]string{"Mount": ""}) {
		t.Fatalf("下马旁观者收=%v", delta)
	}
	if rest := describeFrames(t, got[1:], time.Unix(0, 0)); len(rest) != 3 ||
		!strings.HasPrefix(rest[0], "CurSkillTarget=") || !strings.Contains(rest[1], "s:riding_dismount") ||
		rest[2] != "CurSkillTarget=o:0/0" {
		t.Fatalf("下马旁观者应收本人的 CurSkillTarget → m205 → CurSkillTarget=0：%v", rest)
	}
	// 下马后重建：建档不带 Mount，CurRiderType 还在（官服下马不清）。
	s.presenceLeave(a)
	toB := cardCapture(t, b, func() { s.presenceEnter(a) })
	found := false
	for _, f := range toB {
		if f[0] != 0x28 || binary.LittleEndian.Uint32(f[10:]) != presenceIDA.objectID {
			continue
		}
		found = true
		props := presenceBuild(t, f, presenceIDA, [4]float32{10, 0, 20, 1})
		if _, has := props["Mount"]; has {
			t.Fatalf("下马后建档不应带 Mount：%v", props)
		}
		if props["CurRiderType"] != "4" {
			t.Fatalf("下马后建档应带 CurRiderType=4：%v", props)
		}
	}
	if !found {
		t.Fatalf("乙应收甲的重建：%x", toB)
	}
}

// 服务端自己挪位之后旁观者要收到落位：闪击到位申报（m914）、冲锋到位申报（m212）收编后
// 转——先 0x1F 位置帧（服务端权威位置：停止记录挪不动旁观者那头的副本）、再停止记录；申报的
// 位置没被采纳（切图在途，absorbPlayerPosition 丢弃）不转。
func TestPresenceServerRelocation(t *testing.T) {
	s, a, b := presencePair(t)
	s.presenceEnter(a)
	s.presenceEnter(b)
	got := cardCapture(t, b, func() { s.handleZhaoshiEnd(a, zhaoshiEndMessage(20, 1, 30, 2.5, zhaoshiEndSkillTranslate)) })
	if len(got) != 2 || got[0][0] != 0x1F || got[1][0] != 0x21 {
		t.Fatalf("闪击到位旁观者应收 0x1F 与一条 0x21 停止记录：%x", opOf(got))
	}
	if at := presenceLocation(t, got[0], presenceIDA); at != [4]float32{20, 1, 30, 2.5} {
		t.Fatalf("闪击到位位置帧=%v", at)
	}
	if e := presenceEntry(t, got[1], presenceIDA); e != (presenceRec{dest: [4]float32{20, 1, 30, 2.5}}) {
		t.Fatalf("闪击到位停止记录=%+v", e)
	}
	// 冲锋到位（m212）：没有已授予的暂存时只收编位置——旁观者照样收。
	got = cardCapture(t, b, func() {
		s.handleDashLanding(a, customMsg(212, customFloat32(22), customFloat32(1), customFloat32(32), customFloat32(2.5), customInt(1)))
	})
	if len(got) != 2 || got[0][0] != 0x1F || got[1][0] != 0x21 {
		t.Fatalf("冲锋到位旁观者应收 0x1F 与一条 0x21 停止记录：%x", opOf(got))
	}
	if e := presenceEntry(t, got[1], presenceIDA); e != (presenceRec{dest: [4]float32{22, 1, 32, 2.5}}) {
		t.Fatalf("冲锋到位停止记录=%+v", e)
	}
	// 位置没被采纳（切图在途）不转：到位申报、67B 停步包、行走上报都一样。
	a.sceneSwitchMu.Lock()
	a.sceneSwitch = &sceneSwitchState{}
	a.sceneSwitchMu.Unlock()
	got = cardCapture(t, b, func() { s.handleZhaoshiEnd(a, zhaoshiEndMessage(24, 1, 34, 2.5, zhaoshiEndSkillTranslate)) })
	got = append(got, cardCapture(t, b, func() { s.clientActivity(a, motionPacket(24, 1, 34, 2.5)) })...)
	got = append(got, presenceWalkReport(s, t, a, b, 24, 1, 34, 26, 36, 4.5)...)
	a.sceneSwitchMu.Lock()
	a.sceneSwitch = nil
	a.sceneSwitchMu.Unlock()
	if len(got) != 0 {
		t.Fatalf("没被采纳的落位不应转发：%x", got)
	}
}

// gm tp 挪位：看得到他的人先收 0x1F（副本放到落位处）再收落位处的停止记录。
func TestPresenceGmTeleport(t *testing.T) {
	s, a, b := presencePair(t)
	s.presenceEnter(a)
	s.presenceEnter(b)
	client, server := net.Pipe()
	defer client.Close()
	done := make(chan struct{})
	var toB [][]byte
	go func() {
		defer close(done)
		// gm 命令族挂在维护控制台上（echo.go）：不开监听，直接调。
		toB = cardCapture(t, b, func() { (&EchoConsole{srv: s}).gmCommand(server, []string{"tp", "Alpha", "50", "1", "60", "2.5"}) })
		server.Close()
	}()
	out, _ := io.ReadAll(client)
	<-done
	if !strings.Contains(string(out), "sent (0x1F)") {
		t.Fatalf("gm tp 应答: %q", out)
	}
	if len(toB) != 2 || toB[0][0] != 0x1F || toB[1][0] != 0x21 {
		t.Fatalf("gm tp 旁观者应收 0x1F 与一条 0x21 停止记录：%x", opOf(toB))
	}
	if at := presenceLocation(t, toB[0], presenceIDA); at != [4]float32{50, 1, 60, 2.5} {
		t.Fatalf("gm tp 位置帧=%v", at)
	}
	if e := presenceEntry(t, toB[1], presenceIDA); e != (presenceRec{dest: [4]float32{50, 1, 60, 2.5}}) {
		t.Fatalf("gm tp 停止记录=%+v", e)
	}
}

// presenceOps 帧序的 op 串（两位十六进制一帧），断言用。
func presenceOps(frames [][]byte) string { return fmt.Sprintf("%x", opOf(frames)) }

// 停步跳变（2026-12-17 两号真机：GM 传送之后对方眼里的人一直停在建档处，直到出招的 m337 坐标锚
// 才拉到位——停止记录挪不动客户端上的副本）：客户端的停步上报离上一条上报的当前位置 15 米内只发停止
// 记录；更远＝不是走过来的，先发 0x1F 位置帧再发停止记录。正常走停最大 8 米（tmp/twoacct/stopgap），
// 传送是几百米。
func TestPresenceStopJump(t *testing.T) {
	s, a, b := presencePair(t)
	s.presenceEnter(a)
	s.presenceEnter(b)
	// 14 米：只发停止记录。
	got := cardCapture(t, b, func() { s.clientActivity(a, motionPacket(20, 0, 30, 2.5)) })
	if got := fmt.Sprintf("%x", opOf(got)); got != "21" {
		t.Fatalf("15 米内的停步只应收停止记录：%s", got)
	}
	// 16 米：0x1F + 停止记录。
	got = cardCapture(t, b, func() { s.clientActivity(a, motionPacket(36, 0, 30, 2.5)) })
	if seq := fmt.Sprintf("%x", opOf(got)); seq != "1f21" {
		t.Fatalf("超过 15 米的停步应收 0x1F 与停止记录：%s", seq)
	}
	if at := presenceLocation(t, got[0], presenceIDA); at != [4]float32{36, 0, 30, 2.5} {
		t.Fatalf("位置帧=%v", at)
	}
	if e := presenceEntry(t, got[1], presenceIDA); e != (presenceRec{dest: [4]float32{36, 0, 30, 2.5}}) {
		t.Fatalf("停止记录=%+v", e)
	}
}

// 视口（NINEYIN_PLAYER_VIEW_RADIUS 缺省 50 米——官服群战包里别的玩家的建档距离 p99 49 米；拆除
// 半径 60 米，拆除距离 p90 62 米）：进场只跟视口内的人互建；走进半径两边互建（各收对方的建档）；
// 远出拆除半径两边互拆（各收 0x0E）；50～60 米之间不拆；半径 0＝全场景可见（2026-12-04 的
// 原口径）。
func TestPresenceViewRange(t *testing.T) {
	s, a, b := presencePair(t)
	// 丙离甲 56.6 米（视口外）、离乙 28 米。
	c := presenceJoin(s, 11, "Gamma", presenceIDC, [4]float64{50, 0, 60, 3})
	s.presenceEnter(a)
	s.presenceEnter(b)
	var toB, toC [][]byte
	toA := cardCapture(t, a, func() {
		toC = cardCapture(t, c, func() { toB = cardCapture(t, b, func() { s.presenceEnter(c) }) })
	})
	if len(toA) != 0 {
		t.Fatalf("视口外的人进场，甲不应收帧：%x", opOf(toA))
	}
	if len(toB) != 1 || toB[0][0] != 0x28 || len(toC) != 1 || toC[0][0] != 0x28 {
		t.Fatalf("丙进场：乙 %x 丙 %x，应各收对方一份建档", opOf(toB), opOf(toC))
	}
	if got := presenceBuild(t, toB[0], presenceIDC, [4]float32{50, 0, 60, 3}); got["Name"] != "Gamma" {
		t.Fatalf("乙看丙=%v", got)
	}
	if got := presenceBuild(t, toC[0], presenceIDB, [4]float32{30, 0, 40, 2}); got["Name"] != "Beta" {
		t.Fatalf("丙看乙=%v", got)
	}
	// 丙走到离甲 49.5 米处：甲丙互建——甲收丙的建档（丙此刻的位置；丙动过之后战斗态已起，建档
	// 后还跟一帧丙的生存值现值）、丙收甲的建档。
	toA = nil
	toC = cardCapture(t, c, func() { toA = presenceWalkReport(s, t, c, a, 45, 0, 55, 40, 50, 4.5) })
	if builds := presenceBuildsOf(toA, presenceIDC); len(builds) != 1 || (presenceOps(toA) != "28" && presenceOps(toA) != "282d") {
		t.Fatalf("丙走进视口，甲应只收丙的一份建档（可跟生存值现值）：%x", opOf(toA))
	} else if got := presenceBuild(t, builds[0], presenceIDC, [4]float32{45, 0, 55, 3.14}); got["Name"] != "Gamma" {
		t.Fatalf("甲看丙=%v", got)
	}
	if builds := presenceBuildsOf(toC, presenceIDA); len(builds) != 1 {
		t.Fatalf("丙走进视口应收甲的一份建档：%x", opOf(toC))
	} else if got := presenceBuild(t, builds[0], presenceIDA, [4]float32{10, 0, 20, 1}); got["Name"] != "Alpha" {
		t.Fatalf("丙看甲=%v", got)
	}
	// 丙走远（离甲 86 米、离乙 66 米）：甲乙先收丙这条行走记录，随后互拆——各收丙的 0x0E；丙收甲乙的 0x0E。
	toA, toB = nil, nil
	toC = cardCapture(t, c, func() {
		toB = cardCapture(t, b, func() { toA = presenceWalkReport(s, t, c, a, 20, 0, 105, 10, 115, 4.5) })
	})
	if seq := fmt.Sprintf("%x", opOf(toA)); seq != "210e" || !presenceRemoved(toA[1], presenceIDC) {
		t.Fatalf("丙走出视口，甲应收行走记录与丙的拆除：%x（%v）", opOf(toA), seq)
	}
	if seq := fmt.Sprintf("%x", opOf(toB)); seq != "210e" || !presenceRemoved(toB[1], presenceIDC) {
		t.Fatalf("丙走出视口，乙应收行走记录与丙的拆除：%x", opOf(toB))
	}
	if seq := fmt.Sprintf("%x", opOf(toC)); seq != "210e0e" || !presenceRemoved(toC[1], presenceIDA) || !presenceRemoved(toC[2], presenceIDB) {
		t.Fatalf("丙走出视口应收甲乙的拆除：%x", opOf(toC))
	}
	// 丙走回来（离甲 45 米、离乙 20 米）：与甲乙重新互建。
	toA, toB = nil, nil
	toC = cardCapture(t, c, func() {
		toB = cardCapture(t, b, func() { toA = presenceWalkReport(s, t, c, a, 30, 0, 60, 35, 55, 4.5) })
	})
	if len(presenceBuildsOf(toA, presenceIDC)) != 1 || len(presenceBuildsOf(toB, presenceIDC)) != 1 ||
		len(presenceBuildsOf(toC, presenceIDA)) != 1 || len(presenceBuildsOf(toC, presenceIDB)) != 1 {
		t.Fatalf("丙走回视口应与甲乙互建：甲 %x 乙 %x 丙 %x", opOf(toA), opOf(toB), opOf(toC))
	}
	// 50～60 米之间不拆：丙走到离甲 56.6 米处（离乙 30 米），三人照旧互见，只收行走记录。
	toA, toB = nil, nil
	toC = cardCapture(t, c, func() {
		toB = cardCapture(t, b, func() { toA = presenceWalkReport(s, t, c, a, 40, 0, 68, 45, 75, 4.5) })
	})
	if seq := fmt.Sprintf("%x%x%x", opOf(toA), opOf(toB), opOf(toC)); seq != "212121" {
		t.Fatalf("拆除半径内只应收行走记录：甲 %x 乙 %x 丙 %x", opOf(toA), opOf(toB), opOf(toC))
	}
	// 再远一点（离甲 65 米、离乙 38 米）：只与甲互拆，与乙照旧。
	toA, toB = nil, nil
	toC = cardCapture(t, c, func() {
		toB = cardCapture(t, b, func() { toA = presenceWalkReport(s, t, c, a, 45, 0, 75, 50, 85, 4.5) })
	})
	if seq := fmt.Sprintf("%x", opOf(toA)); seq != "210e" || !presenceRemoved(toA[1], presenceIDC) {
		t.Fatalf("丙远出甲的视口：甲 %x", opOf(toA))
	}
	if seq := fmt.Sprintf("%x", opOf(toB)); seq != "21" {
		t.Fatalf("丙还在乙的视口里：乙 %x", opOf(toB))
	}
	if seq := fmt.Sprintf("%x", opOf(toC)); seq != "210e" || !presenceRemoved(toC[1], presenceIDA) {
		t.Fatalf("丙只应收甲的拆除：%x", opOf(toC))
	}
	// 半径 0＝全场景（原口径）：丙重进，离甲 65 米也互建。
	t.Setenv("NINEYIN_PLAYER_VIEW_RADIUS", "0")
	s.presenceLeave(c)
	toA = nil
	toC = cardCapture(t, c, func() { toA = cardCapture(t, a, func() { s.presenceEnter(c) }) })
	if len(presenceBuildsOf(toA, presenceIDC)) != 1 || len(presenceBuildsOf(toC, presenceIDA)) != 1 || len(presenceBuildsOf(toC, presenceIDB)) != 1 {
		t.Fatalf("全场景口径下丙重进应与甲乙都互建：甲 %x 丙 %x", opOf(toA), opOf(toC))
	}
}

// TestPresenceVitalsCatchup 刚能看到的人补一帧公共生存值现值（0x2D）：建档帧只带血蓝 / 招架比值，
// 怒气 / 战意 / 倒地位 / 选中目标靠增量（peermirror.go）——视口是走进走出动态建的，不补要等下一次
// 变化才有。离场重进的那个人带着存量值（镜像基线从建档起算，存量不会再推），同样补。
func TestPresenceVitalsCatchup(t *testing.T) {
	f := newPvpFixture(t)
	s, a, c := f.s, f.a, f.c
	st := &c.combat
	st.mu.Lock()
	st.live.sp = 7
	st.mu.Unlock()
	s.presenceLeave(c)
	f.drain()
	var toA [][]byte
	toC := cardCapture(t, c, func() { toA = cardCapture(t, a, func() { s.presenceEnter(c) }) })
	// 甲：丙的建档 + 丙的生存值现值；丙：甲乙各一份建档、各跟一帧现值。
	if seq := fmt.Sprintf("%x", opOf(toA)); seq != "282d" {
		t.Fatalf("甲应收丙的建档与生存值现值：%x", opOf(toA))
	}
	if props := presenceDelta(t, toA[1], pvpIDC); props["SP"] != "7" || props["HPRatio"] != "100" {
		t.Fatalf("丙的生存值现值=%v", props)
	}
	if seq := fmt.Sprintf("%x", opOf(toC)); seq != "282d282d" {
		t.Fatalf("丙应收甲乙的建档与生存值现值：%x", opOf(toC))
	}
	if props := presenceDelta(t, toC[1], pvpIDA); props["SP"] != "0" || props["HPRatio"] != "100" {
		t.Fatalf("甲的生存值现值=%v", props)
	}
	if props := presenceDelta(t, toC[3], pvpIDB); props["HPRatio"] != "100" {
		t.Fatalf("乙的生存值现值=%v", props)
	}
}

// 重复进场（ident 没变）：此前互见、这次还在视口内的照旧互见（重发建档）；挪到视口外再重进的两边
// 互拆（各收 0x0E、不再建档）——不拆的话对方屏幕上留下拆不掉的对象。
func TestPresenceReenterOutOfRange(t *testing.T) {
	s, a, b := presencePair(t)
	s.presenceEnter(a)
	s.presenceEnter(b)
	// 乙原地重进：照旧互见，两边各重收对方的建档。
	var toA, toB [][]byte
	toA = cardCapture(t, a, func() { toB = cardCapture(t, b, func() { s.presenceEnter(b) }) })
	if len(presenceBuildsOf(toA, presenceIDB)) != 1 || len(presenceBuildsOf(toB, presenceIDA)) != 1 {
		t.Fatalf("原地重进应重发建档：甲 %x 乙 %x", opOf(toA), opOf(toB))
	}
	// 乙挪到视口外（离甲 350 米）重进：互拆。
	b.roleState.Position = [4]float64{200, 0, 300, 2}
	toA = cardCapture(t, a, func() { toB = cardCapture(t, b, func() { s.presenceEnter(b) }) })
	if seq := presenceOps(toA); seq != "0e" || !presenceRemoved(toA[0], presenceIDB) {
		t.Fatalf("乙出视口重进，甲应只收乙的拆除：%x", opOf(toA))
	}
	if seq := presenceOps(toB); seq != "0e" || !presenceRemoved(toB[0], presenceIDA) {
		t.Fatalf("乙出视口重进，乙应只收甲的拆除：%x", opOf(toB))
	}
	presenceMu.Lock()
	peersA, peersB := len(a.presence.peers), len(b.presence.peers)
	presenceMu.Unlock()
	if peersA != 0 || peersB != 0 {
		t.Fatalf("出视口重进后互见表应清空：甲 %d 乙 %d", peersA, peersB)
	}
}

// 冲刺同步条目（0x4701 / 0x4704，moveecho.go）看得到他的人也收——此前只给本人，旁观者那头的副本
// 不跟着冲、落位才挪过去（2026-12-18）：与下一条本人回显同帧下发的那一条、兜底单发的那一条都转。
func TestPresenceRushSyncRelay(t *testing.T) {
	s, a, b := presencePair(t)
	s.presenceEnter(a)
	s.presenceEnter(b)
	sync := entergen.AllDestEntry{DestX: 12, DestY: 0, DestZ: 22, DestOrient: 1, Speed: 25, Rotate: float32(2 * math.Pi), MoveFlags: 0x4701}
	want := presenceRec{dest: [4]float32{12, 0, 22, 1}, speed: 25, rotate: float32(2 * math.Pi), flags: 0x4701}
	st := &a.combat
	st.mu.Lock()
	st.rushSync = &sync
	st.mu.Unlock()
	// 同帧下发：本人收 [同步条目, 停步回显]；旁观者只收同步条目（停步位置没变，停止记录不转）。
	got := cardCapture(t, b, func() {
		s.handleMovementUpload(a, customMsg(15, customInt(0xA000), customInt(4), customFloat32(10), customFloat32(0), customFloat32(20),
			customFloat32(1), customInt(1)))
	})
	if len(got) != 1 || got[0][0] != 0x21 {
		t.Fatalf("旁观者应只收冲刺同步条目：%x", opOf(got))
	}
	if e := presenceEntry(t, got[0], presenceIDA); e != want {
		t.Fatalf("同步条目=%+v", e)
	}
	// 兜底单发的那一条同样转。
	st.mu.Lock()
	st.rushSync = &sync
	st.mu.Unlock()
	got = cardCapture(t, b, func() { s.flushRushSync(a, 1) })
	if len(got) != 1 || got[0][0] != 0x21 {
		t.Fatalf("兜底单发的同步条目应转给旁观者：%x", opOf(got))
	}
	if e := presenceEntry(t, got[0], presenceIDA); e != want {
		t.Fatalf("兜底单发的同步条目=%+v", e)
	}
	// 没人看：零帧（条目照常取走作废）。
	s.presenceLeave(b)
	st.mu.Lock()
	st.rushSync = &sync
	st.mu.Unlock()
	if got = cardCapture(t, b, func() { s.flushRushSync(a, 2) }); len(got) != 0 {
		t.Fatalf("没人看时不应转发：%x", got)
	}
}
