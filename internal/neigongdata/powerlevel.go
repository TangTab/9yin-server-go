package neigongdata

// powerlevel.go 实力点数面（玩家属性 PowerLevel / LevelTitle；移植 2433 线
// derivePowerLevel / titleForPowerLevel / roleListTitle）。
//
//	PowerLevel ＝已学内功单门点数的最高值——取最高单门、不求和。官服 0x0D
//	    实证（docs/combat/属性系统取证-官服0D与分层口径.md §4.2）：坐忘功
//	    2 层＋唐门一内 2 层的号 PowerLevel=8、YinLevel=10（阴阵营求和）；
//	    六内满层大号 PowerLevel=131、三阵营 1089/623/299。
//	LevelTitle ＝share/faculty/facultylevel.ini [config] r=<点数>,<上限>,
//	    title0NN（0-240 逐点一行；客户端按 desc_title0NN 本地化）。缺表按
//	    同阶梯的算式回落（DefaultTitleFor）。

import (
	"fmt"
	"sort"
	"strings"
)

// titleBand 称号阶梯的一档：点数 ≥ power 落在 title。
type titleBand struct {
	power int32
	title string
}

// PeakPoint 已学内功里单门点数的最高值（PowerLevel 口径）。没有任何一门能
// 查到点数 ok=false——调用方回落存档的实力等级。同一门重复出现只计一次；
// 经脉开通心法（IsJingMaiOpenBook）不算内功、不计。
func (c *Catalog) PeakPoint(books []Learned) (int32, bool) {
	if c == nil {
		return 0, false
	}
	var peak int32
	found := false
	seen := map[string]bool{}
	for i := range books {
		b := &books[i]
		id := strings.TrimSpace(b.ConfigID)
		if id == "" || seen[id] || IsJingMaiOpenBook(id) {
			continue
		}
		seen[id] = true
		static := b.StaticData
		if static == 0 {
			if meta, ok := c.books[id]; ok {
				static = meta.StaticData
			}
		}
		point, ok := c.PointOf(static, b.Level)
		if !ok {
			continue
		}
		if !found || point > peak {
			peak, found = point, true
		}
	}
	return peak, found
}

// VarPropNoOf 书在 level 级的 varprop 档号（＝ MinVarPropNo + Level − 1；
// View43 书行 VarPropNo）。层钳进档区间，口径同 PointOf；档缺 ok=false。
func (c *Catalog) VarPropNoOf(staticData, level int32) (int32, bool) {
	if c == nil {
		return 0, false
	}
	entry, ok := c.ranges[staticData]
	if !ok || entry.min <= 0 || entry.max < entry.min {
		return 0, false
	}
	if level < 1 {
		level = 1
	}
	if level > entry.max-entry.min+1 {
		level = entry.max - entry.min + 1
	}
	return entry.min + level - 1, true
}

// TitleFor 实力点数对应的称号键（title0NN）。facultylevel.ini 缺席或一行
// 都没有时按算式回落；点数低于首档取首档。
func (c *Catalog) TitleFor(points int32) string {
	if c != nil && len(c.titles) > 0 {
		title := c.titles[0].title
		for _, band := range c.titles {
			if band.power > points {
				break
			}
			title = band.title
		}
		return title
	}
	return DefaultTitleFor(points)
}

// DefaultTitleFor 称号阶梯算式（facultylevel.ini [config] 的同构回落，2433
// roleListTitle 同式）：0-5 title001；6-120 每 5 点一档到 title024；121-135
// title025；136 起每 15 点一档，226 以上封顶 title032。
func DefaultTitleFor(points int32) string {
	switch {
	case points <= 5:
		return "title001"
	case points <= 120:
		return fmt.Sprintf("title%03d", (points-1)/5+1)
	case points <= 135:
		return "title025"
	}
	title := 26 + (points-136)/15
	if title > 32 {
		title = 32
	}
	return fmt.Sprintf("title%03d", title)
}

// loadTitles facultylevel.ini [config] r=<点数>,<上限>,<称号键>（逐点一行，
// 按点数升序成阶梯；同点数重复行同称号，无害）。best-effort：缺席 / 畸形行
// 跳过，空阶梯由 TitleFor 按算式回落。
func (c *Catalog) loadTitles(base func(parts ...string) string) {
	_ = parseINI(base("faculty", "facultylevel.ini"), func(section, key, value string) error {
		if section != "config" || key != "r" {
			return nil
		}
		parts := strings.Split(value, ",")
		if len(parts) < 3 {
			return nil
		}
		power, err := parseInt32(parts[0])
		if err != nil {
			return nil
		}
		title := strings.TrimSpace(parts[2])
		if title == "" {
			return nil
		}
		c.titles = append(c.titles, titleBand{power: power, title: title})
		return nil
	})
	sort.Slice(c.titles, func(i, j int) bool { return c.titles[i].power < c.titles[j].power })
}
