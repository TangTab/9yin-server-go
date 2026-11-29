// condition.go 条件求值（只覆盖经脉域用得到的基础条件）。
//
// 规则表两张：rule/condition.ini 是基础条件（Type/Name/Para1..6/min/max/Not），
// rule/condition_formula.ini 把基础条件用公式组合（& 与、| 或、括号；& 优先
// 于 |）。经脉域直接引用的条件来自三处——逐层过关条件（wuxuelevelinfo 第 4
// 列）、珍宝上限表的条件位、珍宝道具的 UseCondition——本包只沿公式取它们的
// 传递闭包，基础条件也只留闭包内的那几百条。
//
// 能求值的基础条件（其余类型按「不满足」处理并计入 Stats.Unsupported）：
//
//	Type 3  容器等级：XueWeiContainer / NeiGongContainer / JingMaiContainer
//	       （Para1=容器 ID，Para2=属性名，min/max=区间）
//	Type 25 经脉行 plug_record 里某属性的值（Para1=经脉，Para2=plug_record，
//	       Para3=属性名，min=下限）
//	Type 1  玩家属性比较：Para1 为 == / <> / !=（min 为比较值）
package jingmaidata

import (
	"strconv"
	"strings"
)

// CondView 条件求值能看到的玩家状态。
type CondView interface {
	// XueWei 穴位容器的属性值（Level / RonghuiLevel）；穴位未打通 ok=false。
	XueWei(id, prop string) (float64, bool)
	// NeiGong 已学内功的等级；未学 ok=false。
	NeiGong(id string) (float64, bool)
	// JingMai 已开通经脉的周天；未开通 ok=false。
	JingMai(id string) (float64, bool)
	// PlayerProp 玩家属性（jmActCount、CurJingMai…）。
	PlayerProp(name string) (string, bool)
	// PlugValue 珍宝记录：经脉行 plug_record 表里某属性的当前值。
	PlugValue(jingmai, prop string) (float64, bool)
}

// condRow 一条基础条件（字段保留原文，求值时再转数值）。
type condRow struct {
	typ, name, not string
	para           [6]string
	min, max       string
	hasMin, hasMax bool
}

// condNode 条件求值树：叶子（基础条件）或 & / | 组合。
type condNode struct {
	op   byte // 0 叶子；'&' 全部满足；'|' 任一满足
	id   string
	row  *condRow
	kids []*condNode
}

// Satisfied 条件是否满足。空条件与占位 "0" 恒真；目录里没有的条件、无法
// 求值的条件恒假。
func (c *Catalog) Satisfied(view CondView, id string) bool {
	if c == nil || view == nil {
		return false
	}
	id = strings.TrimSpace(id)
	if id == "" || id == "0" {
		return true
	}
	node, ok := c.condTree[id]
	if !ok {
		return false
	}
	return node.eval(c, view)
}

func (n *condNode) eval(c *Catalog, view CondView) bool {
	switch n.op {
	case 0:
		return c.evalLeaf(view, n.row)
	case '&':
		for _, kid := range n.kids {
			if !kid.eval(c, view) {
				return false
			}
		}
		return true
	case '|':
		for _, kid := range n.kids {
			if kid.eval(c, view) {
				return true
			}
		}
		return false
	}
	return false
}

// inRange 数值是否落在 [min, max]（缺的一侧不设界）。
func (r *condRow) inRange(v float64) bool {
	if r.hasMin {
		if lo, ok := atof(r.min); !ok || v < lo {
			return false
		}
	}
	if r.hasMax {
		if hi, ok := atof(r.max); !ok || v > hi {
			return false
		}
	}
	return true
}

// evalLeaf 一条基础条件。目录没收这条条件时恒假。
func (c *Catalog) evalLeaf(view CondView, r *condRow) bool {
	if r == nil {
		return false
	}
	var ok bool
	switch r.typ {
	case "3":
		var v float64
		var has bool
		switch r.name {
		case "XueWeiContainer":
			v, has = view.XueWei(r.para[0], r.para[1])
		case "NeiGongContainer":
			v, has = view.NeiGong(r.para[0])
		case "JingMaiContainer":
			v, has = view.JingMai(r.para[0])
		}
		if !has {
			return r.not == "1"
		}
		ok = r.inRange(v)
	case "25":
		if r.name != "JingMaiContainer" || r.para[1] != "plug_record" {
			return false
		}
		v, has := view.PlugValue(r.para[0], r.para[2])
		if !has {
			return r.not == "1"
		}
		ok = r.inRange(v)
	case "1":
		cur, has := view.PlayerProp(r.name)
		if !has {
			return r.not == "1"
		}
		switch r.para[0] {
		case "==":
			ok = sameValue(cur, r.min)
		case "<>", "!=":
			ok = !sameValue(cur, r.min)
		}
	}
	if r.not == "1" {
		return !ok
	}
	return ok
}

// sameValue 玩家属性与比较值相等：两边都是数值按数值比（jmActCount == 3），
// 否则按串比（CurJingMai == jm_dantian）。
func sameValue(cur, want string) bool {
	cur, want = strings.TrimSpace(cur), strings.TrimSpace(want)
	if a, err1 := strconv.ParseFloat(cur, 64); err1 == nil {
		if b, err2 := strconv.ParseFloat(want, 64); err2 == nil {
			return a == b
		}
	}
	return cur == want
}

// formulaIDs 公式里出现的条件 ID（公式只由数字 ID 与 & | ( ) 组成）。
func formulaIDs(text string) []string {
	return strings.FieldsFunc(text, func(r rune) bool { return r < '0' || r > '9' })
}

// loadConditions 收集经脉域直接引用的条件 → 沿公式取闭包 → 装基础条件 →
// 编译求值树。
func (c *Catalog) loadConditions(root string) {
	direct := map[string]bool{}
	note := func(id string) {
		id = strings.TrimSpace(id)
		if id != "" && id != "0" {
			direct[id] = true
		}
	}
	for _, m := range c.meridians {
		for _, lv := range m.Levels {
			note(lv.Gate)
		}
	}
	for _, byMeridian := range c.tonicCaps {
		for _, caps := range byMeridian {
			for _, cap := range caps {
				note(cap.Cond)
			}
		}
	}
	for _, t := range c.tonics {
		for _, id := range t.UseCondition {
			note(id)
		}
	}
	for _, id := range c.itemConditions {
		note(id)
	}
	// 开穴规则的前置条件（融汇段行的 xwid/段/条件 尾段）。
	for _, rules := range c.openRules {
		for _, rule := range rules {
			note(rule.Cond)
		}
	}

	// 公式表全量读入（一万多条，只留公式串）。
	formulas := map[string]string{}
	if err := readItems(root, []string{"rule", "condition_formula.ini"}, func(section, key, value string) error {
		if key == "Formula" && strings.TrimSpace(value) != "" {
			formulas[strings.TrimSpace(section)] = strings.TrimSpace(value)
		}
		return nil
	}); err != nil {
		c.missing("share/rule/condition_formula.ini")
	}

	// 闭包：公式里的 ID 递归并入。
	need := map[string]bool{}
	queue := make([]string, 0, len(direct))
	for id := range direct {
		queue = append(queue, id)
	}
	for len(queue) > 0 {
		id := queue[len(queue)-1]
		queue = queue[:len(queue)-1]
		if need[id] {
			continue
		}
		need[id] = true
		for _, child := range formulaIDs(formulas[id]) {
			if !need[child] {
				queue = append(queue, child)
			}
		}
	}

	// 基础条件只留闭包内、且自身不是公式的那些。
	if err := readItems(root, []string{"rule", "condition.ini"}, func(section, key, value string) error {
		section = strings.TrimSpace(section)
		if !need[section] || formulas[section] != "" {
			return nil
		}
		row := c.condBase[section]
		if row == nil {
			row = &condRow{}
			c.condBase[section] = row
		}
		switch key {
		case "Type":
			row.typ = strings.TrimSpace(value)
		case "Name":
			row.name = strings.TrimSpace(value)
		case "Not":
			row.not = strings.TrimSpace(value)
		case "min":
			row.min, row.hasMin = strings.TrimSpace(value), true
		case "max":
			row.max, row.hasMax = strings.TrimSpace(value), true
		default:
			if len(key) == 5 && strings.HasPrefix(key, "Para") && key[4] >= '1' && key[4] <= '6' {
				row.para[key[4]-'1'] = strings.TrimSpace(value)
			}
		}
		return nil
	}); err != nil {
		c.missing("share/rule/condition.ini")
	}

	// 编译：闭包内每个 ID 一棵树。
	unsupported := map[string]bool{}
	var compile func(id string, stack map[string]bool) *condNode
	compile = func(id string, stack map[string]bool) *condNode {
		if stack[id] { // 公式自引用：按无法求值处理
			unsupported[id] = true
			return nil
		}
		if node, ok := c.condTree[id]; ok {
			return node
		}
		if formula, ok := formulas[id]; ok {
			stack[id] = true
			parser := &condParser{c: c, text: formula, compile: compile, stack: stack}
			node := parser.parseOr()
			delete(stack, id)
			if node == nil {
				unsupported[id] = true
				return nil
			}
			node.id = id
			c.condTree[id] = node
			return node
		}
		row := c.condBase[id]
		if row == nil || !c.supported(row) {
			unsupported[id] = true
			return nil
		}
		node := &condNode{id: id, row: row}
		c.condTree[id] = node
		return node
	}
	ids := make([]string, 0, len(need))
	for id := range need {
		ids = append(ids, id)
	}
	for _, id := range ids {
		compile(id, map[string]bool{})
	}
	c.Stats.Conditions = len(c.condTree)
	c.Stats.UnsupportedByType = map[string]int{}
	for id := range unsupported {
		c.Stats.UnsupportedCount++
		kind := "missing"
		if row := c.condBase[id]; row != nil {
			kind = "type " + row.typ
		} else if formulas[id] != "" {
			kind = "formula"
		}
		c.Stats.UnsupportedByType[kind]++
		if len(c.Stats.Unsupported) < 16 {
			c.Stats.Unsupported = append(c.Stats.Unsupported, id)
		}
	}
}

// supported 这条基础条件的类型是否在能求值的范围内。
func (c *Catalog) supported(r *condRow) bool {
	switch r.typ {
	case "3":
		return r.name == "XueWeiContainer" || r.name == "NeiGongContainer" || r.name == "JingMaiContainer"
	case "25":
		return r.name == "JingMaiContainer" && r.para[1] == "plug_record"
	case "1":
		return r.para[0] == "==" || r.para[0] == "<>" || r.para[0] == "!="
	}
	return false
}

// condParser 公式解析：or := and ('|' and)* ；and := atom ('&' atom)* ；
// atom := ID | '(' or ')'。& 优先于 |。
type condParser struct {
	c       *Catalog
	text    string
	pos     int
	compile func(id string, stack map[string]bool) *condNode
	stack   map[string]bool
}

func (p *condParser) skip() {
	for p.pos < len(p.text) && p.text[p.pos] == ' ' {
		p.pos++
	}
}

func (p *condParser) parseOr() *condNode {
	left := p.parseAnd()
	if left == nil {
		return nil
	}
	for {
		p.skip()
		if p.pos >= len(p.text) || p.text[p.pos] != '|' {
			return left
		}
		p.pos++
		right := p.parseAnd()
		if right == nil {
			return nil
		}
		if left.op == '|' {
			left.kids = append(left.kids, right)
		} else {
			left = &condNode{op: '|', kids: []*condNode{left, right}}
		}
	}
}

func (p *condParser) parseAnd() *condNode {
	left := p.parseAtom()
	if left == nil {
		return nil
	}
	for {
		p.skip()
		if p.pos >= len(p.text) || p.text[p.pos] != '&' {
			return left
		}
		p.pos++
		right := p.parseAtom()
		if right == nil {
			return nil
		}
		if left.op == '&' {
			left.kids = append(left.kids, right)
		} else {
			left = &condNode{op: '&', kids: []*condNode{left, right}}
		}
	}
}

func (p *condParser) parseAtom() *condNode {
	p.skip()
	if p.pos >= len(p.text) {
		return nil
	}
	if p.text[p.pos] == '(' {
		p.pos++
		inner := p.parseOr()
		p.skip()
		if inner == nil || p.pos >= len(p.text) || p.text[p.pos] != ')' {
			return nil
		}
		p.pos++
		return inner
	}
	start := p.pos
	for p.pos < len(p.text) && p.text[p.pos] >= '0' && p.text[p.pos] <= '9' {
		p.pos++
	}
	if p.pos == start {
		return nil
	}
	return p.compile(p.text[start:p.pos], p.stack)
}
