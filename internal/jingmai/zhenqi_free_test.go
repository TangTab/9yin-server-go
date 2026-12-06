package jingmai

// zhenqi_free_test.go 不占今日额度的真气入账（AccrueFree；汇气丹「不消耗玩家真气
// 上限」一类）：进度与升层照走，今日已得 / 剩余额度 / 丹药追加 / 累积额度都不动，
// 额度用尽也能入账；被过关条件挡住、修到满层的部分丢弃、不退。

import "testing"

func TestAccrueFree(t *testing.T) {
	s := newSystem(t)
	st := openedState(t, s)
	st.JingMaiState.PowerLevel = 0 // 配额 1000
	s.SetCultivating(st, "jm_a")

	// 没有修炼位 / 非正数：不入账。
	st.JingMaiState.Cur = ""
	if got := s.AccrueFree(st, 10); got.Applied != 0 {
		t.Fatalf("没有修炼位不应入账: %+v", got)
	}
	s.SetCultivating(st, "jm_a")
	if got := s.AccrueFree(st, 0); got.Applied != 0 {
		t.Fatalf("零入账应无变化: %+v", got)
	}

	// 进度照加，今日已得 / 剩余额度不动。
	got := s.AccrueFree(st, 60)
	if got.Applied != 60 || got.FromBank != 0 || got.Level != 1 || got.Fill != 60 || got.Meridian != "jm_a" {
		t.Fatalf("不占额度入账异常: %+v", got)
	}
	if props := s.Props(st); props.DayValue != 0 || props.DayLast != 1000 || props.PLValue != 1000 {
		t.Fatalf("不占额度不该动今日额度: %+v", props)
	}
	// 升层照走。
	if got = s.AccrueFree(st, 40); !got.Leveled || got.Level != 2 || got.Fill != 0 || got.Applied != 40 {
		t.Fatalf("不占额度也应升层: %+v", got)
	}
	// 被过关条件挡住（3 层要穴 xw_1001）：只吸纳 2 层 150＋3 层 200，多出的 50 丢弃。
	got = s.AccrueFree(st, 400)
	if !got.Leveled || got.Level != 3 || got.Fill != 200 || !got.Capped || got.Applied != 350 {
		t.Fatalf("被门槛挡住时应只吸纳到层顶: %+v", got)
	}
	if props := s.Props(st); props.DayValue != 0 || props.DayLast != 1000 {
		t.Fatalf("被挡住后额度仍不该动（多出的不退、也没扣）: %+v", props)
	}
	// 已卡门：零吸纳。
	if got = s.AccrueFree(st, 50); got.Applied != 0 || !got.Capped {
		t.Fatalf("卡门后应零吸纳: %+v", got)
	}
	// 开穴后照常推进。
	s.OpenXueWei(st, "xw_1001")
	if got = s.AccrueFree(st, 200); !got.Leveled || got.Level != 4 || got.Fill != 200 || got.Applied != 200 {
		t.Fatalf("开穴后应升 4 层: %+v", got)
	}

	// 今日额度已用尽：占额度的入不了，不占额度的照入。
	st.JingMaiState.ZhenQiGain = 1000
	if got = s.Accrue(st, 10); got.Applied != 0 {
		t.Fatalf("额度用尽后占额度的不应入账: %+v", got)
	}
	if got = s.AccrueFree(st, 50); !got.Leveled || got.Level != 5 || got.Fill != 0 || got.Applied != 50 {
		t.Fatalf("额度用尽不影响不占额度的入账: %+v", got)
	}
	// 累积额度已开启（jm_a 到 5 周天）：不占额度的入账也不动它。
	s.AddBank(st, 100)
	s.AddExtra(st, 30)
	if got = s.AccrueFree(st, 100); got.Applied != 100 || got.FromBank != 0 {
		t.Fatalf("不占额度应全额入账: %+v", got)
	}
	if props := s.Props(st); props.DayValue != 1000 || props.DayLast != 30 || props.ActValue != 30 || props.UnUsedValue != 100 {
		t.Fatalf("今日已得 / 丹药追加 / 累积额度都不该动: %+v", props)
	}

	// 修到数据满层（jm_b 4 层满、无门槛）：3 层差 5 点，只吸纳这 5 点，多出的丢弃；
	// 已在满层零吸纳。
	s.SetCultivating(st, "jm_b")
	Row(st, "jm_b").Level, Row(st, "jm_b").Fill = 3, 75
	if got = s.AccrueFree(st, 100); !got.Capped || got.Level != 4 || got.Fill != 0 || got.Applied != 5 {
		t.Fatalf("修到满层应只吸纳差额: %+v", got)
	}
	if got = s.AccrueFree(st, 100); got.Applied != 0 || !got.Capped {
		t.Fatalf("满层后应零吸纳: %+v", got)
	}
	// 没有目录不入账。
	if got := (*System)(nil).AccrueFree(st, 10); got.Applied != 0 {
		t.Fatal("没有目录不应入账")
	}
}
