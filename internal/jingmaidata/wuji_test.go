package jingmaidata

// wuji_test.go 穴位的档号（xuewei_static.ini）与冲开奖励的武技点（wuji.ini
// [xuewei_wuji]）——真实 share 树对拍。官服锚点：抓包 A-切换武器与招架（大号）
// 登录就绪簇里 MaxWuJiPoint=95、WuJiPoint=81，其 View44 共 70 行穴位，按下表
// 逐穴求和恰为 95。
//
//	go test ./internal/jingmaidata -run WuJi -v

import "testing"

// officialBigAccountXueWei 官服大号的 70 个已冲开穴位（View44 行序）。
var officialBigAccountXueWei = []string{
	"xw_0801", "xw_0802", "xw_0905", "xw_1005", "xw_2801", "xw_0605", "xw_2802", "xw_2803", "xw_2901", "xw_2902",
	"xw_2904", "xw_2903", "xw_2905", "xw_0806", "xw_1105", "xw_0405", "xw_0305", "xw_0705", "xw_2701", "xw_2702",
	"xw_2703", "xw_2704", "xw_2705", "xw_1006", "xw_1106", "xw_0606", "xw_0706", "xw_0906", "xw_0406", "xw_0306",
	"xw_3201", "xw_0803", "xw_0701", "xw_0702", "xw_0703", "xw_0301", "xw_0302", "xw_0303", "xw_0601", "xw_0901",
	"xw_0902", "xw_0903", "xw_0602", "xw_0603", "xw_1001", "xw_1002", "xw_1003", "xw_1101", "xw_1102", "xw_1103",
	"xw_0401", "xw_0402", "xw_4101", "xw_0403", "xw_0804", "xw_0904", "xw_1004", "xw_0604", "xw_0704", "xw_0404",
	"xw_0805", "xw_0304", "xw_1104", "xw_2804", "xw_2706", "xw_2805", "xw_2906", "xw_2806", "xw_3202", "xw_3301",
}

func TestRealWuJiPointTable(t *testing.T) {
	c := realCatalog(t)
	if c.Stats.WuJiPointRows != 159 || c.Stats.WuJiPointTotal != 252 {
		t.Errorf("武技点表 %d 穴 / 合计 %d，要 159 / 252", c.Stats.WuJiPointRows, c.Stats.WuJiPointTotal)
	}
	for id, want := range map[string]int32{
		"xw_0101": 2, "xw_0102": 1, "xw_1206": 1, // 十二正经：首穴 2、第 2–6 穴 1
		"xw_0107": 0, "xw_0309": 0, // 第 7 穗起没有
		"xw_2301": 2, "xw_3106": 2, // 逆脉每穴 2
		"xw_4101": 3, "xw_4102": 1, "xw_4103": 1, // 丹田
		"xw_4201": 2, "xw_4406": 2, // 跷脉
		"xw_5001": 2, "xw_5002": 1, "xw_5101": 2, // 经筋 / 逆经筋
		"xw_1301": 0, "xw_1601": 0, "xw_3201": 0, // 奇经 / 隐穴不在表里
	} {
		if got := c.WuJiPointOf(id); got != want {
			t.Errorf("%s 武技点 = %d，要 %d", id, got, want)
		}
	}
	if got := c.WuJiPointOf("xw_none"); got != 0 {
		t.Errorf("目录里没有的穴位 = %d", got)
	}
	// 官服大号：70 穴逐穴求和＝MaxWuJiPoint 95。
	total := int32(0)
	for _, id := range officialBigAccountXueWei {
		total += c.WuJiPointOf(id)
	}
	if total != 95 {
		t.Errorf("官服大号 70 穴武技点合计 = %d，要 95", total)
	}
}

func TestRealXueWeiVarPropNo(t *testing.T) {
	c := realCatalog(t)
	// 官服 View44 行（A-切换武器与招架 16.454）：ConfigID → VarPropNo / StaticData。
	for id, want := range map[string][2]int32{
		"xw_0801": {1010167, 67}, "xw_0802": {1010168, 68}, "xw_0905": {1010181, 81},
		"xw_1005": {1010191, 91}, "xw_2801": {1010367, 267}, "xw_0101": {1010101, 1},
	} {
		a, ok := c.Acupoint(id)
		if !ok {
			t.Fatalf("目录里没有 %s", id)
		}
		if a.VarPropNo != want[0] || a.StaticData != want[1] || a.MaxVarPropNo != want[0] {
			t.Errorf("%s 档号 / 静态号 = %d..%d / %d，要 %d / %d", id, a.VarPropNo, a.MaxVarPropNo, a.StaticData, want[0], want[1])
		}
	}
	if len(c.Stats.Missing) > 0 {
		t.Errorf("缺表: %v", c.Stats.Missing)
	}
}
