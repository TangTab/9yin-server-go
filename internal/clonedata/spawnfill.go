// spawnfill.go 无摆放 Boss 的补位表（设计书 §6.6）：服务端私有
// Res\ini\Scene\clone_boss_spawn.xml 的装载、四种位置写法的解析（解析需要
// 原型场景的摆放行与 mappath 路线，锚点表在解析时从摆放文件全量抽——含
// 不下发的事件 / 触发 / 机关对象，且**不按难度过滤**），与候选生成
// （§6.6.4 第 3 条：同名兄弟＞备注同名事件对象＞路线首点＞联动成员）。
package clonedata

import (
	"encoding/xml"
	"fmt"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/lizhanyin/9yin-server-go/internal/npcfeed"
	"github.com/lizhanyin/9yin-server-go/internal/sharedata"
)

// FillRow 补位表一行（一行一个 Boss，可按难度细分）。属性名＝XML 行属性
// （encoding/xml 无标签字段只匹配子元素——全部显式打 attr 标签）。
type FillRow struct {
	Scene       string `xml:"Scene,attr"`       // 摆放目录名（原型场景）
	Boss        string `xml:"Boss,attr"`        // 模板 ID（大小写不敏感）
	Level       string `xml:"Level,attr"`       // 难度 1-4；空＝四档通用
	Pos         string `xml:"Pos,attr"`         // 位置写法（四种，见 ResolvePos）
	NpcProgress string `xml:"NpcProgress,attr"` // 可选：顶替缺失的摆放属性
	CloneMode   string `xml:"CloneMode,attr"`   // 可选
	RefreshTime string `xml:"RefreshTime,attr"` // 可选；缺省＝不复活（副本口径）
	Confirm     string `xml:"Confirm,attr"`     // 已确认 / 待确认——**标签不设闸**（A19 先上后证）
	Source      string `xml:"Source,attr"`      // 必填：坐标怎么定的（装载时缺 Source 的行拒绝）
}

// spawnFillXML XML 文档形态（服务端自建文件）。
type spawnFillXML struct {
	Rows []FillRow `xml:"row"`
}

// loadFills 装载补位表（缺省文件不存在＝空表；Source 为空的行拒绝并留痕
// ——通过 error 返给上层 trace？不：缺行只是数据问题，返回带标记的表。
// 这里返回全部带 Source 的行；坏行以 Source="(missing)" 占位丢弃）。
func loadFills(path string) []FillRow {
	data, err := sharedata.ReadTextFile(path)
	if err != nil {
		return nil // 缺省不存在＝空表
	}
	var doc spawnFillXML
	if err := xml.Unmarshal(data, &doc); err != nil {
		return nil
	}
	out := make([]FillRow, 0, len(doc.Rows))
	for _, row := range doc.Rows {
		row.Scene = strings.TrimSpace(row.Scene)
		row.Boss = strings.TrimSpace(row.Boss)
		row.Pos = strings.TrimSpace(row.Pos)
		if row.Scene == "" || row.Boss == "" || strings.TrimSpace(row.Source) == "" {
			continue // Scene/Boss/Source 必填（§6.6.3）
		}
		out = append(out, row)
	}
	return out
}

// ResolvedPos 解析出的创建点（From 是人可读的来源说明，登记 / trace 用）。
type ResolvedPos struct {
	X, Y, Z, Orient float64
	From            string
}

// placementsOf 原型场景的全部摆放行（锚点 / near 用；含被 eligible 闸拦的行）。
func (c *Catalog) placementsOf(dir string) []npcfeed.Placement {
	placements, err := npcfeed.LoadPlacements(c.root, dir)
	if err != nil {
		return nil
	}
	return placements
}

// ResolvePos 解析一行 Pos 写法（dir＝原型场景目录）：
//
//	x,y,z[,朝向]                       显式坐标
//	path=<路线ID>[#序号]                路线上某点（缺省首点；序号 1 起）
//	anchor=<对象ID>[,dx,dy,dz][,朝向]   原型摆放里该对象的坐标＋偏移
//	near=<模板ID>                       同场景该模板全部摆放点的质心
//
// anchor 不按难度过滤对象行（「宇文绝动画」EventNpcClone003006 只有
// CloneMode=3/4 两行——锚点只是借坐标）；同 ID 多行取第一条带坐标的静态
// 行，不写朝向时沿用对象行的 ay。
func (c *Catalog) ResolvePos(dir, pos string) (ResolvedPos, bool) {
	fields := splitList(pos)
	if len(fields) == 0 {
		return ResolvedPos{}, false
	}
	switch {
	case strings.HasPrefix(fields[0], "path="):
		spec := strings.TrimPrefix(fields[0], "path=")
		idx := 1
		if i := strings.IndexByte(spec, '#'); i >= 0 {
			if n, err := strconv.Atoi(spec[i+1:]); err == nil && n > 0 {
				idx = n
			}
			spec = spec[:i]
		}
		return c.resolvePathPos(dir, spec, idx)
	case strings.HasPrefix(fields[0], "anchor="):
		return c.resolveAnchorPos(dir, fields)
	case strings.HasPrefix(fields[0], "near="):
		return c.resolveNearPos(dir, strings.TrimPrefix(fields[0], "near="))
	default:
		if len(fields) < 3 {
			return ResolvedPos{}, false
		}
		var nums [4]float64
		for i := 0; i < 3; i++ {
			f, ok := parseFloat(fields[i])
			if !ok {
				return ResolvedPos{}, false
			}
			nums[i] = f
		}
		if len(fields) >= 4 {
			if o, ok := parseFloat(fields[3]); ok {
				nums[3] = o
			}
		}
		return ResolvedPos{X: nums[0], Y: nums[1], Z: nums[2], Orient: nums[3], From: "显式坐标"}, true
	}
}

// resolvePathPos 路线上第 idx 点（1 起；越界钳到末点）。朝向哨兵 0＝未设，
// 取 0。
func (c *Catalog) resolvePathPos(dir, pathID string, idx int) (ResolvedPos, bool) {
	routes := npcfeed.LoadPatrolRoutes(filepath.Join(c.root, "share", "creator", "mappath"), dir)
	route, ok := routes[strings.TrimSpace(pathID)]
	if !ok || len(route.Waypoints) == 0 {
		return ResolvedPos{}, false
	}
	if idx > len(route.Waypoints) {
		idx = len(route.Waypoints)
	}
	wp := route.Waypoints[idx-1]
	return ResolvedPos{X: float64(wp.X), Y: float64(wp.Y), Z: float64(wp.Z), Orient: float64(wp.Orient),
		From: fmt.Sprintf("路线 %s 第 %d 点", pathID, idx)}, true
}

// resolveAnchorPos anchor=<对象ID>[,dx,dy,dz][,朝向]。对象行不按难度过滤；
// 同 ID 多行取第一条。
func (c *Catalog) resolveAnchorPos(dir string, fields []string) (ResolvedPos, bool) {
	objectID := strings.TrimPrefix(fields[0], "anchor=")
	if objectID == "" {
		return ResolvedPos{}, false
	}
	placements := c.placementsOf(dir)
	var hit *npcfeed.Placement
	for i := range placements {
		if strings.EqualFold(placements[i].ID, objectID) {
			hit = &placements[i]
			break
		}
	}
	if hit == nil {
		return ResolvedPos{}, false
	}
	out := ResolvedPos{X: hit.X, Y: hit.Y, Z: hit.Z, Orient: hit.AY,
		From: "锚点 " + objectID}
	if len(fields) >= 4 { // ,dx,dy,dz
		if dx, ok := parseFloat(fields[1]); ok {
			out.X += dx
		}
		if dy, ok := parseFloat(fields[2]); ok {
			out.Y += dy
		}
		if dz, ok := parseFloat(fields[3]); ok {
			out.Z += dz
		}
	}
	if len(fields) >= 5 {
		if o, ok := parseFloat(fields[4]); ok {
			out.Orient = o
		}
	}
	return out, true
}

// resolveNearPos near=<模板ID>：同场景该模板全部摆放点的质心。
func (c *Catalog) resolveNearPos(dir, template string) (ResolvedPos, bool) {
	var sum [3]float64
	n := 0
	for _, p := range c.placementsOf(dir) {
		if !strings.EqualFold(p.ID, template) {
			continue
		}
		sum[0], sum[1], sum[2] = sum[0]+p.X, sum[1]+p.Y, sum[2]+p.Z
		n++
	}
	if n == 0 {
		return ResolvedPos{}, false
	}
	return ResolvedPos{X: sum[0] / float64(n), Y: sum[1] / float64(n), Z: sum[2] / float64(n),
		From: fmt.Sprintf("质心 %s×%d", template, n)}, true
}

// Candidate 一个无摆放 Boss 的候选锚点（suggest 输出）。Form 是可直接落
// 进补位表 Pos 列的写法（anchor=/path=/显式坐标）。
type Candidate struct {
	Boss   string
	Name   string // 模板 Name 列（角色名）
	Kind   string // 同名兄弟 / 备注同名 / 路线首点 / 联动成员
	Detail string
	Form   string // 补位表 Pos 写法
	Pos    ResolvedPos
}

// Suggest 列出该副本全部无摆放 Boss 的候选（§6.6.2 规则；排序＝输出序：
// 同名兄弟＞备注同名＞路线首点＞联动成员，Boss 内候选按此优先级取首个）。
// 角色名 / PathID / CallHelpID 取 Boss 模板单表（bossAttrsOf——全树合并表
// 会被同 ID 小怪行稀释）。
func (c *Catalog) Suggest(dir string) []Candidate {
	def := c.ByDir(dir)
	if def == nil {
		return nil
	}
	placed := c.placedOf(dir)
	placements := c.placementsOf(dir)
	bosses := c.bossAttrsOf()
	var out []Candidate
	seen := map[string]bool{}
	for level := 1; level <= 3; level++ {
		if def.Levels[level] == nil {
			continue
		}
		for _, col := range def.Levels[level].Cols {
			if col.Boss == "" || placed[strings.ToLower(col.Boss)] || seen[strings.ToLower(col.Boss)] {
				continue
			}
			seen[strings.ToLower(col.Boss)] = true
			if cand, ok := c.suggestBoss(dir, col.Boss, placements, placed, bosses); ok {
				out = append(out, cand)
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Boss < out[j].Boss })
	return out
}

// bossAttrsOf Boss 模板单表（share/npc/npcconfig/clonenpc/bossnpc.txt，
// 三行头 TAB，GBK）：按 ID 直读——不走 npcfeed 的全树合并表（同 ID 多表
// 首档胜出会把 attacknpc.txt 的同 ID 行顶进来，PathID / CallHelpID 这些
// Boss 专属列就丢了）。懒装载缓存。
func (c *Catalog) bossAttrsOf() map[string]map[string]string {
	c.bossOnce.Do(func() {
		c.bossAttrs = map[string]map[string]string{}
		data, err := sharedata.ReadTextFile(filepath.Join(c.root, "share", "npc", "npcconfig", "clonenpc", "bossnpc.txt"))
		if err != nil {
			return
		}
		lines := strings.Split(string(data), "\n")
		keys := -1
		for i, line := range lines {
			cells := strings.Split(strings.TrimRight(line, "\r"), "\t")
			if keys < 0 {
				if strings.TrimSpace(cells[0]) == "ID" {
					keys = i
				}
				continue
			}
			if len(cells) < 2 || strings.TrimSpace(cells[0]) == "" {
				continue
			}
			header := strings.Split(strings.TrimRight(lines[keys], "\r"), "\t")
			row := map[string]string{}
			for j, key := range header {
				if j < len(cells) {
					row[strings.TrimSpace(key)] = strings.TrimSpace(cells[j])
				}
			}
			c.bossAttrs[row["ID"]] = row
		}
	})
	return c.bossAttrs
}

// suggestBoss 一个 Boss 的首个候选（按优先级）。
func (c *Catalog) suggestBoss(dir, boss string, placements []npcfeed.Placement, placed map[string]bool, bosses map[string]map[string]string) (Candidate, bool) {
	cand := Candidate{Boss: boss}
	row := bosses[boss]
	name := row["Name"]
	cand.Name = name
	// ① 同名兄弟：同 Name、不同 ID、已摆放在本场景。
	if name != "" {
		for _, p := range placements {
			if strings.EqualFold(p.ID, boss) {
				continue
			}
			if sibling := bosses[p.ID]; sibling["Name"] == name {
				cand.Kind, cand.Detail, cand.Form = "同名兄弟", "兄弟 "+p.ID, posForm(p)
				cand.Pos = ResolvedPos{X: p.X, Y: p.Y, Z: p.Z, Orient: p.AY, From: "同名兄弟 " + p.ID}
				return cand, true
			}
		}
		// ② 备注同名：摆放行的中文备注里写着 Boss 的角色名（事件 / 触发对象）。
		for _, p := range placements {
			if strings.Contains(p.Attrs["desc"], name) {
				cand.Kind, cand.Detail, cand.Form = "备注同名", p.ID+"「"+p.Attrs["desc"]+"」", "anchor="+p.ID
				cand.Pos = ResolvedPos{X: p.X, Y: p.Y, Z: p.Z, Orient: p.AY, From: "备注同名 " + p.ID}
				return cand, true
			}
		}
	}
	// ③ 路线首点：模板 PathID 的首个路点（候选，弱——回验 5/13 吻合）。
	if pathID := strings.TrimSpace(row["PathID"]); pathID != "" {
		if pos, ok := c.resolvePathPos(dir, pathID, 1); ok {
			cand.Kind, cand.Detail, cand.Form = "路线首点", "PathID="+pathID, "path="+pathID
			cand.Pos = pos
			return cand, true
		}
	}
	// ④ 联动成员：CallHelpID 清单里有同场景已摆放的。
	for _, id := range splitList(strings.ReplaceAll(row["CallHelpID"], ";", ",")) {
		if id == "" || !placed[strings.ToLower(id)] {
			continue
		}
		for _, p := range placements {
			if strings.EqualFold(p.ID, id) {
				cand.Kind, cand.Detail, cand.Form = "联动成员", "CallHelpID="+id, posForm(p)
				cand.Pos = ResolvedPos{X: p.X, Y: p.Y, Z: p.Z, Orient: p.AY, From: "联动成员 " + id}
				return cand, true
			}
		}
	}
	return cand, false
}

// posForm 显式坐标形态（同名兄弟 / 联动成员没有可复写的对象 / 路线）。
func posForm(p npcfeed.Placement) string {
	return strconv.FormatFloat(p.X, 'f', -1, 64) + "," + strconv.FormatFloat(p.Y, 'f', -1, 64) + "," +
		strconv.FormatFloat(p.Z, 'f', -1, 64) + "," + strconv.FormatFloat(p.AY, 'f', -1, 64)
}
