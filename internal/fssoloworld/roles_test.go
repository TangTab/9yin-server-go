package fssoloworld

// roles_test.go 选角 0x04 单测：实力称号（rolePara f23，0x0D PWL1 尾段解析 +
// facultylevel 阶梯映射 + 官方三件方言回落新手档）；选角模型（身体外观位＝进场后
// 客户端手里外观的投影，RSL1 存档尾段解析）。

import (
	"encoding/binary"
	"strings"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/proto"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// rolesListPayload 构造 0x0D QueryAccount 回执：{client, serial, count,
// {arch-str uid, arch-wstr name, arch-wstr para}×n}（+可选 PWL1 尾段——
// fssolostore server.go 0x10 Go 内网扩展）。DecodeVarList 只解一个
// varlist，多角色帧会报「尾部多字节」，用例统一单角色。
func rolesListPayload(t *testing.T, clientID, serial uint32, name string, powers []int32) []byte {
	t.Helper()
	b := make([]byte, 0, 64)
	b = binary.LittleEndian.AppendUint32(b, clientID)
	b = binary.LittleEndian.AppendUint32(b, serial)
	b = binary.LittleEndian.AppendUint32(b, 1)
	uid := append([]byte("uid-"+name), 0)
	b = binary.LittleEndian.AppendUint32(b, uint32(len(uid)))
	b = append(b, uid...)
	b = appendArchWideTest(b, name)
	b = appendArchWideTest(b, "book1,hair1")
	if powers != nil {
		b = binary.LittleEndian.AppendUint32(b, pwL1Magic)
		b = binary.LittleEndian.AppendUint32(b, uint32(len(powers)))
		for _, p := range powers {
			b = binary.LittleEndian.AppendUint32(b, uint32(p))
		}
	}
	return b
}

// rolesListTitle23 驱动 storeRolesList 下行 0x04，取角色行的 rolePara f23。
func rolesListTitle23(t *testing.T, s *Server, name string, powers []int32) string {
	t.Helper()
	frames := captureFrames(t)
	s.players.AddPlayer(7, 0, "")
	if !s.storeRolesList(0, rolesListPayload(t, 7, 0, name, powers)) {
		t.Fatal("storeRolesList")
	}
	if len(*frames) != 1 || (*frames)[0][0] != 0x04 {
		t.Fatalf("下行帧 %v", *frames)
	}
	vl, err := proto.DecodeVarList((*frames)[0][0x29:])
	if err != nil || vl == nil || len(vl.Values) != 6 || vl.Values[2].Text != name {
		t.Fatalf("varlist err=%v vals=%v", err, vl)
	}
	return strings.Split(vl.Values[3].Text, ",")[23]
}

// TestRolesListPowerTitle 选角实力称号随 0x0D PWL1 尾段下发：夹具阶梯
// 0-5 title001 / 6-10 title002 / 96-100 title020（withPowerLevelTree）；
// 尾段缺席（官方三件方言）/ 数目不符 / 0 点一律回落新手档。
func TestRolesListPowerTitle(t *testing.T) {
	withPowerLevelTree(t)
	s := newNpcTestServer(t)
	if s.neiGongCatalogOf() == nil {
		t.Fatal("夹具内功目录装载失败")
	}
	if got := rolesListTitle23(t, s, "甲", []int32{100}); got != "title020" {
		t.Fatalf("f23 = %q，要 title020（实力 100）", got)
	}
	if got := rolesListTitle23(t, s, "甲", []int32{8}); got != "title002" {
		t.Fatalf("f23 = %q，要 title002（实力 8）", got)
	}
	// 尾段缺席（官方方言）：新手档。
	if got := rolesListTitle23(t, s, "甲", nil); got != "title001" {
		t.Fatalf("无尾段 f23 = %q，要 title001", got)
	}
	// 数目不符（1 角色 2 点）：整段忽略，回落新手档。
	if got := rolesListTitle23(t, s, "甲", []int32{100, 8}); got != "title001" {
		t.Fatalf("数目不符 f23 = %q，要 title001", got)
	}
	// 0 点（建号态 / 旧档无 powerLevel）。
	if got := rolesListTitle23(t, s, "甲", []int32{0}); got != "title001" {
		t.Fatalf("0 点 f23 = %q，要 title001", got)
	}
}

// ---- 选角模型（身体外观位）----

// roleParaOf 驱动 sendRolesFrame 下行 0x04，取角色行的 rolePara 逗号字段。
func roleParaOf(t *testing.T, s *Server, pl *Player, role roleEntry) []string {
	t.Helper()
	frames := captureFrames(t)
	s.sendRolesFrame(pl, []roleEntry{role})
	if len(*frames) != 1 || (*frames)[0][0] != 0x04 {
		t.Fatalf("下行帧 %v", *frames)
	}
	vl, err := proto.DecodeVarList((*frames)[0][0x29:])
	if err != nil || vl == nil || len(vl.Values) != 6 {
		t.Fatalf("varlist err=%v vals=%v", err, vl)
	}
	return strings.Split(vl.Values[3].Text, ",")
}

// selectParity 选角 rolePara 的外观位 → 客户端进场后手里的同名外观属性（form_roles.lua
// show_role_model：hat / cloth / pants / shoes / mantle 各贴一层皮肤、weapon 写 weapon_name、
// action_set 进 SetRoleActionSet）。
var selectParity = []struct {
	index int
	name  string
}{
	{6, "ShowEquipType"}, {7, "Hat"}, {9, "Cloth"}, {10, "Pants"}, {11, "Shoes"}, {12, "Weapon"}, {21, "ActionSet"},
}

// TestSelectRoleParaProjectsMaterialize 选角页模型＝进场后客户端手里外观的投影（官服
// 大号登陆.pcapng：0x04 rolePara 的帽 / 衣 / 裤 / 鞋 / 武器 / 动作集与本人 0x0D 逐字
// 相同）。displayFixture 同一身穿戴（真剑＋真衣裤鞋帽＋身份装整套＋时装三件＋衣帽卡 /
// 剑卡 / 披风卡 / 面具卡）在三个显示档位下各比一次：客户端外观＝0x0D 起底、就绪簇的
// 外观 0x10 组后写覆盖。
func TestSelectRoleParaProjectsMaterialize(t *testing.T) {
	s, pl := displayFixture(t)
	st := &pl.roleState
	st.EquipsSeeded = true // 线上跑着的号都记过布衣闸（读档 / 建号置位）
	for _, mode := range []int32{0, 1, 2} {
		st.ShowEquipType = mode
		client := materializeProps(t, s, pl)
		for name, value := range displayProps(t, st) {
			client[name] = value
		}
		fields := roleParaOf(t, s, pl, roleEntry{name: "甲", appearance: st.Appearance, state: st})
		for _, pair := range selectParity {
			if got, want := fields[pair.index], appearanceValue(client, pair.name); got != want {
				t.Fatalf("档位 %d：f%d(%s)=%q，进场后客户端=%q\nrolePara=%q\nclient=%v",
					mode, pair.index, pair.name, got, want, strings.Join(fields, ","), client)
			}
		}
	}
	// 没带档的角色（建号态）：只穿初始布衣的形，三档一致。
	st.Cards.Equipped, st.ShowEquipType = nil, 0
	fields := roleParaOf(t, s, pl, roleEntry{name: "乙", appearance: st.Appearance})
	if fields[7] != `obj\char\b_hair\b_hair4` || fields[9] != `obj\char\b_jianghu001\b_cloth001` ||
		fields[10] != `obj\char\b_jianghu001\b_pants001` || fields[11] != `obj\char\b_jianghu001\b_shoes001` ||
		fields[12] != "" || fields[21] != "" || fields[6] != "0" {
		t.Fatalf("建号态 rolePara=%q", strings.Join(fields, ","))
	}
}

// TestSelectRoleParaFreshRole 没带档的号按建号态算外观（官服 建号.pcapng 0x04 新号形）：
// 帽位＝发型、001 族布衣三件、无武器、动作集空；女号走 g_ 族，性别位随档里的性别走。
func TestSelectRoleParaFreshRole(t *testing.T) {
	s := newNpcTestServer(t)
	pl := s.players.AddPlayer(7, 0, "")
	male := roleParaOf(t, s, pl, roleEntry{name: "男", appearance: []string{"book2", `icon\players\boy01_create.png`, "face-m", "", `obj\char\b_hair\b_hair1`}})
	if male[0] != "0" || male[7] != `obj\char\b_hair\b_hair1` || male[33] != `obj\char\b_hair\b_hair1` ||
		male[9] != `obj\char\b_jianghu001\b_cloth001` || male[10] != `obj\char\b_jianghu001\b_pants001` ||
		male[11] != `obj\char\b_jianghu001\b_shoes001` || male[12] != "" || male[21] != "" || male[23] != "title001" {
		t.Fatalf("新号 rolePara=%q", strings.Join(male, ","))
	}
	female := roleParaOf(t, s, pl, roleEntry{name: "女", appearance: []string{"book2", `icon\players\girl01_create.png`}})
	if female[0] != "1" || female[7] != `obj\char\g_hair\g_hair4` ||
		female[9] != `obj\char\g_jianghu001\g_cloth001` || female[11] != `obj\char\g_jianghu001\g_shoes001` {
		t.Fatalf("女号 rolePara=%q", strings.Join(female, ","))
	}
	// 带了档、记过布衣闸、身上确实没穿（玩家自己脱光的号）：空槽是裸身 000 族（0x0D 同款），
	// 不是布衣。
	bare := roleParaOf(t, s, pl, roleEntry{name: "裸", appearance: []string{"book2"},
		state: &rolestate.RoleState{Sex: 2, EquipsSeeded: true}})
	if bare[0] != "1" || bare[9] != `obj\char\g_jianghu000\g_cloth000` || bare[10] != `obj\char\g_jianghu000\g_pants000` ||
		bare[11] != `obj\char\g_jianghu000\g_shoes000` || bare[7] != `obj\char\g_hair\g_hair4` {
		t.Fatalf("空槽 rolePara=%q", strings.Join(bare, ","))
	}
	// 布衣闸上线前的存量档（没记闸位）：读档侧会补穿布衣再进场，选角页同样显布衣。
	legacy := roleParaOf(t, s, pl, roleEntry{name: "旧", appearance: []string{"book2"},
		state: &rolestate.RoleState{Sex: 1, Faculty: 5}})
	if legacy[9] != `obj\char\b_jianghu001\b_cloth001` || legacy[10] != `obj\char\b_jianghu001\b_pants001` {
		t.Fatalf("存量档 rolePara=%q", strings.Join(legacy, ","))
	}
}

// rolesListStatePayload 0x0D QueryAccount 回执（单角色）：官方三件 + PWL1 实力尾段 +
// RSL1 存档尾段（states 的每个元素一份 role_state_json；空串＝空档长 0）。rawTail
// 非 nil 时原样接在帧尾（畸形尾段用例）。
func rolesListStatePayload(name string, power int32, states []string, rawTail []byte) []byte {
	return rolesListStatePayloadAs(name, "book1", power, states, rawTail)
}

// rolesListStatePayloadAs 同 rolesListStatePayload，外观串（建角外观逗号串）指定。
func rolesListStatePayloadAs(name, appearance string, power int32, states []string, rawTail []byte) []byte {
	b := rolesListPayloadAs(name, appearance)
	b = binary.LittleEndian.AppendUint32(b, pwL1Magic)
	b = binary.LittleEndian.AppendUint32(b, 1)
	b = binary.LittleEndian.AppendUint32(b, uint32(power))
	if rawTail != nil {
		return append(b, rawTail...)
	}
	b = binary.LittleEndian.AppendUint32(b, rsL1Magic)
	b = binary.LittleEndian.AppendUint32(b, uint32(len(states)))
	for _, js := range states {
		b = binary.LittleEndian.AppendUint32(b, uint32(len(js)))
		b = append(b, js...)
	}
	return b
}

// rolesListPayloadOf 官方三件方言的最小清单回执（单角色）。
func rolesListPayloadOf(name string) []byte {
	return rolesListPayloadAs(name, "book1")
}

// rolesListPayloadAs 同 rolesListPayloadOf，外观串指定。
func rolesListPayloadAs(name, appearance string) []byte {
	b := make([]byte, 0, 64)
	b = binary.LittleEndian.AppendUint32(b, 7)
	b = binary.LittleEndian.AppendUint32(b, 0)
	b = binary.LittleEndian.AppendUint32(b, 1)
	uid := append([]byte("uid-"+name), 0)
	b = binary.LittleEndian.AppendUint32(b, uint32(len(uid)))
	b = append(b, uid...)
	b = appendArchWideTest(b, name)
	b = appendArchWideTest(b, appearance)
	return b
}

// TestRolesListStateTail RSL1 存档尾段：带档的角色选角外观按这份档现算（投影与直接
// 按档算的一致）；PWL1 与 RSL1 同帧共存（实力称号与外观各取各的）；空档长 0 / 角色数
// 不符 / 长度越界 / 解不出的 JSON 都回落到「没有存档尾段」的基线，不炸。
func TestRolesListStateTail(t *testing.T) {
	withPowerLevelTree(t)
	s := newNpcTestServer(t)
	s.players.AddPlayer(7, 0, "")
	state := rolestate.RoleState{Sex: 1, Appearance: []string{"book1"}, EquipsSeeded: true}
	state.Equips = []rolestate.EquipItem{
		{Slot: 4, ConfigID: "pants_b0002", EquipType: "Pants", ItemType: 142},
		{Slot: 22, ConfigID: "sword_b0001", EquipType: "Weapon", ItemType: 102},
	}
	js, err := rolestate.MarshalRoleState(state)
	if err != nil {
		t.Fatal(err)
	}
	list := func(payload []byte) []string {
		t.Helper()
		frames := captureFrames(t)
		if !s.storeRolesList(0, payload) {
			t.Fatal("storeRolesList")
		}
		if len(*frames) != 1 || (*frames)[0][0] != 0x04 {
			t.Fatalf("下行帧 %v", *frames)
		}
		vl, err := proto.DecodeVarList((*frames)[0][0x29:])
		if err != nil || vl == nil || len(vl.Values) != 6 {
			t.Fatalf("varlist err=%v vals=%v", err, vl)
		}
		return strings.Split(vl.Values[3].Text, ",")
	}
	// 带档：外观位＝按这份档现算的投影（手持剑 → 动作集 2h，建号态是空）；实力称号取 PWL1。
	look := entergen.SelectAppearanceOf(&state)
	fields := list(rolesListStatePayload("甲", 100, []string{js}, nil))
	if fields[21] != "2h" || fields[23] != "title020" || fields[6] != "0" ||
		fields[7] != look.Hat || fields[9] != look.Cloth || fields[10] != look.Pants ||
		fields[11] != look.Shoes || fields[12] != look.Weapon {
		t.Fatalf("带档 rolePara=%q look=%+v", strings.Join(fields, ","), look)
	}
	// 没有存档尾段（旧 store）：官方三件 + PWL1——回落基线。
	base := list(rolesListPayload(t, 7, 0, "甲", []int32{100}))
	if base[21] != "" || base[23] != "title020" {
		t.Fatalf("无存档尾段 rolePara=%q", strings.Join(base, ","))
	}
	// 空档长 0 / 解不出的档 / 角色数不符 / 长度越界：外观回落基线，实力尾段照认。
	bad := [][]byte{
		rolesListStatePayload("甲", 100, []string{""}, nil),
		append(rolesListStatePayload("甲", 100, nil, nil), []byte("not json")...),
		append(rolesListStatePayload("甲", 100, nil, nil), 0, 0, 0, 2, 0, 0, 0, 0), // n=2 与 1 角色不符
		append(rolesListStatePayload("甲", 100, nil, nil), 0, 0, 0, 1, 0xff, 0xff, 0xff, 0x7f),
	}
	for i, tail := range bad {
		fields = list(tail)
		if fields[23] != "title020" {
			t.Fatalf("回落尾段 %d rolePara=%q", i, strings.Join(fields, ","))
		}
		for _, pair := range selectParity {
			if fields[pair.index] != base[pair.index] {
				t.Fatalf("回落尾段 %d：f%d(%s)=%q，基线=%q", i, pair.index, pair.name, fields[pair.index], base[pair.index])
			}
		}
	}
	// 空档槽（长 0）不是「一份空档」：女号仍按建号态走 g_ 族布衣。把长 0 当成一份空档
	// 解的话，那份档没有性别，补出来的是 b_ 族男布衣（男号两种算法同形，分不出来）。
	fields = list(rolesListStatePayloadAs("乙", "book2,"+`icon\players\girl01_create.png`, 100, []string{""}, nil))
	if fields[0] != "1" || fields[9] != `obj\char\g_jianghu001\g_cloth001` ||
		fields[10] != `obj\char\g_jianghu001\g_pants001` || fields[11] != `obj\char\g_jianghu001\g_shoes001` || fields[12] != "" {
		t.Fatalf("女号空档槽 rolePara=%q，要建号态 g_ 族布衣", strings.Join(fields, ","))
	}
}
