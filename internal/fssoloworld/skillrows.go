package fssoloworld

// skillrows.go View40 技能行的数据面（entergen.SkillRowSource）：技能目录三层联查（RowDefinition，
// 不限逻辑类）＋ wuxuebaseinfo 品阶 / 五行 ＋ wuxuelevelinfo 当前级修炼度 ＋ 使用限制包（CanUse）。
// 列序、零省与各列的数据来源见 docs/combat/技能系统建模.md §一（官服大号 503 行＋新号 31 行
// 逐列对数据定版）。登记在 skillCatalog 首次装载时——enterContext 建帧前先确保目录已装载，
// 没登记时行只有存档列。
//
// CanUse 的三个出口（官服新号抓包 初始账号登陆-完整引导-女）：
//   - 登录 / 切图整推的行里带（可用才带）；
//   - 学会簇只给可用的行发单属性帧：可用的行 MaxLevel → CanUse=1（#2445 / #2446）；一次学会
//     针 / 弹丸 / 飞刀 / 飞镖五个暗器招式时身上没暗器，五行都只有 MaxLevel 帧（#5407..#5429）；
//   - 换装后按变化补推：换上飞镖（ItemType 114）→ 装备行之后紧跟 #5551 行 16 CanUse=1，五个
//     暗器招式里只有飞镖那行。变回不可用推 CanUse=0 没有样本，按对称推。
//
// 客户端认定的 CanUse 记在 pl.skillCanUseSynced，与面板、技能行参数的基线同位建
// （markPanelSynced → markSkillParamsSynced）。

import (
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/neigongdata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
	"github.com/lizhanyin/9yin-server-go/internal/skilldata"
)

// skillRowInfo 一行技能的数据：目录缺这个技能（或没有目录）返回 false，行退回存档列。
func (s *Server) skillRowInfo(state rolestate.RoleState, skill rolestate.StarterSkill) (entergen.SkillRowInfo, bool) {
	catalog := s.skillCatalog()
	if catalog == nil || skill.ConfigID == "" {
		return entergen.SkillRowInfo{}, false
	}
	level := skill.Level
	if level <= 0 {
		level = 1
	}
	def, err := catalog.RowDefinition(skill.ConfigID, level)
	if err != nil {
		return entergen.SkillRowInfo{}, false
	}
	faculty := s.neiGongCatalogOf()
	info := entergen.SkillRowInfo{Def: def, Quality: faculty.QualityOf(skill.ConfigID)}
	info.WuXing = skillRowWuXing(faculty, skill.ConfigID)
	info.CurFill = skill.Fill
	if fill, ok := faculty.LevelFill(skill.ConfigID, int32(level)); ok {
		info.TotalFill, info.HasTotalFill = int(fill), true
	}
	// 武技换出来的变体技能（wuji_<招式>）要那个武技穿着 / 激活着才可用（wuji.go）。
	info.Usable = s.skillUsable(&state, strconv.Itoa(def.UseLimit)) && s.wujiVariantUsable(&state, skill.ConfigID)
	return info, true
}

// skillRowWuXing 技能行的五行＝wuxuebaseinfo nWuXing（官服大号 481 / 497 行逐行对上）。
// 对不上的 16 行只有两个套路：CS_jh_mzjf、CS_jh_xfz（含 _hide）——nWuXing=5 太极，官服行给 2
// （大号运行阴柔内功），同为大号太极攻击套路的 CS_jh_zq / CS_jh_dl / CS_wd_tjj 等 110 行都
// 照发 5；wuxuebaseinfo、skill_static、skill_use_limit、weapon_transfrom 里都没有区分这两
// 个套路的列，规则没找到，按数据发 nWuXing（留档）。
func skillRowWuXing(faculty *neigongdata.Catalog, configID string) int32 {
	return faculty.WuXingOf(configID)
}

// skillRowUsable 这一行技能此刻的 CanUse，与行集同口径（entergen.skillRowInfoOf：目录里
// 没有的技能按可用）。
func (s *Server) skillRowUsable(state rolestate.RoleState, skill rolestate.StarterSkill) bool {
	info, ok := s.skillRowInfo(state, skill)
	return !ok || info.Usable
}

// skillUsable 技能此刻可用（View40 行的 CanUse）：使用限制包按玩家自己一侧求值——官服大号
// 503 行对拍：UseLimit=2「单手剑」的 112 行全带 CanUse、刀 / 匕首 / 双剑…的 150 行全不带
// （大号手持单手剑＋飞刀：UseLimit=26 飞刀 7 行全带）；新号徒手招式带、暗器招式不带。
// useLimit 空 / 未收录＝没有限制。
func (s *Server) skillUsable(state *rolestate.RoleState, useLimit string) bool {
	if useLimit == "" || useLimit == "0" {
		return true
	}
	return s.useLimitCatalog().Satisfied(useLimit, skillUseLimitView{itemTypes: s.weaponItemTypes(state), freshMan: freshManFlag(state)})
}

// freshManFlag 新手保护位的取值串（UseLimit 的 FreshManProtect 行）：保护中 "1"，否则 "0"。
func freshManFlag(state *rolestate.RoleState) string {
	if rolestate.FreshManProtected(state) {
		return "1"
	}
	return "0"
}

// weaponItemTypes 已穿武器 / 暗器的 ItemType（多值 | 连接，如 "102|113"）。存档行没记
// ItemType 的老件按 ConfigID 从物品目录补（itemTypeWithCatalog 同款）。
func (s *Server) weaponItemTypes(state *rolestate.RoleState) string {
	var types []string
	for _, equip := range state.Equips {
		if equip.ConfigID == "" || (equip.EquipType != "Weapon" && equip.EquipType != "ShotWeapon") {
			continue
		}
		if itemType := s.itemTypeWithCatalog(equip.ItemType, equip.ConfigID); itemType > 0 {
			types = append(types, strconv.Itoa(itemType))
		}
	}
	return strings.Join(types, "|")
}

// skillUseLimitView 使用限制求值看得到的自己一侧：ItemType＝已穿武器 / 暗器的 ItemType。
// 本服没有的状态按「空」给，方向要对：阵法（CurZhenFaID / BelongZhenFa / UseZhenFaSkill）
// 空值让「在某阵法里」的 == 行不成立、「不在」的 != 行成立（官服大号 zf_jh_03_02 行
// UseLimit=96 不带 CanUse）；坐骑（Mount）空值让「马上使用」的 != 行不成立；新手保护
// FreshManProtect 按档给真值（rolestate.FreshManProtected，freshman.go）——保护中「不在
// 保护中」的 != 行不成立，脱离保护时 CanUse 跟着重推。其余（LogicState、GroupID、CurQingGongType…）
// 这里不给——建行在登录 / 切图 / 学会簇，不在战斗中；给了反而要把战斗会话态带进建帧侧。
// 求不了的按成立（skilldata.Satisfied）。
type skillUseLimitView struct {
	itemTypes string
	freshMan  string // FreshManProtect：新手保护中 "1"，否则 "0"
}

func (v skillUseLimitView) SelfProp(name string) (string, bool) {
	switch name {
	case "ItemType":
		return v.itemTypes, true
	case "CurZhenFaID", "BelongZhenFa", "UseZhenFaSkill":
		return "", true // 本服没有阵法
	case "Mount":
		return "", true // 骑乘中回模型路径留给运行期（View40 建帧不在上下马点，不跟骑乘态刷新）
	case "FreshManProtect":
		return v.freshMan, true // 新手保护（rolestate.FreshManProtected）
	}
	return "", false
}

// ---- CanUse 的运行期 ----

// skillCanUseRows 玩家每一行技能此刻的 CanUse（行号 → 可用；ConfigID 空的占位行不列）。
func (s *Server) skillCanUseRows(st *rolestate.RoleState) map[int]bool {
	out := make(map[int]bool, len(st.Skills))
	for index, skill := range st.Skills {
		if skill.ConfigID == "" {
			continue
		}
		out[index+1] = s.skillRowUsable(*st, skill)
	}
	return out
}

// canUseFrame View40 某一行的 CanUse 单属性帧（官服 #5551：15 字节 0x10 x=1 obj=40）。
func canUseFrame(row int, usable bool) ([]byte, error) {
	return entergen.ObjectPropertyFrame(uint32(entergen.ViewportSkill), uint32(row), 1,
		[]entergen.IndexedProperty{entergen.NamedProperty("CanUse", entergen.ByteValue(byte(boolToInt(usable))))})
}

// skillMaxLevelFrame View40 某一行的 MaxLevel 单属性帧：学会簇跟在行帧之后，页 / 篇
// 抬已学招式的修炼上限也走它（行级增量——已存在行号裸 0x18 不触发客户端
// updateitem，entergen.BookUpdateFrame 注；抬上限的应答没有官服样本，待真机）。
func skillMaxLevelFrame(row, maxLevel int) ([]byte, error) {
	return entergen.ObjectPropertyFrame(uint32(entergen.ViewportSkill), uint32(row), 1,
		[]entergen.IndexedProperty{entergen.NamedProperty("MaxLevel", entergen.Int32Value(int32(max(maxLevel, 1))))})
}

// learnedSkillRowFrames 学会簇里新追加的那一行（index＝在 roleState.Skills 里的 0 基下标，
// 行已追加）跟在行帧之后：MaxLevel（总发）→ CanUse（可用才发）。这一行的 CanUse 同时记进
// 客户端认定集（换装后 skillCanUseDeltaFrames 从它比起）。MaxLevel 按存档行（学会时按书的
// 生效上限落——页 SkillMaxLevel / 概率表，官服新学给 3＝tbook 表值 1=3；itemuse.go）。
func (s *Server) learnedSkillRowFrames(pl *Player, index int, skill rolestate.StarterSkill, maxLevel int) [][]byte {
	var out [][]byte
	maxFrame, err := skillMaxLevelFrame(index+1, maxLevel)
	if err != nil {
		s.trace("skill row: MaxLevel 帧编码失败 %s: %v", skill.ConfigID, err)
	} else {
		out = append(out, maxFrame)
	}
	usable := s.skillRowUsable(pl.roleState, skill)
	if pl.skillCanUseSynced == nil {
		pl.skillCanUseSynced = map[int]bool{}
	}
	pl.skillCanUseSynced[index+1] = usable
	if !usable {
		return out
	}
	frame, err := canUseFrame(index+1, true)
	if err != nil {
		s.trace("skill row: CanUse 帧编码失败 %s: %v", skill.ConfigID, err)
		return out
	}
	return append(out, frame)
}

// skillCanUseDeltaFrames 相对客户端认定的 CanUse（登录整推 / 切图重入 / 学会簇建的基线），
// 变化的行各推一帧 CanUse=1 / 0，按行号升序；推完更新基线。没有基线（没经过整推的会话）
// 就以此刻建基线、不推——客户端还没有行。没有变化返回 nil。
func (s *Server) skillCanUseDeltaFrames(pl *Player) [][]byte {
	cur := s.skillCanUseRows(&pl.roleState)
	if pl.skillCanUseSynced == nil {
		pl.skillCanUseSynced = cur
		return nil
	}
	var rows []int
	for row, usable := range cur {
		if prev, ok := pl.skillCanUseSynced[row]; !ok || prev != usable {
			rows = append(rows, row)
		}
	}
	for row := range pl.skillCanUseSynced {
		if _, ok := cur[row]; !ok { // 行只会增不会减；防御
			rows = append(rows, row)
		}
	}
	pl.skillCanUseSynced = cur
	if len(rows) == 0 {
		return nil
	}
	sort.Ints(rows)
	out := make([][]byte, 0, len(rows))
	for _, row := range rows {
		frame, err := canUseFrame(row, cur[row])
		if err != nil {
			s.trace("skill row: CanUse 帧编码失败 行 %d: %v", row, err)
			continue
		}
		out = append(out, frame)
	}
	return out
}

// useLimitCached 使用限制包的进程级缓存（技能产物所在的数据根；全缺返回 nil＝没有限制）。
var useLimitCached struct {
	mu      sync.Mutex
	tried   string
	catalog *skilldata.UseLimitCatalog
}

func (s *Server) useLimitCatalog() *skilldata.UseLimitCatalog {
	roots := skillDataRoots()
	key := strings.Join(roots, "\x00")
	useLimitCached.mu.Lock()
	defer useLimitCached.mu.Unlock()
	if key == useLimitCached.tried {
		return useLimitCached.catalog
	}
	useLimitCached.tried, useLimitCached.catalog = key, nil
	for _, root := range roots {
		if catalog, err := skilldata.LoadUseLimits(root); err == nil {
			useLimitCached.catalog = catalog
			break
		}
	}
	return useLimitCached.catalog
}

// resetSkillRowSource 测试缝：撤销技能行数据面登记与使用限制包缓存，并让技能目录下次
// 重新装载（登记只在首次装载里做）。
func resetSkillRowSource() {
	entergen.SetSkillRowSource(nil)
	entergen.SetNormalAttackRowSource(nil)
	useLimitCached.mu.Lock()
	useLimitCached.tried, useLimitCached.catalog = "", nil
	useLimitCached.mu.Unlock()
	skillCatalogCache.mu.Lock()
	skillCatalogCache.loaded, skillCatalogCache.catalog, skillCatalogCache.err = false, nil, nil
	skillCatalogCache.mu.Unlock()
}
