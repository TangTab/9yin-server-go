package skilldata

// 事件包联查与 buff 逐级行 EventProcess 的夹具测试（真值取自仓内 testdata
// rep 层里的构建产物：Skill_Flow 3666/7461、buf_CS_wd_tjq08/buf_CantParry
// 三层行）。

import "testing"

// CS_jh_cqgf04 的逐级行 88061 EventProcess=3666 → 事件包行只有 HitTime。
func TestEventPackOfHitTimeOnly(t *testing.T) {
	def, err := loadFixture(t).Definition("CS_jh_cqgf04", 1)
	if err != nil {
		t.Fatal(err)
	}
	if def.EventProcess != 3666 {
		t.Fatalf("EventProcess 不符: %d", def.EventProcess)
	}
	pack, ok := loadFixture(t).EventPackOf(def)
	if !ok {
		t.Fatal("事件包行 3666 应可解")
	}
	if pack.HitTimeMS != 1000 || pack.HitEffect != "" || pack.HitActions != nil {
		t.Errorf("事件包 3666 不符: %+v", pack)
	}
}

// 全列事件包（真实行 7461：动作/时机/特效齐备）。
func TestEventPackOfFullColumns(t *testing.T) {
	pack, ok := loadFixture(t).EventPackOf(Definition{EventProcess: 7461})
	if !ok {
		t.Fatal("事件包行 7461 应可解")
	}
	want := EventPack{
		PrepareTimeMS: 3000, PrepareAction: "NA_s_atk6_3",
		HitActions: []string{"atkhit5"}, HitTimeMS: 500,
		HitEffect: "body_hit_3_self", ActionEffect: "att_BossClone005015_sltzg",
	}
	if pack.PrepareTimeMS != want.PrepareTimeMS || pack.PrepareAction != want.PrepareAction ||
		pack.HitTimeMS != want.HitTimeMS || pack.HitEffect != want.HitEffect || pack.ActionEffect != want.ActionEffect ||
		len(pack.HitActions) != 1 || pack.HitActions[0] != want.HitActions[0] {
		t.Errorf("事件包 7461 不符:\n got %+v\nwant %+v", *pack, want)
	}
}

// EventProcess 为 0 / 行缺席：false。
func TestEventPackOfMissing(t *testing.T) {
	c := loadFixture(t)
	if _, ok := c.EventPackOf(Definition{}); ok {
		t.Error("EventProcess=0 不应有事件包")
	}
	if _, ok := c.EventPackOf(Definition{EventProcess: 999999}); ok {
		t.Error("缺席行不应有事件包")
	}
}

// buff 的事件包在逐级行（buff_static 全表无此列）：buf_CS_wd_tjq08 档行
// 118801 EventProcess=804；buf_CantParry 档行 82101 EventProcess=6362。
func TestBuffEventProcessFromVarProp(t *testing.T) {
	c := loadFixture(t)
	def, err := c.Buff("buf_CS_wd_tjq08", 1)
	if err != nil {
		t.Fatal(err)
	}
	if def.EventProcess != 804 || def.LifeTimeMS != 7000 || def.EffectRatio != 100 {
		t.Errorf("buf_CS_wd_tjq08 档行不符: ep=%d life=%d ratio=%d", def.EventProcess, def.LifeTimeMS, def.EffectRatio)
	}
	def, err = c.Buff("buf_CantParry", 1)
	if err != nil {
		t.Fatal(err)
	}
	if def.EventProcess != 6362 || def.Category != 5 || def.LifeTimeMS != 5000 {
		t.Errorf("buf_CantParry 档行不符: ep=%d cat=%d life=%d", def.EventProcess, def.Category, def.LifeTimeMS)
	}
}
