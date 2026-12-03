// equiptmpl.go GM 定制（模板）装备生成：按官方生活技能模板一键生成带词条
// 的 51 级金装（60501 家族基座，ColorLevel=6 / Level=51 / MaxBuildCount=6），
// 直接放入装备背包并落档。自参考服（9yin-go-server2 gm_equip_template.go，
// 真机跑通）移植，词条三来源：
//
//   - 武器（厨师）＝ 6 条属性词条：senior_weapon_rand 该武器专属段内不重复
//     随机（武器伤害/破防族随机档位）；命令带了套路位时另加 3 条招式词条。
//   - 武器（铁匠）＝ 3 条属性词条（同上随机）＋ 3 条招式词条：按套路掷，
//     实 / 虚 / 怒各一（equiptaolu.go；用户 2026-12-03 口径）。此前是
//     rollSkillAffixes 的「已学招式」口径——新号没学对应套路的招式时一条都
//     出不来；该函数现在只给护腕用。
//   - 护腕（wrist_60501）＝ 3 条阳刚臂力固定词条（+33/+35/+35，官方模板
//     就是两条同档 +35，保留重复）＋ 3 条招式词条（固定口径：只出徒手与
//     暗器类，与身上武器无关）。
//   - 防具 8 部位（帽子/项链/衣服/裤子/绑腿/鞋子/耳环/戒指）＝ 固定 5 条
//     红词条（外功防御能力+46/+47、阴柔 体魄/内息/臂力）；绿色招架词条
//     来自装备配置默认包（烙印时模板 @PropModifyPackRec 一并写进实例）。
//
// 实例权威不变式：烙印件的 ItemTraits.Props/Skills 一旦非空即已含模板默认
// 包（面板 equipSource / equippedSkillPacks 据此跳过模板包防双计）。招式
// 词条的战斗生效在 M5：出招时 equippedSkillBonus → applySkillBonus 现查（只认
// <系>DamageMul / <系>DamageAdd 两类参数），这里只做显示＋入档。
package fssoloworld

import (
	"fmt"
	"math/rand"
	"net"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/lizhanyin/9yin-server-go/internal/fskit"
	"github.com/lizhanyin/9yin-server-go/internal/modifypack"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
	"github.com/lizhanyin/9yin-server-go/internal/sharedata"
	"github.com/lizhanyin/9yin-server-go/internal/skilldata"
)

// ---- 基座映射与固定词条（对照官方截图逐一在 proppack.ini 验证过） ----

// equipTmplWeaponBases 武器 ItemType（GM 面板下拉）→ 60501 模板基座。
var equipTmplWeaponBases = map[int]string{
	101: "blade_60501",    // 单刀
	102: "sword_60501",    // 单剑
	103: "thorn_60501",    // 匕首
	104: "sblade_60501",   // 双刀
	105: "ssword_60501",   // 双剑
	106: "sthorn_60501",   // 双刺
	107: "lstuff_60501",   // 长棍
	108: "cosh_60501",     // 短棍
	122: "claymore_60501", // 重剑
}

// equipTmplWeaponNames 武器 ItemType 的中文名（摘要文案）。
var equipTmplWeaponNames = map[int]string{
	101: "单刀", 102: "单剑", 103: "匕首", 104: "双刀",
	105: "双剑", 106: "双刺", 107: "长棍", 108: "短棍",
	122: "重剑",
}

// equipTmplCrafterCook 厨师（6 条属性词条）；另一个职业铁匠（3 属性＋3 招式）。
const equipTmplCrafterBlacksmith = "smith"

// equipTmplArmorBases 防具部位 key → 60501 模板基座。
var equipTmplArmorBases = map[string]string{
	"helmet": "helmet_60501", // 帽子
	"amulet": "amulet_60501", // 项链
	"cloth":  "cloth_60501",  // 衣服
	"pants":  "pants_60501",  // 裤子
	"leg":    "leg_60501",    // 绑腿
	"shoes":  "shoes_60501",  // 鞋子
	"ear":    "ear_60501",    // 耳环
	"ring":   "ring_60501",   // 戒指
}

// equipTmplArmorNames 防具部位 key 的中文名（摘要文案）。
var equipTmplArmorNames = map[string]string{
	"helmet": "帽子", "amulet": "项链", "cloth": "衣服", "pants": "裤子",
	"leg": "绑腿", "shoes": "鞋子", "ear": "耳环", "ring": "戒指",
}

// equipTmplArmorProps 防具 8 部位的固定红词条（proppack id）：外功防御
// 能力+46 / 阴柔 体魄+29 / 外功防御能力+47 / 阴柔 内息+39 / 阴柔 臂力+35。
// 绿色招架词条由装备配置默认包自带（烙印时写入实例）。
var equipTmplArmorProps = []string{"62992", "64531", "62994", "64741", "64637"}

// equipTmplBracerBase 护腕模板基座（ItemType=145 Wrist）。
const equipTmplBracerBase = "wrist_60501"

// equipTmplBracerProps 护腕固定属性词条：阳刚 臂力+33/+35/+35（官方模板
// 就是两条同档 +35，保留重复 id）。
var equipTmplBracerProps = []string{"64135", "64137", "64137"}

// equipTmplSkillAffixCount 招式词条条数（官方淬炼一次固定 3 条、有放回）。
const equipTmplSkillAffixCount = 3

// equipTmplWeaponPropCount 厨师 / 铁匠的属性词条条数。
const (
	equipTmplCookPropCount  = 6
	equipTmplSmithPropCount = 3
)

// equipTmplAnqiTypeMin / Max 暗器兵器 ItemType 区间（针/弹丸/飞刀/飞镖/
// 机括/绳索/毒虫）。护腕招式词条只放行该区间与徒手。
const (
	equipTmplAnqiTypeMin = 111
	equipTmplAnqiTypeMax = 117
)

// equipTmplAnqiTexts desc3「兵器限制：X」描述里的暗器类关键词（无 UseLimit
// 声明套路的兜底判定）。
var equipTmplAnqiTexts = []string{"针", "弹丸", "飞刀", "飞镖", "机括", "绳索", "毒虫", "袖箭"}

// ---- 词条池与兵器闸门（进程级缓存，锚定装备目录胜出的数据根） ----

var (
	equipTmplMu        sync.Mutex
	equipTmplTried     string
	seniorRandCached   map[string][]string
	equipSkillGateCchd *equipSkillGate
	equipTaoluCchd     *equipTaoluIndex
)

// equipTmplResources 词条池＋兵器闸门＋套路索引（与装备目录同一胜出根；目录不可用
// 返回双 nil）。池或闸门数据缺失只降级（nil / 闸门 hardData=false），不报错。
func (s *Server) equipTmplResources() (map[string][]string, *equipSkillGate) {
	catalog := s.equipCatalogOf()
	if catalog == nil {
		return nil, nil
	}
	root := catalog.Source
	equipTmplMu.Lock()
	defer equipTmplMu.Unlock()
	if root == equipTmplTried {
		return seniorRandCached, equipSkillGateCchd
	}
	equipTmplTried, seniorRandCached, equipSkillGateCchd, equipTaoluCchd = root, nil, nil, nil
	if pool, err := loadSeniorRandPool(root); err == nil {
		seniorRandCached = pool
	} else {
		s.trace("equip template: senior_weapon_rand 不可用（武器词条走全池兜底或将失败）: %v", err)
	}
	equipSkillGateCchd = s.loadEquipSkillGate(root)
	equipTaoluCchd = s.buildEquipTaoluIndex(root, equipSkillGateCchd)
	return seniorRandCached, equipSkillGateCchd
}

// loadSeniorRandPool share/item/senior_weapon_rand.ini：节＝武器基座
// ConfigID、r= 逗号分隔 proppack id（该武器的专属随机段）。
func loadSeniorRandPool(root string) (map[string][]string, error) {
	path := filepath.Join(root, "share", "item", "senior_weapon_rand.ini")
	data, err := sharedata.ReadTextFile(path)
	if err != nil {
		return nil, fmt.Errorf("数据根缺 share/item/senior_weapon_rand.ini: %w", err)
	}
	pool := map[string][]string{}
	err = fskit.ParseItems(data, func(section, key, value string) error {
		if section == "" || key != "r" {
			return nil
		}
		for _, tok := range strings.Split(value, ",") {
			tok = strings.TrimSpace(tok)
			if n, err := strconv.ParseInt(tok, 10, 32); err != nil || n <= 0 {
				continue
			}
			pool[section] = append(pool[section], tok)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("senior_weapon_rand.ini: %w", err)
	}
	return pool, nil
}

// equipSkillGate 招式词条的兵器限制判定数据（三源，惰性装载一次）：
//   - useLimits     skill_use_limit.ini（UseLimit id → 必需武器 ItemType）；
//   - skillUseLimit skill_new.ini 各技能的 UseLimit 字段值；
//   - taoluWeapon   desc3.idres 套路描述的「兵器限制：X」（skill_new 无声明
//     的套路靠它区分徒手与隐性兵器限制）。
//
// 三源全缺时 rollSkillAffixes 跳过兵器过滤（降级），一旦有任一源则严格执行。
type equipSkillGate struct {
	useLimits     *skilldata.UseLimitCatalog
	skillUseLimit map[string]string
	taoluWeapon   map[string]string
}

// hardData 是否有任一兵器限制数据源。
func (g *equipSkillGate) hardData() bool {
	return g != nil && (g.useLimits != nil || len(g.taoluWeapon) > 0)
}

// loadEquipSkillGate 从数据根装三源；单源缺失只降级（记 trace）。
func (s *Server) loadEquipSkillGate(root string) *equipSkillGate {
	gate := &equipSkillGate{skillUseLimit: map[string]string{}, taoluWeapon: map[string]string{}}
	if limits, err := skilldata.LoadUseLimits(root); err == nil {
		gate.useLimits = limits
	} else {
		s.trace("equip template: skill_use_limit 不可用（招式词条不按兵器限制过滤）: %v", err)
	}
	skillNew, err := sharedata.ReadTextFile(filepath.Join(root, "share", "skill", "skill_new.ini"))
	if err != nil {
		s.trace("equip template: skill_new 不可用（招式词条不按兵器限制过滤）: %v", err)
	} else if err := fskit.ParseItems(skillNew, func(section, key, value string) error {
		if key == "UseLimit" {
			if id := strings.TrimSpace(value); id != "" {
				gate.skillUseLimit[section] = id
			}
		}
		return nil
	}); err != nil {
		s.trace("equip template: skill_new 解析失败（招式词条不按兵器限制过滤）: %v", err)
	}
	descs, _, err := sharedata.ReadIDres(filepath.Join(root, "text", "chineses", "desc3.idres"))
	if err != nil {
		s.trace("equip template: desc3.idres 不可用（无声明套路按未声明处理）: %v", err)
	} else {
		for key, val := range descs {
			if !strings.HasPrefix(key, "desc_") {
				continue
			}
			limit, ok := parseTaoluWeaponLimitText(val)
			if !ok {
				continue
			}
			name := strings.TrimPrefix(key, "desc_")
			if i := strings.LastIndex(name, "_"); i > 0 && isAllDigitsASCII(name[i+1:]) {
				name = name[:i]
			}
			taolu := taoluKeyOf(name)
			if taolu == "" {
				continue
			}
			if _, exists := gate.taoluWeapon[taolu]; !exists { // 同一套路只保留首条
				gate.taoluWeapon[taolu] = limit
			}
		}
	}
	return gate
}

// parseTaoluWeaponLimitText 从 desc3 值里抽「兵器限制：X」的纯文本，如
// `兵器限制：<font color="#FFB428">单剑</font><br>套路属性：…` → "单剑"。
func parseTaoluWeaponLimitText(val string) (string, bool) {
	idx := strings.Index(val, "兵器限制：")
	if idx < 0 {
		return "", false
	}
	rest := val[idx+len("兵器限制："):]
	if strings.HasPrefix(rest, "<") { // 跳过 font 颜色标签
		if gt := strings.Index(rest, ">"); gt >= 0 {
			rest = rest[gt+1:]
		}
	}
	if lt := strings.Index(rest, "<"); lt >= 0 {
		rest = rest[:lt]
	}
	rest = strings.TrimSpace(rest)
	return rest, rest != ""
}

// isAllDigitsASCII 非空 ASCII 数字串。
func isAllDigitsASCII(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// taoluKeyOf 技能 ConfigID → 套路分组键：CS_wd_tjj01 → wd_tjj、
// jh_hyjf03_power → jh_hyjf。无法剥尾号时原样返回（仅影响分组粒度）。
func taoluKeyOf(skillConfig string) string {
	key := strings.ToLower(strings.TrimSpace(skillConfig))
	key = strings.TrimSuffix(key, "_power")
	key = strings.TrimPrefix(key, "cs_")
	for len(key) > 0 {
		last := key[len(key)-1]
		if last < '0' || last > '9' {
			break
		}
		key = key[:len(key)-1]
	}
	return key
}

// packWeaponTypes 一个招式词条包的兵器限制：合并其全部目标技能经
// UseLimit → skill_use_limit 声明的武器 ItemType。第二返回值 false＝该包
// 没有任何武器限制声明（技能无 UseLimit 或限制表未加载）。
func packWeaponTypes(gate *equipSkillGate, skills []string) ([]int32, bool) {
	if gate == nil || gate.useLimits == nil || len(gate.skillUseLimit) == 0 {
		return nil, false
	}
	seen := make(map[int32]struct{}, 2)
	merged := make([]int32, 0, 2)
	declared := false
	for _, skill := range skills {
		limitID, ok := gate.skillUseLimit[skill]
		if !ok {
			continue
		}
		pack, ok := gate.useLimits.ByID[limitID]
		if !ok || len(pack.NeedWeaponTypes) == 0 {
			continue
		}
		declared = true
		for _, t := range pack.NeedWeaponTypes {
			if _, dup := seen[t]; dup {
				continue
			}
			seen[t] = struct{}{}
			merged = append(merged, t)
		}
	}
	return merged, declared
}

// packFistOrAnqi 护腕口径：兵器限制声明全部落在暗器区间，或（无声明时）
// desc3 套路描述的兵器限制为「无」（徒手）或暗器关键词。没有任何依据可判
// 的套路一律排除。
func packFistOrAnqi(gate *equipSkillGate, skills []string) bool {
	types, declared := packWeaponTypes(gate, skills)
	if declared {
		for _, t := range types {
			if t < equipTmplAnqiTypeMin || t > equipTmplAnqiTypeMax {
				return false
			}
		}
		return true
	}
	for _, skill := range skills {
		text, ok := gate.taoluWeapon[taoluKeyOf(skill)]
		if !ok {
			continue
		}
		if text == "无" {
			return true
		}
		for _, kw := range equipTmplAnqiTexts {
			if strings.Contains(text, kw) {
				return true
			}
		}
		return false
	}
	return false
}

// equipSkillScope 招式词条的兵器过滤口径：weaponType>0＝武器本体（候选
// 套路必须经 UseLimit 声明精确需要该 ItemType）；armor＝护腕/防具（只允许
// 徒手与暗器类，与身上是否持武器无关）。
type equipSkillScope struct {
	weaponType int
	armor      bool
}

// rollSkillAffixes 抽 count 条招式词条（有放回）。约束：
//  1. 只出 PackCategory=5、全 r 行数值一致＝0.1（威力增加 1 成）的包；
//  2. 目标招式必须是玩家已学（pack 任一目标技能命中 roleState.Skills）；
//  3. 兵器限制按 scope 过滤（数据全缺时降级跳过）。
func (s *Server) rollSkillAffixes(pl *Player, count int, scope *equipSkillScope) ([]string, error) {
	packs := s.skillPacksOf()
	if packs == nil {
		return nil, fmt.Errorf("招式包装载失败（数据根缺 share/modifypack/skillpack.ini）")
	}
	known := map[string]struct{}{}
	for _, skill := range pl.roleState.Skills {
		if skill.Level > 0 {
			known[skill.ConfigID] = struct{}{}
		}
	}
	if len(known) == 0 {
		return nil, fmt.Errorf("角色没有已学招式")
	}
	var gate *equipSkillGate
	if scope != nil {
		_, gate = s.equipTmplResources()
		if !gate.hardData() {
			gate = nil // 三源全缺 → 降级为不过滤
		}
	}
	var candidates []string
	packs.Each(modifypack.Skill, func(pack *modifypack.Pack) bool {
		if pack.Category != "5" || len(pack.Rows) == 0 {
			return true
		}
		// 约束 1：仅 1 成档位（数值行不齐 / 混合档位 / 字符串参数行的包跳过）。
		targets := make([]string, 0, len(pack.Rows))
		oneTier := true
		for _, row := range pack.Rows {
			if row.Raw != "" || row.Value != 0.1 {
				oneTier = false
				break
			}
			targets = append(targets, row.Target)
		}
		if !oneTier {
			return true
		}
		// 约束 2：已学招式（同一包的五行伤害乘区指向同一招式，集合去重防误判）。
		learned := false
		seen := map[string]struct{}{}
		for _, skill := range targets {
			if _, dup := seen[skill]; dup {
				continue
			}
			seen[skill] = struct{}{}
			if _, ok := known[skill]; ok {
				learned = true
				break
			}
		}
		if !learned {
			return true
		}
		// 约束 3：兵器限制按口径过滤。
		if gate != nil {
			switch {
			case scope.weaponType > 0:
				need, declared := packWeaponTypes(gate, targets)
				if !declared || !containsInt32(need, int32(scope.weaponType)) {
					return true
				}
			case scope.armor:
				if !packFistOrAnqi(gate, targets) {
					return true
				}
			}
		}
		candidates = append(candidates, pack.ID)
		return true
	})
	if len(candidates) == 0 {
		if scope != nil && scope.weaponType > 0 {
			return nil, fmt.Errorf("没有兵器限制为 %s 的已学招式 1 成词条", equipTmplWeaponNames[scope.weaponType])
		}
		if scope != nil && scope.armor {
			return nil, fmt.Errorf("没有兵器限制为徒手或暗器的已学招式 1 成词条")
		}
		return nil, fmt.Errorf("已学招式中没有可生成的词条目标")
	}
	out := make([]string, 0, count)
	for i := 0; i < count; i++ {
		out = append(out, candidates[rand.Intn(len(candidates))])
	}
	return out, nil
}

func containsInt32(list []int32, want int32) bool {
	for _, v := range list {
		if v == want {
			return true
		}
	}
	return false
}

// rollDistinct 从池里抽 count 个不重复 id（Fisher-Yates 前缀部分洗牌）。
// 官方模板 6 条词条数值各不相同，重复 id 在 tooltip 会显示成两条同值词条；
// 池小于 count 时返回全池。
func rollDistinct(pool []string, count int) []string {
	if len(pool) == 0 || count < 1 {
		return nil
	}
	shuffled := append([]string(nil), pool...)
	rand.Shuffle(len(shuffled), func(i, j int) { shuffled[i], shuffled[j] = shuffled[j], shuffled[i] })
	if len(shuffled) > count {
		shuffled = shuffled[:count]
	}
	return shuffled
}

// equipTmplAllRandIDs 全池兜底：把整张池展平去重（该武器没有专属段时）。
func equipTmplAllRandIDs(pool map[string][]string) []string {
	seen := map[string]struct{}{}
	var out []string
	for _, ids := range pool {
		for _, id := range ids {
			if _, dup := seen[id]; dup {
				continue
			}
			seen[id] = struct{}{}
			out = append(out, id)
		}
	}
	return out
}

// ---- 生成 ----

// equipTmplSpawn 生成一件带词条的模板装备：模板默认包＋生成词条烙进实例
// （Props/Skills），入装备背包（view 2）并推帧。词条记录行由
// BagItemPushFrames 自动携带。
func (s *Server) equipTmplSpawn(pl *Player, configID string, props, skills []string) (rolestate.BagItem, error) {
	catalog := s.equipCatalogOf()
	if catalog == nil {
		return rolestate.BagItem{}, fmt.Errorf("装备目录不可用（数据根缺 share/item/equipment.ini）")
	}
	tmpl, ok := catalog.Item(configID)
	if !ok {
		return rolestate.BagItem{}, fmt.Errorf("装备目录里没有 %s", configID)
	}
	traits := s.itemTraitsOf(configID)
	// 默认词条（绿色招架等）在前、模板词条追加在后，不覆盖。
	traits.Props = append(append([]string(nil), tmpl.Packs...), props...)
	traits.Skills = dedupeStrings(append(append([]string(nil), tmpl.SkillPacks...), skills...))
	item, push, err := s.grantBagItemTraits(pl, configID, 1, 2, traits, func(item *rolestate.BagItem) {
		if item.ItemType == 0 {
			item.ItemType = tmpl.ItemType // 60501 族不在物品目录时从装备模板补
		}
		if item.EquipType == "" {
			item.EquipType = tmpl.EquipType
		}
	})
	if err != nil {
		return rolestate.BagItem{}, err
	}
	for _, frame := range push {
		s.sendToClient(pl, frame)
	}
	return item, nil
}

// dedupeStrings 保序去重。
func dedupeStrings(in []string) []string {
	seen := map[string]struct{}{}
	out := make([]string, 0, len(in))
	for _, v := range in {
		if _, dup := seen[v]; dup {
			continue
		}
		seen[v] = struct{}{}
		out = append(out, v)
	}
	return out
}

// equipTemplateWeapon 生成一件武器模板：厨师 6 属性词条；铁匠 3 属性＋ 3 招式
// （实 / 虚 / 怒各一，按套路掷——equiptaolu.go）。taoluKey 选定套路时厨师口径也带
// 这 3 条招式词条（用户点名要这个套路的加成）；roll 失败不致命：武器照常生成，
// 摘要里说明原因。
func (s *Server) equipTemplateWeapon(pl *Player, weaponType int, crafter, taoluKey string) (string, error) {
	base, ok := equipTmplWeaponBases[weaponType]
	if !ok {
		return "", fmt.Errorf("不支持的武器类型 %d（支持 %v）", weaponType, equipTmplWeaponTypes())
	}
	weaponName := equipTmplWeaponNames[weaponType]
	pool, _ := s.equipTmplResources()
	// 属性词条：优先该武器的专属段，缺失时兜底全池。
	section := pool[base]
	if len(section) == 0 {
		section = equipTmplAllRandIDs(pool)
	}
	if len(section) == 0 {
		return "", fmt.Errorf("属性词条池不可用（数据根缺 share/item/senior_weapon_rand.ini）")
	}
	propCount := equipTmplCookPropCount
	if crafter == equipTmplCrafterBlacksmith {
		propCount = equipTmplSmithPropCount
	}
	props := rollDistinct(section, propCount)
	var skills []string
	skillNote := ""
	if crafter == equipTmplCrafterBlacksmith || strings.TrimSpace(taoluKey) != "" {
		idx := s.equipTaoluIndexOf()
		picks, err := idx.roll(weaponType, taoluKey)
		if err != nil {
			skillNote = "（招式词条未生成：" + err.Error() + "）"
		} else {
			skills = taoluPickPacks(picks)
			skillNote = "，招式词条 " + taoluPicksText(idx, picks)
		}
	}
	item, err := s.equipTmplSpawn(pl, base, props, skills)
	if err != nil {
		return "", err
	}
	crafterLabel := "厨师"
	if crafter == equipTmplCrafterBlacksmith {
		crafterLabel = "铁匠"
	}
	summary := fmt.Sprintf("已生成%s模板[%s] %s → 背包槽位%d，属性词条 %v %s",
		crafterLabel, weaponName, base, item.Slot, props, skillNote)
	s.trace("equip template weapon type=%d crafter=%s taolu=%q config=%s slot=%d props=%v skills=%v",
		weaponType, crafter, taoluKey, base, item.Slot, props, skills)
	return summary, nil
}

// equipTemplateArmor 生成一件固定词条防具（8 部位同一套固定红词条）。
func (s *Server) equipTemplateArmor(pl *Player, slotKey string) (string, error) {
	base, ok := equipTmplArmorBases[slotKey]
	if !ok {
		return "", fmt.Errorf("不支持的防具部位 %q（支持 helmet/amulet/cloth/pants/leg/shoes/ear/ring）", slotKey)
	}
	item, err := s.equipTmplSpawn(pl, base, equipTmplArmorProps, nil)
	if err != nil {
		return "", err
	}
	summary := fmt.Sprintf("已生成防具模板[%s] %s → 背包槽位%d，固定词条 %v（绿色招架词条由装备配置自动附带）",
		equipTmplArmorNames[slotKey], base, item.Slot, equipTmplArmorProps)
	s.trace("equip template armor slot=%s config=%s bag_slot=%d props=%v", slotKey, base, item.Slot, equipTmplArmorProps)
	return summary, nil
}

// equipTemplateBracer 生成护腕模板：3 条阳刚臂力固定词条＋3 条招式词条
// （徒手＋暗器口径）。招式词条生成失败不致命。
func (s *Server) equipTemplateBracer(pl *Player) (string, error) {
	var skills []string
	skillNote := ""
	if rolled, err := s.rollSkillAffixes(pl, equipTmplSkillAffixCount, &equipSkillScope{armor: true}); err != nil {
		skillNote = "（招式词条未生成：" + err.Error() + "）"
	} else {
		skills = rolled
	}
	item, err := s.equipTmplSpawn(pl, equipTmplBracerBase, equipTmplBracerProps, skills)
	if err != nil {
		return "", err
	}
	summary := fmt.Sprintf("已生成护腕模板 %s → 背包槽位%d，属性词条 %v %s",
		equipTmplBracerBase, item.Slot, equipTmplBracerProps, skillNote)
	s.trace("equip template bracer config=%s bag_slot=%d props=%v skills=%v",
		equipTmplBracerBase, item.Slot, equipTmplBracerProps, skills)
	return summary, nil
}

// equipTmplWeaponTypes 支持的武器类型列表（错误文案用，升序）。
func equipTmplWeaponTypes() []int {
	types := make([]int, 0, len(equipTmplWeaponBases))
	for t := range equipTmplWeaponBases {
		types = append(types, t)
	}
	for i := 1; i < len(types); i++ {
		for j := i; j > 0 && types[j-1] > types[j]; j-- {
			types[j-1], types[j] = types[j], types[j-1]
		}
	}
	return types
}

// ---- echo 命令入口（gmcmd.go case "equiptmpl" 分流到这里） ----

// gmEquipTemplate gm equiptmpl <who> weapon <type> [cook|smith] [taolu] |
// armor <helmet|amulet|cloth|pants|leg|shoes|ear|ring> | wrist
//
// weapon 的第 5 位是套路键（gm taolu <type> 列出）：给了＝实 / 虚 / 怒三条招式词条都
// 出自它；省略＝按武器类型随机套路（后两条 40% / 20% 沿用第一条的）。
func (s *Server) gmEquipTemplate(pl *Player, nc net.Conn, fields []string) {
	usage := ">usage: gm equiptmpl <who> weapon <101|102|103|104|105|106|107|108|122> [cook|smith] [taolu]\r" +
		">       gm equiptmpl <who> armor <helmet|amulet|cloth|pants|leg|shoes|ear|ring>\r" +
		">       gm equiptmpl <who> wrist\r" +
		">       gm taolu <type> 列出该武器可选的套路\r"
	if len(fields) < 3 {
		fmt.Fprint(nc, usage)
		return
	}
	var (
		summary string
		err     error
	)
	switch fields[2] {
	case "weapon":
		weaponType := 0
		if len(fields) >= 4 {
			if v, parseErr := strconv.Atoi(fields[3]); parseErr == nil {
				weaponType = v
			}
		}
		crafter := "cook"
		if len(fields) >= 5 && fields[4] == equipTmplCrafterBlacksmith {
			crafter = equipTmplCrafterBlacksmith
		}
		var taolu string
		if len(fields) >= 6 {
			taolu = fields[5]
		}
		summary, err = s.equipTemplateWeapon(pl, weaponType, crafter, taolu)
	case "armor":
		slotKey := ""
		if len(fields) >= 4 {
			slotKey = strings.ToLower(strings.TrimSpace(fields[3]))
		}
		summary, err = s.equipTemplateArmor(pl, slotKey)
	case "wrist":
		summary, err = s.equipTemplateBracer(pl)
	default:
		fmt.Fprint(nc, usage)
		return
	}
	if err != nil {
		fmt.Fprintf(nc, ">gm equiptmpl: %v\r", err)
		return
	}
	s.sendRoleSave(pl)
	fmt.Fprintf(nc, ">gm equiptmpl: %s (saved)\r", summary)
}
