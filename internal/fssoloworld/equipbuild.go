package fssoloworld

// equipbuild.go 装备开光（客户端叫「强化」：生活技能光标 life_skill_<xx>_qianghua 对着装备
// → form_enhance_reduce → C2S 861）。规则表与链头选取在 equipdata/build.go。
//
//	C2S 861 (CLIENT_CUSTOMMSG_BEGIN_QIANGHUA) [861, view, index, jobid, itemreduce]
//	  view=1 穿戴视图（index=身体槽）/ 121 装备背包页；jobid=生活职业（sh_tj…，客户端按
//	  行上 PropGetPack 的池显示的光标）；itemreduce=减免券 ConfigID（四品质以下且该部位有
//	  适用的券时客户端弹 form_enhance_reduce 选券，不选为空串）。
//
// 没有应答（Lua 里没有 861 的收包处理）：结果靠行更新体现——0x18 行 + 记录行 + 面板 diff。
// 失败走系统提示 m1（systeminfo：1231 金钱不足 / 1232 材料不足 / equip_sale_cailiao 带券
// 材料不足 / 1233 {@0:职业}身份不足）。
//
// 一步的流程（equipBuildStep）：校验（模板可开光、还能开、客户端送的职业＝当前步的职业、
// 生活职业等级 ≥ 池的 JobLevel、钱 / 料 / 券都够）→ 扣费（池的 Cost；带券＝Cost − 券的
// 减免额，另扣 1 张券）→ 扣料（池的 Item）→ 掷包（PropPack / SkillPack 两池各等概率一个）
// → 记实例（Props / Skills / Built、BuildCount+1；NeedBind 的池开完绑定）→ 没开满按当前
// 规则的继续概率决定能不能接着开（掐断记 BuildStop），能就走到下一步（BuildRule = Next）
// → 重建行与记录行、面板 diff、落档。
//
// 客户端的光标闸（form_job_main_new.lua is_can_qianghua）：行上 IsCanBuild>0、PropGetPack
// 池的职业＝光标职业、玩家该职业等级 ≥ 池的 JobLevel，三者都满足光标才亮——所以行上
// 的开光位就是客户端的可用性来源，服务端的职业校验是第二道。
//
// 实例在链上的位置：新件入包时定链头（itemTraitsOf），开光上线前入包的件登录时补
// （equipBuildLoginPrepare）。链头是推定口径（equipdata/build.go 文件头），真机不对用
// gm build setrule 改单件。

import (
	"fmt"
	"math/rand"
	"net"
	"slices"
	"strconv"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/equipdata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// clientCustomBeginQiangHua CLIENT_CUSTOMMSG_BEGIN_QIANGHUA（client_custom_define.lua）。
const clientCustomBeginQiangHua int32 = 861

// 开光失败提示（systeminfo.idres）。
const (
	buildTipMoney    = "1231"               // 金钱不足，不能进行加工
	buildTipMaterial = "1232"               // 材料不足，不能进行加工
	buildTipCoupon   = "equip_sale_cailiao" // 您的材料不足，无法使用特殊开光服务
	buildTipJob      = "1233"               // 您的{@0:职业}身份不足，无法进行操作
)

// equipBuildIntn / equipBuildFloat 开光的随机源（测试换成定值）。
var (
	equipBuildIntn  = rand.Intn
	equipBuildFloat = rand.Float64
)

// equipBuildTables 开光规则表（与装备目录同一数据根；目录 / 规则表不可用＝nil）。
func (s *Server) equipBuildTables() *equipdata.BuildTables {
	catalog := s.equipCatalogOf()
	if catalog == nil {
		return nil
	}
	return catalog.Build()
}

// equipBuildInit 一件新装备的开光初始态：模板不可开光＝全零；可开光＝次数上限与选定的
// 链头（数据里配不出链头时只有上限，行上不带可开光位）。
func (s *Server) equipBuildInit(item equipdata.Item) (max, rule int) {
	if !item.IsCanBuild {
		return 0, 0
	}
	max = equipdata.BuildMax(item)
	if head, ok := s.equipBuildTables().Pick(item, equipBuildIntn); ok {
		rule = head.Rule
	}
	return max, rule
}

// equipBuildRowOf 装备行的开光位（entergen.SetEquipBuild 的取面）：模板不可开光全零；
// 可开光的带次数上限、已开次数，还能开时带当前这一步的池与下一步。实例没定链头（旧档、
// 数据里配不出链头）只带上限。开满且不在链终点的件（6 步链只开 4 次）官服行不带下一步。
func (s *Server) equipBuildRowOf(configID string, traits rolestate.ItemTraits) entergen.EquipBuildRow {
	catalog := s.equipCatalogOf()
	if catalog == nil {
		return entergen.EquipBuildRow{}
	}
	item, ok := catalog.Item(configID)
	if !ok || !item.IsCanBuild {
		return entergen.EquipBuildRow{}
	}
	row := entergen.EquipBuildRow{Max: traits.MaxBuildCount}
	if row.Max <= 0 {
		row.Max = equipdata.BuildMax(item)
	}
	if traits.BuildRule <= 0 {
		return row
	}
	row.Count = traits.BuildCount
	row.CanBuild = !traits.BuildStop && traits.BuildCount < row.Max
	if cur, ok := catalog.Build().Rule(traits.BuildRule); ok {
		row.Pool = cur.Pool
		if row.CanBuild || cur.Next == cur.ID {
			row.NextRule = cur.Next
		}
	}
	return row
}

// equipBuildLoginPrepare 登录自愈：开光上线前入包的件没有链头（旧口径把已开次数写成满）——
// 模板可开光、也没开过的件按新件定链头、已开次数清零。
func (s *Server) equipBuildLoginPrepare(pl *Player) {
	catalog := s.equipCatalogOf()
	if catalog == nil || pl == nil {
		return
	}
	heal := func(traits *rolestate.ItemTraits, configID string) {
		item, ok := catalog.Item(configID)
		if !ok || !item.IsCanBuild || traits.BuildRule > 0 || len(traits.Built) > 0 {
			return
		}
		traits.MaxBuildCount, traits.BuildRule = s.equipBuildInit(item)
		traits.BuildCount, traits.BuildStop = 0, false
	}
	for i := range pl.roleState.BagItems {
		heal(&pl.roleState.BagItems[i].ItemTraits, pl.roleState.BagItems[i].ConfigID)
	}
	for i := range pl.roleState.Equips {
		heal(&pl.roleState.Equips[i].ItemTraits, pl.roleState.Equips[i].ConfigID)
	}
}

// ---- 寻址 ----

// equipBuildRef 一次 861 指向的装备：已穿戴槽或装备背包页。
type equipBuildRef struct {
	wire  uint16 // 行帧 / 记录帧用的线视图号
	slot  int32
	worn  bool
	index int
}

func (r *equipBuildRef) traits(st *rolestate.RoleState) *rolestate.ItemTraits {
	if r.worn {
		return &st.Equips[r.index].ItemTraits
	}
	return &st.BagItems[r.index].ItemTraits
}

func (r *equipBuildRef) configID(st *rolestate.RoleState) string {
	if r.worn {
		return st.Equips[r.index].ConfigID
	}
	return st.BagItems[r.index].ConfigID
}

// equipBuildResolve 解析 (view, slot) 指向的装备；找不到返回 nil。
func equipBuildResolve(pl *Player, view, slot int32) *equipBuildRef {
	if slot < 1 {
		return nil
	}
	st := &pl.roleState
	if view == equipViewWire {
		for i := range st.Equips {
			if st.Equips[i].Slot == int(slot) {
				return &equipBuildRef{wire: uint16(equipViewWire), slot: slot, worn: true, index: i}
			}
		}
		return nil
	}
	page := entergen.BagPageOfWireView(uint16(view))
	if page == 0 {
		return nil
	}
	index := bagRowIndex(st, page, int(slot))
	if index < 0 {
		return nil
	}
	return &equipBuildRef{wire: entergen.BagViewOf(page), slot: slot, index: index}
}

// ---- C2S 861 ----

// handleBuildCustom CLIENT_CUSTOMMSG_BEGIN_QIANGHUA（861）：[861, view, index, jobid, itemreduce]。
func (s *Server) handleBuildCustom(pl *Player, message entergen.CustomInbound) {
	if pl == nil || !pl.haveRoleState || len(message.Values) < 3 {
		return
	}
	view, okView := message.Values[1].ExactInt32()
	index, okIndex := message.Values[2].ExactInt32()
	if !okView || !okIndex {
		return
	}
	job, _ := customStringAt(message, 3)
	coupon, _ := customStringAt(message, 4)
	if err := s.equipBuildStep(pl, view, index, job, coupon); err != nil {
		s.trace("equip build: %s view=%d slot=%d job=%q client=%d: %v", pl.Name, view, index, job, pl.Conn1, err)
	}
}

// equipBuildStep 开一步；没过校验什么都不动。要告诉客户端的失败（钱 / 料 / 券 / 职业等级）
// 就地发系统提示，其余静默；返回的 error 只进日志。
func (s *Server) equipBuildStep(pl *Player, view, slot int32, job, coupon string) error {
	catalog := s.equipCatalogOf()
	tables := s.equipBuildTables()
	ref := equipBuildResolve(pl, view, slot)
	if catalog == nil || tables == nil || ref == nil {
		return nil // 没有装备系统 / 找不到行：静默
	}
	st := &pl.roleState
	configID := ref.configID(st)
	item, ok := catalog.Item(configID)
	traits := ref.traits(st)
	if !ok || !item.IsCanBuild || traits.BuildRule <= 0 {
		return fmt.Errorf("%s 不可开光（模板 %t 链头 %d）", configID, ok && item.IsCanBuild, traits.BuildRule)
	}
	if traits.BuildStop || traits.BuildCount >= equipBuildLimit(item, *traits) {
		return fmt.Errorf("%s 已开 %d/%d 掐断=%t", configID, traits.BuildCount, equipBuildLimit(item, *traits), traits.BuildStop)
	}
	rule, _ := tables.Rule(traits.BuildRule)
	pool, ok := tables.Pool(rule.Pool)
	if !ok {
		return fmt.Errorf("%s 规则 %d 的池 %d 不在表里", configID, traits.BuildRule, rule.Pool)
	}
	if job != "" && job != pool.Job {
		return fmt.Errorf("%s 这一步是 %s，客户端送 %q", configID, pool.Job, job)
	}
	// 提示里的职业名取池的职业，不取客户端送来的串（它只是校验用的对照）。
	deny := func(tip string, err error) error {
		s.buildNotice(pl, tip, pool.Job)
		return err
	}
	if idx := st.LifeJobIndex(pool.Job); idx < 0 || st.Life.Jobs[idx].Level < int32(pool.JobLevel) {
		return deny(buildTipJob, fmt.Errorf("%s %s 等级不够（要 %d）", configID, pool.Job, pool.JobLevel))
	}
	// 券：带了的必须适用（部位 NeedMet 列了、等级与品质有减免值）且身上有；带券这一步
	// 的花费＝池的 Cost − 券的减免额（客户端同式）。
	cost := pool.Cost
	if coupon != "" {
		if !tables.CouponApplies(coupon, item.EquipType, item.Level, item.ColorLevel) {
			return fmt.Errorf("%s 券 %q 不适用", configID, coupon)
		}
		reduce, _ := tables.CouponReduce(coupon, item.ColorLevel) // 适用已核过，必有
		cost = max(pool.Cost-reduce, 0)
		if taskBagCount(pl, coupon) < 1 {
			return deny(buildTipCoupon, fmt.Errorf("%s 券 %s 不够", configID, coupon))
		}
	}
	if st.Money < cost {
		return deny(buildTipMoney, fmt.Errorf("%s 钱 %d < %d", configID, st.Money, cost))
	}
	for _, m := range pool.Materials {
		if m.Count > 0 && taskBagCount(pl, m.Item) < m.Count {
			if coupon != "" {
				return deny(buildTipCoupon, fmt.Errorf("%s 材料 %s ×%d 不够", configID, m.Item, m.Count))
			}
			return deny(buildTipMaterial, fmt.Errorf("%s 材料 %s ×%d 不够", configID, m.Item, m.Count))
		}
	}
	// 校验都过了才动手。
	if coupon != "" {
		s.consumeItemByConfigID(pl, coupon, 1)
	}
	for _, m := range pool.Materials {
		s.consumeItemByConfigID(pl, m.Item, m.Count)
	}
	if cost > 0 {
		st.Money -= cost
		if frame, err := moneyFrame(pl); err == nil {
			s.sendToClient(pl, frame)
		}
	}
	// 扣件会删背包行：之前取的行号与指针都作废，按 (view, slot) 重新定位再写实例。
	if ref = equipBuildResolve(pl, view, slot); ref == nil {
		return fmt.Errorf("%s 扣料后找不到行", configID)
	}
	traits = ref.traits(st)
	equipBuildApply(traits, item, pool, rule)
	s.equipBuildRebuild(pl, ref)
	s.sendRoleSave(pl)
	s.trace("equip build: %s 开光 %d/%d job=%s cost=%d client=%d", configID, traits.BuildCount, equipBuildLimit(item, *traits),
		pool.Job, cost, pl.Conn1)
	return nil
}

// equipBuildLimit 这一件的次数上限（实例记的 > 模板 / 品质缺省）。
func equipBuildLimit(item equipdata.Item, traits rolestate.ItemTraits) int {
	if traits.MaxBuildCount > 0 {
		return traits.MaxBuildCount
	}
	return equipdata.BuildMax(item)
}

// equipBuildApply 一步的结果落到实例：第一次开光先把模板包烙成实例前缀（之后面板以实例
// 为准，模板属性不丢），再记这一步掷出的包；没开满按继续概率决定走不走下一步。
func equipBuildApply(traits *rolestate.ItemTraits, item equipdata.Item, pool *equipdata.Pool, rule equipdata.Rule) {
	if traits.BuildCount == 0 {
		if !entergen.HasAffixPrefix(traits.Props, item.Packs) {
			traits.Props = append(slices.Clone(item.Packs), traits.Props...)
		}
		if !entergen.HasAffixPrefix(traits.Skills, item.SkillPacks) {
			traits.Skills = append(slices.Clone(item.SkillPacks), traits.Skills...)
		}
	}
	if len(pool.PropPacks) > 0 {
		pack := pool.PropPacks[equipBuildIntn(len(pool.PropPacks))]
		traits.Props = append(traits.Props, strconv.Itoa(pack))
		traits.Built = append(traits.Built, "1,"+strconv.Itoa(pack))
	}
	if len(pool.SkillPacks) > 0 {
		pack := pool.SkillPacks[equipBuildIntn(len(pool.SkillPacks))]
		traits.Skills = append(traits.Skills, strconv.Itoa(pack))
		traits.Built = append(traits.Built, "2,"+strconv.Itoa(pack))
	}
	traits.BuildCount++
	if pool.NeedBind {
		traits.Bind = 1
	}
	if traits.BuildCount >= equipBuildLimit(item, *traits) {
		return // 开满：停在这一步
	}
	if equipBuildFloat() < rule.Keep {
		traits.BuildRule = rule.Next
	} else {
		traits.BuildStop = true
	}
}

// equipBuildRebuild 重建这一行：清槽 + 行 + 记录行 → ping；已穿戴的再推面板 diff。
func (s *Server) equipBuildRebuild(pl *Player, ref *equipBuildRef) {
	st := &pl.roleState
	if ref.worn {
		item := st.Equips[ref.index]
		s.sendToClient(pl, entergen.ViewRemoveFrame(ref.wire, uint16(ref.slot)))
		if frames, err := entergen.EquipRowPushFrames(item); err == nil {
			s.sendFrames(pl, frames)
		} else {
			s.trace("equip build rebuild: 纸娃娃行编码失败 %s: %v", item.ConfigID, err)
		}
	} else {
		item := st.BagItems[ref.index]
		if frames, err := entergen.BagItemPushFrames(item); err == nil {
			s.sendFrames(pl, frames)
		} else {
			s.trace("equip build rebuild: 背包行编码失败 %s: %v", item.ConfigID, err)
		}
	}
	if ping, err := entergen.TreasurePingFrame(uint32(ref.wire), uint32(ref.slot), 1); err == nil {
		s.sendToClient(pl, ping)
	}
	if ref.worn {
		s.pushEquipPanel(pl)
	}
}

// buildNotice 系统提示 m1 [1,2,<文案键>,…]；带 {@0:职业} 的文案给职业名。
func (s *Server) buildNotice(pl *Player, tip, job string) {
	if tip == buildTipJob {
		name := job
		if catalog := s.lifeCatalog(); catalog != nil {
			name = lifeNameText(catalog, job)
		}
		s.treasureNotice(pl, tip, entergen.CustomString(name))
		return
	}
	s.treasureNotice(pl, tip)
}

// ---- GM ----

// gmBuild gm build <who> info <view> <slot> | setrule <view> <slot> <规则号> | reset <view> <slot>：
// 看一件的开光态 / 把它改到指定链头（清掉已开的）/ 重新定链头。真机核对链头推定用。
func (s *Server) gmBuild(pl *Player, nc net.Conn, fields []string) {
	usage := ">usage: gm build <who> info <view> <slot> | setrule <view> <slot> <规则号> | reset <view> <slot>\r" +
		">       view 1=身上（slot=部位槽）121=装备背包页；gm build <who> heads <ConfigID> 列可选链头\r"
	if pl == nil || !pl.haveRoleState || len(fields) < 3 {
		fmt.Fprint(nc, usage)
		return
	}
	catalog := s.equipCatalogOf()
	tables := s.equipBuildTables()
	if catalog == nil || tables == nil {
		fmt.Fprintf(nc, ">gm build: 装备目录 / 开光规则表不可用\r")
		return
	}
	if fields[2] == "heads" {
		if len(fields) < 4 {
			fmt.Fprint(nc, usage)
			return
		}
		s.gmBuildHeads(nc, catalog, tables, fields[3])
		return
	}
	if len(fields) < 5 {
		fmt.Fprint(nc, usage)
		return
	}
	view, err1 := strconv.Atoi(fields[3])
	slot, err2 := strconv.Atoi(fields[4])
	if err1 != nil || err2 != nil || view <= 0 || slot <= 0 {
		fmt.Fprint(nc, usage)
		return
	}
	ref := equipBuildResolve(pl, int32(view), int32(slot))
	if ref == nil {
		fmt.Fprintf(nc, ">gm build: view %d slot %d 没有装备\r", view, slot)
		return
	}
	st := &pl.roleState
	configID := ref.configID(st)
	item, ok := catalog.Item(configID)
	if !ok {
		fmt.Fprintf(nc, ">gm build: %s 不在装备目录里\r", configID)
		return
	}
	traits := ref.traits(st)
	switch fields[2] {
	case "info":
		fmt.Fprintf(nc, ">gm build info: %s（%s 品质 %d 等级 %d）开光 %d/%d 掐断=%t 链头规则=%d 模板位=%t\r", configID,
			item.EquipType, item.ColorLevel, item.Level, traits.BuildCount, equipBuildLimit(item, *traits), traits.BuildStop,
			traits.BuildRule, item.IsCanBuild)
		if traits.BuildRule > 0 {
			if rule, ok := tables.Rule(traits.BuildRule); ok {
				fmt.Fprintf(nc, ">  当前步：%s\r", equipBuildRuleText(tables, rule))
			}
		}
		fmt.Fprintf(nc, ">  模板包 属性=%v 招式=%v；实例 属性=%v 招式=%v；开光序列=%v\r", item.Packs, item.SkillPacks, traits.Props, traits.Skills, traits.Built)
		heads := tables.Heads(item)
		rules := make([]int, 0, len(heads))
		for _, h := range heads {
			rules = append(rules, h.Rule)
		}
		fmt.Fprintf(nc, ">  可选链头 %d 条：%v\r", len(heads), rules)
		if len(item.Direct) > 0 {
			fmt.Fprintf(nc, ">  直列属性：%v\r", item.Direct)
		}
		fmt.Fprintf(nc, ">  套装=%q 特效包=%q；可用的减免券=%v\r", item.TaozhuangID, item.EffectPackID,
			tables.Coupons(item.EquipType, item.Level, item.ColorLevel))
	case "setrule", "reset":
		rule := 0
		if fields[2] == "setrule" {
			if len(fields) < 6 {
				fmt.Fprint(nc, usage)
				return
			}
			rule, err1 = strconv.Atoi(fields[5])
			if err1 != nil || rule <= 0 {
				fmt.Fprint(nc, usage)
				return
			}
			if _, ok := tables.Rule(rule); !ok {
				fmt.Fprintf(nc, ">gm build setrule: 规则 %d 不在 equip_prop_rule.ini 里\r", rule)
				return
			}
		}
		if !item.IsCanBuild {
			fmt.Fprintf(nc, ">gm build: %s 模板不可开光（IsCanBuild 没写）\r", configID)
			return
		}
		s.equipBuildClear(traits)
		traits.MaxBuildCount = equipdata.BuildMax(item)
		if rule > 0 {
			traits.BuildRule = rule
		} else {
			_, traits.BuildRule = s.equipBuildInit(item)
		}
		s.equipBuildRebuild(pl, ref)
		s.sendRoleSave(pl)
		fmt.Fprintf(nc, ">gm build %s: %s 链头规则=%d 已开=%d（saved）\r", fields[2], configID, traits.BuildRule, traits.BuildCount)
	default:
		fmt.Fprint(nc, usage)
	}
}

// equipBuildClear 清掉开光出来的词条（Built 记了哪些包），回到没开过的状态；链头不动。
func (s *Server) equipBuildClear(traits *rolestate.ItemTraits) {
	drop := func(list []string, kind byte) []string {
		out := list[:0]
		for _, id := range list {
			if !slices.Contains(traits.Built, string(kind)+","+id) {
				out = append(out, id)
			}
		}
		return out
	}
	traits.Props, traits.Skills = drop(traits.Props, '1'), drop(traits.Skills, '2')
	traits.Built, traits.BuildCount, traits.BuildStop = nil, 0, false
}

// gmBuildHeads gm build heads <ConfigID>：这件模板能用的链头（职业 / 首步池 / 材料）。
func (s *Server) gmBuildHeads(nc net.Conn, catalog *equipdata.Catalog, tables *equipdata.BuildTables, configID string) {
	item, ok := catalog.Item(configID)
	if !ok {
		fmt.Fprintf(nc, ">gm build heads: %s 不在装备目录里\r", configID)
		return
	}
	heads := tables.Heads(item)
	fmt.Fprintf(nc, ">gm build heads: %s（%s 品质 %d 等级 %d 可开光=%t 上限 %d）可选链头 %d 条\r", configID, item.EquipType,
		item.ColorLevel, item.Level, item.IsCanBuild, equipdata.BuildMax(item), len(heads))
	for _, h := range heads {
		rule, _ := tables.Rule(h.Rule)
		fmt.Fprintf(nc, ">  规则 %d：%s", h.Rule, equipBuildRuleText(tables, rule))
	}
}

// equipBuildRuleText 规则的可读摘要：池号、职业 / 等级、花费、材料、包数、继续概率、下一步。
func equipBuildRuleText(tables *equipdata.BuildTables, rule equipdata.Rule) string {
	pool, ok := tables.Pool(rule.Pool)
	if !ok {
		return fmt.Sprintf("规则 %d 的池 %d 不在表里", rule.ID, rule.Pool)
	}
	return fmt.Sprintf("规则 %d 池 %d %s %d 级 花费 %d 材料 %v 属性包 %d 招式包 %d 绑定=%t 继续概率 %v → 下一步规则 %d",
		rule.ID, pool.ID, pool.Job, pool.JobLevel, pool.Cost, pool.Materials, len(pool.PropPacks), len(pool.SkillPacks), pool.NeedBind, rule.Keep, rule.Next)
}
