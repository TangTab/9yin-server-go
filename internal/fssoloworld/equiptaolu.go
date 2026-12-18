// equiptaolu.go 定制武器的招式词条按套路掷（用户 2026-12-03 口径）：GM 选武器类型
// ＋（可选）套路 → 实招 / 虚招 / 怒招各出一条 1 成词条；没选套路按武器类型随机
// 一套路，后两条分别以 40% / 20% 的概率沿用第一条的套路。
//
// 套路索引（进程级缓存，跟装备词条池 / 兵器闸门同一数据根，equipTmplResources 连带装）：
//
//	词条包   modifypack/skillpack.ini 里 PackCategory=5、全 r 行 0.1（1 成档）的包
//	招式类别 skill_static EffectType：1 实招 / 2 虚招 / 3 架招；怒招＝消耗包 AConsumeSP>0
//	         （太极剑舞 CS_wd_tjj07：EffectType=1、Consume=1180 → AConsumeSP=50）；
//	         技能目录里查不到的招式按实招收（合成根的假招式）
//	套路     skill_static TaoLu（CS_wd_tjj，键取小写）。变体行（_hide / _sky / wuji_）
//	         多数也带正体的 TaoLu；空的 47 个按 ConfigID 剥 wuji_ 前缀与变体尾缀后
//	         取本体招式的 TaoLu，再不行按 ConfigID 剥尾号（taoluKeyOf）
//	兵器     招式 UseLimit → skill_use_limit.ini 声明的武器 ItemType 并集
//
// 真实树（2026-12-03，tmp/equipfix/taolu_survey.py / taolu_variants.py）：2046 个
// 目标招式、253 个套路、220 个实 / 虚 / 怒齐全；单剑 102 下 43 个套路。此前的
// 「已学招式」口径不再用于武器：新号没学剑法时铁匠武器一条招式词条都出不来。
package fssoloworld

import (
	"fmt"
	"io"
	"math/rand"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/lizhanyin/9yin-server-go/internal/modifypack"
	"github.com/lizhanyin/9yin-server-go/internal/rule"
	"github.com/lizhanyin/9yin-server-go/internal/sharedata"
	"github.com/lizhanyin/9yin-server-go/internal/skilldata"
)

// 招式类别键（equipTaolu.pools）。
const (
	equipMoveShi = "shi" // 实招
	equipMoveXu  = "xu"  // 虚招
	equipMoveNu  = "nu"  // 怒招
	// equipMoveOther 既不是实 / 虚 / 怒的包（架招、无类别）：只在三类都空时兜底。
	equipMoveOther = "other"
)

// equipMoveKinds 三条词条的类别（实 / 虚 / 怒各一）。
var equipMoveKinds = []string{equipMoveShi, equipMoveXu, equipMoveNu}

// equipTaoluSameChance 第 i 条沿用第一条套路的概率：第一条恒定；后两条 40% / 20%
// （用户口径）。选了套路时三条都出自它，不走概率。
var equipTaoluSameChance = rule.Floats("Equip", "TaoluSameChance", "Value", []float64{1, 0.4, 0.2}, "定制武器招式词条掷同套路的概率（按档）")

var equipMoveKindName = map[string]string{
	equipMoveShi: "实招", equipMoveXu: "虚招", equipMoveNu: "怒招", equipMoveOther: "招式",
}

// equipTaolu 一个可出招式词条的套路。
type equipTaolu struct {
	key    string              // 套路键（skill_static TaoLu 小写；GM 参数与 gm taolu 清单用它）
	name   string              // 显示名（stringname.idres；没有取词条注释里的套路名；再没有给键）
	weapon []int32             // 可用兵器 ItemType（招式 UseLimit 声明并集；空＝没声明）
	pools  map[string][]string // 类别 → 1 成词条包 id（去重）
}

func (t *equipTaolu) displayName() string {
	if t.name != "" {
		return t.name
	}
	return t.key
}

func (t *equipTaolu) addPack(kind, pack string) {
	for _, have := range t.pools[kind] {
		if have == pack {
			return
		}
	}
	t.pools[kind] = append(t.pools[kind], pack)
}

// pick 从类别的池里取一条；该类没有就按 实 → 虚 → 怒 → 其余 回落（同类优先）。
// taken 里的包尽量避开（同一次掷里不重复出同一招）；池里全取过了才重复。
func (t *equipTaolu) pick(kind string, taken map[string]bool) (string, bool) {
	order := []string{kind, equipMoveShi, equipMoveXu, equipMoveNu, equipMoveOther}
	for i, k := range order {
		if i > 0 && k == kind {
			continue
		}
		pool := t.pools[k]
		if len(pool) == 0 {
			continue
		}
		var fresh []string
		for _, id := range pool {
			if !taken[id] {
				fresh = append(fresh, id)
			}
		}
		if len(fresh) > 0 {
			return fresh[rand.Intn(len(fresh))], true
		}
		return pool[rand.Intn(len(pool))], true
	}
	return "", false
}

// equipTaoluIndex 套路索引：按键查、按兵器列。
type equipTaoluIndex struct {
	byKey    map[string]*equipTaolu
	byWeapon map[int32][]*equipTaolu // 按套路键升序（清单稳定）
	moves    map[string]string       // 词条包 → 招式名（词条注释「<套路>的<招式>威力…」）
}

func emptyEquipTaoluIndex() *equipTaoluIndex {
	return &equipTaoluIndex{byKey: map[string]*equipTaolu{}, byWeapon: map[int32][]*equipTaolu{},
		moves: map[string]string{}}
}

// list 该武器类型可用的套路（GM 清单）。
func (idx *equipTaoluIndex) list(weaponType int) []*equipTaolu {
	return idx.byWeapon[int32(weaponType)]
}

// equipTaoluPick 一条招式词条的落点（GM 摘要用）。
type equipTaoluPick struct {
	pack  string // 词条包 id
	kind  string // 类别键
	taolu string // 套路键
	move  string // 招式名（取不到给首目标招式）
}

// roll 按武器类型与选定套路掷三条：实 / 虚 / 怒各一。taoluKey 非空＝三条都出自该
// 套路（须是这把武器可用的）；空＝第一条的套路在该武器可用套路里等概率，后两条
// 按概率沿用，否则换成另一套（只有一套可用时沿用）。
func (idx *equipTaoluIndex) roll(weaponType int, taoluKey string) ([]equipTaoluPick, error) {
	weaponName := equipTmplWeaponNames[weaponType]
	pool := idx.byWeapon[int32(weaponType)]
	if len(pool) == 0 {
		return nil, fmt.Errorf("没有兵器限制为 %s 的招式词条", weaponName)
	}
	first := pool[rand.Intn(len(pool))]
	if key := strings.ToLower(strings.TrimSpace(taoluKey)); key != "" {
		chosen, ok := idx.byKey[key]
		if !ok {
			return nil, fmt.Errorf("没有套路 %q（gm taolu %d 列出可选套路）", taoluKey, weaponType)
		}
		if !containsInt32(chosen.weapon, int32(weaponType)) {
			return nil, fmt.Errorf("套路 %s 不适用%s（gm taolu %d 列出可选套路）",
				chosen.displayName(), weaponName, weaponType)
		}
		first, taoluKey = chosen, key
	}
	explicit := taoluKey != ""
	picks := make([]equipTaoluPick, 0, len(equipMoveKinds))
	taken := map[string]bool{}
	for i, kind := range equipMoveKinds {
		taolu := first
		if !explicit && i > 0 && rand.Float64() >= equipTaoluSameChance[i] && len(pool) > 1 {
			for taolu == first {
				taolu = pool[rand.Intn(len(pool))]
			}
		}
		pack, ok := taolu.pick(kind, taken)
		if !ok {
			continue
		}
		taken[pack] = true
		picks = append(picks, equipTaoluPick{pack: pack, kind: kind, taolu: taolu.key, move: idx.moves[pack]})
	}
	return picks, nil
}

// packs 词条包 id（保序去重——烙印进实例的 ItemTraits.Skills）。
func taoluPickPacks(picks []equipTaoluPick) []string {
	out := make([]string, 0, len(picks))
	for _, pick := range picks {
		dup := false
		for _, have := range out {
			dup = dup || have == pick.pack
		}
		if !dup {
			out = append(out, pick.pack)
		}
	}
	return out
}

// text GM 摘要里的招式词条段：「实招[太极剑·蜻蜓点水 #3786] 虚招[…] 怒招[…]」。
func taoluPicksText(idx *equipTaoluIndex, picks []equipTaoluPick) string {
	parts := make([]string, 0, len(picks))
	for _, pick := range picks {
		name := pick.taolu
		if t := idx.byKey[pick.taolu]; t != nil {
			name = t.displayName()
		}
		parts = append(parts, fmt.Sprintf("%s[%s·%s #%s]", equipMoveKindName[pick.kind], name, pick.move, pick.pack))
	}
	return strings.Join(parts, " ")
}

// ---- 装载 ----

// equipTaoluIndexOf 套路索引（与装备目录同一胜出根；没有招式包＝空索引，roll 报
// 「没有…词条」）。
func (s *Server) equipTaoluIndexOf() *equipTaoluIndex {
	s.equipTmplResources()
	equipTmplMu.Lock()
	idx := equipTaoluCchd
	equipTmplMu.Unlock()
	if idx == nil {
		return emptyEquipTaoluIndex()
	}
	return idx
}

// buildEquipTaoluIndex 建套路索引。调用方（equipTmplResources）已持 equipTmplMu——
// 这里不再进那把锁；skillCatalog / skillPacksOf 各有自己的锁。
func (s *Server) buildEquipTaoluIndex(root string, gate *equipSkillGate) *equipTaoluIndex {
	idx := emptyEquipTaoluIndex()
	packs := s.skillPacksOf()
	if packs == nil {
		return idx
	}
	catalog := s.skillCatalog()
	names, _, err := sharedata.ReadIDres(filepath.Join(root, "text", "chineses", "stringname.idres"))
	if err != nil {
		names = nil
	}
	byComment := map[string][]string{}
	packs.Each(modifypack.Skill, func(pack *modifypack.Pack) bool {
		if pack.Category != "5" || len(pack.Rows) == 0 {
			return true
		}
		targets := make([]string, 0, len(pack.Rows))
		oneTier := true
		for _, row := range pack.Rows {
			if row.Raw != "" || row.Value != 0.1 {
				oneTier = false
				break
			}
			if !containsString(targets, row.Target) {
				targets = append(targets, row.Target)
			}
		}
		if !oneTier {
			return true
		}
		move := affixMoveName(pack.Comment)
		if move == "" {
			move = targets[0]
		}
		idx.moves[pack.ID] = move
		for _, skill := range targets {
			key, kind := equipTaoluOfSkill(catalog, gate, skill)
			t := idx.byKey[key]
			if t == nil {
				t = &equipTaolu{key: key, pools: map[string][]string{}}
				idx.byKey[key] = t
			}
			for _, w := range limitWeaponTypes(gate, skillUseLimitOf(catalog, gate, skill)) {
				if !containsInt32(t.weapon, w) {
					t.weapon = append(t.weapon, w)
				}
			}
			t.addPack(kind, pack.ID)
			if name := affixTaoluName(pack.Comment); name != "" {
				byComment[key] = append(byComment[key], name)
			}
		}
		return true
	})
	for key, t := range idx.byKey {
		t.name = names[key]
		if t.name == "" && len(byComment[key]) > 0 {
			sort.Strings(byComment[key])
			t.name = byComment[key][0]
		}
		for _, w := range t.weapon {
			idx.byWeapon[w] = append(idx.byWeapon[w], t)
		}
	}
	for w := range idx.byWeapon {
		list := idx.byWeapon[w]
		sort.Slice(list, func(i, j int) bool { return list[i].key < list[j].key })
	}
	return idx
}

// variantSuffix 招式 ConfigID 的变体尾缀：_hide / _sky（可带序号）与纯序号
// （CS_jh_yfjb07_hide_01 → CS_jh_yfjb07）。
var variantSuffix = regexp.MustCompile(`(?i)(_(hide|sky)\d*|_\d+)$`)

// equipTaoluOfSkill 招式 → （套路键, 类别）：技能目录查得到按数据（TaoLu /
// EffectType / SP 消耗）；TaoLu 为空的变体行剥 wuji_ 前缀与尾缀后取本体招式的
// TaoLu；目录里查不到或仍没有 → 按 ConfigID 剥尾号（taoluKeyOf），类别记实招。
func equipTaoluOfSkill(catalog *skilldata.Catalog, gate *equipSkillGate, skill string) (string, string) {
	if catalog != nil {
		if def, err := catalog.RowDefinition(skill, 1); err == nil && def.ID != "" {
			kind := equipMoveOther
			switch {
			case def.Consume.SP > 0:
				kind = equipMoveNu
			case def.EffectType == 1:
				kind = equipMoveShi
			case def.EffectType == 2:
				kind = equipMoveXu
			}
			if key := strings.ToLower(strings.TrimSpace(def.TaoLu)); key != "" {
				return key, kind
			}
			return equipTaoluKeyOfVariant(catalog, skill), kind
		}
	}
	return strings.ToLower(taoluKeyOf(skill)), equipMoveShi
}

// equipTaoluKeyOfVariant TaoLu 为空的行：剥 wuji_ 前缀、逐层剥变体尾缀，取第一个
// 查得到且带 TaoLu 的本体；都不行回落 ConfigID 剥尾号。
func equipTaoluKeyOfVariant(catalog *skilldata.Catalog, skill string) string {
	base := strings.TrimPrefix(strings.ToLower(skill), "wuji_")
	for hop := 0; hop < 4; hop++ {
		if def, err := catalog.RowDefinition(base, 1); err == nil && def.TaoLu != "" {
			return strings.ToLower(strings.TrimSpace(def.TaoLu))
		}
		stripped := variantSuffix.ReplaceAllString(base, "")
		if stripped == base {
			break
		}
		base = stripped
	}
	return strings.ToLower(taoluKeyOf(skill))
}

// skillUseLimitOf 招式的 UseLimit 号：技能目录的定义优先，其次 skill_new 直读的闸门表。
func skillUseLimitOf(catalog *skilldata.Catalog, gate *equipSkillGate, skill string) string {
	if catalog != nil {
		if def, err := catalog.RowDefinition(skill, 1); err == nil && def.UseLimit > 0 {
			return strconv.Itoa(def.UseLimit)
		}
	}
	if gate != nil {
		return gate.skillUseLimit[skill]
	}
	return ""
}

// limitWeaponTypes UseLimit 号 → 声明的武器 ItemType（闸门 / 限制表缺席＝空）。
func limitWeaponTypes(gate *equipSkillGate, limitID string) []int32 {
	if gate == nil || gate.useLimits == nil || limitID == "" || limitID == "0" {
		return nil
	}
	pack, ok := gate.useLimits.ByID[limitID]
	if !ok {
		return nil
	}
	return pack.NeedWeaponTypes
}

func containsString(list []string, want string) bool {
	for _, v := range list {
		if v == want {
			return true
		}
	}
	return false
}

// affixMoveName 词条注释「<套路>的<招式>威力增加X成 / …招式威力提升X成」→ 招式名；
// 没有「的」或「的」后面是空的返回空串。
func affixMoveName(comment string) string {
	i := strings.Index(comment, "的")
	if i <= 0 {
		return ""
	}
	rest := comment[i+len("的"):]
	if j := strings.Index(rest, "威力"); j >= 0 {
		rest = rest[:j]
	}
	rest = strings.TrimSuffix(rest, "招式")
	rest = strings.TrimSpace(rest)
	if strings.Contains(rest, "的") { // 注释不是「套路名的招式名」形态：不硬拆
		return ""
	}
	return rest
}

// affixTaoluName 词条注释里第一个「的」之前的套路名；没有「的」返回空串。
func affixTaoluName(comment string) string {
	i := strings.Index(comment, "的")
	if i <= 0 {
		return ""
	}
	return strings.TrimSpace(comment[:i])
}

// gmTaoluList gm taolu <type>：该武器类型可出招式词条的套路清单（纯目录查询，
// 无目标玩家；gmcmd.go 在目标解析之前分流过来）。行方言 `>键|名|实n 虚n 怒n`，
// >end 收尾——面板的定制装备页按武器类型取这份清单填下拉。
func (s *Server) gmTaoluList(w io.Writer, fields []string) {
	if len(fields) < 2 || equipTmplWeaponNames[atoiOrZero(fields[1])] == "" {
		fmt.Fprint(w, ">usage: gm taolu <101|102|103|104|105|106|107|108|122>\r>end\r")
		return
	}
	weaponType := atoiOrZero(fields[1])
	for _, t := range s.equipTaoluIndexOf().list(weaponType) {
		fmt.Fprintf(w, ">%s|%s|实%d 虚%d 怒%d\r", t.key, t.displayName(),
			len(t.pools[equipMoveShi]), len(t.pools[equipMoveXu]), len(t.pools[equipMoveNu]))
	}
	fmt.Fprint(w, ">end\r")
}

func atoiOrZero(s string) int {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil {
		return 0
	}
	return n
}
