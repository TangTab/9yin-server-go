package entergen

// pkmode_test.go 攻击模式 / 攻击保护的下发面（pkmode.go）：自己的 0x0D 恒带 PKMode、勾着的保护项
// 才带；旁观者建档的 PKMode 跟档走、紧跟 HasLearnExtSkill、从不带 IsProtect*。值与位置按官服帧钉
// （群战包 541 人建档：PKMode 恒带、IsProtect* 0 帧；初始账号登陆-完整引导-女 #487 的 126 项
// 登录形态只带 PKMode；战斗-格挡 #122 勾过的五项各带一条 1）。

import (
	"encoding/binary"
	"slices"
	"strings"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// ownBuildProps 自己的 0x0D 物化帧解回属性表（整帧尾齐）。
func ownBuildProps(t *testing.T, ctx Context) []IndexedProperty {
	t.Helper()
	frame, err := AppearanceFrame(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if frame[0] != 0x0D || len(frame) < 63 {
		t.Fatalf("不是 0x0D 物化帧：%x", frame[:min(len(frame), 16)])
	}
	var props []IndexedProperty
	rest := frame[63:]
	for i, n := 0, int(binary.LittleEndian.Uint16(frame[61:])); i < n; i++ {
		var p IndexedProperty
		p, rest = decodeWireProp(t, rest)
		props = append(props, p)
	}
	if len(rest) != 0 {
		t.Fatalf("属性区尾残留 %d 字节", len(rest))
	}
	return props
}

// named 表里这一项的全部出现。
func named(props []IndexedProperty, name string) []IndexedProperty {
	var out []IndexedProperty
	for _, p := range props {
		if p.Name == name {
			out = append(out, p)
		}
	}
	return out
}

func isProtect(name string) bool { return strings.HasPrefix(name, "IsProtect") }

// TestPKPropsInOwnBuild 自己的 0x0D：PKMode 恒带一条、值跟档（没设过＝和平 1）；勾着的保护项各一条
// 1、按项号升序紧跟在 PKMode 后面，没勾的不带。
func TestPKPropsInOwnBuild(t *testing.T) {
	ctx := testContext(t)
	props := ownBuildProps(t, ctx)
	names := propNames(props)
	if got := named(props, "PKMode"); len(got) != 1 || got[0].Value.Byte != 1 || got[0].Index != playerIdx("PKMode") {
		t.Fatalf("没设过的档 0x0D 应带一条 PKMode=1：%v", got)
	}
	if i := slices.IndexFunc(names, isProtect); i >= 0 {
		t.Fatalf("没勾保护项不该带 IsProtect*：%v", names[i:])
	}
	// 线型：官方表 PKMode 是字节位（439）。
	if e := clientdata.MustPlayerProperty("PKMode"); e.Type != clientdata.WireByte || e.Index != 439 {
		t.Fatalf("PKMode 表项变了： %+v（应 439 字节位）", e)
	}

	// 江湖。
	ctx.State.PKMode = 2
	if got := named(ownBuildProps(t, ctx), "PKMode"); len(got) != 1 || got[0].Value.Byte != 2 {
		t.Fatalf("江湖档 0x0D 应带 PKMode=2：%v", got)
	}
	// 勾了 1 帮会 / 7 联盟 / 10 同服：三项各一条 1，按项号升序、紧跟 PKMode；别的保护项不带。
	ctx.State.PKProtect = 1<<1 | 1<<7 | 1<<10
	props = ownBuildProps(t, ctx)
	names = propNames(props)
	i := slices.Index(names, "PKMode")
	if i < 0 || i+3 >= len(names) {
		t.Fatalf("带保护项的 0x0D 里找不到 PKMode 块：%v", names)
	}
	want := []string{"PKMode", "IsProtectGuild", "IsProtectGuildLeague", "IsProtectActivityCamp"}
	if !slices.Equal(names[i:i+4], want) {
		t.Fatalf("PKMode 块应为 %v，得 %v", want, names[i:min(i+6, len(names))])
	}
	for k, name := range want[1:] {
		p := props[i+1+k]
		if p.Value.Int32 != 1 || p.Index != playerIdx(name) {
			t.Fatalf("%s 应为 int32 的 1、下标按表：%+v", name, p)
		}
	}
	for _, name := range names {
		if isProtect(name) && !slices.Contains(want, name) {
			t.Fatalf("没勾的 %s 不该带：%v", name, names)
		}
	}
	if n := len(named(props, "PKMode")); n != 1 {
		t.Fatalf("PKMode 应只带一条，得 %d", n)
	}
	// 十项的表下标钉官服表（IsProtect* 445 起、都是 int32）：项号对错属性就是这里红。
	for _, p := range PKProtectProps() {
		if e := clientdata.MustPlayerProperty(p.Name); e.Type != clientdata.WireInt32 || e.Index < 445 || e.Index > 455 {
			t.Fatalf("保护项 %d %s 的表项不对： %+v", p.Index, p.Name, e)
		}
	}
}

// TestBystanderPKModeFollowsState 旁观者建档：PKMode 恒带、紧跟 HasLearnExtSkill、排在 LogicState 前
// （官服 541 人全这个位置），值跟档、与自己的 0x0D 逐字节同源；保护勾选从不进旁观者建档。
func TestBystanderPKModeFollowsState(t *testing.T) {
	cardLayers(t, nil)
	check := func(t *testing.T, ctx Context, mode byte) {
		t.Helper()
		props := mustBystanderProps(t, ctx)
		names := propNames(props)
		if !inOrder(names, officialBystanderOrder) {
			t.Fatalf("建档属性序乱了：%v", names)
		}
		i := slices.Index(names, "PKMode")
		if i < 0 || names[i-1] != "HasLearnExtSkill" || names[i+1] != "LogicState" {
			t.Fatalf("PKMode 应紧跟 HasLearnExtSkill、排在 LogicState 前：%v", names)
		}
		if props[i].Value.Byte != mode || props[i].Index != playerIdx("PKMode") {
			t.Fatalf("建档 PKMode=%+v，want 字节 %d", props[i], mode)
		}
		// 与自己的 0x0D 同源（0x0D 里必须真有、且逐字节相同）。
		same := false
		for _, p := range ownBuildProps(t, ctx) {
			if p.Name == "PKMode" {
				same = PropWire(p) == PropWire(props[i])
			}
		}
		if !same {
			t.Fatalf("建档的 PKMode 与 0x0D 不同源：建档=%x", PropWire(props[i]))
		}
		for _, name := range names {
			if isProtect(name) {
				t.Fatalf("旁观者建档不该带 %s（官服 541 人 0 帧）：%v", name, names)
			}
		}
	}
	ctx := testContext(t)
	check(t, ctx, 1)
	ctx.State.PKMode = 2
	ctx.State.PKProtect = 1<<1 | 1<<4 | 1<<9
	check(t, ctx, 2)
}

// TestPKModeOfAndProtectTable 取值面：0 按和平；十项的项号 / 属性 / 文案与客户端一致（1–7 的文案
// 取自 form_main_player 的标签；8–10 同势 / 中立 / 同服按 skin 行位）。
func TestPKModeOfAndProtectTable(t *testing.T) {
	if PKModeOf(&rolestate.RoleState{}) != 1 || PKModeOf(&rolestate.RoleState{PKMode: 2}) != 2 {
		t.Fatalf("没设过（0）应按和平 1，设了照发")
	}
	if PKModeName(0) != "" || PKModeName(1) != "和平" || PKModeName(2) != "江湖" || PKModeName(3) != "阵营" || PKModeName(4) != "戕屠" {
		t.Fatalf("模式名：1 和平 / 2 江湖 / 3 阵营 / 4 戕屠")
	}
	var table []string
	for _, p := range PKProtectProps() {
		table = append(table, p.Name)
		if _, ok := clientdata.PropertyByIndex(int(playerIdx(p.Name))); !ok {
			t.Fatalf("%s 不在属性表里", p.Name)
		}
	}
	want := []string{"IsProtectGuild", "IsProtectSchool", "IsProtectCamp", "IsProtectFriend", "IsProtectGood",
		"IsProtectOther", "IsProtectGuildLeague", "IsProtectJJGGForce", "IsProtectJJGGNeutral", "IsProtectActivityCamp"}
	if !slices.Equal(table, want) {
		t.Fatalf("保护十项：%v", table)
	}
	if p, ok := PKProtectPropOf(10); !ok || p.Label != "同服" {
		t.Fatalf("第 10 项：%+v %v", p, ok)
	}
	for _, bad := range []int{-1, 0, 11, 100} {
		if _, ok := PKProtectPropOf(bad); ok {
			t.Fatalf("项号 %d 不该认", bad)
		}
	}
	if p := PKModeProp(2); p.Index != playerIdx("PKMode") || p.Value.Byte != 2 {
		t.Fatalf("PKModeProp：%+v", p)
	}
	if p := PKProtectPropValue(PKProtectProp{Index: 1, Name: "IsProtectGuild"}, true); p.Value.Int32 != 1 {
		t.Fatalf("勾上的保护项应为 1：%+v", p)
	}
	if p := PKProtectPropValue(PKProtectProp{Index: 1, Name: "IsProtectGuild"}, false); p.Value.Int32 != 0 {
		t.Fatalf("取消的保护项应为 0：%+v", p)
	}
}
