// Package hiteffect 招式命中控制效果的只读装载：控制种类表，与「一招命中附带
// 哪些控制」的效果表。
//
// 三张表都在数据根的 ini/Skill 下（Object/Property XML，一行一条；散文件与资源层
// 经 res 读是同一条路径）：
//
//	ControlKind.xml        手维护。控制种类：描述词表、兜底时长、封哪些动作、置哪些
//	                       属性位、兜底载体 buff、State、打断、位移参数
//	Skill_HitEffect.xml    tools/datagen hiteffect 的产物：按招式描述解析出的一招
//	                       （×等级）一行
//	HitEffect_Override.xml 手维护订正，与产物同格式、按技能优先（同种类同拍的行以它
//	                       为准，多出来的种类是加行，Kind="*" Enabled="0" 整批关）
//
// 描述解析在离线生成时做（internal/skilldesc），服务端运行期只读产物。Go 只留通用
// 引擎（internal/fssoloworld/control.go）：种类表说封什么、挂什么、推什么帧。产物
// 缺席时只有订正表里的行生效。
package hiteffect

import (
	"encoding/xml"
	"fmt"
	"io"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/lizhanyin/9yin-server-go/internal/mpq/res"
	"github.com/lizhanyin/9yin-server-go/internal/npcfeed"
	"github.com/lizhanyin/9yin-server-go/internal/skilldesc"
)

// 表文件名（相对数据根的 ini/Skill）。
const (
	Dir          = "ini/Skill"
	KindFile     = "ControlKind.xml"
	EffectFile   = "Skill_HitEffect.xml"
	OverrideFile = "HitEffect_Override.xml"
)

// Block 服务端闸封的动作位（Kind.Block）。
type Block uint8

const (
	BlockMove     Block = 1 << iota // 行走
	BlockSkill                      // 出招（含普攻）
	BlockItem                       // 用道具
	BlockQingGong                   // 轻功
	BlockParry                      // 招架
	BlockAttack                     // 普攻
)

var blockNames = []struct {
	name string
	bit  Block
}{
	{"move", BlockMove}, {"skill", BlockSkill}, {"item", BlockItem},
	{"qinggong", BlockQingGong}, {"parry", BlockParry}, {"attack", BlockAttack},
}

// String 逗号列表（表里的写法）。
func (b Block) String() string {
	var out []string
	for _, n := range blockNames {
		if b&n.bit != 0 {
			out = append(out, n.name)
		}
	}
	return strings.Join(out, ",")
}

func parseBlock(s string) (Block, error) {
	var b Block
	if strings.TrimSpace(s) == "" {
		return 0, nil
	}
	for _, token := range strings.Split(s, ",") {
		token = strings.ToLower(strings.TrimSpace(token))
		if token == "" {
			continue
		}
		known := false
		for _, n := range blockNames {
			if n.name == token {
				b |= n.bit
				known = true
			}
		}
		if !known {
			return 0, fmt.Errorf("Block 里不认识 %q", token)
		}
	}
	return b, nil
}

// 位移形态（Move.Kind）。帧按受击者分通道（官服两份抓包，见 Move 的通道两列）。
const (
	MovePush   = "push"   // 击退：真人 / 机器人 c56 → c79（带动作名）；NPC c56 → c78 → 位移记录。离开攻击者
	MoveLaunch = "launch" // 击飞：c56 → c78（真人 / 机器人带动作名）→ 位移记录（NPC、机器人、真人都有）。离开攻击者
	MovePull   = "pull"   // 拉近：真人 / 机器人 c56 → c79（动作空）；NPC c56 → c78 → 位移记录。拉向攻击者（停在离攻击者 Dist 处）
)

// Facing 位移记录的飞行朝向（官服击飞函数 PlayHitOut 的 FaceType 列，效果表 FuncNo 16「选定目标击飞」
// 的第 11 个参数）。零值 FaceUnset 是中性的：并入时零值不顶掉另一方的。
type Facing int8

const (
	FaceUnset  Facing = iota // 列没写（零值）：并入时沿用另一方的；不位移的种类 / 行也是它
	FaceBack                 // 列写 0：背朝运动方向（面朝攻击者被击飞；官服效果表的缺省）
	FaceTravel               // 列写非 0：面朝运动方向
)

// Move 位移参数（受控位移的帧与 AllDest 记录）。零值字段表示「不位移」。
type Move struct {
	Kind      string  // 空 = 不位移；push / launch / pull
	Dist      float64 // 位移距离（米）：沿攻击者 → 受击者的方向挪动多少；DistAbs 时是停在离攻击者多远
	DistAbs   bool    // Dist 是「停在离攻击者的距离」而不是「挪动的距离」（抓包复原的震开；拉近恒按它算）
	MS        int     // 到位时长（毫秒）
	Speed     float32 // 记录的速度位；0 = 按官服击飞函数的算法推导（距离 ÷ 滞空时间，见 fssoloworld 的 knockSpeed）
	Motion2   float32 // 跳起速度
	Motion3   float32 // 重力
	MoveFlags uint32  // 移动记录的移动标志位
	StopFlags uint32  // 停止记录的移动标志位
	Action    string  // 位移帧带的动作名：c78 的起手动作用（击飞，空 = 客户端缺省 hurtout / hurtouting）、c79 的受击动作（击退）
	// Facing 飞行朝向（官服击飞函数的同名列 FaceType）：FaceBack（列写 0）= 背朝运动方向（面朝攻击者被击飞，
	// 官服效果表的缺省），FaceTravel（列写非 0）= 面朝运动方向，FaceUnset = 没写（并入时沿用另一方的；击退 /
	// 拉近的记录朝向是运动方向，女号包 737.174 拉进、738.264 震开的记录逐一吻合）。只管位移记录与落地记录里
	// 的朝向位，服务端位置的朝向恒为运动方向。
	Facing Facing

	// 位移帧按受击者分通道。击飞通道（PlayerEvent 0 / c78）官服对 NPC、真人、机器人一律「c56 → c78 →
	// 位移记录」（真人受击者的记录与 c78 同刻，群战包 240 处击飞里 41 处可见）；c79 通道（击退 / 拉近）
	// 官服对真人只发 c56 → c79、同刻没有位移记录（NoRecord），对 NPC 发 c56 → c78 → 位移记录。
	//
	// m24 13 不是位移帧：客户端的「无效」飘字（ini/ui/fightword/fightword.ini 的 self_Flop /
	// other_Flop 用 fight\wuxiao_*.png），官服在控制落不到 NPC 身上时发（怪吃击倒、木桩吃
	// 击飞、击杀簇），在什么条件下发没有判据。2026-12-14 审查订正：早先把它当成「NPC 击飞
	// ＝扑倒」是读错了。
	PlayerEvent int  // 真人 / 机器人受击者的位移帧子码：0 = 78（击飞）；79 = 击退 / 拉近（hitback）。都带动作名 Action
	NoRecord    bool // 真人受击者不发位移记录、服务端不替它落点：位移由受击者客户端演、落点靠它的行走上报。机器人没有客户端替它演，照发记录
}

// IsZero 全零（不位移）。
func (m Move) IsZero() bool { return m == Move{} }

// FacesBack 飞行朝向是否背朝运动方向（FaceType 列写了 0）。没写的按面朝运动方向。
func (m Move) FacesBack() bool { return m.Facing == FaceBack }

// Merge 返回 r 覆写 m 之后的位移参数（r 的零值字段取 m）。
func (m Move) Merge(r Move) Move {
	out := m
	if r.Kind != "" {
		out.Kind = r.Kind
	}
	if r.Dist != 0 {
		out.Dist, out.DistAbs = r.Dist, r.DistAbs
	}
	if r.MS != 0 {
		out.MS = r.MS
	}
	if r.Speed != 0 {
		out.Speed = r.Speed
	}
	if r.Motion2 != 0 {
		out.Motion2 = r.Motion2
	}
	if r.Motion3 != 0 {
		out.Motion3 = r.Motion3
	}
	if r.MoveFlags != 0 {
		out.MoveFlags = r.MoveFlags
	}
	if r.StopFlags != 0 {
		out.StopFlags = r.StopFlags
	}
	if r.Action != "" {
		out.Action = r.Action
	}
	if r.Facing != FaceUnset {
		out.Facing = r.Facing
	}
	if r.PlayerEvent != 0 {
		out.PlayerEvent = r.PlayerEvent
	}
	if r.NoRecord {
		out.NoRecord = true
	}
	return out
}

// Kind 一个控制种类（ControlKind.xml 的一行）。
type Kind struct {
	ID, Name string
	Words    []string // 招式描述里的词
	Enabled  bool

	DefaultMS int // 描述没写时长时的受控时长
	BriefMS   int // 描述写的是「短暂 / 数秒」时的时长
	MaxMS     int // 时长上限（0 = 不截）

	Block       Block
	Props       []string // 受控期间置位的属性位
	Buff        string   // 兜底载体 buff
	State       string   // 受控期间推的 State
	StateMS     int      // State 保持多久（毫秒）；0 = 到受控结束（写了就是短暂的受击反应态，到点先清、受控照旧）
	Interrupt   bool     // 落地时打断在途施放
	IgnoreParry bool     // 被招架住的一击也照样落控（击飞：招架挡得住伤害、挡不住击飞）；效果行写了 Unparried 的仍然挡
	Immune      string   // 目标带这个属性位时不受控
	Hurt        string   // 受控开始时推的受击动作（m18）
	Down        int      // 受控开始时发的击倒帧（m24 子码，官服恒 4；0 = 不发）：[受击者, 4, 攻击者, 1, 受控时长毫秒, 受击者朝向]，后跟受击者位置帧
	Move        Move
}

// Duration 时长（毫秒）：描述写明且不超过上限取描述的；写「短暂」取 BriefMS；没写取
// DefaultMS。
func (k Kind) Duration(descMS int, brief bool) int {
	ms := descMS
	if ms <= 0 {
		ms = k.BriefMS
		if !brief || ms <= 0 {
			ms = k.DefaultMS
		}
	}
	if k.MaxMS > 0 && ms > k.MaxMS {
		ms = k.MaxMS
	}
	return ms
}

// Effect 一招命中附带的一处控制（Skill_HitEffect.xml / HitEffect_Override.xml 的一行）。
type Effect struct {
	Skill string
	Level int // 0 = 全部等级

	Kind    string
	Enabled bool
	DurMS   int  // 0 = 载体 buff 自带的生命期
	Brief   bool // 生成时描述写的是「短暂」而没取到 BriefMS（审计用）
	DelayMS int
	Chance  int // 百分比

	Target      string // skilldesc.TargetVictim / TargetAttacker / TargetSelf
	Beat        string // 空 = 缺省拍 / skilldesc.BeatAll / BeatLast / 第几击的数字
	Unparried   bool   // 只对没招架住的受击者生效
	IgnoreParry bool   // 招架中也生效
	BreakParry  bool   // 破架：受击者在招架中就松架

	Buff      string   // 载体 buff（空 = 种类兜底）
	Riders    []string // 随控制一并挂的其它 buff
	HitBuff   string   // 命中硬直 buff
	HitBuffMS int
	State     string // 受控期间的 State（空 = 取 buff 动作行，再空取种类缺省）

	Knock    string // 位移形态改写：push 击退 / pull 拉近 / launch 击飞（空 = 种类的位移形态）
	FromBeat int    // 位移从第几击起（1 基）
	Move     Move   // 覆写位移参数

	Lua          string // 兜底脚本（非空时命中调脚本，不走通用引擎）
	Cond         string // 不生效的原因
	Word, Clause string // 依据原文
	Source       string // desc 生成 / capture 抓包 / manual 人工

	ord int // 同键的第几行（装载时编）
}

// effectKey 行键（同键的订正行顶替生成行）：技能里的种类、拍、作用对象，与同键的
// 序号——同一种类在一招里可以有几处（对象不同、载体状态不同）。
type effectKey struct {
	kind, beat, target string
	ord                int
}

// Catalog 三张表并好的一份只读目录。
type Catalog struct {
	kinds     map[string]Kind
	order     []string // 种类 ID，文件序
	effects   map[string][]Effect
	overrides int  // 订正表生效的行数
	missing   bool // 效果产物缺席（只有订正行）
}

// Kind 按种类 ID 取定义。
func (c *Catalog) Kind(id string) (Kind, bool) {
	k, ok := c.kinds[id]
	return k, ok
}

// Kinds 全部种类（文件序）。
func (c *Catalog) Kinds() []Kind {
	out := make([]Kind, 0, len(c.order))
	for _, id := range c.order {
		out = append(out, c.kinds[id])
	}
	return out
}

// Vocab 开着的种类的描述词表（交给 skilldesc.NewMatcher）。
func (c *Catalog) Vocab() skilldesc.Vocab {
	vocab := skilldesc.Vocab{}
	for _, id := range c.order {
		if k := c.kinds[id]; k.Enabled && len(k.Words) > 0 {
			vocab[id] = append([]string(nil), k.Words...)
		}
	}
	return vocab
}

// Controls 一招某一等级该当生效的效果行（已并订正；只要行与种类都开着、没指向脚本的），
// 文件序。等级按行逐条回落，见 rows。
func (c *Catalog) Controls(skill string, level int) []Effect {
	var out []Effect
	for _, e := range c.rows(skill, level) {
		if !e.Enabled || e.Lua != "" {
			continue
		}
		if k, ok := c.kinds[e.Kind]; !ok || !k.Enabled {
			continue
		}
		out = append(out, e)
	}
	return out
}

// LuaEffects 一招某一等级指向兜底脚本的效果行（引擎只把命中交给脚本）。
func (c *Catalog) LuaEffects(skill string, level int) []Effect {
	var out []Effect
	for _, e := range c.rows(skill, level) {
		if e.Enabled && e.Lua != "" {
			if k, ok := c.kinds[e.Kind]; ok && k.Enabled {
				out = append(out, e)
			}
		}
	}
	return out
}

// All 一招某一等级的全部行（含关着的；审计 / 面板用）。
func (c *Catalog) All(skill string, level int) []Effect { return c.rows(skill, level) }

// rows 一招某一等级的行：同键（种类 + 拍）只留一条，逐键回落——本等级的行 >
// 全部等级（Level=0）的行 > 低于它的最高等级的行；留下的按文件序。产物在某一
// 等级放了 Kind="*" 的标记行（这一等级没有效果）时，这一等级只认自己的行。
func (c *Catalog) rows(skill string, level int) []Effect {
	all := c.effects[skill]
	if level < 1 {
		level = 1
	}
	exactOnly := false
	for _, e := range all {
		exactOnly = exactOnly || (e.Kind == "*" && e.Level == level)
	}
	// score：本等级的行最大；全等级行记作 level（压过任何更低的等级）；其余记自己的等级。
	score := func(e Effect) int {
		if e.Level == level {
			return 1 << 30
		}
		if e.Level == 0 {
			return level
		}
		return e.Level
	}
	// 同键先出现的留着位置，后来的只在分更高时顶替内容。
	chosen, best := map[effectKey]int{}, map[effectKey]int{}
	var out []Effect
	for _, e := range all {
		if e.Kind == "*" || e.Level > level || (exactOnly && e.Level != level) {
			continue
		}
		k, sc := effectKeyOf(e), score(e)
		if at, seen := chosen[k]; seen {
			if best[k] >= sc {
				continue
			}
			out[at], best[k] = e, sc
			continue
		}
		out = append(out, e)
		chosen[k], best[k] = len(out)-1, sc
	}
	return out
}

// Each 遍历全部效果行（技能字典序、文件序；含关着的行与标记行）；visit 返回 false
// 中止。
func (c *Catalog) Each(visit func(Effect) bool) {
	for _, skill := range c.Skills() {
		for _, e := range c.effects[skill] {
			if !visit(e) {
				return
			}
		}
	}
}

// Count 效果行总数（生成＋订正，并表之后）；Overrides 其中来自订正表的行数；
// ProductMissing 产物缺席。
func (c *Catalog) Count() (total, overrides int, productMissing bool) {
	for _, rows := range c.effects {
		total += len(rows)
	}
	return total, c.overrides, c.missing
}

// Skills 有效果行的技能 ConfigID（字典序）。
func (c *Catalog) Skills() []string {
	out := make([]string, 0, len(c.effects))
	for skill := range c.effects {
		out = append(out, skill)
	}
	sort.Strings(out) // map 迭代序不定
	return out
}

// ---- 装载 ----

// LoadKinds 只装载种类表 ControlKind.xml（生成器用：它不依赖旧产物是否完好，却要
// 种类表的词表与兜底 buff）。
func LoadKinds(root string) (*Catalog, error) {
	cat := &Catalog{kinds: map[string]Kind{}, effects: map[string][]Effect{}}
	raw, err := res.ReadFile(filepath.Join(root, filepath.FromSlash(Dir), KindFile))
	if err != nil {
		return nil, fmt.Errorf("hiteffect: 读种类表失败 %s: %w", filepath.Join(root, filepath.FromSlash(Dir), KindFile), err)
	}
	if err := cat.loadKinds(raw); err != nil {
		return nil, fmt.Errorf("hiteffect: %s: %w", KindFile, err)
	}
	return cat, nil
}

// Load 装载一个数据根的 ini/Skill：种类表必须有着；效果产物缺席不算错（只有订正
// 行生效）；订正表缺席也不算错。目录里同 ID 的行首见胜出。
func Load(root string) (*Catalog, error) { return load(root, true) }

// LoadProduct 只装载种类表与生成产物、不并订正表（生成器回读产物用：订正会顶掉同键
// 的生成行、把某招整批关掉，并表之后的行数对不上是订正的结果，不是产物坏了）。
func LoadProduct(root string) (*Catalog, error) { return load(root, false) }

func load(root string, withOverrides bool) (*Catalog, error) {
	dir := filepath.Join(root, filepath.FromSlash(Dir))
	cat, err := LoadKinds(root)
	if err != nil {
		return nil, err
	}
	raw, err := res.ReadFile(filepath.Join(dir, filepath.FromSlash(EffectFile)))
	if err != nil {
		cat.missing = true
	} else if err := cat.loadEffects(raw, false); err != nil {
		return nil, fmt.Errorf("hiteffect: %s: %w", EffectFile, err)
	}
	if withOverrides {
		if raw, err = res.ReadFile(filepath.Join(dir, filepath.FromSlash(OverrideFile))); err == nil {
			if err := cat.loadEffects(raw, true); err != nil {
				return nil, fmt.Errorf("hiteffect: %s: %w", OverrideFile, err)
			}
		}
	}
	if err := cat.check(); err != nil {
		return nil, fmt.Errorf("hiteffect: %s: %w", KindFile, err)
	}
	return cat, nil
}

// check 开着的种类的兜底 buff 必须有着，且互不相同（同一个载体被两种控制共用，
// 后挂的会把先挂的顶掉）。
func (c *Catalog) check() error {
	owner := map[string]string{}
	for _, id := range c.order {
		k := c.kinds[id]
		if !k.Enabled {
			continue
		}
		if k.Buff == "" {
			return fmt.Errorf("种类 %s 开着但没有兜底 Buff", id)
		}
		if other, dup := owner[k.Buff]; dup {
			return fmt.Errorf("种类 %s 与 %s 共用兜底 Buff %s", other, id, k.Buff)
		}
		owner[k.Buff] = id
	}
	return nil
}

var cache struct {
	mu    sync.Mutex
	tried string
	cat   *Catalog
	err   error
}

// LoadDefault 数据根候选（npcfeed.ResolveRoot → 仓内 testdata，actiondata 同款）里
// 首个有着种类表的；进程级缓存。
func LoadDefault() (*Catalog, error) {
	cache.mu.Lock()
	defer cache.mu.Unlock()
	roots := Roots()
	cacheKey := strings.Join(roots, "\x00")
	if cacheKey == cache.tried {
		return cache.cat, cache.err
	}
	cache.tried, cache.cat, cache.err = cacheKey, nil, nil
	for _, root := range roots {
		if _, err := res.Stat(filepath.Join(root, filepath.FromSlash(Dir), KindFile)); err != nil {
			continue
		}
		cat, err := Load(root)
		if err != nil {
			cache.err = err
			continue
		}
		cache.cat = cat
		return cache.cat, nil
	}
	if cache.err == nil {
		cache.err = fmt.Errorf("hiteffect: 控制种类表缺席（数据根下没有 %s/%s）", Dir, KindFile)
	}
	return nil, cache.err
}

// Reset 清进程级缓存（测试缝：换数据根 / 环境变量后强制重读）。
func Reset() {
	cache.mu.Lock()
	cache.tried, cache.cat, cache.err = "", nil, nil
	cache.mu.Unlock()
}

// Roots 数据根候选（一律绝对路径——res 读不了带「..」的相对路径）：npcfeed.ResolveRoot
// （NINEYIN_DATA_ROOT / 部署 Res / 仓内 testdata）之后再补仓内相对候选。
func Roots() []string {
	var out []string
	if root := npcfeed.ResolveRoot(); root != "" {
		out = append(out, root)
	}
	for _, rel := range []string{"testdata", "../testdata", "../../testdata"} {
		if abs, err := filepath.Abs(rel); err == nil {
			out = append(out, abs)
		}
	}
	return out
}

// ---- 解析 ----

// propertyRows 一行一行的属性表（Object/Property XML）：元素名 Property 的全部属性。
func propertyRows(raw []byte) ([]map[string]string, error) {
	decoder := xml.NewDecoder(strings.NewReader(string(raw)))
	var out []map[string]string
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			return out, nil
		}
		if err != nil {
			return nil, err
		}
		start, ok := token.(xml.StartElement)
		if !ok || start.Name.Local != "Property" {
			continue
		}
		row := make(map[string]string, len(start.Attr))
		for _, a := range start.Attr {
			row[a.Name.Local] = a.Value
		}
		out = append(out, row)
	}
}

func (c *Catalog) loadKinds(raw []byte) error {
	rows, err := propertyRows(raw)
	if err != nil {
		return err
	}
	if len(rows) == 0 {
		return fmt.Errorf("没有种类行")
	}
	for _, r := range rows {
		k, err := parseKind(r)
		if err != nil {
			return fmt.Errorf("种类 %s: %w", r["ID"], err)
		}
		if _, dup := c.kinds[k.ID]; dup {
			continue
		}
		c.kinds[k.ID] = k
		c.order = append(c.order, k.ID)
	}
	return nil
}

func parseKind(r map[string]string) (Kind, error) {
	k := Kind{ID: strings.TrimSpace(r["ID"]), Name: r["Name"], Enabled: flag(r["Enabled"], true),
		Buff: strings.TrimSpace(r["Buff"]), State: r["State"], Immune: strings.TrimSpace(r["Immune"]),
		Hurt: r["Hurt"]}
	if k.ID == "" {
		return k, fmt.Errorf("缺 ID")
	}
	k.Words = splitList(r["Words"], "|")
	block, err := parseBlock(r["Block"])
	if err != nil {
		return k, err
	}
	k.Block = block
	k.Props = splitList(r["Props"], ",")
	k.Interrupt = flag(r["Interrupt"], false)
	k.IgnoreParry = flag(r["IgnoreParry"], false)
	if k.DefaultMS, err = nonNegative(r["DefaultMS"], "DefaultMS"); err != nil {
		return k, err
	}
	if k.BriefMS, err = nonNegative(r["BriefMS"], "BriefMS"); err != nil {
		return k, err
	}
	if k.MaxMS, err = nonNegative(r["MaxMS"], "MaxMS"); err != nil {
		return k, err
	}
	if k.StateMS, err = nonNegative(r["StateMS"], "StateMS"); err != nil {
		return k, err
	}
	if k.Down, err = nonNegative(r["Down"], "Down"); err != nil {
		return k, err
	}
	move := Move{Kind: strings.ToLower(strings.TrimSpace(r["Move"])), Action: r["MoveAction"]}
	if !knownMove(move.Kind) {
		return k, fmt.Errorf("Move 不认识 %q", move.Kind)
	}
	if move.Kind != "" {
		move.Dist = number(r["Dist"])
		move.DistAbs = flag(r["DistAbs"], false)
		move.MS = int(number(r["MoveMS"]))
		move.Speed, move.Motion2, move.Motion3 = float32(number(r["Speed"])), float32(number(r["Motion2"])), float32(number(r["Motion3"]))
		if move.MoveFlags, err = flags(r["MoveFlags"]); err != nil {
			return k, err
		}
		if move.StopFlags, err = flags(r["StopFlags"]); err != nil {
			return k, err
		}
		if move.Dist <= 0 || move.MS <= 0 {
			return k, fmt.Errorf("位移种类要给 Dist 与 MoveMS")
		}
		if err := parseMoveChannels(r, &move); err != nil {
			return k, err
		}
	}
	k.Move = move
	return k, nil
}

// parseMoveChannels 位移帧的通道列（PlayerEvent / NoRecord，见 Move）与飞行朝向列（FaceType：写 0 是
// FaceBack、写非 0 是 FaceTravel，没写留零值 FaceUnset）。
func parseMoveChannels(r map[string]string, move *Move) error {
	var err error
	if move.PlayerEvent, err = nonNegative(r["PlayerEvent"], "PlayerEvent"); err != nil {
		return err
	}
	move.NoRecord = flag(r["NoRecord"], false)
	if strings.TrimSpace(r["FaceType"]) != "" {
		n, err := nonNegative(r["FaceType"], "FaceType")
		if err != nil {
			return err
		}
		move.Facing = FaceTravel
		if n == 0 {
			move.Facing = FaceBack
		}
	}
	return nil
}

// loadEffects 并入一批效果行。override：订正表——同键顶替生成行、多出来的种类加行、
// Kind="*" 且 Enabled="0" 把该招（Level=0 是全部等级）的行整批关掉。
func (c *Catalog) loadEffects(raw []byte, override bool) error {
	rows, err := propertyRows(raw)
	if err != nil {
		return err
	}
	for _, r := range rows {
		e, err := c.parseEffect(r, override)
		if err != nil {
			return fmt.Errorf("效果 %s: %w", r["ID"], err)
		}
		c.put(e, override)
	}
	return nil
}

func (c *Catalog) parseEffect(r map[string]string, override bool) (Effect, error) {
	e := Effect{Skill: strings.TrimSpace(r["ID"]), Kind: strings.ToLower(strings.TrimSpace(r["Kind"])),
		Enabled: flag(r["Enabled"], true), Target: strings.TrimSpace(r["Target"]), Beat: strings.TrimSpace(r["Beat"]),
		Unparried: flag(r["Unparried"], false), IgnoreParry: flag(r["IgnoreParry"], false), BreakParry: flag(r["BreakParry"], false),
		Buff: strings.TrimSpace(r["Buff"]), Riders: splitList(r["Riders"], ";"), HitBuff: strings.TrimSpace(r["HitBuff"]),
		State: r["State"], Knock: strings.ToLower(strings.TrimSpace(r["Knock"])), Lua: strings.TrimSpace(r["Lua"]),
		Cond: r["Cond"], Word: r["Word"], Clause: r["Clause"], Source: strings.TrimSpace(r["Source"]),
		FromBeat: 1}
	var err error
	if e.Skill == "" {
		return e, fmt.Errorf("缺 ID")
	}
	if e.Source == "" {
		if override {
			e.Source = "override"
		} else {
			e.Source = "desc"
		}
	}
	wildcard := false
	if e.Kind == "*" {
		// 产物里是「这一等级没有效果」的标记，订正表里是整批关；都只能关。
		if e.Enabled {
			return e, fmt.Errorf("Kind=\"*\" 只用来关行")
		}
		wildcard = true
	} else if _, ok := c.kinds[e.Kind]; !ok {
		return e, fmt.Errorf("种类 %q 不在 %s 里", e.Kind, KindFile)
	}
	if e.Level, err = nonNegative(r["Level"], "Level"); err != nil {
		return e, err
	}
	for _, item := range []struct {
		name string
		to   *int
	}{{"DurMS", &e.DurMS}, {"DelayMS", &e.DelayMS}, {"HitBuffMS", &e.HitBuffMS}} {
		if *item.to, err = nonNegative(r[item.name], item.name); err != nil {
			return e, err
		}
	}
	if strings.TrimSpace(r["Chance"]) == "" {
		e.Chance = 100 // 没写 = 必中；显式写 0 是「提了几率没给数值」（关着的行）
	} else if e.Chance, err = nonNegative(r["Chance"], "Chance"); err != nil {
		return e, err
	}
	if e.Target == "" {
		e.Target = skilldesc.TargetVictim
	}
	if e.FromBeat, err = nonNegative(r["FromBeat"], "FromBeat"); err != nil {
		return e, err
	}
	if e.FromBeat == 0 {
		e.FromBeat = 1
	}
	if !knownMove(e.Knock) {
		return e, fmt.Errorf("Knock 不认识 %q", e.Knock)
	}
	if e.Move, err = parseMove(r); err != nil {
		return e, err
	}
	// 位移的种类、改了位移形态的行都要有距离与到位时长（行里没写的取种类缺省）。
	if !wildcard {
		move := c.kinds[e.Kind].Move.Merge(e.Move)
		if e.Knock != "" {
			move.Kind = e.Knock
		}
		if move.Kind != "" && (move.Dist <= 0 || move.MS <= 0) {
			return e, fmt.Errorf("位移要给 Dist 与 MoveMS")
		}
	}
	if !wildcard && !e.Enabled && e.Cond == "" {
		return e, fmt.Errorf("关着的行要写 Cond 说明原因")
	}
	return e, nil
}

// knownMove 位移形态（空 = 不位移）。
func knownMove(kind string) bool {
	return kind == "" || kind == MovePush || kind == MoveLaunch || kind == MovePull
}

// parseMove 效果行里的位移覆写列（含通道两列）。
func parseMove(r map[string]string) (Move, error) {
	move := Move{Kind: strings.ToLower(strings.TrimSpace(r["Move"])), Action: r["MoveAction"]}
	move.Dist = number(r["Dist"])
	move.DistAbs = flag(r["DistAbs"], false)
	move.MS = int(number(r["MoveMS"]))
	move.Speed, move.Motion2, move.Motion3 = float32(number(r["Speed"])), float32(number(r["Motion2"])), float32(number(r["Motion3"]))
	var err error
	if move.MoveFlags, err = flags(r["MoveFlags"]); err != nil {
		return move, err
	}
	if move.StopFlags, err = flags(r["StopFlags"]); err != nil {
		return move, err
	}
	err = parseMoveChannels(r, &move)
	return move, err
}

// put 并入一行。override（订正表）：整批关行只留别的等级；同键的行以它为准（键含
// 同键序号）。
func (c *Catalog) put(e Effect, override bool) {
	rows := c.effects[e.Skill]
	if e.Kind == "*" {
		if !override {
			// 产物里的标记：这一等级没有效果，挡住向低等级回落。
			c.effects[e.Skill] = append(rows, e)
			return
		}
		c.overrides++
		var kept []Effect // 整批关：Level=0 是全部等级
		for _, old := range rows {
			if e.Level != 0 && old.Level != e.Level {
				kept = append(kept, old)
			}
		}
		c.effects[e.Skill] = kept
		return
	}
	if override {
		c.overrides++
	}
	e.ord = sameKeyBefore(rows, e, override)
	mine := effectKeyOf(e)
	if override && e.Level == 0 {
		// 全等级的订正：同键的逐级行逐个顶替（各自保留等级）——否则逐级行会压过它。
		hit := false
		for i := range rows {
			if effectKeyOf(rows[i]) == mine && rows[i].Level != 0 {
				same := e
				same.Level = rows[i].Level
				rows[i] = same
				hit = true
			}
		}
		if hit {
			c.effects[e.Skill] = rows
			return
		}
	}
	for i := range rows {
		if effectKeyOf(rows[i]) == mine && rows[i].Level == e.Level {
			rows[i] = e
			c.effects[e.Skill] = rows
			return
		}
	}
	c.effects[e.Skill] = append(rows, e)
}

func effectKeyOf(e Effect) effectKey { return effectKey{e.Kind, e.Beat, e.Target, e.ord} }

// sameKeyBefore 同一来源、同一等级里这一行前面还有几行同键（种类、拍、对象）：订正表
// 里同键的第 n 行顶替产物里同键的第 n 行。
func sameKeyBefore(rows []Effect, e Effect, override bool) int {
	ord := 0
	for _, old := range rows {
		if old.Kind == e.Kind && old.Beat == e.Beat && old.Target == e.Target && old.Level == e.Level &&
			(old.Source != "desc") == override {
			ord++
		}
	}
	return ord
}

// ---- 取值助手 ----

func splitList(s, sep string) []string {
	var out []string
	for _, part := range strings.Split(s, sep) {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}

// flag 缺省值：缺席或空取 fallback；其余 1 / true / yes 为真。
func flag(s string, fallback bool) bool {
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "" {
		return fallback
	}
	return s == "1" || s == "true" || s == "yes"
}

func nonNegative(s, name string) (int, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 0 {
		return 0, fmt.Errorf("%s=%q 不是非负整数", name, s)
	}
	return n, nil
}

func number(s string) float64 {
	f, _ := strconv.ParseFloat(strings.TrimSpace(s), 64)
	return f
}

// flags 标志位列：0x 开头按十六进制，其余按十进制；缺席 / 非法为 0。
func flags(s string) (uint32, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, nil
	}
	base := 10
	if strings.HasPrefix(strings.ToLower(s), "0x") {
		s, base = s[2:], 16
	}
	n, err := strconv.ParseUint(s, base, 32)
	if err != nil {
		return 0, fmt.Errorf("标志位 %q 不合法", s)
	}
	return uint32(n), nil
}
