package fssoloworld

// botconfig.go AI 玩家设置（docs/combat/AI玩家设计书.md §七）：gm bot spawn 的套路 /
// 招式 / 内功 / 血量 / 每击伤害选项——目录查询（gm bot taolus）、选项解析、落到克隆档上。
// 口径照参考仓 GM「添加假人（战斗）」的表单（预设套路下拉 → 招式文本框可增删）；
// 内功是本仓加的一面（参考仓的假人内功只是显示用的 buff 图标）。
//
// 设置全部改写在**克隆出来的那份档**上、无连接登录之前生效：进场链（面板 / 血蓝 /
// 实力点数 / View40·View43 行 / 常驻 buff）读的就是这份档，不必另开钩子；机器人永不
// 存档（红线 R3），改写不会回写到生成者。
//
//	套路 taolu=<键|名|random>  学会整套套路：skill_static TaoLu 分组的全部招式（伴生
//	                          隐藏招随之学会）；AI 只出其中带伤害包、非锁定、非冲锋的招；
//	                          random＝每只各摇一套（botRerollTaolu）
//	招式 skills=<a,b,…>        只出列出的招（ConfigID 或显示名，逗号 / 顿号分隔）；与
//	                          taolu= 并给时整套照学、只出列出的这些；重名招先在该套路里找
//	层数 level=<N|max>         配置招式的层（缺省满层：可修炼满层与目录逐级行数取小）
//	内功 neigong=<号|名>       学会并运行这门内功；nglevel=<N|max> 层（缺省满层）
//	血量 hp=<N>                血上限白板（同 gm set hp：总血量＝N＋五维推导＋内功加成），
//	                          登场满血
//	伤害 dmg=<N>               每击固定伤害（0＝按公式）
//	分类 style=<attack|defense> 主进攻（格挡少）/ 主防御（格挡多）——bot.go 的架招分支；缺省不格挡
//
// AI 可出的招：带伤害包的、运功（落在自己身上的自增益，botYunGong）；锁定 / 冲锋 / 其余无
// 伤害包的不出。

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/lizhanyin/9yin-server-go/internal/mpq/res"
	"github.com/lizhanyin/9yin-server-go/internal/neigongdata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
	"github.com/lizhanyin/9yin-server-go/internal/rule"
	"github.com/lizhanyin/9yin-server-go/internal/script"
	"github.com/lizhanyin/9yin-server-go/internal/sharedata"
	"github.com/lizhanyin/9yin-server-go/internal/skilldata"
)

/* ================= 选项与解析结果 ================= */

// botConfig gm bot spawn 的选项（零值＝克隆档案原样）。
type botConfig struct {
	mode    botMode
	name    string
	taolu   string   // 套路键 / 套路名 / random
	skills  []string // 招式（ConfigID 或显示名）
	level   int      // 招式层数（0＝缺省：满层）
	neigong string   // 内功 configID 或显示名（空＝不改）
	ngLevel int      // 内功层数（0＝缺省：数据满层）
	hp      int      // 血上限白板（0＝不改）
	dmg     int      // 每击固定伤害（0＝按公式）
	style   botStyle // 分类：主进攻 / 主防御（会话态，不落档）
}

// botProfileSkill 解析完的一招。
type botProfileSkill struct {
	id       string
	name     string
	level    int    // 落到档上的层
	cap      int    // 可修炼满层（新学行的修炼上限）
	unusable string // 非空＝AI 不出这一招的原因（锁定技 / 冲锋技 / 无伤害包）
}

// botProfile 解析完的 AI 玩家设置（可以落到克隆档上）。
type botProfile struct {
	skills   []botProfileSkill // 学会的招式：套路序在前、显式列出的跟在后面
	use      []string          // AI 可出的招（nil＝档内已学的，沿用原口径；配置过必非 nil）
	taolu    *botTaolu         // 选定的套路（random 已摇定；没选 nil）
	explicit []string          // skills= 解析后的 ConfigID（保序去重；没给 nil）——random 每只各摇时沿用
	neigong  string            // 运行内功 configID（空＝不改）
	ngName   string            // 内功显示名
	ngLevel  int               // 内功层
	ngMax    int               // 内功的数据满层
	hp, dmg  int
}

/* ================= 套路预设目录 ================= */

// botSkillEntry 套路预设里的一招。
type botSkillEntry struct {
	id     string
	name   string // string_skill_desc.idres；表缺席为空
	reason string // 非空＝AI 不出这一招的原因
}

// entry 行协议里的一个招式项：`id:名` / `id:名:原因`（名里的 | , : 换成全角，
// 保证按这三个半角字符切得开）。
func (e botSkillEntry) entry() string {
	entry := e.id + ":" + botCleanField(e.name)
	if e.reason != "" {
		entry += ":" + e.reason
	}
	return entry
}

// botWeapon 套路的武器类型（清单排序与面板分组用）：名与排序号。
type botWeapon struct {
	name string
	rank int32
}

// botTaolu 一个套路预设（skill_static TaoLu 分组，键取小写）。
type botTaolu struct {
	key     string
	name    string // stringname.idres；没有给键
	skills  []botSkillEntry
	weapons []botWeapon // 武器类型，主武器在前（各招 UseLimit 声明的兵器归类）；使用限制表缺席为 nil
}

// weaponNames 行协议里的武器类型列（`/` 连接）；没算出来的给空列。
func (t *botTaolu) weaponNames() string {
	names := make([]string, 0, len(t.weapons))
	for _, w := range t.weapons {
		names = append(names, w.name)
	}
	return strings.Join(names, "/")
}

// weaponRank 主武器的排序号（清单按它排，同类按键）；没算出来武器类型的排最后。
func (t *botTaolu) weaponRank() int32 {
	if len(t.weapons) == 0 {
		return 1 << 30
	}
	return t.weapons[0].rank
}

/* ================= 武器类型 ================= */

// botWeaponNames 武器 ItemType → 武器类型名（ItemTypeList.xml 的 WEAPON_* 族；前九种与
// equipTmplWeaponNames 同名）。
var botWeaponNames = map[int32]string{
	101: "单刀", 102: "单剑", 103: "匕首", 104: "双刀", 105: "双剑", 106: "双刺", 107: "长棍", 108: "短棍",
	122: "重剑", 123: "拳刃", 124: "笔", 125: "扇", 126: "琴", 129: "长斧",
}

// botWeaponUnarmed 一招都没声明兵器的套路：徒手。
const botWeaponUnarmed = "徒手"

// botWeaponType 武器 ItemType → （武器类型名, 排序号）。暗器各亚类（110–117：铁针 / 弹丸 /
// 飞刀 / 飞镖 / 机括 / 绳索 / 毒虫）并成一类、弓（127）与箭（119）并成一类——分类用不着那么
// 细；排序号取该类最小的 ItemType。表外的兵器按号命名，不丢。
func botWeaponType(itemType int32) (string, int32) {
	switch {
	case itemType >= 110 && itemType <= 117:
		return "暗器", 110
	case itemType == 119 || itemType == 127:
		return "弓箭", 119
	}
	if name := botWeaponNames[itemType]; name != "" {
		return name, itemType
	}
	return "兵器" + strconv.Itoa(int(itemType)), itemType
}

// botTaoluWeapons 一套套路的武器类型：各招 UseLimit 声明的武器 ItemType 归成类后的并集
// （一招声明同类多件的只记一次，暗器手法 r=111|112|… 算一招暗器）。主武器在前＝声明的招
// 最多的一类，一样多取招序在前的先出现的；一招都没声明的＝徒手。useLimits 缺席（数据根缺
// skill_use_limit.ini）回 nil：这时分不出徒手与没查到，行里给空列。
func botTaoluWeapons(useLimits *skilldata.UseLimitCatalog, skills []botSkillEntry, limitOf map[string]string) []botWeapon {
	if useLimits == nil {
		return nil
	}
	counts, ranks := map[string]int{}, map[string]int32{}
	var order []string // 首见序（招按自然序：平手时招序在前的在前）
	for _, sk := range skills {
		hit := map[string]bool{}
		for _, itemType := range useLimits.NeedWeapons(limitOf[sk.id]) {
			name, rank := botWeaponType(itemType)
			if hit[name] {
				continue
			}
			hit[name] = true
			if counts[name] == 0 {
				order = append(order, name)
				ranks[name] = rank
			}
			counts[name]++
		}
	}
	if len(order) == 0 {
		order = append(order, botWeaponUnarmed) // 徒手排最前（排序号 0＝ranks 的零值）
	}
	sort.SliceStable(order, func(i, j int) bool { return counts[order[i]] > counts[order[j]] })
	weapons := make([]botWeapon, 0, len(order))
	for _, name := range order {
		weapons = append(weapons, botWeapon{name: name, rank: ranks[name]})
	}
	return weapons
}

// botTaoluCatalog 套路预设目录（进程级缓存）＋招式解析索引。
type botTaoluCatalog struct {
	taolus    []botTaolu
	byKey     map[string]*botTaolu // 套路键
	byName    map[string]*botTaolu // 套路显示名（小写）
	byID      map[string]string    // 玩家招 ConfigID（小写）→ ConfigID
	bySkill   map[string][]string  // 预设里招式的显示名 → ConfigID（重名的全列，字典序）
	skillName botNames             // 招式显示名（键＝ConfigID 小写）；字表缺席为 nil
}

var (
	botTaoluMu     sync.Mutex
	botTaoluCached *botTaoluCatalog
	botTaoluRoots  string
	botTaoluSkills *skilldata.Catalog
	botTaoluBooks  *bookOrder
)

// resetBotTaoluCatalog 清套路预设缓存（测试缝）。
func resetBotTaoluCatalog() {
	botTaoluMu.Lock()
	botTaoluCached, botTaoluRoots, botTaoluSkills, botTaoluBooks = nil, "", nil, nil
	botTaoluMu.Unlock()
}

// botTaoluCatalog 套路预设目录（进程级缓存；技能目录、书档位序或数据根换了重建）。
// 技能目录缺席返回 nil——调用方按「taolu= / skills= 无从解析」处置。
func (s *Server) botTaoluCatalog() *botTaoluCatalog {
	catalog := s.skillCatalog()
	roots := strings.Join(skillDataRoots(), "\x00")
	order := s.bookOrderOf()
	botTaoluMu.Lock()
	if botTaoluCached != nil && botTaoluSkills == catalog && botTaoluRoots == roots && botTaoluBooks == order {
		cached := botTaoluCached
		botTaoluMu.Unlock()
		return cached
	}
	botTaoluMu.Unlock()
	// 重建在这把锁外做（内功目录的懒装载要登记属性取值面，不叠在锁里）；两边同时
	// 重建出来的内容一样，后到的覆盖先到的无妨。
	var built *botTaoluCatalog
	if catalog != nil {
		ng := s.neiGongCatalogOf()
		player := func(id string) bool {
			lower := strings.ToLower(id)
			if strings.HasPrefix(lower, "cs_single_") || strings.HasPrefix(lower, "cs_clone_") {
				return false // 禁地里的临时招式（禁地散招 / 禁地专用）：出了禁地没有意义
			}
			if ng.LevelRows(id) > 0 {
				return true
			}
			if _, book := order.targets[id]; book {
				return true
			}
			return strings.HasPrefix(lower, "cs_")
		}
		skillNames, taoluNames := s.botPresetNames(catalog, player)
		built = buildBotTaoluCatalog(catalog, s.useLimitCatalog(), skillNames, taoluNames, player, s.botSkillUnusable)
	}
	botTaoluMu.Lock()
	botTaoluCached, botTaoluRoots, botTaoluSkills, botTaoluBooks = built, roots, catalog, order
	botTaoluMu.Unlock()
	return built
}

// botNames 招式显示名表（键＝ConfigID 小写）；nil＝字表缺席。
type botNames map[string]string

func (n botNames) of(id string) string { return n[strings.ToLower(id)] }

// 套路名缺登时的回落字表（九思篆、青筠剑意、驭兽之道这些套路的名字只登在后几张里）。
var botTaoluNameFallbacks = []string{"interface.idres", "desc.idres", "desc2.idres"}

// botNameMaxRunes 回落字表里取的套路名长度上限——这几张表以描述为主，键撞上而值是
// 长句的不算套路名。
var botNameMaxRunes = rule.Int("Bot", "NameMaxRunes", "Value", 16, "AI 玩家名字的字数上限")

// botTextRoot 有客户端字表（text/chineses/string_skill_desc.idres）的数据根；没有回空。
func botTextRoot() string {
	for _, root := range skillDataRoots() {
		if st, err := res.Stat(filepath.Join(root, "text", "chineses", "string_skill_desc.idres")); err == nil && !st.IsDir() {
			return root
		}
	}
	return ""
}

// botPresetNames 套路预设要用的显示名：玩家招候选的招式名（string_skill_desc.idres，键＝
// 技能 ConfigID）与它们所在套路的套路名（stringname.idres，没登的再查回落字表）。只取
// 用得上的条目（见 botIDresSubset）。招式字表缺席 → 招式名 nil：预设不按名字过滤、
// skills= 的招式只认 ConfigID；套路名缺席显示键。
func (s *Server) botPresetNames(catalog *skilldata.Catalog, player func(string) bool) (botNames, map[string]string) {
	ids, keys := map[string]bool{}, map[string]bool{}
	for _, id := range catalog.IDs() {
		if botSkillVariant(id) || !player(id) {
			continue
		}
		ids[strings.ToLower(id)] = true
		key, _ := equipTaoluOfSkill(catalog, nil, id)
		keys[key] = true
	}
	root := botTextRoot()
	if root == "" {
		return nil, map[string]string{}
	}
	dir := filepath.Join(root, "text", "chineses")
	skillNames := botIDresSubset(filepath.Join(dir, "string_skill_desc.idres"), ids)
	taoluNames := botIDresSubset(filepath.Join(dir, "stringname.idres"), keys)
	if taoluNames == nil {
		taoluNames = map[string]string{}
	}
	missing := map[string]bool{}
	for key := range keys {
		if taoluNames[key] == "" {
			missing[key] = true
		}
	}
	for _, table := range botTaoluNameFallbacks {
		if len(missing) == 0 {
			break
		}
		for key, name := range botIDresSubset(filepath.Join(dir, table), missing) {
			if utf8.RuneCountInString(name) > botNameMaxRunes || strings.ContainsAny(name, " \t<>\r") {
				continue
			}
			taoluNames[key] = name
			delete(missing, key)
		}
	}
	return skillNames, taoluNames
}

// botIDresSubset 一张键值行档里键落在 want 里的条目（键统一小写、不分大小写匹配——表里
// CS_ / cs_ 混写；首见胜出）。整档扫一遍、只留用得上的：字表大的近二十万条，用得上的
// 几百到几千条。行口径同 sharedata.MergeIDresLines。档不在回 nil。
func botIDresSubset(path string, want map[string]bool) map[string]string {
	data, err := sharedata.ReadTextFile(path)
	if err != nil {
		return nil
	}
	out := map[string]string{}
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
		if !want[key] {
			continue
		}
		if _, seen := out[key]; !seen {
			out[key] = string(bytes.TrimSpace(line[eq+1:]))
		}
	}
	return out
}

// botVariantRe 招式 ConfigID 的变体尾缀：伴生隐藏招（_hide）、空中版（_sky）、NPC 版
// （_npc），可带序号。
var botVariantRe = regexp.MustCompile(`(?i)_(hide|sky|npc)\d*(_\d+)?$`)

// botSkillVariant 不进套路预设的变体行：_hide / _sky / _npc 尾缀与 wuji_ / xjskill_ /
// wine_skill_ 前缀族。学主招时伴生隐藏招随之学会（skillhide.go），预设只列主招。
func botSkillVariant(id string) bool {
	id = strings.ToLower(id)
	for _, prefix := range []string{"wuji_", "xjskill_", "wine_skill_"} {
		if strings.HasPrefix(id, prefix) {
			return true
		}
	}
	return botVariantRe.MatchString(id)
}

// botSkillUnusable AI 玩家不出这一招的原因（空串＝可出）：锁定技与冲锋要 m220 / m212
// 申报（M1 不履约）；运功（botYunGong）可出——buff 不在身时优先出；其余无伤害包的招
// （架招 / 被动 / 没有落点的纯 buff）打了没有意义。选招（botLearnSkills）与套路预设
// （gm bot taolus）同一口径。
func (s *Server) botSkillUnusable(def skilldata.Definition) string {
	switch {
	case def.Script == skilldata.ScriptLock:
		return "锁定技"
	case def.CanRush:
		return "冲锋技"
	case def.DamageCalculate > 0:
		return ""
	}
	if _, ok := s.botYunGong(def); ok {
		return ""
	}
	return "无伤害包"
}

// botYunGong 运功招与它落在自己身上挂的 buff（selfland.go selfLandBuff：与招式同名的
// buf_<招式>，带时限的才算）。天马行空那种只在专有表里有效果的换血换蓝不在此列——
// 满血满蓝时出它反而亏血。
func (s *Server) botYunGong(def skilldata.Definition) (skilldata.BuffDefinition, bool) {
	if !selfLandSkill(def) {
		return skilldata.BuffDefinition{}, false
	}
	return s.selfLandBuff(def)
}

// buildBotTaoluCatalog 建套路预设目录，只收玩家招式：
//   - player 判定（wuxuelevelinfo 有曲线节 / 是武学书的学习目标 / CS_ 族且不是禁地临时招）
//     把 NPC / 怪物 / 副本 / 宠物招挡在外面——技能对象行一万七千多条，它们占多数；
//   - 字表在位时没名字的行不收（标注用的伪招式：CS_fire、CS_action01…），表缺席时全收
//     （测试层数据根没有 text/chineses）；
//   - 按 skill_static 的 TaoLu 分组（空的按 ConfigID 归组，equipTaoluOfSkill；归组后只剩
//     ConfigID 首段的——CS_tanshe、CS_action01 这类没有 TaoLu 的散招 / 测试行——不收），
//     招按自然序排；字表在位时与本招同名的行只留先到的（同招的变体行）；
//   - AI 一招都出不出的套路不进预设（全是架招 / 被动 / 锁定技的）；
//   - 每套带武器类型（各招 UseLimit 声明的兵器归类，botTaoluWeapons），清单按主武器排序
//     （徒手 → 单刀 → 单剑 → … → 暗器 → 弓箭 …，同类按键）——面板的学习套路下拉按它分组。
//
// 索引：套路按键 / 显示名，招式按 ConfigID（不分大小写）/ 显示名。unusable＝AI 不出一招的
// 原因（botSkillUnusable；测试可换）。
func buildBotTaoluCatalog(catalog *skilldata.Catalog, useLimits *skilldata.UseLimitCatalog, skillNames botNames, taoluNames map[string]string, player func(string) bool, unusable func(skilldata.Definition) string) *botTaoluCatalog {
	out := &botTaoluCatalog{
		byKey: map[string]*botTaolu{}, byName: map[string]*botTaolu{},
		byID: map[string]string{}, bySkill: map[string][]string{}, skillName: skillNames,
	}
	groups := map[string][]botSkillEntry{}
	limitOf := map[string]string{} // 招 ConfigID → UseLimit 号（没有的不记）
	for _, id := range catalog.IDs() {
		if botSkillVariant(id) || !player(id) {
			continue
		}
		name := skillNames.of(id)
		if skillNames != nil && (name == "" || strings.EqualFold(name, id)) {
			continue
		}
		def, err := catalog.Definition(id, 1)
		if err != nil || def.Script != skilldata.ScriptNormal && def.Script != skilldata.ScriptLock {
			continue // 内功 / 轻功 / 阵法 / 目录缺行的：m211 施放面不认
		}
		if def.UseLimit > 0 {
			limitOf[id] = strconv.Itoa(def.UseLimit)
		}
		key, _ := equipTaoluOfSkill(catalog, nil, id)
		if key == strings.ToLower(strings.SplitN(id, "_", 2)[0]) {
			continue
		}
		out.byID[strings.ToLower(id)] = id
		groups[key] = append(groups[key], botSkillEntry{id: id, name: name, reason: unusable(def)})
	}
	keys := make([]string, 0, len(groups))
	for key := range groups {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		skills := groups[key]
		sort.SliceStable(skills, func(i, j int) bool { return botNaturalLess(skills[i].id, skills[j].id) })
		usable, seen := 0, map[string]bool{}
		kept := skills[:0]
		for _, sk := range skills {
			if skillNames != nil && seen[sk.name] {
				continue
			}
			seen[sk.name] = true
			if sk.reason == "" {
				usable++
			}
			kept = append(kept, sk)
		}
		if usable == 0 {
			continue
		}
		name := taoluNames[key]
		if name == "" {
			name = key
		}
		out.taolus = append(out.taolus, botTaolu{key: key, name: name, skills: kept,
			weapons: botTaoluWeapons(useLimits, kept, limitOf)})
	}
	// 按主武器排序（上面已按键排好：稳定排序，同类里仍是键序）
	sort.SliceStable(out.taolus, func(i, j int) bool { return out.taolus[i].weaponRank() < out.taolus[j].weaponRank() })
	for i := range out.taolus { // 切片定了再取地址（追加会让先前的地址失效）
		t := &out.taolus[i]
		out.byKey[t.key] = t
		if name := strings.ToLower(t.name); out.byName[name] == nil {
			out.byName[name] = t
		}
		for _, sk := range t.skills {
			out.bySkill[sk.name] = append(out.bySkill[sk.name], sk.id)
		}
	}
	for name := range out.bySkill {
		sort.Strings(out.bySkill[name])
	}
	return out
}

// botNaturalLess ConfigID 的自然序：数字段按数值比（…09 排在 …10 前面）。
func botNaturalLess(a, b string) bool {
	for len(a) > 0 && len(b) > 0 {
		if isDigit(a[0]) && isDigit(b[0]) {
			var na, nb string
			na, a = cutDigits(a)
			nb, b = cutDigits(b)
			ta, tb := strings.TrimLeft(na, "0"), strings.TrimLeft(nb, "0")
			if len(ta) != len(tb) {
				return len(ta) < len(tb)
			}
			if ta != tb {
				return ta < tb
			}
			continue
		}
		if a[0] != b[0] {
			return a[0] < b[0]
		}
		a, b = a[1:], b[1:]
	}
	return len(a) < len(b)
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

func cutDigits(s string) (digits, rest string) {
	i := 0
	for i < len(s) && isDigit(s[i]) {
		i++
	}
	return s[:i], s[i:]
}

// botCleanField 行协议字段里的显示名：| , : 换成全角（这三个是分隔符）。
func botCleanField(name string) string {
	return strings.NewReplacer("|", "｜", ",", "，", ":", "：").Replace(name)
}

// find 按套路键（不分大小写）或显示名找；random 摇一个。
func (c *botTaoluCatalog) find(want string) *botTaolu {
	want = strings.TrimSpace(want)
	if strings.EqualFold(want, "random") {
		if len(c.taolus) == 0 {
			return nil
		}
		return &c.taolus[rand.Intn(len(c.taolus))]
	}
	if want == "" {
		return nil
	}
	if t := c.byKey[strings.ToLower(want)]; t != nil {
		return t
	}
	return c.byName[strings.ToLower(want)]
}

// skillID 一个词 → 招式 ConfigID：先按 ConfigID（不分大小写），再按显示名；within
// 非空时重名招先在它里面找。都没找到回空串；重名定不了回 (空, 全部候选)。
func (c *botTaoluCatalog) skillID(token string, within *botTaolu) (string, []string) {
	if token = strings.TrimSpace(token); token == "" {
		return "", nil
	}
	if id := c.byID[strings.ToLower(token)]; id != "" {
		return id, nil
	}
	if within != nil {
		for _, sk := range within.skills {
			if sk.name == token {
				return sk.id, nil
			}
		}
	}
	switch ids := c.bySkill[token]; len(ids) {
	case 0:
		return "", nil
	case 1:
		return ids[0], nil
	default:
		return "", ids
	}
}

// gmBotTaolus gm bot taolus：AI 玩家的套路预设清单（纯目录查询，无目标玩家）。
// 行方言（echo 方言，逐行 `>`；面板 echocli 已剥前导）：
//
//	gm bot taolus: N 个套路
//	键|名|可出数|不出数|可出招式|不出的招式|武器类型
//
// 招式项 `id:名`（不出的带原因 `id:名:原因`），逗号分隔。武器类型＝各招 UseLimit 声明的兵器
// 归类（徒手 / 单刀 / 单剑 / … / 暗器 / 弓箭；多兵器的套路主武器在前，`/` 连接；使用限制表
// 缺席是空列）；清单按主武器排序。面板「AI 玩家」子页的套路下拉按它填，选中一套把可出招式
// 填进招式框（可增删）；「武学与修炼」的学习套路下拉按武器类型分组、筛武器。
func (s *Server) gmBotTaolus(w io.Writer) {
	catalog := s.botTaoluCatalog()
	if catalog == nil {
		fmt.Fprint(w, ">gm bot taolus: 没有技能目录（数据根缺 ini/Skill）\r>end\r")
		return
	}
	fmt.Fprintf(w, ">gm bot taolus: %d 个套路\r", len(catalog.taolus))
	var sb strings.Builder
	for i := range catalog.taolus {
		t := &catalog.taolus[i]
		var usable, rest []string
		for _, sk := range t.skills {
			if sk.reason == "" {
				usable = append(usable, sk.entry())
			} else {
				rest = append(rest, sk.entry())
			}
		}
		fmt.Fprintf(&sb, ">%s|%s|%d|%d|%s|%s|%s\r", t.key, botCleanField(t.name),
			len(usable), len(rest), strings.Join(usable, ","), strings.Join(rest, ","), t.weaponNames())
	}
	fmt.Fprint(w, sb.String(), ">end\r")
}

/* ================= 选项解析 ================= */

// botProfileOf 把 gm bot spawn 的选项解析成可落档的设置：目录查询与全部校验在这里
// 做完，任何一项不认得都报错——不静默少学、不少出。调用方在事件循环上、不持锁。
// taolu=random 在这里摇出**第一只**的套路；其后每只由 botRerollTaolu 各摇。
func (s *Server) botProfileOf(cfg botConfig) (*botProfile, error) {
	if cfg.hp < 0 || cfg.dmg < 0 || cfg.level < 0 || cfg.ngLevel < 0 {
		return nil, errors.New("hp= / dmg= / level= / nglevel= 须是非负整数")
	}
	p := &botProfile{hp: cfg.hp, dmg: cfg.dmg}
	skills := s.skillCatalog()
	if cfg.taolu != "" || len(cfg.skills) > 0 {
		if skills == nil {
			return nil, errors.New("没有技能目录（数据根缺 ini/Skill）：taolu= / skills= 无从解析")
		}
		catalog := s.botTaoluCatalog()
		taolu := catalog.find(cfg.taolu) // cfg.taolu 空＝nil
		if cfg.taolu != "" && taolu == nil {
			return nil, fmt.Errorf("未知套路 %q（gm bot taolus 列全部套路）", cfg.taolu)
		}
		// 显式列出的招只在这里解析一次（重名招先在这一只摇到的套路里找）；之后每只各摇套路
		// 时沿用解析好的 ConfigID，不按新套路重解析（botRerollTaolu）。
		explicit, err := botResolveSkills(skills, catalog, cfg.skills, taolu)
		if err != nil {
			return nil, err
		}
		if p.skills, err = s.botProfileSkills(catalog, taolu, explicit, cfg.level); err != nil {
			return nil, err
		}
		if len(explicit) > 0 {
			p.explicit = explicit // 没给 skills= 留 nil（解析器给的是空切片）
		}
		p.taolu, p.use = taolu, botProfileUse(cfg, taolu, explicit)
	}
	if cfg.neigong != "" {
		catalog := s.neiGongCatalogOf()
		if catalog == nil {
			return nil, errors.New("没有内功目录（数据根缺 share/skill/neigong）：neigong= 无从解析")
		}
		id := botFindNeiGong(catalog, cfg.neigong)
		if id == "" {
			return nil, fmt.Errorf("未知内功 %q（gm ngbooks 列全部内功；重名的填 configID）", cfg.neigong)
		}
		meta, _ := catalog.BookMetaOf(id)
		maxLevel := int(catalog.MaxLevelOf(meta.StaticData))
		if maxLevel < 1 {
			return nil, fmt.Errorf("内功 %s 在目录里没有档区间（neigong_static）", id)
		}
		level := cfg.ngLevel
		if level == 0 {
			level = maxLevel
		}
		p.neigong, p.ngName, p.ngLevel, p.ngMax = id, meta.Name, min(level, maxLevel), maxLevel
	}
	return p, nil
}

// botProfileSkills 这一只要学会的招（落到档上的那份）：整套套路的在前、显式列出的跟在
// 后面（去重）；每招带落到档上的层、可修炼满层、AI 不出的原因。显式列出的核一遍是招式
// （预设清单外的行、目录里的别的逻辑类都能按 ConfigID 查到）。首只（botProfileOf）与
// random 之后各摇的每只（botRerollTaolu）同一个函数。
func (s *Server) botProfileSkills(catalog *botTaoluCatalog, taolu *botTaolu, explicit []string, level int) ([]botProfileSkill, error) {
	skills := s.skillCatalog()
	out := make([]botProfileSkill, 0, 16)
	seen := map[string]bool{}
	add := func(id string) error {
		if seen[id] {
			return nil
		}
		if !botMoveByID(skills, id) {
			return fmt.Errorf("%s 不是招式（内功 / 轻功 / 阵法一类，m211 施放不了）", id)
		}
		def, _ := skills.Definition(id, 1)
		lv, cap := s.botSkillLevelOf(id, level)
		out = append(out, botProfileSkill{id: id, name: catalog.skillName.of(id),
			level: lv, cap: cap, unusable: s.botSkillUnusable(def)})
		seen[id] = true
		return nil
	}
	if taolu != nil {
		for _, sk := range taolu.skills {
			if err := add(sk.id); err != nil {
				return nil, err
			}
		}
	}
	for _, id := range explicit {
		if err := add(id); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// botProfileUse AI 出哪些招：给了招式清单就只出清单里的（保序），只给套路出套路里可出的。
func botProfileUse(cfg botConfig, taolu *botTaolu, explicit []string) []string {
	use := []string{}
	if len(cfg.skills) > 0 {
		return append(use, explicit...)
	}
	if taolu != nil {
		for _, sk := range taolu.skills {
			if sk.reason == "" {
				use = append(use, sk.id)
			}
		}
	}
	return use
}

// botRerollTaolu taolu=random 的第二只起每只各摇一套（2026-12-08 用户裁决；此前整批共用
// 首只摇到的那套，与设计书 / 面板的「每只各摇一套」不符）。重摇的只是套路：整套学会的招、
// AI 可出的招换成新套路的；显式列出的招（skills=）沿用上一只解析好的 ConfigID，不按新套路
// 重解析——重名招在上一只的套路里定得了，换一套未必定得了。内功 / 血量 / 伤害与套路无关，
// 原样带过去；prev 一个字段不动，摇出来的是新的一份。不是 random、目录里没有套路、或摇出来
// 还是上一只那套 → (nil, nil)：调用方沿用上一只的。
func (s *Server) botRerollTaolu(cfg botConfig, prev *botProfile) (*botProfile, error) {
	if prev == nil || prev.taolu == nil || !strings.EqualFold(strings.TrimSpace(cfg.taolu), "random") {
		return nil, nil
	}
	catalog := s.botTaoluCatalog()
	if catalog == nil {
		return nil, nil
	}
	taolu := catalog.find("random")
	if taolu == nil || taolu == prev.taolu {
		return nil, nil
	}
	skills, err := s.botProfileSkills(catalog, taolu, prev.explicit, cfg.level)
	if err != nil {
		return nil, err
	}
	p := *prev
	p.taolu, p.skills, p.use = taolu, skills, botProfileUse(cfg, taolu, prev.explicit)
	return &p, nil
}

// botTaoluSummary 套路的摘要：`键 名（N 招，AI 可出 M 招）`。
func botTaoluSummary(t *botTaolu) string {
	usable := 0
	for _, sk := range t.skills {
		if sk.reason == "" {
			usable++
		}
	}
	return fmt.Sprintf("%s %s（%d 招，AI 可出 %d 招）", t.key, t.name, len(t.skills), usable)
}

// botReceipt 一只机器人的设置摘要（没配置的项不出行）：套路 / 已学的招（带层；AI 不
// 出的注明原因）/ 内功 / 血量 / 伤害。
func (s *Server) botReceipt(p *botProfile) []string {
	var lines []string
	if p.taolu != nil {
		lines = append(lines, "套路="+botTaoluSummary(p.taolu))
	}
	return append(append(lines, botReceiptSkills(p)...), botReceiptShared(p)...)
}

// botReceiptBatch 一批生成的回执。used 与 names 一一对应，是实际生成出来的那几只：各只的
// 套路相同（没配 random、只生成了一只、或摇出来恰好同一套）→ 一份 botReceipt；random 摇出了
// 不同的套路 → 套路按只各一行「名字=套路摘要」，已学 / 不出逐只不同、不进回执（每只的可出
// 招数看 gm bot list），内功 / 血量 / 伤害各只相同、出一份。
func (s *Server) botReceiptBatch(used []*botProfile, names []string) []string {
	if len(used) == 0 {
		return nil
	}
	for _, p := range used[1:] {
		if botTaoluKey(p) == botTaoluKey(used[0]) {
			continue
		}
		lines := []string{"套路=随机（每只各摇一套）"}
		for i, p := range used {
			summary := "（未配套路）"
			if p.taolu != nil {
				summary = botTaoluSummary(p.taolu)
			}
			name := ""
			if i < len(names) {
				name = names[i]
			}
			lines = append(lines, name+"="+summary)
		}
		return append(lines, botReceiptShared(used[0])...)
	}
	return s.botReceipt(used[0])
}

func botTaoluKey(p *botProfile) string {
	if p == nil || p.taolu == nil {
		return ""
	}
	return p.taolu.key
}

// botReceiptSkills 已学的招那一两行（没配招式不出行）：`已学=名 L层、…`（没配套路时抬头
// 是「招式=」）与 `不出=名（原因）、…`。
func botReceiptSkills(p *botProfile) []string {
	if len(p.skills) == 0 {
		return nil
	}
	var learned, unusable []string
	for _, sk := range p.skills {
		label := sk.id
		if sk.name != "" {
			label = sk.name
		}
		learned = append(learned, fmt.Sprintf("%s L%d", label, sk.level))
		if sk.unusable != "" {
			unusable = append(unusable, label+"（"+sk.unusable+"）")
		}
	}
	head := "招式="
	if p.taolu != nil {
		head = "已学="
	}
	lines := []string{head + strings.Join(learned, "、")}
	if len(unusable) > 0 {
		lines = append(lines, "不出="+strings.Join(unusable, "、"))
	}
	return lines
}

// botReceiptShared 与套路无关的那几行：内功 / 血量 / 伤害（没配置的项不出行）。
func botReceiptShared(p *botProfile) []string {
	var lines []string
	if p.neigong != "" {
		lines = append(lines, fmt.Sprintf("内功=%s %s L%d/%d（运行）", p.neigong, p.ngName, p.ngLevel, p.ngMax))
	}
	if p.hp > 0 {
		lines = append(lines, fmt.Sprintf("血上限白板=%d（总血量＝白板＋五维推导＋内功加成，登场满血）", p.hp))
	}
	if p.dmg > 0 {
		lines = append(lines, fmt.Sprintf("每击伤害=%d（固定，不按公式）", p.dmg))
	}
	return lines
}

// botResolveSkills skills= 的招式串 → ConfigID（保序去重）。逗号 / 分号 / 竖线 / 斜杠
// （含全角）与空白切开，片内再按顿号切；顿号切出的片段先试着自己是一招，不是就和
// 后面的片段以顿号接回去再试（名字里带顿号的招——「易骨伐髓（臂力、身法）」）。
// 预设清单里的招按 ConfigID 或显示名都认（重名招定了是哪一招要报错：填 configID，或带
// taolu= 在套路里找）；清单外的行按 ConfigID 原样认（预设外的招式 / NPC 招也能配）；
// 认不得的报错。
func botResolveSkills(skills *skilldata.Catalog, catalog *botTaoluCatalog, tokens []string, within *botTaolu) ([]string, error) {
	out := []string{}
	seen := map[string]bool{}
	var unknown []string
	for _, token := range tokens {
		for _, piece := range strings.FieldsFunc(token, func(r rune) bool {
			return strings.ContainsRune(",，;；|/", r)
		}) {
			parts := strings.Split(piece, "、")
			for i := 0; i < len(parts); {
				// 长的先试
				id, ambiguous, text := "", []string(nil), parts[i]
				for j := len(parts); j > i; j-- {
					if candidate, amb := catalog.skillID(strings.Join(parts[i:j], "、"), within); candidate != "" || len(amb) > 0 {
						id, ambiguous, text = candidate, amb, strings.Join(parts[i:j], "、")
						i = j
						break
					}
				}
				if id == "" && len(ambiguous) == 0 {
					part := parts[i]
					i++
					if !botMoveByID(skills, part) {
						unknown = append(unknown, part)
						continue
					}
					id = part
				}
				if len(ambiguous) > 0 {
					return nil, fmt.Errorf("招式 %q 重名（%s）：填 configID，或带 taolu= 在该套路里找",
						text, strings.Join(ambiguous, "、"))
				}
				if !seen[id] {
					seen[id] = true
					out = append(out, id)
				}
			}
		}
	}
	if len(unknown) > 0 {
		return nil, fmt.Errorf("招式无法识别：%s（gm bot taolus 的清单里有 configID 与招式名）", strings.Join(unknown, "、"))
	}
	return out, nil
}

// botMoveByID 这一行是不是招式：技能目录查得到，且是主动技（SkillNormal / SkillLock）。
func botMoveByID(skills *skilldata.Catalog, id string) bool {
	if skills == nil {
		return false
	}
	def, err := skills.Definition(id, 1)
	return err == nil && (def.Script == skilldata.ScriptNormal || def.Script == skilldata.ScriptLock)
}

// botSkillLevelOf 配置层 wanted（0＝缺省满层）落到这一招上的实际层与可修炼满层：夹到
// 可修炼满层（wuxuelevelinfo 行数＋1）与目录逐级行数的较小者——超出逐级行数的层在
// 目录里没有定义，取定义时会悄悄回落首行。
func (s *Server) botSkillLevelOf(id string, wanted int) (level, cap int) {
	cap = 1
	if def, err := s.skillCatalog().Definition(id, 1); err == nil {
		cap = max(min(s.skillTrainMaxOf(id, def.Levels), def.Levels), 1)
	}
	level = cap
	if wanted > 0 {
		level = min(wanted, cap)
	}
	return level, cap
}

// botFindNeiGong 内功 configID（先原样、再不分大小写）或显示名（重名定不了回空）。
func botFindNeiGong(catalog *neigongdata.Catalog, want string) string {
	want = strings.TrimSpace(want)
	if _, ok := catalog.BookMetaOf(want); ok && !neigongdata.IsJingMaiOpenBook(want) {
		return want
	}
	books := catalog.Books()
	for _, b := range books {
		if strings.EqualFold(b.ConfigID, want) {
			return b.ConfigID
		}
	}
	hit := ""
	for _, b := range books {
		if b.Name == want {
			if hit != "" {
				return "" // 重名：填 configID
			}
			hit = b.ConfigID
		}
	}
	return hit
}

/* ================= 落到克隆档上 ================= */

// botProfileApply 把设置落到克隆档上（无连接登录之前；调用方在事件循环上、不持锁）。
// 招式：已学的改层（层变了进度归零）、修炼上限不低于层；没学的追加一行（学书同形：
// 上限＝可修炼满层，伴生形态行随之学会、层与上限跟主招）。内功：已学的改层，没学的建书；
// 设为运行内功，书的五维 Add / buff / 档点数随目录重取（登录刷新同口径）。血量：
// 血上限白板。
func (s *Server) botProfileApply(p *botProfile, st *rolestate.RoleState) {
	skills := s.skillCatalog()
	for _, sk := range p.skills {
		cap := max(sk.cap, sk.level)
		if index := skillIndexOf(st, sk.id); index >= 0 {
			row := &st.Skills[index]
			if row.Level != sk.level {
				row.Level, row.Fill = sk.level, 0
			}
			row.MaxLevel = max(row.MaxLevel, sk.level)
		} else if def, err := skills.Definition(sk.id, 1); err == nil {
			st.Skills = append(st.Skills, rolestate.StarterSkill{
				ConfigID: def.ID, StaticData: def.StaticData, ItemType: def.ItemType,
				Level: sk.level, MaxLevel: cap, PauseTime: float64(def.PauseTimeMS),
			})
		} else {
			continue
		}
		// 伴生形态行（目录有这一招 <招式>_hide* / _sky 的；与学书同规则，skillhide.go）跟主招：
		// 没学的随主招学会，层、上限对到主招（层不超过形态行自己的逐级行数）。
		mainMax := st.Skills[skillIndexOf(st, sk.id)].MaxLevel
		for _, form := range skillVariantsOf(skills, sk.id) {
			index := skillIndexOf(st, form.ID)
			if index < 0 {
				index = len(st.Skills)
				st.Skills = append(st.Skills, formRow(form, mainMax))
			}
			st.Skills[index].Level = min(sk.level, form.Levels)
			st.Skills[index].MaxLevel = max(st.Skills[index].MaxLevel, mainMax)
		}
	}
	if p.neigong != "" {
		catalog := s.neiGongCatalogOf()
		book := equipBookOf(st, p.neigong)
		if book == nil {
			meta, _ := catalog.BookMetaOf(p.neigong)
			st.NeiGong = append(st.NeiGong, rolestate.NeiGongBook{
				ConfigID: p.neigong, ItemType: bookItemType, Level: 1, MaxLevel: 1,
				Total: bookNaturalTotalBase, Power: bookBasePower, MaxPower: bookBasePower,
				StaticData: int(meta.StaticData), WuXing: int(catalog.WuXingOf(p.neigong)),
			})
			book = &st.NeiGong[len(st.NeiGong)-1]
		}
		s.botBookSetLevel(book, p.ngLevel)
		st.CurNeiGong = p.neigong
		refreshNeiGongBooks(catalog, st)
	}
	if p.hp > 0 {
		st.HP = p.hp
	}
}

// botBookSetLevel 书直接设到 level 层——逐层升上去的终态（facultyLevelUp 同口径）：
// 进度归零、层需求取曲线（缺行每级 +200）、内力每层 +20；修炼上限不低于层。
func (s *Server) botBookSetLevel(book *rolestate.NeiGongBook, level int) {
	book.Level, book.Fill = level, 0
	book.MaxLevel = max(book.MaxLevel, level)
	if total, ok := s.neiGongCatalogOf().LevelTotal(book.ConfigID, int32(level)); ok {
		book.Total = int(total)
	} else {
		book.Total = bookNaturalTotalBase + int(facultyNaturalTotalStep)*(level-1)
	}
	book.MaxPower = bookBasePower + 20*(level-1)
	book.Power = book.MaxPower
}

// botPinDamage AI 玩家的每击固定伤害覆写（gm bot dmg=N；0＝不覆写）：只换数值，
// 闪避 / 暴击的判定与帧照旧。
func botPinDamage(pl *Player, result script.HitResult) script.HitResult {
	if pl.botLive() && pl.bot.dmg > 0 && !result.Miss {
		result.Damage = float64(pl.bot.dmg)
	}
	return result
}
