package equipdata

// build.go 装备开光（客户端内部叫「强化」qianghua：form_enhance_reduce.lua → C2S 861）的
// 规则表。规则表 share 直读、惰性装载（第一次用到才读，进程级随装备目录走）：
//
//	rule/equip_prop_rand.ini  开光一步的池：[节号] JobName / JobLevel / Cost / Item /
//	                          NeedBind / PropPack | SkillPack。官服物品行的 PropGetPack 就是这里的
//	                          节号——客户端 tooltip 的「可开光」段按它显示职业、等级、材料、花费
//	                          （tips_func_equip.lua get_enhance_desc）。
//	rule/equip_prop_rule.ini  步与步之间的链：[规则号] r=1,<本步的池>,<下一步的规则>,<继续概率>。
//	                          官服物品行的 RandomRulePack 是当前这一步所在规则的「下一步的规则」。
//	life/equip_sale.ini       四品质以下装备的减免券：[券] level / ColorLevel / Reduce（按品质
//	                          的减免额；带券这一步的花费＝池的 Cost − 减免额。客户端
//	                          form_enhance_reduce 选了券，861 的第 5 位带券的 ConfigID）。
//
// 链的结构〔数据〕（2026-12-16，tmp/equipprobe/tiers.py / depthdist.py / chainwalk.py 全表统计）：
//
//	链头   没有任何规则的 next 指向它的规则（入度 0；全表 8246 条）。
//	步数   奇数步（0 / 2 / 4）是链头职业，偶数步（1 / 3 / 5）是交替职业，最后一步指向自己。
//	品质档 链头的继续概率就是品质：
//		   木 0.7（2 步要材料）  铜 0.8（2 步）  铁 0.95（4 步，材料低档）  银 0.95（4 步，材料高档）
//		   金 1（6 步，材料低档）  玉 1（6 步，材料高档）
//	       另有 51 级起才有的「银 1（4 步）」变体。1 级那档每个品质还多一套首步不要材料的
//	       变体，有带材料的链时不用它。
//	职业   武器 铁匠开头（1、3、5 招式）或厨师开头（只出伤害 / 破防）；头衣裤鞋毒师开头（帽子
//	       另有铁匠开头的铁头功链）；护腕护腿铁匠开头；饰品药师开头。裁缝 / 巧匠开头的链头只给
//	       战场装、练习装用（模板显式写了 RandomRulePack）。
//
// 官服样本对拍〔铁证〕（抓包 tmp/sys16/pcap 的装备行，tmp/equipprobe/rowchain.py）：铜枪
// thorn_drop_20201 0/2 → 铁匠 1 级 0.8；铁刀 blade_drop_30201 0/4 → 0.95；金 71 级 → 1 ×8；
// 玉 71 级 → 1 ×11；61 级双爪 hw_claws_50601 5/6 → 职业等级 10、厨师开头；全部落在上面的
// 档位里。
//
// 实例在链上的位置：当前规则 = 链头沿 next 走「已开次数」步；行上 PropGetPack = 当前规则
// 的池、RandomRulePack = 当前规则的下一步。官服 5/6 的 hw_claws_50601（3284 / 8234）与按步
// 走满的鞋 shoes_60403（430 / 862）都是这个式子。
//
// 链头怎么定〔推断〕：模板表里没有「模板 → 链头」这一列（官服在服务端程序里算），全树只有
// 26 件显式写了 RandomRulePack。其余可开光的件按 Heads 的推定口径：职业 × 职业等级 × 品质
// 档定位后，再按部位 / 兵器过滤——武器看招式步的兵器限制（skill_new UseLimit →
// skill_use_limit 的 ItemType，每一步都得声明这件武器的类型；厨师开头没有招式步，看属性
// 包是近战还是远程伤害），护腕 / 护腿 / 帽子看招式包注释里的套路名（拳掌爪手与暗器 / 腿法
// 踢 / 铁头功；官服样本护腕出鹰爪拳、金顶绵掌、迷魂镖，护腿出逍遥腿法，帽子出铁头功）。
// 同一档里多条链时：铁匠开头在可用套路里等概率（攻略「随机套路」，第 3、5 步沿用第 1 步的
// 套路）；厨师开头 51 级起有 5 个伤害档，表里认不出兵器对应哪档，取规则号最小的一条
// （官服样本剑 29703、双爪 7904 都是各自档里最小的）。真机不对就用 gm build setrule 改单件。

import (
	"maps"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// Material 一种开光材料（rand 节 Item 的一项：物品, 件数）。
type Material struct {
	Item  string
	Count int
}

// Pool equip_prop_rand.ini 的一节：开光一步。
type Pool struct {
	ID         int
	Job        string // 生活职业（sh_tj 铁匠 / sh_cs 厨师 / sh_cf 裁缝 / sh_ds 毒师 / sh_jq 巧匠 / sh_ys 药师）
	JobLevel   int    // 职业等级要求
	Cost       int64  // 花费（与 rand 的 Cost 同单位）
	Materials  []Material
	NeedBind   bool
	PropPacks  []int // 属性包池（掷一个，进属性容器）
	SkillPacks []int // 招式包池（掷一个，进招式加成）
}

// Rule equip_prop_rule.ini 的一节：这一步用哪个池、做完走到哪条规则、还能不能继续开。
type Rule struct {
	ID   int
	Pool int     // 本步的池（equip_prop_rand 节号）
	Next int     // 下一步的规则（终点指向自己）
	Keep float64 // 做完这一步还能继续开的概率
}

// Head 一个可选的链头。
type Head struct {
	Rule int    // 链头规则号（实例的 BuildRule）
	Job  string // 链头职业
	Pool int    // 首步池
}

// classKey （职业, 职业等级）。
type classKey struct {
	job   string
	level int
}

// buildHead 一个链头的画像（装载期算好）。
type buildHead struct {
	Head
	keep  float64  // 链头的继续概率
	color int      // 品质档 1–6（0＝没归进任何档，不参与选取）
	steps []int    // 链上各步的规则号（走到终点为止）
	depth int      // 最后一个要材料的步序 + 1（0＝整条链不要材料）
	first Material // 第一个要材料的步的材料（品质档看它）
	// skillWeapons 各招式步声明的兵器 ItemType 并集（下标＝步序；没招式包的步为 nil）。
	skillWeapons [][]int
	names        []string // 招式包注释里的套路名（去重升序）
	pattern      uint32   // 哪些步要材料（下标＝步序；1 级那档的金 / 玉有两套变体，按它分开切）
	melee, shot  float64  // 链上属性包里近战 / 远程伤害的最大值（厨师开头的链按它分近战 / 远程）
}

// BuildTables 开光规则表。
type BuildTables struct {
	pools map[int]*Pool
	rules map[int]Rule

	heads  []*buildHead                // 全部链头，按规则号升序
	byRule map[int]*buildHead          // 规则号 → 链头
	tier   map[classKey][][]*buildHead // （职业, 职业等级）→ 品质 → 链头
	typed  bool                        // 兵器 / 套路信息装到了（没装到就不按部位 / 兵器过滤）

	skills      map[int]string             // 招式包 → 注释
	skillSkills map[int][]string           // 招式包 → 目标招式
	skillLimit  map[string]string          // 招式 → 使用限制包
	useLimits   map[string][]int           // 使用限制包 → 兵器 ItemType
	propAttrs   map[int]map[string]float64 // 属性包 → 首行属性值（只记链头各步用到的包）
	propWanted  map[int]bool               // 链头各步用到的属性包

	sales      map[string]*saleEntry    // 减免券 → 行（装载期暂存）
	reduce     map[string]map[int]int64 // 减免券 → 品质 → 减免后的花费
	saleLevels map[string][]string      // 减免券 → 适用的装备等级（equip_sale.ini level）
	saleCost   map[string][]string      // 装备部位 → 可用的减免券（equip_sale_cost.ini NeedMet）
}

// saleEntry equip_sale.ini 的一行（装载期暂存）。
type saleEntry struct {
	levels []string
	colors []string
	reduce []string
}

// Build 开光规则表（nil＝数据根缺 equip_prop_rand.ini / equip_prop_rule.ini）。
func (c *Catalog) Build() *BuildTables {
	if c == nil {
		return nil
	}
	c.buildMu.Lock()
	defer c.buildMu.Unlock()
	if c.buildLoaded {
		return c.build
	}
	c.buildLoaded = true
	b := &BuildTables{pools: map[int]*Pool{}, rules: map[int]Rule{}, byRule: map[int]*buildHead{},
		tier: map[classKey][][]*buildHead{}, skills: map[int]string{}, skillSkills: map[int][]string{},
		skillLimit: map[string]string{}, useLimits: map[string][]int{}, propAttrs: map[int]map[string]float64{},
		propWanted: map[int]bool{}, sales: map[string]*saleEntry{}, reduce: map[string]map[int]int64{},
		saleLevels: map[string][]string{}, saleCost: map[string][]string{}}
	share := filepath.Join(c.Source, "share")
	if err := c.load(filepath.Join(share, "rule", "equip_prop_rand.ini"), b.onPool, false); err != nil || len(b.pools) == 0 {
		return nil
	}
	if err := c.load(filepath.Join(share, "rule", "equip_prop_rule.ini"), b.onRule, false); err != nil || len(b.rules) == 0 {
		return nil
	}
	b.index()
	// 兵器 / 套路信息（缺席只降级：不按部位 / 兵器过滤）。
	_ = c.load(filepath.Join(share, "modifypack", "skillpack.ini"), b.onSkillPack, false)
	_ = c.load(filepath.Join(share, "skill", "skill_new.ini"), b.onSkillLimit, false)
	_ = c.load(filepath.Join(share, "skill", "skill_use_limit.ini"), b.onSkillLimitPack, false)
	_ = c.load(filepath.Join(share, "modifypack", "proppack.ini"), b.onPropPack, false)
	b.describe()
	_ = c.load(filepath.Join(share, "life", "equip_sale.ini"), b.onSale, false)
	_ = c.load(filepath.Join(share, "life", "equip_sale_cost.ini"), b.onSaleCost, false)
	b.reduceOf()
	c.build = b
	return b
}

func (b *BuildTables) onPool(section, key, value string) {
	id := atoi(section)
	p := b.pools[id]
	if p == nil {
		p = &Pool{ID: id}
		b.pools[id] = p
	}
	value = strings.TrimSpace(value)
	switch key {
	case "JobName":
		p.Job = value
	case "JobLevel":
		p.JobLevel = atoi(value)
	case "Cost":
		p.Cost = atoi64(value)
	case "NeedBind":
		p.NeedBind = value == "1"
	case "Item":
		p.Materials = parseMaterials(value)
	case "PropPack":
		p.PropPacks = parseInts(value)
	case "SkillPack":
		p.SkillPacks = parseInts(value)
	}
}

func (b *BuildTables) onRule(section, key, value string) {
	if key != "r" {
		return
	}
	parts := strings.Split(strings.TrimSpace(value), ",")
	if len(parts) < 4 {
		return
	}
	id := atoi(section)
	if _, seen := b.rules[id]; seen {
		return // 多行节只认首行
	}
	r := Rule{ID: id, Pool: atoi(parts[1]), Next: atoi(parts[2])}
	r.Keep, _ = strconv.ParseFloat(strings.TrimSpace(parts[3]), 64)
	b.rules[id] = r
}

func (b *BuildTables) onSale(section, key, value string) {
	e := b.sales[section]
	if e == nil {
		e = &saleEntry{}
		b.sales[section] = e
	}
	switch key {
	case "level":
		e.levels = strings.Split(strings.TrimSpace(value), ",")
	case "ColorLevel":
		e.colors = strings.Split(strings.TrimSpace(value), ",")
	case "Reduce":
		e.reduce = strings.Split(strings.TrimSpace(value), ",")
	}
}

// onSaleCost equip_sale_cost.ini：[装备部位] NeedMet=券,券（这个部位能用的减免券）。
func (b *BuildTables) onSaleCost(section, key, value string) {
	if key != "NeedMet" {
		return
	}
	for _, part := range strings.Split(value, ",") {
		if id := strings.TrimSpace(part); id != "" {
			b.saleCost[section] = append(b.saleCost[section], id)
		}
	}
}

func (b *BuildTables) onSkillPack(section, key, value string) {
	id := atoi(section)
	switch key {
	case "Comment":
		b.skills[id] = strings.TrimSpace(value)
	case "r":
		target := strings.TrimSpace(strings.Split(value, ",")[0])
		if target != "" {
			b.skillSkills[id] = append(b.skillSkills[id], target)
		}
	}
}

func (b *BuildTables) onSkillLimit(section, key, value string) {
	if key != "UseLimit" {
		return
	}
	if id := strings.TrimSpace(value); id != "" {
		b.skillLimit[section] = id
	}
}

// onSkillLimitPack skill_use_limit.ini：r=0,ItemType,105|106,==,（只有自己一侧的 ItemType 行）。
func (b *BuildTables) onSkillLimitPack(section, key, value string) {
	if key != "r" {
		return
	}
	fields := strings.Split(strings.TrimSpace(value), ",")
	if len(fields) < 3 || strings.TrimSpace(fields[0]) != "0" || strings.TrimSpace(fields[1]) != "ItemType" {
		return
	}
	for _, part := range strings.Split(fields[2], "|") {
		if n := atoi(part); n > 0 {
			b.useLimits[section] = append(b.useLimits[section], n)
		}
	}
}

func (b *BuildTables) onPropPack(section, key, value string) {
	if key != "r" {
		return
	}
	id := atoi(section)
	if !b.propWanted[id] {
		return
	}
	fields := strings.Split(strings.TrimSpace(value), ",")
	if len(fields) < 2 {
		return
	}
	m := b.propAttrs[id]
	if m == nil {
		m = map[string]float64{}
		b.propAttrs[id] = m
	}
	attr := strings.TrimSpace(fields[1])
	if _, seen := m[attr]; !seen {
		m[attr], _ = strconv.ParseFloat(strings.TrimSpace(fields[2]), 64)
	}
}

// reduceOf 减免券表收尾。
func (b *BuildTables) reduceOf() {
	for name, e := range b.sales {
		m := map[int]int64{}
		for i, color := range e.colors {
			if i >= len(e.reduce) {
				break
			}
			m[atoi(color)] = atoi64(e.reduce[i])
		}
		b.reduce[name] = m
		b.saleLevels[name] = e.levels
	}
	b.sales = nil
}

// Pool 某个池。
func (b *BuildTables) Pool(id int) (*Pool, bool) {
	if b == nil {
		return nil, false
	}
	p, ok := b.pools[id]
	return p, ok
}

// Rule 某条规则。
func (b *BuildTables) Rule(id int) (Rule, bool) {
	if b == nil {
		return Rule{}, false
	}
	r, ok := b.rules[id]
	return r, ok
}

// Step 链上第 count 步（0 起）所在的规则：从链头沿 Next 走 count 次（终点自环，怎么走
// 都有）；链头不在表里返回 false。
func (b *BuildTables) Step(head, count int) (Rule, bool) {
	if b == nil || count < 0 {
		return Rule{}, false
	}
	id := head
	for i := 0; i < count; i++ {
		r, ok := b.rules[id]
		if !ok {
			return Rule{}, false
		}
		id = r.Next
	}
	r, ok := b.rules[id]
	return r, ok
}

// CouponReduce 减免券对某品质的减免额（equip_sale.ini 的 Reduce）：带券这一步的花费＝池的
// Cost − 减免额（客户端 form_enhance_reduce.lua fresh_form_by_itemId：money = money − Reduce）。
func (b *BuildTables) CouponReduce(coupon string, colorLevel int) (int64, bool) {
	if b == nil || coupon == "" {
		return 0, false
	}
	m, ok := b.reduce[coupon]
	if !ok {
		return 0, false
	}
	cost, ok := m[colorLevel]
	return cost, ok
}

// CouponApplies 减免券对这件装备适不适用：equip_sale_cost.ini 把它列在该部位的 NeedMet 里、
// equip_sale.ini 的 level 含这件的等级、且对该品质有减免值（客户端 form_enhance_reduce
// fresh_combox 同判——四品质以下才走券）。
func (b *BuildTables) CouponApplies(coupon, equipType string, level, colorLevel int) bool {
	if b == nil || coupon == "" || colorLevel > 4 {
		return false
	}
	if _, ok := b.CouponReduce(coupon, colorLevel); !ok {
		return false
	}
	if !slices.Contains(b.saleLevels[coupon], strconv.Itoa(level)) || !slices.Contains(b.saleCost[equipType], coupon) {
		return false
	}
	return true
}

// Coupons 这件装备能用的减免券（equip_sale_cost.ini NeedMet 的次序）。
func (b *BuildTables) Coupons(equipType string, level, colorLevel int) []string {
	if b == nil {
		return nil
	}
	var out []string
	for _, coupon := range b.saleCost[equipType] {
		if b.CouponApplies(coupon, equipType, level, colorLevel) {
			out = append(out, coupon)
		}
	}
	return out
}

// ---- 链头索引 ----

// index 找链头（入度 0）、走链、归品质档。
func (b *BuildTables) index() {
	indeg := map[int]bool{}
	for _, r := range b.rules {
		if r.Next != r.ID {
			indeg[r.Next] = true
		}
	}
	byClass := map[classKey][]*buildHead{}
	for _, r := range b.rules {
		if indeg[r.ID] {
			continue
		}
		p := b.pools[r.Pool]
		if p == nil || p.JobLevel <= 0 {
			continue // 职业等级 0 的池是战场装特例，只走显式 RandomRulePack
		}
		h := &buildHead{Head: Head{Rule: r.ID, Job: p.Job, Pool: r.Pool}, keep: r.Keep, steps: b.walk(r.ID)}
		h.first, h.depth, h.pattern = b.chainMats(h.steps)
		b.heads = append(b.heads, h)
		b.byRule[r.ID] = h
		byClass[classKey{p.Job, p.JobLevel}] = append(byClass[classKey{p.Job, p.JobLevel}], h)
	}
	sort.Slice(b.heads, func(i, j int) bool { return b.heads[i].Rule < b.heads[j].Rule })
	for _, h := range b.heads {
		for _, step := range h.steps {
			for _, pack := range b.pools[b.rules[step].Pool].PropPacks {
				b.propWanted[pack] = true
			}
		}
	}
	b.classify(byClass)
}

// walk 从链头沿 next 走到重复为止（终点自环只记一次）。
func (b *BuildTables) walk(head int) []int {
	var steps []int
	seen := map[int]bool{}
	for id := head; len(steps) < 32; {
		r, ok := b.rules[id]
		if !ok || seen[id] || b.pools[r.Pool] == nil {
			break
		}
		steps = append(steps, id)
		if r.Next == id {
			break
		}
		seen[id] = true
		id = r.Next
	}
	return steps
}

// chainMats 第一个要材料的步的材料（品质档看它）、最后一个要材料的步序 + 1、哪些步要材料。
func (b *BuildTables) chainMats(steps []int) (Material, int, uint32) {
	var first Material
	depth, pattern := 0, uint32(0)
	for i, id := range steps {
		m := b.pools[b.rules[id].Pool].Materials
		if len(m) == 0 {
			continue
		}
		if depth == 0 {
			first = m[0]
		}
		depth = i + 1
		if i < 32 {
			pattern |= 1 << uint(i)
		}
	}
	return first, depth, pattern
}

// describe 算链头的兵器 / 套路 / 伤害类型（兵器信息装到了才按部位 / 兵器过滤）。
func (b *BuildTables) describe() {
	if len(b.skills) == 0 || len(b.skillLimit) == 0 || len(b.useLimits) == 0 || len(b.propAttrs) == 0 {
		return
	}
	b.typed = true
	for _, h := range b.heads {
		h.skillWeapons = make([][]int, len(h.steps))
		names := map[string]bool{}
		for i, id := range h.steps {
			p := b.pools[b.rules[id].Pool]
			for _, pack := range p.SkillPacks {
				if name := taoluNameOf(b.skills[pack]); name != "" {
					names[name] = true
				}
			}
			if len(p.SkillPacks) > 0 {
				set := map[int]bool{}
				for _, pack := range p.SkillPacks {
					for _, skill := range b.skillSkills[pack] {
						for _, w := range b.useLimits[b.skillLimit[skill]] {
							set[w] = true
						}
					}
				}
				// 招式步没有声明兵器时也要是非 nil 的空集（hasSkills 靠非 nil 认招式步）。
				weapons := slices.AppendSeq([]int{}, maps.Keys(set))
				slices.Sort(weapons)
				h.skillWeapons[i] = weapons
			}
			// 近战 / 远程伤害的最大值（厨师开头的链按它分型：有的池两种都带，看哪个大）。
			for _, pack := range p.PropPacks {
				attrs := b.propAttrs[pack]
				if attrs["MinMeleeDamage"] > h.melee {
					h.melee = attrs["MinMeleeDamage"]
				}
				if attrs["MinShotDamage"] > h.shot {
					h.shot = attrs["MinShotDamage"]
				}
			}
		}
		h.names = slices.Sorted(maps.Keys(names))
	}
}

// classify 给每个链头定品质档：继续概率定 木（0.7）/ 铜（0.8）与「铁银」（0.95）「金银」
// （1、6 步要材料）两组，组内按首步材料升序、在最均衡处切成低档 / 高档；继续概率 1、
// 3～4 步要材料的链归银（「银不断」变体）；继续概率 1 却只有 2 步要材料的链用途不明，
// 不参与选取。
func (b *BuildTables) classify(byClass map[classKey][]*buildHead) {
	for class, heads := range byClass {
		b.tier[class] = make([][]*buildHead, 7)
		byKeep := map[int][]*buildHead{}
		for _, h := range heads {
			byKeep[int(h.keep*100+0.5)] = append(byKeep[int(h.keep*100+0.5)], h)
		}
		assign := func(color int, group []*buildHead) {
			for _, h := range group {
				h.color = color
				b.tier[class][color] = append(b.tier[class][color], h)
			}
		}
		// 整条链不要材料的变体：这一档里有带材料的链就不用它。
		prune := func(group []*buildHead) []*buildHead {
			var out []*buildHead
			for _, h := range group {
				if h.depth > 0 {
					out = append(out, h)
				}
			}
			if len(out) == 0 {
				return group
			}
			return out
		}
		// 一个继续概率里挤着两个品质：按首步材料（编号、件数）升序，在最均衡的缝隙切成
		// 低档 / 高档（例：毒师 10 级 金 ×8 42 条、玉 ×11 42 条；铁匠 10 级 金 ×8 823 条、
		// 玉 ×11 808 条，外加 ×5、×13 各 15 条 outliers）。
		var split func(group []*buildHead, low, high int)
		split = func(group []*buildHead, low, high int) {
			group = prune(group)
			if len(group) == 0 {
				return
			}
			// 同一种材料步型、同一个材料类别的链才放在一起比（铁匠 1 级的金 / 玉有「首步要
			// 武器材料」「首步不要、第二步要裁缝材料」两套变体，各有金 / 玉，混在一起会切错）。
			type variant struct {
				pattern uint32
				family  int
			}
			byVariant := map[variant][]*buildHead{}
			var order []variant
			for _, h := range group {
				key := variant{h.pattern, materialFamily(h.first.Item)}
				if _, seen := byVariant[key]; !seen {
					order = append(order, key)
				}
				byVariant[key] = append(byVariant[key], h)
			}
			if len(order) > 1 {
				for _, key := range order {
					split(byVariant[key], low, high)
				}
				return
			}

			sort.Slice(group, func(i, j int) bool { return group[i].Rule < group[j].Rule })
			sort.SliceStable(group, func(i, j int) bool { return materialLess(group[i].first, group[j].first) })
			// 各材料档的分界下标（升序）。
			bounds := []int{0}
			for i, h := range group {
				if i > 0 && h.first != group[i-1].first {
					bounds = append(bounds, i)
				}
			}
			cut := (len(group) + 1) / 2 // 只有一种材料：按规则号对半
			if len(bounds) > 1 {
				best := -1
				for _, at := range bounds[1:] {
					if score := min(at, len(group)-at); score > best {
						best, cut = score, at
					}
				}
			}
			assign(low, group[:cut])
			assign(high, group[cut:])
		}
		assign(1, prune(byKeep[70]))
		assign(2, prune(byKeep[80]))
		split(byKeep[95], 3, 4)
		var short, full []*buildHead
		for _, h := range prune(byKeep[100]) {
			switch {
			case h.depth >= 5:
				full = append(full, h)
			case h.depth >= 3:
				short = append(short, h)
			}
		}
		assign(4, short)
		split(full, 5, 6)
	}
}

// materialLess 首步材料哪个更省：先比编号（ronghe_10001 < ronghe_10005 < ronghe_20001），
// 再比件数。
func materialLess(a, b Material) bool {
	na, nb := materialRank(a.Item), materialRank(b.Item)
	if na != nb {
		return na < nb
	}
	return a.Count < b.Count
}

// materialRank 融合石的编号：ronghe_<编号>；不是这个形状给 0。
func materialRank(item string) int {
	digits, ok := strings.CutPrefix(item, "ronghe_")
	if !ok || !isDigits(digits) {
		return 0
	}
	return atoi(digits)
}

// materialFamily 融合石的类别（编号第一位：1 武器、2 饰品、3 裁缝、4 巧匠、5 毒师）；认不出给 0。
func materialFamily(item string) int {
	return materialRank(item) / 10000
}

// taoluNameOf 招式包注释「<套路>的<招式>威力增加…」里的套路名；没有「的」给空串。
func taoluNameOf(comment string) string {
	i := strings.Index(comment, "的")
	if i <= 0 {
		return ""
	}
	return comment[:i]
}

func isDigits(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return len(s) > 0
}

// atoi64 十进制整数（解析不了给 0）。
func atoi64(s string) int64 {
	v, _ := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
	return v
}

// parseInts 逗号分隔的正整数列表（非正数丢）。
func parseInts(value string) []int {
	var out []int
	for _, part := range strings.Split(value, ",") {
		if n := atoi(part); n > 0 {
			out = append(out, n)
		}
	}
	return out
}

// parseMaterials rand 节 Item：物品,件数,标志;…（只有一种时没有分号）。
func parseMaterials(value string) []Material {
	var out []Material
	for _, part := range strings.Split(value, ";") {
		fields := strings.Split(strings.TrimSpace(part), ",")
		if len(fields) < 2 || strings.TrimSpace(fields[0]) == "" {
			continue
		}
		out = append(out, Material{Item: strings.TrimSpace(fields[0]), Count: atoi(fields[1])})
	}
	return out
}

// ---- 选取 ----

// buildJob 一个能开头的职业与它的权重。
type buildJob struct {
	job    string
	weight int
}

// buildJobs 一类装备能开头的生活职业与权重〔推断：见文件头；官服样本里武器 4 件铁匠开头、
// 4 件厨师开头，帽子 5 件毒师开头、1 件铁匠开头〕。nil＝这类装备不可开光。
func buildJobs(equipType string) []buildJob {
	switch equipType {
	case "Weapon", "ShotWeapon":
		return []buildJob{{job: "sh_tj", weight: 1}, {job: "sh_cs", weight: 1}}
	case "Hat":
		return []buildJob{{job: "sh_ds", weight: 4}, {job: "sh_tj", weight: 1}}
	case "Cloth", "Pants", "Shoes":
		return []buildJob{{job: "sh_ds", weight: 1}}
	case "Wrist", "Leg":
		return []buildJob{{job: "sh_tj", weight: 1}}
	case "Necklace", "Earring", "Fingerring":
		return []buildJob{{job: "sh_ys", weight: 1}}
	}
	return nil
}

// buildJobLevel 装备等级对应的生活职业等级要求〔数据：官服行上 21 级 → 1、31 → 2、41 → 4、
// 51 → 8、61 与 71 → 10（池的 JobLevel）〕。
func buildJobLevel(level int) int {
	switch {
	case level < 31:
		return 1
	case level < 41:
		return 2
	case level < 51:
		return 4
	case level < 61:
		return 8
	}
	return 10
}

// BuildMax 开光次数上限：模板的 MaxBuildCount；没写时按品质（木 / 铜 2、铁 / 银 4、
// 金 / 玉 6——〔数据〕equipment.ini 9807 件可开光模板的写法）。
func BuildMax(item Item) int {
	if item.MaxBuildCount > 0 {
		return item.MaxBuildCount
	}
	switch {
	case item.ColorLevel >= 5:
		return 6
	case item.ColorLevel >= 3:
		return 4
	}
	return 2
}

// Heads 这件装备能用的开光链头（按品质档、部位 / 兵器过滤，规则号升序）。空＝这件不能
// 开光（模板不可开 / 规则表不可用 / 数据里配不出链头）。显式写了 RandomRulePack 的模板
// 只有那一条。
func (b *BuildTables) Heads(item Item) []Head {
	if b == nil || !item.IsCanBuild || item.ColorLevel < 1 || item.ColorLevel > 6 {
		return nil
	}
	if item.RandomRulePack > 0 {
		if r, ok := b.rules[item.RandomRulePack]; ok && b.pools[r.Pool] != nil {
			return []Head{{Rule: r.ID, Job: b.pools[r.Pool].Job, Pool: r.Pool}}
		}
		return nil
	}
	var out []Head
	for _, j := range buildJobs(item.EquipType) {
		// 某个职业在这个职业等级上没有链（数据缺一角）时档位表是空的：跳过，不越界。
		tiers := b.tier[classKey{j.job, buildJobLevel(item.Level)}]
		if item.ColorLevel >= len(tiers) {
			continue
		}
		for _, h := range tiers[item.ColorLevel] {
			if b.fits(h, item) {
				out = append(out, h.Head)
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Rule < out[j].Rule })
	return out
}

// Pick 给一件新装备定链头：先按职业权重选职业，再在该职业的可用链头里选——厨师开头取
// 规则号最小的（伤害档的通用档），其余在可用的首步池里等概率、同池多条再等概率。
// intn 是随机源（rand.Intn）。
func (b *BuildTables) Pick(item Item, intn func(n int) int) (Head, bool) {
	heads := b.Heads(item)
	if len(heads) == 0 {
		return Head{}, false
	}
	if len(heads) == 1 || intn == nil {
		return heads[0], true
	}
	byJob := map[string][]Head{}
	var jobs []string
	for _, h := range heads {
		if _, seen := byJob[h.Job]; !seen {
			jobs = append(jobs, h.Job)
		}
		byJob[h.Job] = append(byJob[h.Job], h)
	}
	job := jobs[0]
	if len(jobs) > 1 {
		total := 0
		for _, j := range jobs {
			total += jobWeight(item.EquipType, j)
		}
		r := intn(total)
		for _, j := range jobs {
			if r -= jobWeight(item.EquipType, j); r < 0 {
				job = j
				break
			}
		}
	}
	group := byJob[job]
	if job == "sh_cs" || len(group) == 1 {
		return group[0], true
	}
	pools := []int{group[0].Pool}
	for _, h := range group[1:] {
		if h.Pool != pools[len(pools)-1] {
			pools = append(pools, h.Pool)
		}
	}
	pool := pools[intn(len(pools))]
	var same []Head
	for _, h := range group {
		if h.Pool == pool {
			same = append(same, h)
		}
	}
	return same[intn(len(same))], true
}

// jobWeight 某类装备上这个职业的权重（buildJobs 没列的给 1）。
func jobWeight(equipType, job string) int {
	for _, j := range buildJobs(equipType) {
		if j.job == job {
			return j.weight
		}
	}
	return 1
}

// fits 这条链能不能给这件装备用（兵器 / 套路信息没装到时不过滤）。
func (b *BuildTables) fits(h *buildHead, item Item) bool {
	if !b.typed {
		return true
	}
	switch item.EquipType {
	case "Weapon", "ShotWeapon":
		if !h.hasSkills() {
			// 厨师开头：链上的伤害是近战还是远程（数值大的那种）。
			if item.EquipType == "ShotWeapon" {
				return h.shot > 0 && h.shot >= h.melee
			}
			return h.melee > 0 && h.melee > h.shot
		}
		// 铁匠开头：每个招式步都得有招式声明这件武器的 ItemType。
		for _, weapons := range h.skillWeapons {
			if weapons == nil {
				continue
			}
			if !slices.Contains(weapons, item.ItemType) {
				return false
			}
		}
		return true
	case "Wrist", "Leg", "Hat":
		if !h.hasSkills() {
			return true // 没有招式步的链（帽子的毒师链）不看套路
		}
		// 护腕：徒手拳掌爪手类套路，或整套都是暗器套路；护腿：腿法；帽子：铁头功。
		switch item.EquipType {
		case "Wrist":
			return anyTaolu(h.names, "拳", "掌", "爪", "手", "指", "肘", "钩", "抓") || h.allHidden()
		case "Leg":
			return anyTaolu(h.names, "腿", "踢")
		default:
			return anyTaolu(h.names, "铁头")
		}
	}
	return true
}

// hasSkills 链上有没有招式步（skillWeapons 只在招式步上非 nil）。
func (h *buildHead) hasSkills() bool {
	for _, weapons := range h.skillWeapons {
		if weapons != nil {
			return true
		}
	}
	return false
}

// allHidden 招式步声明的兵器全是暗器（ItemType 110–119）。
func (h *buildHead) allHidden() bool {
	any := false
	for _, weapons := range h.skillWeapons {
		if len(weapons) == 0 {
			continue
		}
		for _, w := range weapons {
			if w < 110 || w > 119 {
				return false
			}
			any = true
		}
	}
	return any
}

func anyTaolu(names []string, keywords ...string) bool {
	for _, name := range names {
		for _, k := range keywords {
			if strings.Contains(name, k) {
				return true
			}
		}
	}
	return false
}
