// books.go 内功点数计算器的目录面：全目录枚举（面板「内功点数」页的数据源
// gm ngbooks）。点数曲线是逐行数据表（point.go），浏览器端要自己按层查，
// 所以每门书把 L1 到满层的单门点数整条带出去。
package neigongdata

import (
	"sort"
	"strings"
)

// BookPointHole 曲线有洞的层（varprop 档行缺失）在 BookEntry.Points 里的
// 占位值——与 PointOf 的口径一致：洞是洞，不入总。
const BookPointHole int32 = -1

// BookEntry 一门内功的点数目录行（Catalog.Books）。
type BookEntry struct {
	ConfigID   string
	Name       string // 显示名（行里没写为空，显示回退 configID）
	School     string // 门派 / 势力代码（neigong.ini School；没写为空）
	StaticData int32
	MaxLevel   int32   // 数据满层（档区间行数）
	Camp       int32   // 阴阳太极（WuXingYinRou / WuXingYangGang / WuXingTaiji；未归类 0），与 AggregatePoints 同口径
	Points     []int32 // L1…满层的单门点数（单倍）；曲线有洞的层为 BookPointHole
}

// Books 内功点数计算器的全目录：玩家可学的内功书按 configID 字典序。
//
// 只收 QName 为 ng_ 族的书行。真实表里还混着 NPC / 怪物挂 buff 用的内功行
// （QName 为 buf_* / buff_*、显示名与 QName 相同、School 记 ng_mind）与一条
// QName=0 的门派行残片，都不是玩家书；经脉开通心法（ng_jm_*）不算内功
// （IsJingMaiOpenBook）；没有档区间的书（点数无从查起）不列。
func (c *Catalog) Books() []BookEntry {
	if c == nil {
		return nil
	}
	ids := make([]string, 0, len(c.books))
	for id := range c.books {
		if strings.HasPrefix(id, "ng_") && !IsJingMaiOpenBook(id) {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	out := make([]BookEntry, 0, len(ids))
	for _, id := range ids {
		meta := c.books[id]
		entry, ok := c.ranges[meta.StaticData]
		if !ok || entry.min <= 0 || entry.max < entry.min {
			continue
		}
		maxLevel := entry.max - entry.min + 1
		book := BookEntry{
			ConfigID: id, Name: meta.Name, School: meta.School, StaticData: meta.StaticData,
			MaxLevel: maxLevel, Camp: c.campOf(id, meta.StaticData),
			Points: make([]int32, 0, maxLevel),
		}
		for row := entry.min; row <= entry.max; row++ {
			point := BookPointHole
			if record, exists := c.varProps[row]; exists {
				point = record.NeiGongLevel
			}
			book.Points = append(book.Points, point)
		}
		out = append(out, book)
	}
	return out
}
