package fssoloworld

// roles_test.go 选角 0x04 的实力称号（rolePara f23）单测：0x0D PWL1 尾段
// 解析 + facultylevel 阶梯映射 + 官方三件方言（无尾段）回落新手档。

import (
	"encoding/binary"
	"strings"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/proto"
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
