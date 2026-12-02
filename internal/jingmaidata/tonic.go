// tonic.go 奇珍（珍宝）目录：道具行、档值表、两个价位档的最大档表。
//
// 奇珍是 script=Tonic 的道具（tool_item.ini），每件绑定一条经脉：
//
//	[qizhen_0101] Name=雪莲子 script=Tonic jingmai=jm_dantian propadd=StaAdd useprice=10000 …
//
// 服用（C2S m160）花药引钱随机获得一条「已获得效果」，记在该经脉行的
// plug_record 表里（属性名, 当前值, 珍宝 ID）。能到的最大档由价位档决定：
//
//	tonic_suiyin_max_info.ini  碎银档  [jm_*] r=<条件>,<最大档>,<珍宝>  随机替换（可能降低）
//	tonic_yinzi_max_info.ini   银子档  同上（银卡 / 银票：只替换为更好的）
//
// 同一珍宝在表里多行：条件 0 恒真（基础档），其余按条件解锁更高的档
// （正经的条件是「前 N 个穴位已打通」的公式）。最大档＝已满足条件里的最大
// 值；档对应的属性值查 tonic_step.ini [档]（第 30 档＝全属性 +30、气血 +300）。
//
// tonic_step.ini 有几族：1–105 给五维 / 气血 / 内力 / 封劲；201–285、401–437
// 给招架耐力与外 / 内功忽视（百年奇珍）；601–705 只给招架耐力（琥珀君王）。
package jingmaidata

import (
	"sort"
	"strings"
)

// 珍宝的价位档（tonic_*_max_info.ini 的两张表）。
const (
	// TierSuiYin 碎银档：随机替换，可能降低。
	TierSuiYin = "suiyin"
	// TierYinZi 银子档（银卡 / 银票）：随机结果只替换为更好的。
	TierYinZi = "yinzi"
)

// Tonic 一件奇珍道具。
type Tonic struct {
	ConfigID string
	// Name 道具名（雪莲子…）。
	Name string
	// JingMai 绑定的经脉。
	JingMai string
	// Props 服用后获得的属性（propadd，逗号拆）。
	Props []string
	// UsePrice 药引钱（文；10000＝10 两）。
	UsePrice int64
	// UseCondition 道具的使用条件 ID（可空）。
	UseCondition []string
	// Effect 服用特效名（ToolUseEffect）。
	Effect string
}

// TonicCap 一行上限：条件满足时该珍宝最大可到 Step 档。
type TonicCap struct {
	// Cond 条件 ID；"0"＝无条件。
	Cond  string
	Step  int32
	Tonic string
}

// Tonic 按道具 ConfigID 取奇珍定义。
func (c *Catalog) Tonic(id string) (*Tonic, bool) {
	if c == nil {
		return nil, false
	}
	t, ok := c.tonics[id]
	return t, ok
}

// TonicCount 收录的奇珍件数。
func (c *Catalog) TonicCount() int {
	if c == nil {
		return 0
	}
	return len(c.tonics)
}

// TonicsOfMeridian 某经脉的全部奇珍（tool_item.ini 节序）。
func (c *Catalog) TonicsOfMeridian(jingmai string) []*Tonic {
	if c == nil {
		return nil
	}
	var out []*Tonic
	for _, id := range c.tonicOrder {
		if t := c.tonics[id]; t.JingMai == jingmai {
			out = append(out, t)
		}
	}
	return out
}

// StepValue 某档某属性的值（档或属性不在表里 ok=false）。
func (c *Catalog) StepValue(step int32, prop string) (float64, bool) {
	if c == nil {
		return 0, false
	}
	v, ok := c.tonicSteps[step][prop]
	return v, ok
}

// TonicMaxStep 该珍宝在该经脉、该价位档下当前能到的最大档：已满足条件的上限
// 行里的最大值。没有可用档（表缺席 / 条件全不满足）ok=false。
func (c *Catalog) TonicMaxStep(view CondView, jingmai, tonic, tier string) (int32, bool) {
	caps := c.tonicCapsFor(jingmai, tonic, tier)
	var best int32
	found := false
	for _, cap := range caps {
		if !c.Satisfied(view, cap.Cond) {
			continue
		}
		if !found || cap.Step > best {
			best, found = cap.Step, true
		}
	}
	return best, found
}

// TonicSteps 该珍宝在该经脉、该价位档下的全部档（升序去重），供界面 / 诊断。
func (c *Catalog) TonicSteps(jingmai, tonic, tier string) []int32 {
	caps := c.tonicCapsFor(jingmai, tonic, tier)
	set := map[int32]bool{}
	for _, cap := range caps {
		set[cap.Step] = true
	}
	if len(set) == 0 {
		return nil
	}
	out := make([]int32, 0, len(set))
	for step := range set {
		out = append(out, step)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

func (c *Catalog) tonicCapsFor(jingmai, tonic, tier string) []TonicCap {
	if c == nil {
		return nil
	}
	return c.tonicCaps[tier][jingmai+"\x00"+tonic]
}

// loadTonics 道具行 + 档值表 + 两张上限表（tool_item.ini 那一遍顺带收穴位道具，
// xueweiitem.go）。
func (c *Catalog) loadTonics(root string) {
	// tool_item.ini 有 20MB，只留 script=Tonic / XueWeiItem 的节：逐条目回调，按节缓冲。
	var cur string
	buf := map[string]string{}
	flush := func() {
		c.flushXueWeiItem(cur, buf) // 穴位道具（xueweiitem.go）同在这一遍里收
		if cur == "" || buf["script"] != "Tonic" {
			return
		}
		t := &Tonic{ConfigID: cur, Name: strings.TrimSpace(buf["Name"]), JingMai: strings.TrimSpace(buf["jingmai"])}
		for _, p := range strings.Split(buf["propadd"], ",") {
			if p = strings.TrimSpace(p); p != "" {
				t.Props = append(t.Props, p)
			}
		}
		for _, id := range strings.Split(buf["UseCondition"], ",") {
			if id = strings.TrimSpace(id); id != "" {
				t.UseCondition = append(t.UseCondition, id)
			}
		}
		if v, ok := atoi32(buf["useprice"]); ok {
			t.UsePrice = int64(v)
		}
		t.Effect = strings.TrimSpace(buf["ToolUseEffect"])
		if t.JingMai == "" || len(t.Props) == 0 {
			return
		}
		if _, dup := c.tonics[cur]; !dup {
			c.tonics[cur] = t
			c.tonicOrder = append(c.tonicOrder, cur)
		}
	}
	isDomainItem := func(section string) bool {
		return strings.HasPrefix(section, "jmitem_") || strings.HasPrefix(section, "zhenqi_")
	}
	if err := readItems(root, []string{"item", "tool_item.ini"}, func(section, key, value string) error {
		if section != cur {
			flush()
			// 经脉域的丹药（激活丹 jmitem_actadd_*、真气丹 zhenqi_*）：使用条件并入条件闭包。
			if isDomainItem(cur) {
				for _, id := range strings.Split(buf["UseCondition"], ",") {
					if id = strings.TrimSpace(id); id != "" {
						c.itemConditions = append(c.itemConditions, id)
					}
				}
			}
			cur, buf = section, map[string]string{}
		}
		buf[key] = value
		return nil
	}); err != nil {
		c.missing("share/item/tool_item.ini")
	}
	flush()
	if isDomainItem(cur) {
		for _, id := range strings.Split(buf["UseCondition"], ",") {
			if id = strings.TrimSpace(id); id != "" {
				c.itemConditions = append(c.itemConditions, id)
			}
		}
	}
	c.Stats.Tonics = len(c.tonics)
	c.Stats.XueWeiItems = len(c.xueWeiItems)

	if secs, err := readSections(root, "skill", "jingmai", "tonic_step.ini"); err == nil {
		for _, s := range secs {
			step, ok := atoi32(s.Name)
			if !ok {
				continue
			}
			if _, dup := c.tonicSteps[step]; dup {
				continue
			}
			values := map[string]float64{}
			for i, key := range s.Keys {
				if v, ok := atof(s.Values[i]); ok {
					values[key] = v
				}
			}
			c.tonicSteps[step] = values
		}
	} else {
		c.missing("share/skill/jingmai/tonic_step.ini")
	}

	for tier, file := range map[string]string{TierSuiYin: "tonic_suiyin_max_info.ini", TierYinZi: "tonic_yinzi_max_info.ini"} {
		c.tonicCaps[tier] = map[string][]TonicCap{}
		secs, err := readSections(root, "skill", "jingmai", file)
		if err != nil {
			c.missing("share/skill/jingmai/" + file)
			continue
		}
		for _, s := range secs {
			jingmai := strings.TrimSpace(s.Name)
			if jingmai == "" {
				continue
			}
			for i, key := range s.Keys {
				if key != "r" {
					continue
				}
				parts := strings.Split(s.Values[i], ",")
				if len(parts) < 2 {
					continue
				}
				step, ok := atoi32(parts[1])
				if !ok {
					continue
				}
				cond := strings.TrimSpace(parts[0])
				if cond == "" {
					cond = "0"
				}
				tonic := ""
				if len(parts) > 2 {
					tonic = strings.TrimSpace(parts[2])
				}
				cap := TonicCap{Cond: cond, Step: step, Tonic: tonic}
				c.tonicCaps[tier][jingmai+"\x00"+tonic] = append(c.tonicCaps[tier][jingmai+"\x00"+tonic], cap)
				c.Stats.TonicCaps++
			}
		}
	}
}
