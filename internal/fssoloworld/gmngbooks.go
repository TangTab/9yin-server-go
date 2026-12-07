// gmngbooks.go gm ngbooks：内功点数计算器的全目录——面板「内功点数」页的
// 数据源（纯目录查询，无目标玩家）。面板把它整份取回，层数文本框每敲一下
// 都在浏览器里按层查表求和，不必每改一层就打一趟 world。
//
// 行协议（echo 方言，逐行 `>`；面板 echocli 已剥前导）：
//
//	gm ngbooks: N 门（江湖×2=<mode>）                      计数头＋翻倍开关现值
//	<configID>|<名>|<门派代码>|<门派名>|<门派|势力|江湖|其它>|<阴|阳|太极|->|<满层>|<翻倍 0/1>|<L1,L2,…>
//
// 点数列是 L1 到满层的单门点数（单倍，查表口径同 gm ngpoint / 聚合）；曲线
// 有洞的层记 x。翻倍位与阵营都是服务端按当前开关算好的——面板只做加法，
// 结果与 gm ngpoint <who> 对同一组内功逐项相等。目录只收内功书
// （neigongdata.Catalog.Books）：经脉开通心法（ng_jm_*）不算内功、不列。
// 行序＝门派、势力、江湖、其它，其内按门派代码、configID。
package fssoloworld

import (
	"fmt"
	"net"
	"sort"
	"strconv"
	"strings"

	"github.com/lizhanyin/9yin-server-go/internal/neigongdata"
)

// ngSectSchools 门派（neigong.ini School 代码）。其余非江湖的 School 一律按
// 「势力」列（隐士门派与各地势力）。
var ngSectSchools = map[string]bool{
	"ng_sl": true, "ng_wd": true, "ng_em": true, "ng_gb": true, "ng_tm": true, "ng_jz": true, "ng_jy": true, "ng_jl": true,
	"ng_kl": true, "ng_mj": true, "ng_ts": true, "ng_wxp": true, "ng_xt": true,
}

// ngSchoolNames 门派 / 势力代码 → 显示名：客户端字表 `tips_ng_<代码>=归属：<名>`
// 行——35 家在 Res/text/chineses/tips.idres，天轮寺 ng_tl / 青衣阁 ng_qy 两家在
// interface.idres（2026-12-07 用户指出）；南海疆域 ng_nh 两张表都没有，按用户
// 口头对照。本仓数据根没有这些字表，只在 skill_use_limit.ini 里见键名。
// 表里没有的代码回代码本身。
var ngSchoolNames = map[string]string{
	// 门派
	"ng_sl": "少林", "ng_wd": "武当", "ng_em": "峨眉", "ng_gb": "丐帮", "ng_tm": "唐门", "ng_jz": "君子堂", "ng_jy": "锦衣卫", "ng_jl": "极乐谷",
	"ng_kl": "昆仑派", "ng_mj": "明教", "ng_ts": "天山", "ng_wxp": "巫墟", "ng_xt": "刑天城",
	// 势力
	"ng_gm": "西山古墓", "ng_hs": "华山派", "ng_cf": "长风镖局", "ng_nl": "念萝坝", "ng_dm": "达摩派", "ng_qy": "青衣阁",
	"ng_tl": "天轮寺", "ng_tyhg": "天涯海阁", "ng_whz": "望辉洲", "ng_xmg": "星渺阁", "ng_sjy": "神机营", "ng_ssg": "神水宫",
	"ng_wx": "五仙教", "ng_bh": "帮会", "ng_bg": "长乐坊", "ng_xd": "血刀堂", "ng_th": "第一轩", "ng_yh": "移花宫",
	"ng_wg": "无根门", "ng_xj": "徐家庄", "ng_sj": "沈家堡", "ng_ws": "百兽庄",
	"ng_qfg": "晴芳宫", "ng_nh": "南海疆域",
	"ng_jh": "江湖",
}

// ngBookKinds 分组顺序（行序＝此序）。
var ngBookKinds = []string{"门派", "势力", "江湖", "其它"}

// ngSchoolKind 门派代码 → 分组（门派 / 势力 / 江湖 / 其它）。
func ngSchoolKind(school string) string {
	switch {
	case school == "ng_jh":
		return "江湖"
	case ngSectSchools[school]:
		return "门派"
	case school == "":
		return "其它"
	}
	return "势力"
}

// gmNeiGongBooksCommand gm ngbooks：内功点数计算器的全目录（无目标玩家）。
func (s *Server) gmNeiGongBooksCommand(nc net.Conn) {
	catalog := s.neiGongCatalogOf()
	if catalog == nil {
		fmt.Fprint(nc, ">gm ngbooks: 没有内功目录（数据根缺 share/skill/neigong）\r")
		return
	}
	mode := jianghuDouble()
	books := catalog.Books()
	kindRank := func(school string) int {
		for i, kind := range ngBookKinds {
			if kind == ngSchoolKind(school) {
				return i
			}
		}
		return len(ngBookKinds)
	}
	sort.SliceStable(books, func(i, j int) bool { // Books 已按 configID 排好：稳定排序保住组内序
		if ri, rj := kindRank(books[i].School), kindRank(books[j].School); ri != rj {
			return ri < rj
		}
		return books[i].School < books[j].School
	})
	fmt.Fprintf(nc, ">gm ngbooks: %d 门（江湖×2=%s）\r", len(books), mode)
	var sb strings.Builder
	for i := range books {
		b := &books[i]
		points := make([]string, len(b.Points))
		for k, p := range b.Points {
			if p == neigongdata.BookPointHole { // varprop 档行缺失
				points[k] = "x"
				continue
			}
			points[k] = strconv.Itoa(int(p))
		}
		doubled := 0
		if catalog.IsJianghuDouble(mode, b.ConfigID, b.StaticData) {
			doubled = 1
		}
		name, schoolName := b.Name, ngSchoolNames[b.School]
		if name == "" {
			name = b.ConfigID
		}
		if schoolName == "" {
			schoolName = b.School // 没有中文名的代码原样显示
		}
		fmt.Fprintf(&sb, ">%s|%s|%s|%s|%s|%s|%d|%d|%s\r",
			b.ConfigID, name, b.School, schoolName, ngSchoolKind(b.School), ngCampLabel(b.Camp),
			b.MaxLevel, doubled, strings.Join(points, ","))
	}
	fmt.Fprint(nc, sb.String())
}
