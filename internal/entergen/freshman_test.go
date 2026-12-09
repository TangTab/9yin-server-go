package entergen

// freshman_test.go 新手保护的下发面（pkmode.go pkProps / FreshManProtectProp）：保护中的号自己的 0x0D
// 在 PKMode 前多一条 FreshManProtect=1（int32，官服表 436；战斗\npc.pcapng 旁观者建档里紧排 PKMode
// 之前），不在保护里的号没有这一项（队伍.pcapng 新号首登 126 项）。

import (
	"slices"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

func TestFreshManProtectInOwnBuild(t *testing.T) {
	// 线型：官方属性表 FreshManProtect 是 int32（436）。
	if e := clientdata.MustPlayerProperty("FreshManProtect"); e.Type != clientdata.WireInt32 || e.Index != 436 {
		t.Fatalf("FreshManProtect 表项变了：%+v（应 436 int32）", e)
	}
	if p := FreshManProtectProp(true); p.Index != 436 || p.Value.Int32 != 1 || p.Name != "FreshManProtect" {
		t.Fatalf("FreshManProtectProp(true)：%+v", p)
	}
	if p := FreshManProtectProp(false); p.Index != 436 || p.Value.Int32 != 0 {
		t.Fatalf("FreshManProtectProp(false)：%+v", p)
	}
	ctx := testContext(t)
	ctx.State.NeiGong = []rolestate.NeiGongBook{{ConfigID: "ng_jh_001", Level: 1}}
	// 没结算的档（规则上线前的旧档，登录准备才结算）：不带。
	if got := named(ownBuildProps(t, ctx), "FreshManProtect"); len(got) != 0 {
		t.Fatalf("没结算的档不该带 FreshManProtect：%v", got)
	}
	// 结算过、坐忘功一层：保护中，PKMode 前一条 1。
	ctx.State.FreshManSettled = true
	props := ownBuildProps(t, ctx)
	names := propNames(props)
	i := slices.Index(names, "PKMode")
	got := named(props, "FreshManProtect")
	if i < 1 || names[i-1] != "FreshManProtect" || len(got) != 1 || got[0].Value.Int32 != 1 || got[0].Index != 436 {
		t.Fatalf("保护中的 0x0D 应在 PKMode 前带一条 FreshManProtect=1：PKMode 位 %d，得 %v", i, got)
	}
	// 修到门槛：不再带。
	ctx.State.NeiGong[0].Level = 11
	if got := named(ownBuildProps(t, ctx), "FreshManProtect"); len(got) != 0 {
		t.Fatalf("脱离保护后不该再带 FreshManProtect：%v", got)
	}
	// 其它内功五层同样脱离。
	ctx.State.NeiGong = []rolestate.NeiGongBook{{ConfigID: "ng_xt_006", Level: 5}}
	if got := named(ownBuildProps(t, ctx), "FreshManProtect"); len(got) != 0 {
		t.Fatalf("其它内功五层已脱离保护：%v", got)
	}
	ctx.State.NeiGong[0].Level = 4
	if got := named(ownBuildProps(t, ctx), "FreshManProtect"); len(got) != 1 {
		t.Fatalf("其它内功四层仍在保护中：%v", got)
	}
}

// TestFreshManProtectInBystanderBuild 旁观者建档：保护中的号带 FreshManProtect=1（int32），排在外观
// 部位之后、HasLearnExtSkill 与 PKMode 之前（官服战斗\npc.pcapng「公良佳雯」…[428] StallStyle [436]
// FreshManProtect [437] HasLearnExtSkill [439] PKMode）；不在保护里的号没有这一项。
func TestFreshManProtectInBystanderBuild(t *testing.T) {
	ctx := testContext(t)
	ctx.State.NeiGong = []rolestate.NeiGongBook{{ConfigID: "ng_jh_001", Level: 1}}
	ctx.State.FreshManSettled = true
	props := mustBystanderProps(t, ctx)
	names := propNames(props)
	i := slices.Index(names, "FreshManProtect")
	if i < 1 || slices.Index(names, "Shoes") < 0 || slices.Index(names, "Shoes") > i || props[i].Index != 436 ||
		props[i].Value.Int32 != 1 || !inOrder([]string{"FreshManProtect", "HasLearnExtSkill", "PKMode"}, names) {
		t.Fatalf("保护中的旁观者建档应带一条 FreshManProtect=1，排在外观部位之后、HasLearnExtSkill / PKMode 之前：%+v\n%v",
			props[i], names)
	}
	ctx.State.NeiGong[0].Level = rolestate.FreshManZuoWangLevel
	if got := named(mustBystanderProps(t, ctx), "FreshManProtect"); len(got) != 0 {
		t.Fatalf("脱离保护后的旁观者建档不该再带 FreshManProtect：%v", got)
	}
	ctx.State.FreshManSettled = false // 没结算的档（规则前的旧档）：不带
	if got := named(mustBystanderProps(t, ctx), "FreshManProtect"); len(got) != 0 {
		t.Fatalf("没结算的档不该带 FreshManProtect：%v", got)
	}
}
