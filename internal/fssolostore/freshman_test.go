package fssolostore

// freshman_test.go 新手保护结算打标（server.go 0x02 取档）：规则上线前建的旧档（档里没有
// freshmanSettled）取档时打上 freshmanBoost 并回写，回执里的 RSL1 档就是打过标的那份——世界服
// 装载时消费（内功一次性抬到达标，fssoloworld/freshman.go）；重复取档不再改档；已结算的新号档
// 不打；存档解不开的不动。新号建号带结算标记见 TestFullLinkCreateRoleAndQuery。

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// rst1Of 取档回执 para 之后的 RST1 档（server.go 0x02：['RST1'][len u32][json]，与名册
// 0x0D 的 RSL1 尾段 rsl1Tail 不是一个格式）。
func rst1Of(t *testing.T, rest []byte) string {
	t.Helper()
	if len(rest) < 8 || binary.LittleEndian.Uint32(rest) != 0x31545352 {
		t.Fatalf("取档回执没有 RST1 档：%x", rest[:min(8, len(rest))])
	}
	n := int(binary.LittleEndian.Uint32(rest[4:]))
	if n <= 0 || len(rest) < 8+n {
		t.Fatalf("RST1 长度 %d 越界（剩 %d 字节）", n, len(rest)-8)
	}
	return string(rest[8 : 8+n])
}

func TestLoadRoleTagsFreshManBoost(t *testing.T) {
	s, store := startTestServer(t)
	wc := dialMember(t, fmt.Sprintf("127.0.0.1:%d", s.InnerPort()))
	wc.send(commWorld, 61, innerIdentifyID2, nil)

	const name = "老测试号"
	saveBlob := []byte{0x0D, 0x0B, 9, 9, 9, 9, 0, 0xFF} // 官方存档里程碑：回写不许冲掉
	if _, err := store.CreateRole("hero", name, "GUID-FM-0001", 11, RoleMeta{SavePara1: "book1,hair1"}, saveBlob); err != nil {
		t.Fatal(err)
	}
	frame := make([]byte, 0xBC)
	binary.LittleEndian.PutUint32(frame[0:], 7)
	binary.LittleEndian.PutUint32(frame[4:], 61)
	binary.LittleEndian.PutUint32(frame[8:], 11)
	copy(frame[0xC:], "hero")
	for i, u := range utf16.Encode([]rune(name)) {
		binary.LittleEndian.PutUint16(frame[0x2D+i*2:], u)
	}
	// load 取一次档（frame[0x2D:] 的名字），回执里的 RSL1 档。
	load := func() string {
		t.Helper()
		wc.send(commWorld, 61, 0x02, frame)
		_, req, id2, p := wc.recv()
		if req != 61 || id2 != 0x02 || binary.LittleEndian.Uint32(p[8:]) != 1 {
			t.Fatalf("load reply req=%d id2=%#x ok=%d", req, id2, binary.LittleEndian.Uint32(p[8:]))
		}
		rest := p[12:]
		wideNameOfNext(&rest) // para 宽串
		return rst1Of(t, rest)
	}
	// put 直接改写库里的档（绕过取档）；stored 此刻库里的档。
	put := func(js string) {
		t.Helper()
		_, meta, ok, err := store.LoadRole("hero", name, 11)
		if err != nil || !ok {
			t.Fatalf("改档前取档: %v %v", ok, err)
		}
		meta.RoleStateJSON = js
		if err := store.SaveRole(name, meta, saveBlob); err != nil {
			t.Fatal(err)
		}
	}
	stored := func() string {
		t.Helper()
		_, meta, ok, err := store.LoadRole("hero", name, 11)
		if err != nil || !ok {
			t.Fatalf("库里取档: %v %v", ok, err)
		}
		return meta.RoleStateJSON
	}
	seed := func(state rolestate.RoleState) string {
		t.Helper()
		js, err := rolestate.MarshalRoleState(state)
		if err != nil {
			t.Fatal(err)
		}
		put(js)
		return js
	}

	// 坐忘功三层的旧档：取档即打上待结算标并回写；内功本身不动（抬层在世界服）。
	seed(rolestate.RoleState{NeiGong: []rolestate.NeiGongBook{{ConfigID: rolestate.FreshManZuoWang, Level: 3}}})
	got := load()
	st, err := rolestate.UnmarshalRoleState(got)
	if err != nil || !st.FreshManBoost || st.FreshManSettled || len(st.NeiGong) != 1 || st.NeiGong[0].Level != 3 {
		t.Fatalf("旧档取档后应带待结算标、内功不动：err=%v boost=%v settled=%v %+v", err, st.FreshManBoost, st.FreshManSettled, st.NeiGong)
	}
	if strings.Contains(got, `"freshmanSettled"`) || stored() != got {
		t.Fatalf("回执的档应已回写库：回执 %s 库里 %s", got, stored())
	}
	// 回写按角色名落在这一个角色上：save_data 原样保留，没有多出以账号命名的角色。
	if blob, _, ok, err := store.LoadRole("hero", name, 11); err != nil || !ok || !bytes.Equal(blob, saveBlob) {
		t.Fatalf("取档回写不该动 save_data：ok=%v err=%v blob=%x", ok, err, blob)
	}
	if _, _, ok, _ := store.LoadRole("hero", "hero", 11); ok {
		t.Fatal("回写误用账号当角色名，会多出一条影子角色")
	}
	if again := load(); again != got || stored() != got {
		t.Fatalf("重复取档不该再改档：%s / %s", again, stored())
	}

	// 已结算的新号档（建号即带结算标记与初始布衣；坐忘功一层、还在保护里）：不打标、不改档。
	fresh := seed(rolestate.RoleState{FreshManSettled: true, EquipsSeeded: true,
		NeiGong: []rolestate.NeiGongBook{{ConfigID: rolestate.FreshManZuoWang, Level: 1}}})
	if got := load(); got != fresh || strings.Contains(got, `"freshmanBoost"`) || stored() != fresh {
		t.Fatalf("新号档不该打待结算标：回执 %s 库里 %s", got, stored())
	}

	// 内功早已达标的旧档：这里照样只打标（到没到门槛由世界服判，到了就只置结算标记）。
	seed(rolestate.RoleState{NeiGong: []rolestate.NeiGongBook{{ConfigID: "ng_xt_006", Level: 7}}})
	if st, err := rolestate.UnmarshalRoleState(load()); err != nil || !st.FreshManBoost || st.FreshManSettled || st.NeiGong[0].Level != 7 {
		t.Fatalf("达标的旧档取档后也应带待结算标：err=%v boost=%v settled=%v", err, st.FreshManBoost, st.FreshManSettled)
	}

	// 存档解不开：不动、照发、不崩。
	const broken = `{"neigong":[`
	put(broken)
	if got := load(); got != broken || stored() != broken {
		t.Fatalf("解不开的档不该动：回执 %s 库里 %s", got, stored())
	}

	// 没有存档的老号（RST1 机制前的存量行）：取档时补建的档不带结算标记、跟着打上待结算标。
	const old = "补建老号"
	if _, err := store.CreateRole("hero", old, "GUID-FM-0002", 11, RoleMeta{SavePara1: "book2,hair1"}, nil); err != nil {
		t.Fatal(err)
	}
	for i := range frame[0x2D : 0x2D+0x44] {
		frame[0x2D+i] = 0
	}
	for i, u := range utf16.Encode([]rune(old)) {
		binary.LittleEndian.PutUint16(frame[0x2D+i*2:], u)
	}
	if st, err := rolestate.UnmarshalRoleState(load()); err != nil || !st.FreshManBoost || st.FreshManSettled || !st.EquipsSeeded {
		t.Fatalf("补建的存档应带待结算标：err=%v boost=%v settled=%v seeded=%v", err, st.FreshManBoost, st.FreshManSettled, st.EquipsSeeded)
	}
	// 补建结果已落库：再取不重建（时间戳没变就是同一份）。
	if _, meta, ok, err := store.LoadRole("hero", old, 11); err != nil || !ok || !strings.Contains(meta.RoleStateJSON, `"freshmanBoost":true`) ||
		strings.Contains(meta.RoleStateJSON, `"freshmanSettled"`) {
		t.Fatalf("补建的存档应已回写库：ok=%v err=%v %s", ok, err, meta.RoleStateJSON)
	}
}
