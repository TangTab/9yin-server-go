package neigongdata

// point_test.go 点数面单测：钳满层、分阵营聚合、江湖翻倍开关、重复书去重、
// 经脉开通心法不计。

import "testing"

// pointTree 夹具：太极/阴柔/阳刚各一门门派内功（各 3 层，点数 L+6）、
// 十大江湖一门（阴柔，3 层 30/31/32）、葵花一门（阴柔）、吸星一门（太极，
// BelongType=ng_jh 但不在十大名单）、无阵营一门。
func pointTree(t *testing.T) string {
	t.Helper()
	return writeTree(t, map[string]string{
		"share/faculty/wuxuebaseinfo.ini": "[ng_tj]\nnWuXing=5\n[ng_yr]\nnWuXing=6\n[ng_yg]\nnWuXing=7\n" +
			"[ng_jh_209]\nnWuXing=6\n[ng_jh_507]\nnWuXing=6\n[ng_jh_306]\nnWuXing=5\n",
		"share/skill/neigong/neigong.ini": "[mind_ng_jh_306]\nItemType=1002\nName=吸星大法\nQName=ng_jh_306\nStaticData=306\nscript=NeiGong\n" +
			// 经脉开通心法：与内功书同表、有档区间（借 1 号曲线 7/8/9），但不算内功
			"[mind_ng_jm_01]\nItemType=1002\nName=阴跷脉开通心法\nQName=ng_jm_01\nStaticData=1\nscript=NeiGong\n",
		"share/skill/neigong/neigong_static.ini": "[1]\nMinVarPropNo=1001\nMaxVarPropNo=1003\n" +
			"[2]\nMinVarPropNo=2001\nMaxVarPropNo=2003\n" +
			"[3]\nMinVarPropNo=3001\nMaxVarPropNo=3003\n" +
			"[4]\nMinVarPropNo=4001\nMaxVarPropNo=4003\n" +
			"[5]\nMinVarPropNo=5001\nMaxVarPropNo=5003\n" +
			"[306]\nMinVarPropNo=6001\nMaxVarPropNo=6003\nBelongType=ng_jh\n" +
			"[7]\nMinVarPropNo=7001\nMaxVarPropNo=7003\n",
		"share/skill/neigong/neigong_varprop.ini": func() string {
			s := ""
			// 门派内功：L+6
			for _, base := range []int{1000, 2000, 3000} {
				for lv := 1; lv <= 3; lv++ {
					s += "[" + itoa(base+lv) + "]\nLevel=" + itoa(lv) + "\nNeiGongLevel=" + itoa(lv+6) + "\n"
				}
			}
			// 江湖族：30/31/32
			for _, base := range []int{4000, 5000, 6000} {
				for lv := 1; lv <= 3; lv++ {
					s += "[" + itoa(base+lv) + "]\nLevel=" + itoa(lv) + "\nNeiGongLevel=" + itoa(29+lv) + "\n"
				}
			}
			// 无阵营：1/2/3
			for lv := 1; lv <= 3; lv++ {
				s += "[" + itoa(7000+lv) + "]\nLevel=" + itoa(lv) + "\nNeiGongLevel=" + itoa(lv) + "\n"
			}
			return s
		}(),
	})
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}

func TestPointOfClampsToMaxLevel(t *testing.T) {
	c, err := Load(pointTree(t))
	if err != nil {
		t.Fatal(err)
	}
	if p, ok := c.PointOf(1, 2); !ok || p != 8 {
		t.Fatalf("PointOf(1,2)=%d,%v want 8", p, ok)
	}
	// 超过满层钳到满层；0/负层钳到 1 层。
	if p, ok := c.PointOf(1, 99); !ok || p != 9 {
		t.Fatalf("超层应钳满层 9: %d,%v", p, ok)
	}
	if p, ok := c.PointOf(1, 0); !ok || p != 7 {
		t.Fatalf("0 层应钳 1 层 7: %d,%v", p, ok)
	}
	if _, ok := c.PointOf(999, 1); ok {
		t.Fatal("未知书应 ok=false")
	}
}

func TestAggregatePointsCampAndDouble(t *testing.T) {
	c, err := Load(pointTree(t))
	if err != nil {
		t.Fatal(err)
	}
	books := []Learned{
		{ConfigID: "ng_tj", StaticData: 1, Level: 3},     // 太极 9
		{ConfigID: "ng_yr", StaticData: 2, Level: 2},     // 阴柔 8
		{ConfigID: "ng_yg", StaticData: 3, Level: 1},     // 阳刚 7
		{ConfigID: "ng_jh_209", StaticData: 4, Level: 3}, // 冰心（十大，阴柔）32
		{ConfigID: "ng_jh_507", StaticData: 5, Level: 1}, // 葵花（阴柔）30
		{ConfigID: "ng_jh_306", Level: 2},                // 吸星（太极）31，StaticData 走目录
		{ConfigID: "ng_none", StaticData: 7, Level: 2},   // 无阵营 2
	}
	// 内功等级＝单倍 Σ＝9+8+7+32+30+31+2＝119，三种开关下不变。
	for _, mode := range []JianghuDouble{JianghuDoubleNone, JianghuDoubleMajor, JianghuDoubleAll} {
		if got := c.AggregatePoints(books, mode).Total; got != 119 {
			t.Fatalf("mode %v: Total=%d want 119（单倍）", mode, got)
		}
	}
	none := c.AggregatePoints(books, JianghuDoubleNone)
	if none.Yin != 70 || none.Yang != 7 || none.Taiji != 40 || none.Unattributed != 2 || none.Doubled != 0 {
		t.Fatalf("none: %+v", none)
	}
	major := c.AggregatePoints(books, JianghuDoubleMajor)
	// 冰心、葵花翻倍：阴 8+64+60；吸星不翻倍。
	if major.Yin != 132 || major.Yang != 7 || major.Taiji != 40 || major.Doubled != 2 {
		t.Fatalf("major: %+v", major)
	}
	all := c.AggregatePoints(books, JianghuDoubleAll)
	// 冰心、葵花、吸星全翻倍：阴 8+64+60；太极 9+62。
	if all.Yin != 132 || all.Taiji != 71 || all.Doubled != 3 {
		t.Fatalf("all: %+v", all)
	}
	// 重复书只计一次；空 ID 跳过。
	dup := c.AggregatePoints(append(books, books[0], Learned{ConfigID: " ", StaticData: 1}), JianghuDoubleMajor)
	if dup != major {
		t.Fatalf("重复书应去重: %+v", dup)
	}
}

// TestAggregatePointsSkipsJingMaiOpen 经脉开通心法不算内功：学进了内功行集
// （存档 / GM 给书都会这样）也不计点——总点数与三阵都不动，也不占翻倍名额。
// 报了 StaticData、走目录查 StaticData、首尾带空白三种写法一个口径。
func TestAggregatePointsSkipsJingMaiOpen(t *testing.T) {
	c, err := Load(pointTree(t))
	if err != nil {
		t.Fatal(err)
	}
	real := []Learned{
		{ConfigID: "ng_tj", StaticData: 1, Level: 3}, // 太极 9
		{ConfigID: "ng_yr", StaticData: 2, Level: 3}, // 阴柔 9
	}
	opened := append([]Learned{}, real...)
	opened = append(opened,
		Learned{ConfigID: "ng_jm_01", StaticData: 1, Level: 3}, // 不剔除会多 9 点（总 9、未归类 9）
		Learned{ConfigID: "ng_jm_19", Level: 3},                // StaticData 走目录：查不到本就不计
		Learned{ConfigID: " ng_jm_01 ", StaticData: 1, Level: 1},
	)
	for _, mode := range []JianghuDouble{JianghuDoubleNone, JianghuDoubleMajor, JianghuDoubleAll} {
		want, got := c.AggregatePoints(real, mode), c.AggregatePoints(opened, mode)
		if got != want {
			t.Fatalf("mode %v: 开通心法不该计点: got %+v want %+v", mode, got, want)
		}
	}
}

func TestParseJianghuDouble(t *testing.T) {
	for in, want := range map[string]JianghuDouble{
		"": JianghuDoubleMajor, "major": JianghuDoubleMajor, "part": JianghuDoubleMajor, "1": JianghuDoubleMajor,
		"ALL": JianghuDoubleAll, "2": JianghuDoubleAll, " none ": JianghuDoubleNone, "0": JianghuDoubleNone, "off": JianghuDoubleNone,
		"garbage": JianghuDoubleMajor,
	} {
		if got := ParseJianghuDouble(in); got != want {
			t.Errorf("ParseJianghuDouble(%q)=%v want %v", in, got, want)
		}
	}
}

func TestAggregatePointsNilCatalog(t *testing.T) {
	var c *Catalog
	if p := c.AggregatePoints([]Learned{{ConfigID: "ng_tj", StaticData: 1, Level: 3}}, JianghuDoubleAll); p != (Points{}) {
		t.Fatalf("nil 目录应为零: %+v", p)
	}
}
