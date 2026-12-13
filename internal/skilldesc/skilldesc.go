// Package skilldesc 招式描述里「命中控制效果」的解析：纯函数，不读文件。
//
// 输入是 string_skill_desc.idres 的一段原文（带 <font> / <br> 富文本与
// {@N:伤害包} 占位），输出是描述里点到的控制效果（种类、时长、几率、作用
// 对象……）以及「为什么不该生效」的判语。只给 tools/datagen hiteffect 用：
// 解析在离线生成时做一遍，服务端运行期只读产物（internal/hiteffect）。
//
// 一句描述里控制词出现的方式分几类，只有第一类是命中效果：
//
//	命中效果   「使敌人定身2秒」「将周围敌人击倒」「并造成3秒眩晕」
//	免疫       「自身无法被击飞」「出招过程中免疫昏迷」
//	自身限制   「施展招式过程中无法移动」「招架成功时击退自身」
//	日后触发   「使用轻功则眩晕5秒」「被攻击则定身」
//	改别的招   「使招式【空穴来风】附加击飞」「定身效果延长2秒」
//	带条件     「破防成功时：定身3秒」「若目标存在“风”则使其昏迷2秒」
//
// 「未招架的敌人」「（招架则不会触发）」不算条件——格挡中不受控是全局
// 规则，由引擎判。
package skilldesc

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Vocab 控制种类的描述词表：种类 ID → 词。同一个词不能同时属于两个种类。
type Vocab map[string][]string

// 作用对象（Effect.Target）。
const (
	TargetVictim   = "victim"   // 受击者（缺省）
	TargetAttacker = "attacker" // 出招的人
	TargetSelf     = "self"
)

// 生效拍（Effect.Beat）：空 = 取种类缺省。
const (
	BeatAll  = "all"
	BeatLast = "last"
)

// Effect 描述里的一处控制效果。Why 非空时不该生效：
//
//	immune    免疫 / 无法被 …
//	self      施展者自己的行动限制
//	cleanse   解除控制
//	reactive  受击者日后做了什么才触发
//	modifier  改的是别的招，或次数 / 延长一类的说明
//	note      提到控制词但不是在施加（括号里的注释、「击飞状态中施展」）
//	chance    提了几率没给数值
//	scaled    时长是算出来的，取不到数
//	cond:…    带条件，冒号后是条件原文
type Effect struct {
	Kind        string
	Word        string
	DurMS       int     // 描述写明的时长；0 = 没写
	Brief       bool    // 写的是「短暂」
	DelayMS     int     // 「2秒后击倒」的延迟
	Chance      int     // 100 = 没提几率；-1 = 提了没给数值
	Dist        float64 // 「击退目标3米」
	Target      string
	Beat        string
	State       string // 载体状态的显示名（「给敌人添加“泽”：禁轻功」里的 泽）
	Unparried   bool
	IgnoreParry bool // 写了「无视招架」
	Why         string
	Clause      string // 命中的分句（去标签）
}

// Matcher 一份词表编译好的解析器（词多、描述多，编译一次反复用）。
type Matcher struct {
	words       *regexp.Regexp
	kind        map[string]string
	immuneList  *regexp.Regexp // 并列免疫：「无法被击飞、击退、击倒」后两个词的前面
	passiveRe   *regexp.Regexp // 「被击退击倒击飞时」：在说已被控制的人
	cleanseList *regexp.Regexp // 解除：「从受击硬直，击退，击倒状态恢复」里的控制词
}

// NewMatcher 按词表编译；词长的在前（同一位置先匹配长的）。同一个词出现在
// 两个种类里报错。
func NewMatcher(vocab Vocab) (*Matcher, error) {
	m := &Matcher{kind: map[string]string{}}
	var words []string
	for kind, list := range vocab {
		for _, word := range list {
			word = strings.TrimSpace(word)
			if word == "" {
				continue
			}
			if owner, dup := m.kind[word]; dup && owner != kind {
				return nil, fmt.Errorf("skilldesc: 词 %q 同时属于 %s 与 %s", word, owner, kind)
			}
			m.kind[word] = kind
			words = append(words, word)
		}
	}
	if len(words) == 0 {
		return nil, fmt.Errorf("skilldesc: 词表为空")
	}
	sort.Slice(words, func(i, j int) bool {
		if len(words[i]) != len(words[j]) {
			return len(words[i]) > len(words[j])
		}
		return words[i] < words[j]
	})
	m.words = regexp.MustCompile(strings.Join(words, "|"))
	// 「自身无法被击飞、击退、击倒」：后两个词与否定词之间只有控制词和连接词。
	m.immuneList = regexp.MustCompile(immuneLead + `(?:` + strings.Join(words, "|") +
		`|硬直|锁定|控制|打断|效果|状态|一次|和|或|与|及|、)*$`)
	m.passiveRe = regexp.MustCompile(`被(?:` + strings.Join(words, "|") + `|、|，|和|或|及)+(时|后)`)
	m.cleanseList = regexp.MustCompile(`(从|解除|移除|清除|祛除|驱散|摆脱|脱离|净化)[^。；]{0,24}(?:` + strings.Join(words, "|") +
		`|硬直|锁定|控制|打断|效果|状态|所受的|和|或|与|及|、|，|并)*$`)
	return m, nil
}

// Parse 一段招式描述里的控制效果（同类、同对象、同拍、同载体的只留一处）。
func (m *Matcher) Parse(text string) []Effect {
	var out []Effect
	for _, line := range strings.Split(Normalize(text), "\n") {
		lead := "" // 本行里、当前句之前的文字（找「…：」条件前缀用）
		for start := 0; start < len(line); {
			end := len(line)
			if i := strings.IndexAny(line[start:], "。；;"); i >= 0 {
				_, size := utf8.DecodeRuneInString(line[start+i:])
				end = start + i + size
			}
			out = m.parseSentence(out, lead, line[start:end])
			lead += line[start:end]
			start = end
		}
	}
	return out
}

var (
	brRe     = regexp.MustCompile(`(?i)<br\s*/?>`)
	tagRe    = regexp.MustCompile(`<[^>]*>`)
	placeRe  = regexp.MustCompile(`\{@\d+:([^}]*)\}`)
	entities = strings.NewReplacer("&nbsp;", " ", "&quot;", `"`, "&amp;", "&",
		"&lt;", "<", "&gt;", ">", "&ldquo;", "“", "&rdquo;", "”")
)

// Normalize 去富文本标签、还原转义、{@N:伤害包} 占位只留显示名，<br> 换成换行。
func Normalize(text string) string {
	s := brRe.ReplaceAllString(text, "\n")
	s = tagRe.ReplaceAllString(s, "")
	s = placeRe.ReplaceAllString(s, "$1")
	return strings.TrimSpace(entities.Replace(s))
}

// clauseBound 句内分句的边界：控制词的「本分句」在这之内。
const clauseBound = "，、：:。（）()"

func (m *Matcher) parseSentence(out []Effect, lead, s string) []Effect {
	for _, loc := range m.words.FindAllStringIndex(s, -1) {
		e := m.classify(lead, s, loc[0], loc[1])
		if e.Why == "" && e.Chance < 0 {
			e.Why = "chance"
		}
		out = mergeEffect(out, e)
	}
	return out
}

// mergeEffect 同类、同对象、同拍、同载体的在先一处保留：在先的不该生效而
// 后面的该生效时顶替它；都该生效时后面的只补它缺的数。
func mergeEffect(list []Effect, e Effect) []Effect {
	for i := range list {
		old := &list[i]
		if old.Kind != e.Kind || old.Target != e.Target || old.Beat != e.Beat || old.State != e.State {
			continue
		}
		if old.Why != "" && e.Why == "" {
			*old = e
		} else if old.Why == "" && e.Why == "" {
			if old.DurMS == 0 {
				old.DurMS, old.Brief = e.DurMS, e.Brief
			}
			if old.Chance == 100 {
				old.Chance = e.Chance
			}
			if old.Dist == 0 {
				old.Dist = e.Dist
			}
			if old.DelayMS == 0 {
				old.DelayMS = e.DelayMS
			}
			old.Unparried = old.Unparried || e.Unparried
			old.IgnoreParry = old.IgnoreParry || e.IgnoreParry
		}
		return list
	}
	return append(list, e)
}

var (
	num = `(\d+(?:\.\d+)?)`
	any = `((?:\d+(?:\.\d+)?)|[一二两三四五六七八九十半]+)`
)

// immuneLead 否定 / 抵挡一类的引导；immuneRe 接在本分句的控制词前面，
// immuneList 接并列的控制词前面。
const immuneLead = `(免疫|无法|不可|不能|不会|不易|仅能|只能|抵挡|抵御|抵抗|豁免)(被|受到|陷入|处于|中|一次|\d+次)?[被受到陷入\d次]*`

var immuneRe = regexp.MustCompile(immuneLead + `[^，。；：的]{0,12}$`)

// cleanseRe 「解除 / 清除」的后面紧跟控制词。
var cleanseRe = regexp.MustCompile(`(清除|解除|祛除|驱散|净化)[^，。；：]{0,6}$`)

// selfRe / selfAfterRe 控制的是施展者自己（「击退自身」「自身被击飞」）；
// selfDirRe 「向自身方向击飞」「以自身为中心」里自身是方位，不算。
var (
	selfRe      = regexp.MustCompile(`(自身|自己|本人)[^，。；：]{0,3}$`)
	selfAfterRe = regexp.MustCompile(`^(自身|自己|本人)`)
	selfDirRe   = regexp.MustCompile(`(自身|自己)(方向|周围|身边|附近|脚下|一方|位置|身旁|为中心)`)
	// selfCastRe 自带否定词的控制词（「无法移动」）前面是施展者的出招过程。
	selfCastRe = regexp.MustCompile(`(自身|自己|本人|出招|施展|施法|施放|念咒|引导|过程中|读条)[^，。；：]{0,4}$`)
	negWordRe  = regexp.MustCompile(`^(无法|不能|不可)`)
	// selfBuffRe 给施展者自己挂状态的写法。
	selfBuffRe = regexp.MustCompile(`(为|给)(自身|自己)(添加|获得|附加)|自身获得`)
)

// unparriedAnyRe 「未招架」的几种写法；unparriedThenRe 它紧跟在控制词前面
// （带不带「则」都是）：格挡中不受控是全局规则，命中效果照常。
var (
	unparriedAnyRe  = regexp.MustCompile(`未招架|未被招架|未格挡|未及招架`)
	unparriedThenRe = regexp.MustCompile(`(未招架|未被招架|未格挡|未及招架)[^，。；：]{0,6}$`)
)

// reactiveRe 控制词前面是受击者日后的动作（「使用轻功则」「被攻击后」）、
// 别的状态触发之时（「触发‘情绕’的同时」）或之后（「状态结束后」）。
var reactiveRe = regexp.MustCompile(`(则|便|即)(被|将|使|令|对其|将其)?$|(使用轻功|施展|施放|出招|受到|遭受|被攻击|被击|移动|逃跑|闪避|格挡|招架)[^，。；：]{0,8}(则|时|后|有几率|都将|会)(被|将|使|令|对其|将其)?$|(被打断|被打|被击中|受击)[^，。；：]{0,8}(则|时|后|可|会|将)(被|将|使|令)?$|(结束|消失|到期|触发|叠加|叠满|感染|使用|施放|释放)[^，。；：]{0,6}后[^，。；：]{0,12}$|(期间|时)[^，。；：]*被[^，。；：]{0,12}(击中|命中|攻击)[^，。；：]{0,6}$|(触发|引发|引爆)[^，。；：]{0,10}(时|的同时|后)[^，。；：]{0,6}$|(走出|离开|踏入|靠近|接近|误入)[^，。；：]{0,10}$|进入[^，。；：]{0,10}(时|后|则)$`)

var (
	// hitOnlyRe 「命中目标时」「中第一击则」是命中本身，不以「时 / 后 / 则」论处。
	hitOnlyRe = regexp.MustCompile(`^(命中|击中|攻击|打到|触碰|碰触)[^，。；：]{0,6}(时|后)?$|^(中|命中)[^，。；：]{0,6}则?$`)
	// delayTailRe 「2秒后击倒」是延迟不是日后触发；delayInnerRe 「3秒后内伤发作
	// 陷入昏迷」隔了别的事，是条件。
	delayTailRe  = regexp.MustCompile(num + `秒后$`)
	delayInnerRe = regexp.MustCompile(num + `秒后[^，。；：]{1,8}$`)
	// nthUseRe 「第3次可以击飞」数的是出招次数，不是命中拍。
	nthUseRe = regexp.MustCompile(`第[一二三四五六七八九十\d]+次`)
)

// modifierRe 整句在改别的招，或在说次数 / 延长。
var modifierRe = regexp.MustCompile(`使招式【|可被招式【|招式【[^】]*】(附加|附加特殊)|延长|附加特殊|仅能被|只能被|变更为|改为`)

// modifierLRe 控制词前面是「延长 / 提高」一类。
var modifierLRe = regexp.MustCompile(`(延长|提高|增强|增加)[^，。；：]{0,8}$`)

// noteAfterRe 控制词后面接的是「状态中」「效果12秒内无法再次触发」「消耗」，
// 是在提它不是在施加。
var noteAfterRe = regexp.MustCompile(`^(状态|效果)(中|下|时|后|结束|触发|恢复|消失|解除|的|可|会|将|持续|递减|无法|仅|只|最多|\d)|^(绝招|招式|武功|手法|技能)|^(消耗|需要|需)|^[^，。；：]{0,10}时不`)

// verbRe 「且附带缴械效果」「并附加击飞效果」：有施放动词，是施加。
var verbRe = regexp.MustCompile(`(附带|附加|添加|赋予|施加|并|且|有|带|造成|使|可|能|会)[^，。；：]{0,6}$`)

// consumingRe 「消耗一层 X」：要花状态才生效，按条件处理。
var consumingRe = regexp.MustCompile(`消耗[^，。；：]{0,10}$`)

// condMarkers 条件前缀里见得到的字眼。
var condMarkers = regexp.MustCompile(`若|存在|处于|消耗|需要|成功|反震|反击|触发|格挡|招架|破防|破除|低于|高于|超过|不足|[一二两三四五六七八九十\d]+层|暴击|时$|后$`)

// targetStateRe 控制词后面接的是目标的状态（「可击飞倒地敌人」）。
var targetStateRe = regexp.MustCompile(`^[^，。；：]{0,8}(破防|倒地|浮空|空中|昏迷|眩晕|定身|站立不稳)的?(目标|敌人|单位)$|^[^，。；：]{0,6}(存在|处于|带有|拥有|身带|附有|身中|中)[^，。；：]{0,14}的?(目标|敌人)$|^[^，。；：]{0,6}被[^，。；：]{1,10}的(目标|敌人)`)

// scaledRe 时长是算出来的（「（等级×0.2）秒」）；perUnitRe 按单位数递增的时长
// （「每连击点昏迷1秒」「每层定身1秒」）：写着 N 秒也不是准数。
var (
	scaledRe  = regexp.MustCompile(`(等级|层数|层|功力|级)[^，。；]{0,8}(×|\*|x|X|\+|加|乘)[^，。；]{0,6}秒|[)）]\s*秒`)
	perUnitRe = regexp.MustCompile(`每(连击点|连击|层|怒气|功力|等级)[^，。；]{1,6}` + num + `\s*秒`)
)

// attribRe 控制词后面接「住的敌人」「中的目标」：在说已处于该状态的目标。
var attribRe = regexp.MustCompile(`^(住|中|着)的?[^\d，。；：]{0,6}$`)

// attribTargetRe 控制词后面接「的（未招架）目标 / 敌人」：在描述目标已处于的状态
// （「已被本套路定身的未招架目标」）。「击退目标」没有 的，是施加。
var attribTargetRe = regexp.MustCompile(`^的(未招架|未格挡|未被招架|未及招架)?(目标|敌人|单位)$`)

// timeTailRe 本分句以「…时 / …后」收尾且后面是后果：整句是个时间状语
// （「命中无法招架的目标时造成额外伤害」）。
var timeTailRe = regexp.MustCompile(`^[^，。；：]{0,8}(时|后)($|[^，。；：]*(额外|受到|造成|则))`)

// headCondRe 控制词之前（同句）的条件引导：若 / 当、…成功或破防之时、自身或
// 目标处于某状态、数值比较、目标已带着某个状态。
var headCondRe = regexp.MustCompile(`(?:若[^，。；：]{0,24}$|(如果|假如|一旦)[^，。；：]{0,20}$|[^，。；：]{1,8}(状态|形态|姿态|模式)下[^，。；：]{0,12}$|[^，。；：]{0,8}(结束|到期|消失|终止)[^，。；：]{0,8}$|(蓄力|引导|读条|蓄势|起手|收招)(时间|期间|过程)[^，。；：]{0,10}$|[^，。；：]{0,6}(暴击|会心)[^，。；：]{0,8}$|((成功(击破|破防|破除|打断|招架|格挡|闪避)|(破防|破招|破守)成功)|(击破|破除|打破)[^，。；：]{0,4}(防御|招架|格挡|护体))[^，。；：]{0,10}$|(满|至|到|达|有|叠|共)[^，。；：]{0,4}[一二两三四五六七八九十\d]+层[^，。；：]{0,8}$|^当[^，。；：]{1,16}$|[^，。；：]{0,12}(成功|破防|击破|破除|打破)[^，。；：]{0,8}(时|后|同时)[^，。；：]{0,4}$|(破防|破除防御|击破招架)[^，。；：]{0,6}$|(存在|处于)[^，。；：]{0,14}$|[^，。；：]{0,10}(低于|高于|超过|不足)[^，。；：]{0,10}$|被[^，。；：]{2,10}的(目标|敌人)[^，。；：会将则]{0,4}$|对[“"][^”"]{1,12}[”"][^，。；：]{0,3}(目标|敌人)[^，。；：]{0,4}$|[^，。；：]{0,8}(拥有|身带|带有|附有)[^，。；：]{0,14}$|(命中|攻击)[^，。；：]{0,4}(身中|带有|拥有|附有|处于|存在)[^，。；：]{0,16}$|(倒地|浮空|空中|起身|站立|下盘不稳)[^，。；：]{0,4}(目标|敌人)[^，。；：]{0,6}$)`)

// carrierRe 「给敌人添加“泽”：…」「添加3秒的“昏迷”状态」里的状态名：添加类
// 动词后面、带引号的名字。addVerbRe 同一批动词，用来把状态名之前的部分切出来。
var (
	carrierRe    = regexp.MustCompile(`(添加|获得|附加|赋予|施加|使其|令其|成为|陷入|造成)[^，。；“”"]{0,8}[“"]([^”"]{1,12})[”"]\s*(状态|效果)?\s*[：:]?[^，。；：]*$`)
	addVerbRe    = regexp.MustCompile(`添加|获得|附加|赋予|施加|使其|令其|成为|陷入|造成`)
	carrierDurRe = regexp.MustCompile(num + `\s*秒[^，。；“”"]{0,6}[“"]`)
	// carrierInRe 状态名就是控制词本身：前面是添加类动词加左引号（「添加3秒的“昏迷
	// 状态」）；carrierInAfterRe 词后面合上引号接「状态 / 效果」。
	carrierInRe      = regexp.MustCompile(`(添加|获得|附加|赋予|施加)[^，。；“”"]{0,8}[“"]$`)
	carrierInAfterRe = regexp.MustCompile(`^[”"]\s*(状态|效果)`)
)

// prefixOf 本行里这一分句之前、最近一个冒号前面的那段话（「破防成功时：」
// 的 破防成功时）。
func prefixOf(before string) string {
	colon := strings.LastIndexAny(before, "：:")
	if colon < 0 {
		return ""
	}
	head := before[:colon]
	return head[afterBoundary(head, strings.LastIndexAny(head, "。；;")):]
}

func carrierOf(before string) string {
	if m := carrierRe.FindStringSubmatch(before); m != nil {
		return m[2]
	}
	return ""
}

// timeCond 控制词所在分句里有没有「X时」引导的时间状语（「破除敌人招架时使其…」
// 「准备时目标反向击退」）。不算的：同时 / 暂时 / 时间 / 时长 一类的词，命中 / 击中
// 之时（那是命中本身，效果照常），「未招架时」（那是格挡那条全局规则）。
var (
	timeNotBefore = "同暂即实届此那这平小计限超适临定随不按何偶片霎顿立瞬刹少经过费耗延准及"
	timeNotAfter  = "间长限期"
	timeHitRe     = regexp.MustCompile(`命中|击中|打中|打到|中招`)
	unparriedTime = regexp.MustCompile(`(未招架|未被招架|未格挡|未及招架)(的)?(目标|敌人)?时`)
)

func timeCond(sentenceHead string) string {
	head := sentenceHead[afterBoundary(sentenceHead, strings.LastIndexAny(sentenceHead, "，。；")):]
	head = unparriedTime.ReplaceAllString(head, "")
	for i, r := range head {
		if r != '时' || i == 0 {
			continue
		}
		prev, _ := utf8.DecodeLastRuneInString(head[:i])
		next, _ := utf8.DecodeRuneInString(head[i+len("时"):])
		if strings.ContainsRune(timeNotBefore, prev) || strings.ContainsRune(timeNotAfter, next) ||
			timeHitRe.MatchString(head[:i]) {
			continue
		}
		return strings.TrimSpace(sentenceHead)
	}
	return ""
}

// condIfRe 控制词后面另起一个条件（冒号之后的「如果…」）。
var condIfRe = regexp.MustCompile(`^(如果|若|假如|一旦)`)

// clauseBefore sentenceHead 里、本分句（clauseL 是它的后缀）之前紧挨着的那个逗号分句
// （「破防成功时，使目标定身」的 破防成功时）。紧挨着的必须是逗号——句号 / 分号那头是上一句，
// 冒号归 prefixOf；超过 14 个字的不算（那是一句完整的话，不是状语）。
//
// 2026-12-14 订正：原先取的是 rest 里最后一个边界之后的部分，而 rest 就以那个边界收尾，取到的
// 恒为空串——这条规则从来没生效过，「破防成功时，使目标定身」的条件被逗号切丢，产物里成了
// 无条件生效的行（wuji_CS_jz_yxjf04：定身与击倒都开着）。
func clauseBefore(sentenceHead, clauseL string) string {
	if !strings.HasSuffix(sentenceHead, clauseL) {
		return ""
	}
	rest := strings.TrimSuffix(sentenceHead, clauseL)
	if !strings.HasSuffix(rest, "，") {
		return ""
	}
	prev := rest[:len(rest)-len("，")]
	prev = prev[afterBoundary(prev, strings.LastIndexAny(prev, "，。；：:")):] // 冒号前头是状态名 / 招式名，不是状语
	if utf8.RuneCountInString(prev) > 14 {
		return ""
	}
	return prev
}

// trailingTime 本分句以「…时 / …后 / …下」收尾且是日后的事（「被攻击时」）；收尾的
// 「暂时」「击中目标时」经 timeCond 的豁免放行。
func trailingTime(clauseL string) bool {
	if strings.HasSuffix(clauseL, "后") || strings.HasSuffix(clauseL, "下") {
		return true
	}
	return strings.HasSuffix(clauseL, "时") && timeCond(clauseL) != ""
}

// colonTail 控制词后面只隔一个短词（buff）就是冒号时，冒号到句读之间的那段话。
func colonTail(clauseR, right string) string {
	if len(clauseR) > 6 || !strings.HasPrefix(right, clauseR) {
		return ""
	}
	rest := strings.TrimLeft(right[len(clauseR):], "：:")
	if len(rest) == len(right[len(clauseR):]) {
		return ""
	}
	return strings.TrimSpace(rest[:firstIndexAny(rest, "。；")])
}

// condOf 条件原文（空 = 无条件）：先看本分句是不是在描述目标的状态或整句
// 是时间状语，再看句子里控制词之前的条件引导，最后看本行里「…：」的前缀
// （「给其添加“秉烛西窗”状态：」这种给状态起名的前缀只看添加之前的部分）。
// unparriedThen：控制词前紧挨着「未招架则」，字眼表里的 招架 不算条件。
func condOf(clauseL, clauseR, right, before, sentenceHead, carrier string, unparriedThen bool) string {
	if targetStateRe.MatchString(clauseR) {
		return strings.TrimSpace(clauseR)
	}
	if m := timeTailRe.FindStringSubmatch(clauseR); m != nil {
		return strings.TrimSpace(clauseL + m[1])
	}
	if head := timeCond(sentenceHead); head != "" {
		return head
	}
	// 「阵法开启时，敌方未格挡目标击倒」「破防成功时，使目标定身」：前一个逗号分句整个是时间状语
	// ——要以「时」收尾才算（「施展招式时将掷出一团火焰」「咆哮时撼天动地」是招式自己的形容，时 在
	// 句中，不是给下一分句设条件）。
	if prev := clauseBefore(sentenceHead, clauseL); prev != "" && strings.HasSuffix(prev, "时") && timeCond(prev) != "" {
		return prev
	}
	if condIfRe.MatchString(clauseR) {
		return strings.TrimSpace(clauseR) // 「使其昏迷：若目标…」
	}
	// 「添加点穴buff：如果对手使用架招」：控制词是状态名，条件写在冒号后面。
	if tail := colonTail(clauseR, right); tail != "" && (condIfRe.MatchString(tail) || timeCond(tail) != "") {
		return tail
	}
	if unparriedThen {
		return ""
	}
	if head := headCondRe.FindString(sentenceHead); head != "" {
		return head
	}
	prefix := prefixOf(before)
	if carrier != "" {
		if verbs := addVerbRe.FindAllStringIndex(prefix, -1); len(verbs) > 0 {
			prefix = prefix[:verbs[len(verbs)-1][0]]
		}
	}
	// 「并给未招架的敌人添加“溃败”状态：禁轻功」「招式命中敌人（无视招架）添加“寒来暑往”
	// 状态：定身」：未招架 / 无视招架说的是格挡那条全局规则，抹掉它再看剩下的字眼
	// （「招架成功后」的招架还在）。
	if prefix = parryNoteRe.ReplaceAllString(prefix, ""); prefix != "" && condMarkers.MatchString(prefix) {
		return prefix
	}
	return ""
}

// parryNoteRe 冒号前缀里可以抹掉的格挡字眼。
var parryNoteRe = regexp.MustCompile(`[（(]?(未招架|未被招架|未格挡|未及招架|无视招架|无视格挡)[）)]?`)

// classify 判 s[a:b] 这处控制词（词表里的一个词）是什么。
func (m *Matcher) classify(lead, s string, a, b int) Effect {
	word := s[a:b]
	left, right := s[:a], s[b:]
	e := Effect{Kind: m.kind[word], Word: word, Target: TargetVictim, Chance: 100}
	e.Clause = strings.TrimSpace(s[afterBoundary(left, strings.LastIndexAny(left, "，。；")) : b+firstIndexAny(right, "，。；")])

	// 括号里的是注释（「（招架则不会触发眩晕）」「（昏迷持续2秒）」）：不施加，
	// 只可能给同句在先的那处补时长。
	if unmatchedParens(s[:a]) > 0 {
		e.Why = "note"
		return e
	}

	// 「被击退击倒击飞时获得2层“金蝉脱壳”」：整句在说已被控制的人。
	if m.passiveRe.MatchString(e.Clause) {
		e.Why = "note"
		return e
	}

	cFrom := afterBoundary(left, strings.LastIndexAny(left, clauseBound))
	clauseL := left[cFrom:]
	clauseR := right[:firstIndexAny(right, "，。；：（）()")]
	segL := left[afterBoundary(left, strings.LastIndexAny(left, "，。；")):] // 自上一个逗号以来：并列的几个控制词共用前面的「无法被」
	before := lead + left[:len(left)-len(clauseL)]                        // 本行里这一分句之前的全部文字（含边界字符）
	prefix := prefixOf(before)
	// 载体状态名：多数在冒号前面（「添加“溃败”状态：禁轻功」），也有与控制词
	// 同分句的（「添加3秒的“昏迷”状态」）。head 是它所在的那段文字。
	carrier, head := carrierOf(before), before
	if carrier == "" {
		if carrierInRe.MatchString(clauseL) && carrierInAfterRe.MatchString(right) {
			carrier, head = word, clauseL
		}
	}

	unparriedThen := unparriedThenRe.MatchString(clauseL)
	// hitLead 「命中后则击退」「招式命中未招架目标则将其击倒」：则 字前面是命中本身。
	hitLead := strings.Contains(clauseL, "命中") || hitOnlyRe.MatchString(clauseL)
	selfSubject := (selfRe.MatchString(clauseL) || (negWordRe.MatchString(word) && selfCastRe.MatchString(clauseL))) &&
		!selfDirRe.MatchString(clauseL)
	selfTarget := selfSubject || selfAfterRe.MatchString(clauseR) || (head == before && carrier != "" && selfBuffRe.MatchString(prefix))

	// 免疫只管到控制词自己这一段（「免疫一次击飞、击倒」「对击飞免疫」）；
	// 别的分句里的「免疫伤害」不相干。
	if strings.Contains(segL, "免疫") || strings.HasPrefix(clauseR, "免疫") {
		e.Why = "immune"
		return e
	}
	cond := condOf(clauseL, clauseR, right, before, s[:a], carrierOf(before), unparriedThen)
	switch {
	case immuneRe.MatchString(clauseL) || m.immuneList.MatchString(segL):
		e.Why = "immune"
	case cleanseRe.MatchString(clauseL) || m.cleanseList.MatchString(lead+left):
		e.Why = "cleanse"
	case selfTarget:
		e.Target, e.Why = TargetSelf, "self"
	case clauseL == "被" && (strings.HasPrefix(clauseR, "的") || timeTailRe.MatchString(clauseR)):
		e.Why = "note" // 「被击退的敌人会被禁轻功」「被击退击倒击飞时」：在说已被控制的人
	case m.passiveOther(clauseL):
		e.Why = "cond:" + strings.TrimSpace(clauseL)
	case attribRe.MatchString(clauseR) || attribTargetRe.MatchString(clauseR):
		e.Why = "cond:" + strings.TrimSpace(clauseL+word+clauseR)
	case nthUseRe.MatchString(s):
		e.Why = "cond:" + nthUseRe.FindString(s)
	case delayInnerRe.MatchString(clauseL):
		e.Why = "cond:" + strings.TrimSpace(clauseL)
	case !unparriedThen && !hitLead && !delayTailRe.MatchString(clauseL) && !strings.HasSuffix(clauseL, "同时") &&
		(reactiveRe.MatchString(clauseL) || trailingTime(clauseL) || strings.Contains(clauseL, "则")):
		e.Why = "reactive" // 「…则造成击飞」：则 字前面是日后的事；「若目标未招架则击晕」不算
	case modifierRe.MatchString(s) || modifierLRe.MatchString(clauseL) || noteAfterRe.MatchString(clauseR):
		e.Why = "modifier"
	case clauseR == "效果" && !verbRe.MatchString(clauseL):
		e.Why = "modifier" // 「缴械效果」「击飞效果」：在提它
	case cond != "":
		e.Why = "cond:" + cond
	case consumingRe.MatchString(clauseL):
		e.Why = "cond:" + strings.TrimSpace(clauseL)
	}

	e.Unparried = unparriedAnyRe.MatchString(s)
	e.IgnoreParry = strings.Contains(s, "无视招架") || strings.Contains(s, "无视格挡")
	if hasAttacker(clauseL) {
		e.Target = TargetAttacker
	}
	e.State = carrier
	e.Chance = chanceOf(segL, prefix, clauseR)
	e.Beat = beatOf(e.Clause, s)
	e.DelayMS = seconds(delayTailRe.FindStringSubmatch(clauseL), 1)
	e.Dist = metersOf(clauseR)
	e.DurMS, e.Brief = m.durationOf(word, clauseL, clauseR, right, head, carrier != "")
	if e.Why == "" && (perUnitRe.MatchString(s) || (e.DurMS == 0 && !e.Brief && scaledRe.MatchString(s))) {
		e.Why = "scaled"
	}
	return e
}

var (
	chanceNumRe = regexp.MustCompile(`(\d+)\s*[%％]\s*(的)?\s*(几率|概率|机会)`)
	chanceAnyRe = regexp.MustCompile(`几率|概率|机会`)
)

// chanceOf 几率：给了百分比取数；提了没给数返回 -1；没提返回 100。
func chanceOf(segL, prefix, clauseR string) int {
	for _, text := range []string{segL, prefix, clauseR} {
		if m := chanceNumRe.FindStringSubmatch(text); m != nil {
			n, _ := strconv.Atoi(m[1])
			return n
		}
		if chanceAnyRe.MatchString(text) {
			return -1
		}
	}
	return 100
}

var (
	beatAllRe  = regexp.MustCompile(`每[一]?击|每一击|每击`)
	beatLastRe = regexp.MustCompile(`最后一?[击掌]|末[一]?击`)
	beatNthRe  = regexp.MustCompile(`第([一二三四五六七八九十\d]+)[击掌]`)
)

// beatOf 生效拍：本分句点明的优先，其次整句里的（「每击造成伤害并定身」）。
func beatOf(clause, s string) string {
	for _, text := range []string{clause, s} {
		if beatLastRe.MatchString(text) {
			return BeatLast
		}
		if m := beatNthRe.FindStringSubmatch(text); m != nil {
			return strconv.Itoa(countOf(m[1]))
		}
		if beatAllRe.MatchString(text) {
			return BeatAll
		}
	}
	return ""
}

// countOf 「3」「一」「十二」→ 整数（招式没有上百击的）。
func countOf(s string) int {
	if n, err := strconv.Atoi(s); err == nil {
		return n
	}
	digits := map[rune]int{'一': 1, '二': 2, '两': 2, '三': 3, '四': 4, '五': 5, '六': 6, '七': 7, '八': 8, '九': 9}
	total, digit := 0, 0
	for _, r := range s {
		if r == '十' {
			total += max(digit, 1) * 10
			digit = 0
			continue
		}
		digit = digits[r]
	}
	return total + digit
}

var (
	durRightRe = regexp.MustCompile(`^[^，。；：N]{0,8}?` + any + `\s*(?:秒|S\b|s\b)`)
	durKeepRe  = regexp.MustCompile(`^[^，。；：]{0,8}?，?\s*持续\s*` + any + `\s*秒`)
	durLeftRe  = regexp.MustCompile(any + `\s*秒((内|的|间)?[^，。；：]{0,3})$`)
	parenDurRe = regexp.MustCompile(`[（(]([^（）()]{0,30}` + any + `\s*秒[）)])`)
	// parenOnlyDurRe 词后面（至多隔几个字）的括号里只有一个时长（「击晕未招架目标（3秒）」）。
	parenOnlyDurRe = regexp.MustCompile(`^[^，。；：（()]{0,8}[（(]\s*` + num + `\s*(?:秒|s|S)\s*[）)]`)
	briefLeft      = regexp.MustCompile(`(短暂|数秒)[^，。；：]{0,3}$`)
	briefRight     = regexp.MustCompile(`^(短暂|数秒)`)
	matchDist      = regexp.MustCompile(`^[^，。；：N]{0,5}?` + num + `\s*米`)
)

// durationOf 描述写明的时长（毫秒；0 = 没写）。依次看：控制词后面紧挨着的
// 「N秒」、到下一个冒号 / 句读为止的「持续N秒」、前面的「N秒内」（「2秒后」
// 是延迟不算）、括号里点着同类控制词的复述（「（昏迷持续2秒）」）、状态名
// 之前的「施加20秒“困龙”状态」。「持续N秒」只认紧跟控制词的：隔了别的效果
// （「击飞敌人并给其添加“易伤”效果（持续10秒）」）是别人的时长。
func (m *Matcher) durationOf(word, clauseL, clauseR, right, head string, hasCarrier bool) (int, bool) {
	if m := durRightRe.FindStringSubmatch(clauseR); m != nil {
		return seconds(m, 1), false
	}
	if m := durKeepRe.FindStringSubmatch(right); m != nil {
		return seconds(m, 1), false
	}
	if m := durLeftRe.FindStringSubmatch(clauseL); m != nil && !strings.HasPrefix(m[2], "后") {
		return seconds(m, 1), false
	}
	if m := parenOnlyDurRe.FindStringSubmatch(right); m != nil {
		return seconds(m, 1), false
	}
	if p := parenDurRe.FindStringSubmatch(right[:firstIndexAny(right, "。；：")]); p != nil && m.sameKindIn(p[1], m.kind[word]) {
		return seconds(p, 2), false
	}
	if hasCarrier {
		if m := carrierDurRe.FindStringSubmatch(head); m != nil {
			return seconds(m, 1), false
		}
	}
	return 0, briefLeft.MatchString(clauseL) || briefRight.MatchString(clauseR)
}

// sameKindIn text 里有没有 kind 这一类的控制词。
func (m *Matcher) sameKindIn(text, kind string) bool {
	for w, k := range m.kind {
		if k == kind && strings.Contains(text, w) {
			return true
		}
	}
	return false
}

// metersOf 「击退目标3米」；「周围3米范围内」「垂直向上击飞周围8米的玩家」「拉扯影响范围20米」
// 的米是作用范围，不算。「牵引至周围5米区域内」的算是落点。
func metersOf(clauseR string) float64 {
	m := matchDist.FindStringSubmatch(clauseR)
	if m == nil {
		return 0
	}
	rest := clauseR[len(m[0]):]
	if strings.Contains(m[0], "范围") || strings.HasPrefix(rest, "范围") || strings.HasPrefix(rest, "内") ||
		strings.Contains(m[0], "周围") && !strings.HasPrefix(rest, "区域") {
		return 0
	}
	f, _ := strconv.ParseFloat(m[1], 64)
	return f
}

// seconds 「2」「2.5」「三」→ 毫秒。
func seconds(m []string, i int) int {
	if len(m) <= i {
		return 0
	}
	if f, err := strconv.ParseFloat(m[i], 64); err == nil {
		return int(f*1000 + 0.5)
	}
	digits := map[rune]float64{'一': 1, '二': 2, '两': 2, '三': 3, '四': 4, '五': 5, '六': 6, '七': 7, '八': 8, '九': 9, '半': 0.5}
	total, digit := 0.0, 0.0
	for _, r := range m[i] {
		if r == '十' {
			total += max(digit, 1) * 10
			digit = 0
			continue
		}
		digit = digits[r]
	}
	return int((total+digit)*1000 + 0.5)
}

func hasAttacker(clauseL string) bool {
	return strings.Contains(clauseL, "攻击者") || strings.Contains(clauseL, "攻击自己") ||
		strings.Contains(clauseL, "来敌") || strings.Contains(clauseL, "触发者")
}

// passiveOther 分句以 被 起头而 被 字后面不是控制词：「被定入骨针玩家定身」；
// 「将被定身」「被击退的敌人」的 被 字后面就是控制词，不在此列。
func (m *Matcher) passiveOther(clauseL string) bool {
	rest := strings.TrimPrefix(clauseL, "被")
	return rest != clauseL && !m.startsWithWord(rest)
}

func (m *Matcher) startsWithWord(s string) bool {
	loc := m.words.FindStringIndex(s)
	return loc != nil && loc[0] == 0
}

// unmatchedParens s 里没合上的左括号数。
func unmatchedParens(s string) int {
	return strings.Count(s, "（") + strings.Count(s, "(") - strings.Count(s, "）") - strings.Count(s, ")")
}

// firstIndexAny 字节下标；没有时返回串长。
func firstIndexAny(s, chars string) int {
	if i := strings.IndexAny(s, chars); i >= 0 {
		return i
	}
	return len(s)
}

// afterBoundary s 里 i 处那个边界字符之后的位置（i < 0 = 没有边界，从头算）。
func afterBoundary(s string, i int) int {
	if i < 0 || i >= len(s) {
		return 0
	}
	_, size := utf8.DecodeRuneInString(s[i:])
	return i + size
}
