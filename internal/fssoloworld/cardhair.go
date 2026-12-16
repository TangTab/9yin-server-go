package fssoloworld

// cardhair.go 风物志里「与服饰分开的头发」＝图纸（用户 2026-12-11 口径）：
//
// 服饰类风物志有两种。头发和整套服饰在一起的（card.ini 模型串自带 Hat）——穿卡就带出来
// （装饰层，card.go / entergen/cosmetic.go）。分开的（头单独配在 ini/ui/attire/
// card_head.ini）——头发不走卡（用户同日裁决「自动带头收掉」：装饰层不再带它），是以图纸
// 另给的：官服礼盒说明「右键点击打开可获得风物志"XX"1张及对应性别的换装图纸1张」、图纸
// 说明「购买风物志"XX"即可获得」。图纸＝梳妆阁的换装图纸（share/item/tool_item.ini 的
// Tab_b_* 男 / Tab_g_* 女、ItemType 601 帽位；internal/attire）。
//
// 卡 → 图纸在数据里没有直连字段（图纸节不带 CardID；huanpi_suits / attire_item 只管
// 套装），按 cardHairBlueprints 对（用户 2026-12-11 裁决「都发」「按卡名补」「一张就一张」）：
//
//	精确  头表里这张卡在该性别下的 Hat 模型 ＝ 图纸外观包里该性别的模型；
//	变体  与精确那张同目录、文件名只差一个「_数字」尾巴的别的模型（断夜捻金服「有斗笠 / 无斗笠」）；
//	点名  图纸说明写着「购买风物志X…获得」——X＝这张卡的名字（cardHairNameGroups：卡名先认，
//	      卡名没被点到才认卡牌道具名；各再去掉「（30天）」「(限时）」这类时限尾巴），引号可有可无
//	      （「购买风物志湛影瑶光衫可获得此图纸」）；有精确那张时，模型是头表里别的卡的头的那些
//	      不算（同名的易色版卡不因说明点了名就多拿一张原版的头）；
//	张数  卡牌道具是开某个礼盒得的，礼盒说明点了这张卡的名并写了「换装图纸 N 张」→ 多于 N 张
//	      的只发前 N 张（蛟鳞衣的卡牌道具同装在写 2 张的 box_card_004 与写 1 张的 box_card_070
//	      里；女号加上「女性玩家可额外多获得」的那几张——赤情魔焰衫 box_card_256）；不足 N 张时
//	      用说明写「风物志“X”配套头饰」的（与清单里某张同模型的绑定版）补足（蝶恋衣礼盒
//	      box_card_4005）。不是开礼盒得的（GM 发放 / 邮件附件 / 商店 / 任务奖励…）没有礼盒可对，
//	      发整单。
//
// 没有精确那张的卡（限时版 / 易色版没在头表里单配头、头发和服饰在一起的卡）按卡名补：点名那
// 一路照发（蛟鳞衣（30天）的图纸说明写的是「蛟鳞衣」；蓝雪雅仙 / 虎头衣（30天）靠道具名才
// 找得到）。
//
// 同一个模型只发 ConfigID 最小的一张（「配套头饰」的绑定版只在补张数时才发）。说明里不带
// 「购买」的不算：「风物志“X”易色为某色后可在神秘裁缝处领取」是易色后才领的（金蛇衣 /
// 羽仙裳 / 逐月销金袍 / 蓝仙翁…各 4 张）。字表的键不分大小写（desc_Tab_b_head_073_b_0 与
// desc_tab_b_head_079_b_0 两种写法都有，按键小写查）。单看「同目录」不行：只差「_数字」才算
// 变体（赤情魔焰衫女号的 179a_b 不是变体，是点名点到的）。
//
// 礼盒说明没有直连字段（道具行不带说明键），客户端按 desc_<箱号>、desc_<箱号>_1、_2… 逐行读
// 字表（风物志礼包第一行是「装有丰厚道具的礼包」，张数写在 _1 那行）。写法有十来种：
// 「风物志“X”1张及对应性别的…换装图纸N张」「衣服类风物志“X”卡牌1张、对应性别的无限次使用
// 换装图纸N张和绑定染色剂1个」「内含X风物志*1及对应性别的换装图纸*2」——按句读拆开，句里
// 引号中的每个名字都记（第二个名字前面没有「风物志」三字：「风物志“霜雪骓”1张、“蛟鳞衣”
// 1张及…换装图纸1张」），没点名的整句留着、查的时候按卡名是不是句里的 substring 认（「、」
// 不断句：一句里列了几张卡时，张数对句里点到的每个名字都算——坐骑 / 兵器卡没有图纸，不受
// 影响）。
//
// 发放：卡牌道具进背包的两个漏斗（grantItemUnits——开箱拾取 / 商店 / 任务奖励 / 触发器 /
// Lua；grantBagItemTraits——GM 发放 / 邮件附件 / 掉落）都跟着把这张卡在这个号性别下的图纸
// 发进背包，数量同卡；开礼盒的两条路（逐格拾取 / 关箱结算、整单直接入包）把礼盒号带进来按
// 张数发。条件开包脚本（item/box/<箱号>）那条路不带礼盒号：脚本根里发卡牌道具的 14 份脚本
// 箱，说明都没写图纸张数。某张放不下只留痕（卡照发）。这里发的是背包里的图纸道具——要在
// 梳妆阁里用得先收藏（右键＝C2S 685 / msg31 记账，attirecollect.go；2026-12-16 起不再全解锁）。
// GM：gm card give / gm item 回执带图纸（整单）；gm card hair 只发图纸。

import (
	"bytes"
	"fmt"
	"net"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/lizhanyin/9yin-server-go/internal/attire"
	"github.com/lizhanyin/9yin-server-go/internal/carddata"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/equipdata"
	"github.com/lizhanyin/9yin-server-go/internal/itemdata"
	"github.com/lizhanyin/9yin-server-go/internal/mpq/res"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
	"github.com/lizhanyin/9yin-server-go/internal/sharedata"
)

// cardHairModel 模型串归一：首尾空白、大小写、斜杠方向。
func cardHairModel(model string) string {
	return strings.ToLower(strings.ReplaceAll(strings.TrimSpace(model), "/", "\\"))
}

// cardHairLookModel 外观包里这个性别自己那一列的模型（归一后；不借另一性别回落的模型）。
func cardHairLookModel(look equipdata.Look, sex int) string {
	if sex == attire.SexFemale {
		return cardHairModel(look.FemaleModel)
	}
	return cardHairModel(look.MaleModel)
}

// cardHairMatch 模型对的本体（精确那张）：头表里这张卡在这个性别下的 Hat 模型 ＝ 图纸外观包
// 里该性别的模型。只认帽位图纸（ItemType 601）；同模型多张取 ConfigID 最小的（与传入顺序
// 无关）。目录缺 / 没有单配的头 / 候选里没有同模型的都 ok=false。
func cardHairMatch(cards *carddata.Catalog, blueprints []attire.Blueprint, lookOf func(int) (equipdata.Look, bool), cardID int32, sex int) (attire.Blueprint, bool) {
	if cards == nil {
		return attire.Blueprint{}, false
	}
	sex = carddata.Sex(sex)
	head := cardHairModel(cards.Head(cardID, sex))
	if head == "" {
		return attire.Blueprint{}, false
	}
	var best attire.Blueprint
	found := false
	for _, bp := range blueprints {
		if bp.Slot != attire.SlotHat {
			continue
		}
		look, ok := lookOf(bp.ArtPack)
		if !ok {
			continue
		}
		if cardHairLookModel(look, sex) == head && (!found || bp.ConfigID < best.ConfigID) {
			best, found = bp, true
		}
	}
	return best, found
}

// cardHairVariantNum 模型文件名尾巴的「_数字」。
var cardHairVariantNum = regexp.MustCompile(`_\d+$`)

// cardHairClaimedHeads 头表里所有卡在该性别下的头模型（归一后）：模型在这张表里的图纸是别的卡的
// 精确那张，不因说明点了名就跟到这张卡上。
func cardHairClaimedHeads(cards *carddata.Catalog, sex int) map[string]bool {
	claimed := map[string]bool{}
	if cards == nil {
		return claimed
	}
	for _, id := range cards.IDs() {
		if head := cardHairModel(cards.Head(id, sex)); head != "" {
			claimed[head] = true
		}
	}
	return claimed
}

// cardHairSplit 归一后的模型 →（目录, 文件名）。
func cardHairSplit(model string) (dir, file string) {
	if at := strings.LastIndexByte(model, '\\'); at >= 0 {
		return model[:at], model[at+1:]
	}
	return "", model
}

// ---- 名字 ----

// cardHairTimedRe 卡名 / 道具名尾巴上的时限：「（30天）」「(限时）」「（7天）」（括号中英混写）。
var cardHairTimedRe = regexp.MustCompile(`[（(]\s*(?:限时|永久|\d+\s*(?:天|日|小时|个月|年))\s*[）)]\s*$`)

// cardHairNames 几个名字与各自去掉时限尾巴的本来名字（保序去重）。
func cardHairNames(names ...string) []string {
	var out []string
	for _, name := range names {
		for _, one := range []string{name, cardHairTimedRe.ReplaceAllString(name, "")} {
			if one = strings.TrimSpace(one); one != "" && !slices.Contains(out, one) {
				out = append(out, one)
			}
		}
	}
	return out
}

// cardHairNameGroups 这张卡在文案里可能被叫的名字，分两组（各组内再去掉时限尾巴）：card.ini 的
// 卡名一组；卡牌道具名一组（目录里这张卡的主道具，加这次发进包的那个——item 空＝不是按道具
// 发的）。图纸说明点名时卡名组先认，卡名没被点到才认道具名组：卡名与道具名指向两套衣服的
// 只有几张 1 天卡（922 / 923 / 925——道具名写串了，模型跟卡名走）。礼盒说明点名两组都认。
func (s *Server) cardHairNameGroups(card carddata.Card, item string) [][]string {
	items := s.itemCatalogOf()
	byItem := []string{}
	if main, ok := s.cardCatalogOf().ItemOfCard(card.ID); ok {
		byItem = append(byItem, cardHairItemName(items, main))
	}
	byItem = append(byItem, cardHairItemName(items, item))
	return [][]string{cardHairNames(card.Name), cardHairNames(byItem...)}
}

// cardHairItemName 物品目录里这一行的显示名（目录缺 / 没有这一行给空）。
func cardHairItemName(items *itemdata.Catalog, configID string) string {
	if configID == "" {
		return ""
	}
	entry, _ := items.Lookup(configID)
	return entry.Name
}

// ---- 说明字表里的链接（按图纸目录缓存）----

// cardHairBoxLine 礼盒说明的一句里「点名了哪张风物志、换装图纸几张」。点了名的 name 有值（句里
// 每个引号里的名字都算——「风物志“霜雪骓”1张、“蛟鳞衣”1张及…换装图纸1张」）；没点名、把卡名
// 写在「风物志」前面的（「内含蝶恋衣风物志*1及…换装图纸*2」）记整句 bare，查的时候按卡名是不是
// 句里的 substring 认。extra 是女号另外多得的张数（「(女性玩家可额外多获得1张换装图纸)」）。
type cardHairBoxLine struct {
	name  string
	bare  string
	count int
	extra int
}

// cardHairLinks 说明字表扫一遍得到的链接：图纸说明点了哪张风物志的名（购买 / 配套头饰）、
// 礼盒说明点名了谁、图纸几张。
type cardHairLinks struct {
	named map[string]map[string]bool   // 风物志名 → 说明写「购买风物志X…获得」的图纸 ConfigID 集（男女都收）
	twins map[string]map[string]bool   // 风物志名 → 说明写「风物志“X”配套头饰」的图纸 ConfigID 集
	boxes map[string][]cardHairBoxLine // 说明键（小写）→ 这条说明里的「点名 × 张数」
}

// cardHairNoLinks 没有图纸目录 / 字表时用的空链接。
var cardHairNoLinks = &cardHairLinks{
	named: map[string]map[string]bool{},
	twins: map[string]map[string]bool{},
	boxes: map[string][]cardHairBoxLine{},
}

var (
	cardHairLinksMu  sync.Mutex
	cardHairLinksFor *attire.Catalog // 这份链接是按哪个图纸目录算的
	cardHairLinksCur *cardHairLinks
)

// cardHairNamedLinkRe 图纸说明里的「购买风物志“X”…获得」（引号可有可无；「即可获得」「可获得」
// 同算）——带「购买」的才是随礼盒给的；「风物志“X”易色后…领取」不算。
var cardHairNamedLinkRe = regexp.MustCompile(`购买风物志\s*(?:[“"]([^”"]+)[”"]|([^\s“”"，。；、]+?))\s*(?:即可|可)?获得`)

// cardHairTwinLinkRe 图纸说明里的「风物志“X”配套头饰」：与精确那张同模型的绑定版。
var cardHairTwinLinkRe = regexp.MustCompile(`风物志\s*(?:[“"]([^”"]+)[”"]|([^\s“”"，。；、]+?))\s*配套头饰`)

// cardHairNamedFiles 说明字表（先到的根里先到的表胜出；键不分大小写）。
var cardHairNamedFiles = []string{"desc.idres", "desc2.idres", "desc3.idres"}

// cardHairLinks 说明字表里的链接。按图纸目录缓存（目录重装就重算；registerAttire 启动时预热，
// 第一次发卡牌道具不再现扫）；没有图纸目录 / 字表给空的。
func (s *Server) cardHairLinks() *cardHairLinks {
	catalog := s.attireCatalogOf()
	if catalog == nil {
		return cardHairNoLinks
	}
	cardHairLinksMu.Lock()
	defer cardHairLinksMu.Unlock()
	if cardHairLinksFor == catalog {
		return cardHairLinksCur
	}
	cardHairLinksFor, cardHairLinksCur = catalog, cardHairLinksOf(catalog)
	return cardHairLinksCur
}

// namedOf 这些名字被哪些图纸「购买」点名（图纸 ConfigID 集）。
func (l *cardHairLinks) namedOf(names []string) map[string]bool {
	return l.union(l.named, names)
}

// twinsOf 这些名字的「配套头饰」图纸（图纸 ConfigID 集）。
func (l *cardHairLinks) twinsOf(names []string) map[string]bool {
	return l.union(l.twins, names)
}

func (l *cardHairLinks) union(table map[string]map[string]bool, names []string) map[string]bool {
	out := map[string]bool{}
	for _, name := range names {
		for id := range table[name] {
			out[id] = true
		}
	}
	return out
}

// boxCount 礼盒 box 的说明里点名了这些名字之一的那句「换装图纸 N 张」（sex 是女号时加上女号
// 另外多得的张数；没有给 0）。说明键按 desc_<箱号>、_0、_1…_9 依次找（客户端逐行读），同一
// 箱号先到的行胜出；箱子号大小写不敏感。
func (l *cardHairLinks) boxCount(box string, names []string, sex int) int {
	if box == "" {
		return 0
	}
	key := "desc_" + strings.ToLower(strings.TrimSpace(box))
	for _, suffix := range [...]string{"", "_0", "_1", "_2", "_3", "_4", "_5", "_6", "_7", "_8", "_9"} {
		for _, line := range l.boxes[key+suffix] {
			for _, name := range names {
				if line.name == name || (line.bare != "" && strings.Contains(line.bare, name)) {
					if sex == carddata.SexFemale {
						return line.count + line.extra
					}
					return line.count
				}
			}
		}
	}
	return 0
}

// cardHairScanner 一张字表扫一遍：图纸说明（键 desc_<ConfigID>_0，只留用得上的条目，同
// botIDresSubset）与礼盒说明（文本带「换装图纸 N 张」的）都收；键不分大小写，首见胜出。
type cardHairScanner struct {
	want, seen map[string]bool
	byLower    map[string]string // ConfigID 小写 → 原样
	links      *cardHairLinks
}

// cardHairLinksOf 扫说明字表建链接：先到的、带 desc.idres 的数据根胜出。
func cardHairLinksOf(catalog *attire.Catalog) *cardHairLinks {
	links := &cardHairLinks{
		named: map[string]map[string]bool{},
		twins: map[string]map[string]bool{},
		boxes: map[string][]cardHairBoxLine{},
	}
	sc := &cardHairScanner{want: map[string]bool{}, seen: map[string]bool{}, byLower: map[string]string{}, links: links}
	for _, sex := range []int{attire.SexMale, attire.SexFemale} {
		for _, bp := range catalog.ForSex(sex) {
			if bp.Slot == attire.SlotHat {
				lower := strings.ToLower(bp.ConfigID)
				sc.want["desc_"+lower+"_0"], sc.byLower[lower] = true, bp.ConfigID
			}
		}
	}
	for _, root := range skillDataRoots() {
		if root == "" {
			continue
		}
		dir := filepath.Join(root, "text", "chineses")
		if _, err := res.Stat(filepath.Join(dir, cardHairNamedFiles[0])); err != nil {
			continue
		}
		for _, name := range cardHairNamedFiles {
			sc.file(filepath.Join(dir, name))
		}
		return links
	}
	return links
}

// file 扫一张字表（读不到 / 解不动当没有）。
func (sc *cardHairScanner) file(path string) {
	data, err := sharedata.ReadTextFile(path)
	if err != nil {
		return
	}
	for len(data) > 0 {
		end := bytes.IndexByte(data, '\n')
		var line []byte
		if end < 0 {
			line, data = data, nil
		} else {
			line, data = data[:end], data[end+1:]
		}
		line = bytes.TrimSpace(bytes.TrimSuffix(line, []byte("\r")))
		if len(line) == 0 || line[0] == ';' || bytes.HasPrefix(line, []byte("//")) {
			continue
		}
		eq := bytes.IndexByte(line, '=')
		if eq <= 0 {
			continue
		}
		key := strings.ToLower(string(bytes.TrimSpace(line[:eq])))
		if sc.seen[key] {
			continue
		}
		sc.seen[key] = true
		text := string(bytes.TrimSpace(line[eq+1:]))
		if sc.want[key] {
			id := sc.byLower[strings.TrimSuffix(strings.TrimPrefix(key, "desc_"), "_0")]
			sc.add(sc.links.named, cardHairNamedLinkRe, text, id)
			sc.add(sc.links.twins, cardHairTwinLinkRe, text, id)
		}
		if strings.Contains(text, "换装图纸") {
			sc.links.boxes[key] = cardHairBoxLinesOf(text)
		}
	}
}

// add 说明 text 按 re 点到的风物志名 → 图纸 ConfigID（引号里 / 外两个捕获组二选一）。
func (sc *cardHairScanner) add(table map[string]map[string]bool, re *regexp.Regexp, text, id string) {
	for _, m := range re.FindAllStringSubmatch(text, -1) {
		name := m[1]
		if name == "" {
			name = m[2]
		}
		if table[name] == nil {
			table[name] = map[string]bool{}
		}
		table[name][id] = true
	}
}

var (
	cardHairTagRe       = regexp.MustCompile(`<[^>]*>`)                           // 说明里的 <font color=…> 一类标签
	cardHairBoxClauseRe = regexp.MustCompile(`[。；，,]`)                            // 礼盒说明的句读
	cardHairBoxQuotedRe = regexp.MustCompile(`[“"]([^”"]+)[”"]`)                  // 句里引号中的名字
	cardHairBoxCountRe  = regexp.MustCompile(`换装图纸\s*(?:[*×]\s*(\d+)|(\d+)\s*张)`) // 「换装图纸N张」「换装图纸*N」（两个捕获组合起来是数字）
	cardHairBoxExtraRe  = regexp.MustCompile(`[（(]\s*女性玩家可额外多获得\s*(\d+)\s*张换装图纸`) // 女号另外多得的张数
)

// cardHairBoxLinesOf 一条礼盒说明 →「点名 × 张数」：去掉标签、按句读拆开（「、」不断句——
// 「风物志“霜雪骓”1张、“蛟鳞衣”1张及…换装图纸1张」是一句）；写了张数的句子里引号中的每个
// 名字各记一行，没点名的把整句记成 bare（查的时候按 substring 认）。说明里写了女号另外多得
// 几张的，记在每一行上。
func cardHairBoxLinesOf(text string) []cardHairBoxLine {
	plain := cardHairTagRe.ReplaceAllString(text, "")
	var lines []cardHairBoxLine
	extra := 0
	if m := cardHairBoxExtraRe.FindStringSubmatch(plain); m != nil {
		extra, _ = strconv.Atoi(m[1])
	}
	for _, clause := range cardHairBoxClauseRe.Split(plain, -1) {
		var names []string
		for _, m := range cardHairBoxQuotedRe.FindAllStringSubmatch(clause, -1) {
			if !slices.Contains(names, m[1]) {
				names = append(names, m[1])
			}
		}
		count := cardHairBoxCountRe.FindStringSubmatch(clause)
		if count == nil {
			continue
		}
		n, _ := strconv.Atoi(count[1] + count[2])
		if len(names) == 0 {
			lines = append(lines, cardHairBoxLine{bare: strings.TrimSpace(clause), count: n, extra: extra})
			continue
		}
		for _, name := range names {
			lines = append(lines, cardHairBoxLine{name: name, count: n, extra: extra})
		}
	}
	return lines
}

// ---- 卡 → 图纸 ----

// cardHairBlueprints 卡 cardID 在 sex 下要跟着发的头发图纸（第一张是精确那张，其余 ConfigID
// 升序；没有给 nil）——官服礼盒说明「风物志“X”1张及对应性别的换装图纸N张」里的那几张：
//
//	精确  头表里这张卡在该性别下的 Hat 模型 ＝ 图纸外观包里该性别的模型（cardHairMatch）；
//	变体  与精确那张同目录、文件名只差一个「_数字」尾巴的别的模型；
//	点名  图纸说明写着「购买风物志X…获得」，X＝这张卡的名字（cardHairNameGroups：卡名组先认，
//	      卡名没被点到才认道具名组）；
//	张数  box 非空时按这个礼盒说明里写的张数（女号加「女性玩家可额外多获得」的那几张）：多于
//	      N 张只发前 N 张，不足 N 张用「配套头饰」补。
//
// item 是这次发进包的卡牌道具（取名用，空＝只按卡名与主道具名）；box 是它出自的礼盒（空＝
// 不是开礼盒得的，发整单）。没有精确那张的卡只有点名那一路（按卡名补）；有精确那张时，
// 点了名但模型是别的卡的头的图纸不算。同一个模型只发 ConfigID 最小的一张。
func (s *Server) cardHairBlueprints(cardID int32, sex int, item, box string) []attire.Blueprint {
	cards, catalog := s.cardCatalogOf(), s.attireCatalogOf()
	if cards == nil || catalog == nil {
		return nil
	}
	card, known := cards.Get(cardID)
	if !known {
		return nil
	}
	sex = carddata.Sex(sex)
	looks := s.equipCatalogOf()
	ordered := slices.Clone(catalog.ForSex(sex))
	slices.SortFunc(ordered, func(a, b attire.Blueprint) int { return strings.Compare(a.ConfigID, b.ConfigID) })
	// 只认帽位图纸：点了名 / 撞上变体模型的衣位图纸（Tab_b_cloth_*）不算。
	ordered = slices.DeleteFunc(ordered, func(bp attire.Blueprint) bool { return bp.Slot != attire.SlotHat })
	groups := s.cardHairNameGroups(card, item)
	links := s.cardHairLinks()
	named, twins := links.namedOf(groups[0]), links.twinsOf(groups[0])
	if len(named) == 0 {
		named, twins = links.namedOf(groups[1]), links.twinsOf(groups[1])
	}
	names := slices.Concat(groups...)
	primary, has := cardHairMatch(cards, ordered, looks.Look, cardID, sex)
	if !has && len(named) == 0 {
		return nil
	}
	var out []attire.Blueprint
	picked, dir, stem := map[string]bool{}, "", ""
	if has {
		out = append(out, primary)
		if look, ok := looks.Look(primary.ArtPack); ok {
			if model := cardHairLookModel(look, sex); model != "" {
				picked[model] = true
				dir, stem = cardHairSplit(model)
			}
		}
	}
	claimed := cardHairClaimedHeads(cards, sex)
	for _, bp := range ordered {
		if has && bp.ConfigID == primary.ConfigID {
			continue
		}
		look, ok := looks.Look(bp.ArtPack)
		if !ok {
			continue
		}
		model := cardHairLookModel(look, sex)
		if model == "" || picked[model] {
			continue // 同模型已有更小号的那张
		}
		d, file := cardHairSplit(model)
		variant := has && d == dir && cardHairVariantNum.ReplaceAllString(file, "") == stem
		if !variant && !named[bp.ConfigID] {
			continue
		}
		if !variant && has && claimed[model] {
			continue // 点名的那张是别的卡的头：自己有精确那张，就不跟着多拿
		}
		picked[model] = true
		out = append(out, bp)
	}
	if n := links.boxCount(box, names, sex); n > 0 {
		if len(out) > n {
			return out[:n]
		}
		// 不足 N 张：说明写「配套头饰」的（与清单里某张同模型的绑定版）补足。
		for _, bp := range ordered {
			if len(out) >= n {
				break
			}
			if twins[bp.ConfigID] && !slices.ContainsFunc(out, func(got attire.Blueprint) bool { return got.ConfigID == bp.ConfigID }) {
				out = append(out, bp)
			}
		}
	}
	return out
}

// ---- 跟着发 ----

// cardItemOf 物品是不是卡牌目录里的卡牌道具；是给卡号。卡牌目录缺 / 不是给 false。
func (s *Server) cardItemOf(configID string) (int32, bool) {
	cards := s.cardCatalogOf()
	if cards == nil {
		return 0, false
	}
	return cards.CardOfItem(configID)
}

// grantCardHair 服饰卡牌道具进包后跟着发它的头发图纸：configID 是卡牌道具、这张卡在这个号
// 的性别下有对上的图纸 → 每张都按卡的数量 amount 发进背包（grantItemUnits 同款叠堆 / 开行，
// 每条变化的行交给调用方的 sink）。box 是这张卡出自的礼盒（空＝不是开礼盒得的）：礼盒说明
// 写了几张就发几张。不是卡牌道具 / 没有对上的图纸 / 图纸目录缺 → 什么都不做；某张放不下只
// 留痕，卡和其余图纸不受影响。图纸自己不是卡牌道具，递归到这里就停。
func (s *Server) grantCardHair(pl *Player, configID string, amount int, box string, sink func(rolestate.BagItem, string)) {
	id, ok := s.cardItemOf(configID)
	if !ok || amount <= 0 {
		return
	}
	for _, bp := range s.cardHairBlueprints(id, pl.roleState.Sex, configID, box) {
		if !s.grantItemUnits(pl, bp.ConfigID, amount, "card hair", sink) {
			s.trace("card hair: 卡 %d 的头发图纸 %s 入包失败（背包满 / 物品目录缺这一行）client=%d", id, bp.ConfigID, pl.Conn1)
			continue
		}
		if pl.State == PlOnline {
			s.trace("card hair: 卡牌道具 %s → 卡 %d 的头发图纸 %s x%d client=%d", configID, id, bp.ConfigID, amount, pl.Conn1)
		}
	}
}

// grantCardHairFrames grantBagItemTraits 漏斗用的 sink：图纸的行帧（编码失败只留痕）。这条
// 漏斗没有礼盒可对（GM 发放 / 邮件附件 / 掉落），发整单。
func (s *Server) grantCardHairFrames(pl *Player, configID string, amount int) [][]byte {
	var frames [][]byte
	s.grantCardHair(pl, configID, amount, "", func(row rolestate.BagItem, _ string) {
		push, err := entergen.BagItemPushFrames(row)
		if err != nil {
			s.trace("card hair: 图纸 %s 行帧编码失败 client=%d: %v", row.ConfigID, pl.Conn1, err)
			return
		}
		frames = append(frames, push...)
	})
	return frames
}

// ---- 回执 ----

// cardHairWatch 回执用（gm card give / gm item / gm card hair）：发之前记下这张卡牌道具要
// 跟着的图纸与背包里它们已有的行，发之后 report 逐张报「进了哪一行、几件 / 没发进去」。
type cardHairWatch struct {
	bps    []attire.Blueprint
	before map[int64]int // 这些图纸已有的行：行序号 → 件数
}

// watchCardHairItem 同 watchCardHair，按物品 ConfigID 认卡（gm item 用）；不是卡牌道具给 nil。
func (s *Server) watchCardHairItem(pl *Player, configID string) *cardHairWatch {
	id, ok := s.cardItemOf(configID)
	if !ok {
		return nil
	}
	return s.watchCardHairItemOf(pl, id, configID)
}

// watchCardHair 发之前调（GM 发放不是开礼盒，图纸按整单跟）。不是服饰卡牌道具 / 这张卡没有要跟
// 的图纸 → nil（suffix 给空串）。
func (s *Server) watchCardHair(pl *Player, cardID int32) *cardHairWatch {
	return s.watchCardHairItemOf(pl, cardID, "")
}

func (s *Server) watchCardHairItemOf(pl *Player, cardID int32, item string) *cardHairWatch {
	bps := s.cardHairBlueprints(cardID, pl.roleState.Sex, item, "")
	if len(bps) == 0 {
		return nil
	}
	owned := make(map[string]bool, len(bps))
	for _, bp := range bps {
		owned[bp.ConfigID] = true
	}
	before := map[int64]int{}
	for i := range pl.roleState.BagItems {
		if row := &pl.roleState.BagItems[i]; owned[row.ConfigID] {
			before[row.Seq] = row.Amount
		}
	}
	return &cardHairWatch{bps: bps, before: before}
}

// suffix 发之后调：与快照比，逐张报「进了哪一行、几件 / 没发进去」（只有这次件数变多的行才算
// ——同一图纸有多行时不会把别的行报上），前缀「；头发图纸 」；不跟图纸给空串。
func (w *cardHairWatch) suffix(pl *Player) string {
	parts := w.report(pl)
	if len(parts) == 0 {
		return ""
	}
	return "；头发图纸 " + strings.Join(parts, "、")
}

// report 发之后调：每张图纸一段（「A（名）→ 背包 1.2 ×1」／「B 入包失败（…）」）。
func (w *cardHairWatch) report(pl *Player) []string {
	if w == nil {
		return nil
	}
	parts := make([]string, 0, len(w.bps))
	for _, bp := range w.bps {
		delta, where := 0, ""
		for i := range pl.roleState.BagItems {
			row := &pl.roleState.BagItems[i]
			if row.ConfigID != bp.ConfigID {
				continue
			}
			got := row.Amount
			if had, seen := w.before[row.Seq]; seen {
				got -= had
			}
			if got > 0 {
				delta += got
				where = fmt.Sprintf("背包 %d.%d", row.ViewID, row.Slot)
			}
		}
		if delta == 0 {
			parts = append(parts, fmt.Sprintf("%s 入包失败（背包满 / 物品目录缺这一行）", bp.ConfigID))
			continue
		}
		parts = append(parts, fmt.Sprintf("%s（%s）→ %s ×%d", bp.ConfigID, bp.Name, where, delta))
	}
	return parts
}

// cardHairNamed 回执里指一张卡：卡 40（流云衫）；卡没名字只写卡号。
func cardHairNamed(id int32, name string) string {
	if name == "" {
		return fmt.Sprintf("卡 %d", id)
	}
	return fmt.Sprintf("卡 %d（%s）", id, name)
}

// gmCardHair gm card <who> hair <卡号>：只发这张卡要跟的头发图纸（整单；give 是卡牌道具带着
// 图纸一起发）。按这个号的性别取、每张发一件；卡没有分开的头发 / 图纸说明里也没点它的名，
// 或头对不上图纸，都说清楚。
func (s *Server) gmCardHair(pl *Player, nc net.Conn, fields []string) {
	usage := ">usage: gm card <who> hair <卡号>\r"
	if len(fields) < 4 {
		fmt.Fprint(nc, usage)
		return
	}
	id, err := strconv.Atoi(fields[3])
	if err != nil {
		fmt.Fprintf(nc, ">gm card hair: 卡号 %q 非法\r", fields[3])
		return
	}
	cards := s.cardCatalogOf()
	card, known := cards.Get(int32(id))
	if !known {
		fmt.Fprintf(nc, ">gm card hair: 卡 %d 不在目录\r", id)
		return
	}
	named := cardHairNamed(int32(id), card.Name)
	watch := s.watchCardHair(pl, int32(id))
	if watch == nil {
		if head := cards.Head(int32(id), pl.roleState.Sex); head != "" {
			fmt.Fprintf(nc, ">gm card hair: %s的头 %s 在图纸目录里没有对上的图纸\r", named, head)
		} else {
			fmt.Fprintf(nc, ">gm card hair: %s没有单独的头发，图纸说明里也没有点名它的头发图纸\r", named)
		}
		return
	}
	for _, bp := range watch.bps {
		if !s.grantItemUnits(pl, bp.ConfigID, 1, "gm card hair", func(item rolestate.BagItem, configID string) {
			s.pushBagRow(pl, item, configID)
		}) {
			s.trace("card hair: gm 发卡 %d 的头发图纸 %s 入包失败 client=%d", id, bp.ConfigID, pl.Conn1)
		}
	}
	s.sendRoleSave(pl)
	fmt.Fprintf(nc, ">gm card hair: %s的头发图纸 %s\r", named, strings.Join(watch.report(pl), "、"))
}
