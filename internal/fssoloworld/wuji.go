package fssoloworld

// wuji.go 武技面板（C2S 150 的子令 21–28，与经脉同一消息号 custom_jingmai_wuji_msg；
// S2C 435 on_wuji_msg）。数据面 internal/wujidata，存档 rolestate.WuJi。
//
// 客户端契约（form_wuxue_skill.lua 的 on_wuji_msg——custom_handler.lua 只把 435 派给
// 它；同目录的 form_wuxue_wuji_new.lua 是没人引用的旧窗，格数都不一样，不算。武学
// 主表单在、且武技面板或招式表单开着时才处理；官服抓包里 435 零帧——帧序是客户端
// Lua 的要求，没有真机样本）：
//
//	打开面板  C2S 150/21 → 435/8 栏 1 → 435/8 栏 2 → 435/6 已学位图 → 435/4 栏 1 →
//	          435/4 栏 2 → 435/5 栏 3 激活位图。客户端关面板时清本地状态，每次打开都重推；
//	          435/4 是追加语义（AddWearWuJi），推之前先 435/8 清栏。
//	435/4    [435, 4, 栏, 武技号…]  整栏格子：栏 1 一页 8 格、栏 2 四页共 64 格，已解锁的
//	          格各一项，0＝空格；客户端拿列表长度当已解锁格数
//	435/5    [435, 5, 栏, (格, 武技号)…]  改已有格子；栏 3 是 (行号, 位图)… 激活位图
//	435/6    [435, 6, (行号, 位图)…]  已学位图；行＝(号−1)/32、位＝(号−1)%32
//	435/8    [435, 8, 栏]  清栏
//	解锁格    150/22 [栏, 格下标（0 基，栏 2 跨页连续）, 引导]：只能解下一格；要的武技点
//	          ＝ wujibox_need[格 + 1]（1–6 免、7 起 1 / 2 / 4 / 8），扣 WuJiPoint → 整栏重推
//	穿戴     150/23 [栏, 武技号, 格]：武技类型要属于这个栏、已学、格已解锁 → 整栏重推
//	清一格   150/28 [栏, 格]：花修为 ResetSingle
//	清一栏   150/24 [栏]：花修为 ResetWuJi
//	重置格   150/27：花修为 ResetSlot，两栏格子全收回、花掉的武技点退还
//	激活     150/25 / 26 [武技号]：wuji_activate.ini [wuji_action] 里的武技（真表 65 条：
//	          特效类 31 ＋ 增强类 34，按激活分组认、不按类型），同激活分组只能激活一个
//	          → 435/5 栏 3
//
// 位图（435/6、435/5 栏 3）每次都推 0 行到最大号所在行的整段：客户端那张「行号 → 位图」
// 的表是按行覆盖的，只推有值的行，取消到空时旧位会留在客户端。
//
// 效果：
//   - 第二栏穿着的武技进玩家记录 SecondWearWuJiRec（官方 196；entergen/wujirecords.go）。
//     客户端条件表拿它判「武技穿着」——condition.ini Type=4 Name=SecondWearWuJiRec
//     Para2=武技号 290 条，与 [wuji_replace_skill] 的条件号一一对应（113969↔171、
//     113949↔102）：用被替换的那一招时客户端自动换成武技变体技能 wuji_<招式>。
//   - 变体技能（[wuji_replace_skill] 的替换技能，一律叫 wuji_<招式>）第一次穿时补进技能
//     视图（View40 行 → MaxLevel → CanUse），之后各变体行的 CanUse 按「武技穿着 / 激活着」
//     重推（skillrows.go skillRowInfo）；行不回收。表里 286 个替换技能只有 431 的第二个
//     不带 wuji_ 前缀（CS_slzp_lzs03_hide——本体招式自己的伴生隐藏招式），不归武技管。
//   - 激活位图＝显式激活的（150/25、26）∪ 第二栏穿着的——所以第二栏一变（穿戴 / 清格 /
//     清栏 / 重置格）激活位图也要重推，不然客户端的激活态要等重开面板才跟上。
//
// 穿戴变化一律整栏重推（435/8 → 435/4），不发 435/5 的单格更新：435/5 只改格子位置，
// 客户端的穿戴状态只在 435/4 的追加路径上走（参考服 wuji.go 在同款客户端上的结论）。
//
// 没接的：武技书（道具 WuJiIndex>0 使用学会）、[wuji_level] 等级分组、overload 435/7；
// 激活态只在面板打开时经 435/5 下发（登录即生效的权威通道没有样本——参考服推的
// WuJiActivateRec 不在官方记录表里）；参考服「穿一个＝同家族整组穿戴」的私服口径没跟
// （这份 condition.ini 里没有整套条件，单穿条件按武技号逐条判）。

import (
	"fmt"
	"net"
	"strconv"
	"strings"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/jingmai"
	"github.com/lizhanyin/9yin-server-go/internal/npcfeed"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
	"github.com/lizhanyin/9yin-server-go/internal/wujidata"
)

// 消息号与子消息。
const (
	serverWuJiMsg int32 = 435 // on_wuji_msg
	wujiMsgWear   int32 = 4
	wujiMsgUpdate int32 = 5
	wujiMsgLearn  int32 = 6
	wujiMsgClear  int32 = 8
)

// C2S 150 子令（form_wuxue_skill.lua MSG_CLIENT_WUJI_* / MSG_CHIENT_WUJI_*）。
const (
	wujiSubRefresh  int32 = 21 // 打开面板
	wujiSubOpenBox  int32 = 22 // 解锁下一格
	wujiSubWear     int32 = 23 // 穿戴
	wujiSubClearBar int32 = 24 // 清一栏
	wujiSubActivate int32 = 25 // 激活特效类
	wujiSubCancel   int32 = 26 // 取消激活
	wujiSubDelSlots int32 = 27 // 重置全部格
	wujiSubClearOne int32 = 28 // 清一格
)

// wujiTipNoFaculty 修为不足（systeminfo 8059）：清格 / 清栏 / 重置格扣修为不够时——
// 这三处客户端不做本地校验，别的拒绝（点不足、重复穿、格不对）客户端自己已经拦过。
const wujiTipNoFaculty = "8059"

// wujiRecord SecondWearWuJiRec 的官方记录下标。
func wujiRecord() uint16 { return clientdata.MustRecordIndexByName("SecondWearWuJiRec") }

func (s *Server) wujiCatalog() *wujidata.Catalog {
	return wujidata.Cached(npcfeed.ResolveRoot())
}

// handleWuJi C2S 150 的武技子令（jingmai.go handleJingMaiCultivate 分流；v 是整条消息
// 的值表，参数从第 3 位起）。
func (s *Server) handleWuJi(pl *Player, sub int32, v []entergen.CustomInboundValue) {
	c := s.wujiCatalog()
	if c == nil || c.Len() == 0 {
		s.trace("wuji: 武技目录缺席（数据根 %s）client=%d", npcfeed.ResolveRoot(), pl.Conn1)
		return
	}
	s.wujiEnsureLearned(&pl.roleState, c)
	arg := func(i int) (int32, bool) {
		if i >= len(v) {
			return 0, false
		}
		return v[i].ExactInt32()
	}
	bar, okBar := arg(2)
	switch sub {
	case wujiSubRefresh:
		s.wujiPushPanel(pl, c)
	case wujiSubOpenBox:
		if slot, ok := arg(3); okBar && ok {
			s.wujiOpenBox(pl, c, bar, slot)
		}
	case wujiSubWear:
		id, okID := arg(3)
		if pos, ok := arg(4); okBar && okID && ok {
			s.wujiWear(pl, c, bar, id, pos)
		}
	case wujiSubClearBar:
		if okBar {
			s.wujiClearBar(pl, c, bar)
		}
	case wujiSubClearOne:
		if pos, ok := arg(3); okBar && ok {
			s.wujiClearOne(pl, c, bar, pos)
		}
	case wujiSubDelSlots:
		s.wujiResetSlots(pl, c)
	case wujiSubActivate, wujiSubCancel:
		if id, ok := arg(2); ok {
			s.wujiActivate(pl, c, id, sub == wujiSubActivate)
		}
	}
}

// wujiEnsureLearned 第一次开面板：已学集合落成表里的默认学会清单（之后只增不减）。
func (s *Server) wujiEnsureLearned(st *rolestate.RoleState, c *wujidata.Catalog) {
	if len(st.WuJi.Learned) > 0 || c == nil {
		return
	}
	st.WuJi.Learned = c.DefaultLearned()
}

// wujiPoints 剩余武技点与上限。
func (s *Server) wujiPoints(st *rolestate.RoleState) (max, cur int32) {
	return jingmai.WuJiPoints(st)
}

// ---- 帧构造 ----

// wujiSend 一帧 435：values 是子消息起的整串值（编码失败只留痕）。
func (s *Server) wujiSend(pl *Player, values ...entergen.CustomValue) {
	s.jingMaiCustom(pl, serverWuJiMsg, values...)
}

// wujiBitmapValues 位图的 (行号, 位图) 对：行＝(号−1)/32、位＝(号−1)%32，0 行到 rows−1
// 行整段都给（零值行也占一行——客户端拿行数当已学计数）。
func wujiBitmapValues(ids []int32, rows int) []entergen.CustomValue {
	bits := make([]int32, rows)
	for _, id := range ids {
		if id >= 1 && int((id-1)/32) < rows {
			bits[(id-1)/32] |= 1 << uint((id-1)%32)
		}
	}
	values := make([]entergen.CustomValue, 0, rows*2)
	for row, value := range bits {
		values = append(values, entergen.CustomInt(int32(row)), entergen.CustomInt(value))
	}
	return values
}

// wujiSendClear 435/8 清栏。
func (s *Server) wujiSendClear(pl *Player, bar int32) {
	s.wujiSend(pl, entergen.CustomInt(wujiMsgClear), entergen.CustomInt(bar))
}

// wujiSendBar 435/4 整栏格子（0＝空格；一格都没解锁时不发——客户端对只有栏号的这一帧
// 直接丢，435/8 已经清过）。
func (s *Server) wujiSendBar(pl *Player, bar int32) {
	slots := pl.roleState.WuJi.Slots[bar-1]
	if len(slots) == 0 {
		return
	}
	values := []entergen.CustomValue{entergen.CustomInt(wujiMsgWear), entergen.CustomInt(bar)}
	for _, id := range slots {
		values = append(values, entergen.CustomInt(id))
	}
	s.wujiSend(pl, values...)
}

// wujiSendLearned 435/6 已学位图。
func (s *Server) wujiSendLearned(pl *Player, c *wujidata.Catalog) {
	s.wujiSend(pl, append([]entergen.CustomValue{entergen.CustomInt(wujiMsgLearn)},
		wujiBitmapValues(pl.roleState.WuJi.Learned, c.BitmapRows())...)...)
}

// wujiActiveIDs 激活位图的武技集：显式激活的 ∪ 第二栏穿着的。
func wujiActiveIDs(st *rolestate.RoleState) []int32 {
	ids := append([]int32(nil), st.WuJi.Active...)
	return append(ids, st.WuJi.Slots[1]...)
}

// wujiSendActive 435/5 栏 3 激活位图。
func (s *Server) wujiSendActive(pl *Player, c *wujidata.Catalog) {
	s.wujiSend(pl, append([]entergen.CustomValue{entergen.CustomInt(wujiMsgUpdate), entergen.CustomInt(wujidata.BarEffect)},
		wujiBitmapValues(wujiActiveIDs(&pl.roleState), c.BitmapRows())...)...)
}

// wujiPushPanel 打开面板的整推（帧序见文件头）。
func (s *Server) wujiPushPanel(pl *Player, c *wujidata.Catalog) {
	for bar := int32(1); bar <= 2; bar++ {
		s.wujiSendClear(pl, bar)
	}
	s.wujiSendLearned(pl, c)
	for bar := int32(1); bar <= 2; bar++ {
		s.wujiSendBar(pl, bar)
	}
	s.wujiSendActive(pl, c)
}

// ---- 面板动作 ----

// wujiOpenBox 解锁下一格：只能解「已解锁格数」那一格；要的武技点＝wujibox_need[格 + 1]。
func (s *Server) wujiOpenBox(pl *Player, c *wujidata.Catalog, bar, slot int32) {
	st := &pl.roleState
	if bar != wujidata.BarCombo && bar != wujidata.BarEnhance {
		return
	}
	slots := &st.WuJi.Slots[bar-1]
	if slot != int32(len(*slots)) || slot >= int32(wujidata.BarSlots[bar]) {
		s.trace("wuji: 解锁格被拒 bar=%d slot=%d client=%d", bar, slot, pl.Conn1)
		return
	}
	need := c.SlotNeed(int(slot) + 1)
	if _, cur := s.wujiPoints(st); cur < need {
		s.trace("wuji: 武技点不足 要 %d 有 %d bar=%d slot=%d client=%d", need, cur, bar, slot, pl.Conn1)
		return
	}
	st.JingMaiState.WuJiSpent += need
	if need > 0 {
		_, cur := s.wujiPoints(st)
		s.jingMaiProp(pl, "WuJiPoint", entergen.Int32Value(cur))
	}
	*slots = append(*slots, 0)
	s.wujiSendClear(pl, bar)
	s.wujiSendBar(pl, bar)
	s.sendRoleSave(pl)
}

// wujiWear 穿戴：格要已解锁；武技类型属于这个栏、已学。同一个武技别处穿着的先摘掉
// （客户端本地拦了，这是兜底），顶掉的那一格按清格走（不收费）。
func (s *Server) wujiWear(pl *Player, c *wujidata.Catalog, bar, id, pos int32) {
	st := &pl.roleState
	def, ok := c.Def(id)
	if !ok || bar < 1 || bar > 2 || bar != def.Bar || !st.WuJiLearned(id) {
		s.trace("wuji: 穿戴被拒 bar=%d id=%d pos=%d client=%d", bar, id, pos, pl.Conn1)
		return
	}
	if pos < 0 || pos >= int32(len(st.WuJi.Slots[bar-1])) {
		s.trace("wuji: 穿戴的格没解锁 bar=%d pos=%d client=%d", bar, pos, pl.Conn1)
		return
	}
	// 被摘掉格的栏与这次穿的栏都要重推（下标＝栏号 − 1）。
	var touched [2]bool
	for other := range st.WuJi.Slots {
		for i, worn := range st.WuJi.Slots[other] {
			if worn == id {
				st.WuJi.Slots[other][i] = 0
				touched[other] = true
			}
		}
	}
	touched[bar-1] = true
	st.WuJi.Slots[bar-1][pos] = id
	for b := range touched {
		if touched[b] {
			s.wujiChanged(pl, c, int32(b+1))
		}
	}
}

// wujiClearOne 清一格（花修为 ResetSingle）；空格不动、不收费。
func (s *Server) wujiClearOne(pl *Player, c *wujidata.Catalog, bar, pos int32) {
	st := &pl.roleState
	if bar < 1 || bar > 2 || pos < 0 || pos >= int32(len(st.WuJi.Slots[bar-1])) || st.WuJi.Slots[bar-1][pos] == 0 {
		return
	}
	if _, _, single := c.Cost(); !s.wujiSpendFaculty(pl, single) {
		return
	}
	st.WuJi.Slots[bar-1][pos] = 0
	s.wujiChanged(pl, c, bar)
}

// wujiClearBar 清一栏（花修为 ResetWuJi）；整栏本来就空不动、不收费。
func (s *Server) wujiClearBar(pl *Player, c *wujidata.Catalog, bar int32) {
	st := &pl.roleState
	if bar < 1 || bar > 2 || !wujiBarWorn(st.WuJi.Slots[bar-1]) {
		return
	}
	barCost, _, _ := c.Cost()
	if !s.wujiSpendFaculty(pl, barCost) {
		return
	}
	wujiBarEmpty(&st.WuJi.Slots[bar-1])
	s.wujiChanged(pl, c, bar)
}

// wujiResetSlots 重置全部格（花修为 ResetSlot）：两栏格子全收回，花掉的武技点退还。
func (s *Server) wujiResetSlots(pl *Player, c *wujidata.Catalog) {
	st := &pl.roleState
	if len(st.WuJi.Slots[0]) == 0 && len(st.WuJi.Slots[1]) == 0 {
		return
	}
	_, slotsCost, _ := c.Cost()
	if !s.wujiSpendFaculty(pl, slotsCost) {
		return
	}
	st.WuJi.Slots = [2][]int32{}
	st.JingMaiState.WuJiSpent = 0
	_, cur := s.wujiPoints(st)
	s.jingMaiProp(pl, "WuJiPoint", entergen.Int32Value(cur))
	for bar := int32(1); bar <= 2; bar++ {
		s.wujiSendClear(pl, bar)
	}
	s.wujiSyncRecord(pl)
	s.wujiSendActive(pl, c) // 第二栏穿着的从激活位图里退掉
	s.wujiApplyVariants(pl, c)
	s.sendRoleSave(pl)
}

// wujiActivate 激活 / 取消激活特效类武技（同激活分组互斥）。
func (s *Server) wujiActivate(pl *Player, c *wujidata.Catalog, id int32, on bool) {
	st := &pl.roleState
	def, ok := c.Def(id)
	if !ok || def.ActGroup == 0 || !st.WuJiLearned(id) {
		s.trace("wuji: 激活被拒 id=%d on=%t client=%d", id, on, pl.Conn1)
		return
	}
	if !st.WuJiToggleActive(id, on, c.ActGroupMembers(def.ActGroup)) {
		return
	}
	s.wujiSendActive(pl, c)
	s.wujiApplyVariants(pl, c)
	s.sendRoleSave(pl)
}

// wujiChanged bar 那一栏的格子变了：整栏重推 → （第二栏）重建穿戴记录、激活位图重推
// （穿着的也算激活着）→ 变体技能 → 落库。
func (s *Server) wujiChanged(pl *Player, c *wujidata.Catalog, bar int32) {
	s.wujiSendClear(pl, bar)
	s.wujiSendBar(pl, bar)
	if bar == wujidata.BarEnhance {
		s.wujiSyncRecord(pl)
		s.wujiSendActive(pl, c)
	}
	s.wujiApplyVariants(pl, c)
	s.sendRoleSave(pl)
}

// wujiSpendFaculty 扣修为并推余额；不够发「修为不足」。收费为 0（表里没给）不扣不推。
func (s *Server) wujiSpendFaculty(pl *Player, cost int32) bool {
	st := &pl.roleState
	if cost <= 0 {
		return true
	}
	if st.Faculty < cost {
		s.trace("wuji: 修为不足 要 %d 有 %d client=%d", cost, st.Faculty, pl.Conn1)
		s.lifeTip(pl, wujiTipNoFaculty)
		return false
	}
	st.Faculty -= cost
	s.jingMaiProp(pl, "Faculty", entergen.Int32Value(st.Faculty))
	return true
}

// wujiBarWorn 这一栏有没有穿着的武技。
func wujiBarWorn(slots []int32) bool {
	for _, worn := range slots {
		if worn != 0 {
			return true
		}
	}
	return false
}

// wujiBarEmpty 整栏清空（格子保留）。
func wujiBarEmpty(slots *[]int32) {
	for i := range *slots {
		(*slots)[i] = 0
	}
}

// ---- 穿戴记录 ----

// wujiSyncRecord SecondWearWuJiRec 重建：行＝第二栏穿着的武技（格序），按 memo 记的旧行数
// 倒序删后从 0 行整推。
func (s *Server) wujiSyncRecord(pl *Player) {
	s.rebuildRecord(pl, wujiRecord(), &pl.wujiRecRows, entergen.SecondWearWuJiRows(pl.roleState.WuJi.Slots[1]))
}

// wujiEnterSync 登录 / 切图重入后记下记录海推了的 SecondWearWuJiRec 行数（运行期重建
// 按它倒序删；行推在 entergen/wujirecords.go）。
func (s *Server) wujiEnterSync(pl *Player) {
	pl.wujiRecRows = len(entergen.SecondWearWuJiRows(pl.roleState.WuJi.Slots[1]))
}

// ---- 效果：替换出来的变体技能 ----

// wujiIsVariant 是不是武技换出来的变体技能：[wuji_replace_skill] 的替换技能按 wuji_<招式>
// 命名；不带这个前缀的（431 的第二个 CS_slzp_lzs03_hide）是本体招式的伴生隐藏招式，当普通
// 技能。
func wujiIsVariant(configID string) bool {
	return strings.HasPrefix(strings.ToLower(configID), "wuji_")
}

// wujiVariantUsable 一个技能行此刻能不能用：是武技换出来的变体时看那个武技是否
// 穿着 / 激活着；别的技能不看这一层（skillrows.go skillRowInfo 调）。
func (s *Server) wujiVariantUsable(st *rolestate.RoleState, configID string) bool {
	if !wujiIsVariant(configID) {
		return true
	}
	id, ok := s.wujiCatalog().WuJiOfVariant(configID)
	return !ok || st.WuJiWorn(id)
}

// wujiApplyVariants 穿戴 / 激活集合变了：穿着的武技换出来的变体技能还没进技能视图的
// 补进行去（第一次穿＝学会），之后全部变体行的 CanUse 按穿着与否重推。
func (s *Server) wujiApplyVariants(pl *Player, c *wujidata.Catalog) {
	st := &pl.roleState
	for bar := range st.WuJi.Slots {
		for _, id := range st.WuJi.Slots[bar] {
			s.wujiLearnVariants(pl, c, id)
		}
	}
	for _, id := range st.WuJi.Active {
		s.wujiLearnVariants(pl, c, id)
	}
	s.sendFrames(pl, s.skillCanUseDeltaFrames(pl))
}

// wujiLearnVariants 某个穿着的武技换出来的变体技能，没学的学会。
func (s *Server) wujiLearnVariants(pl *Player, c *wujidata.Catalog, id int32) {
	def, ok := c.Def(id)
	if !ok {
		return
	}
	for _, replace := range def.Replaces {
		if wujiIsVariant(replace.Variant) && skillIndexOf(&pl.roleState, replace.Variant) < 0 {
			s.wujiLearnSkill(pl, replace.Variant)
		}
	}
}

// wujiLearnSkill 把一招变体补进技能视图（目录里没有的不落档）：View40 行 → MaxLevel →
// CanUse（learnedSkillRowFrames；triggerSkillLearn 同形，不带「学会」提示簇——玩家没有
// 学书，招式表单里也不该弹）。
func (s *Server) wujiLearnSkill(pl *Player, configID string) {
	st := &pl.roleState
	catalog := s.skillCatalog()
	if catalog == nil {
		return
	}
	def, err := catalog.Definition(configID, 1)
	if err != nil {
		s.trace("wuji: 变体技能 %s 不在技能目录 client=%d", configID, pl.Conn1)
		return
	}
	row := rolestate.StarterSkill{ConfigID: def.ID, StaticData: def.StaticData, ItemType: def.ItemType,
		Level: 1, MaxLevel: s.skillTrainMaxOf(def.ID, def.Levels), PauseTime: float64(def.PauseTimeMS)}
	index := len(st.Skills)
	frame, err := entergen.SkillRowFrame(pl.roleState, index, row)
	if err != nil {
		s.trace("wuji: 技能行帧编码失败 %s: %v", configID, err)
		return
	}
	st.Skills = append(st.Skills, row)
	s.sendToClient(pl, frame)
	s.sendFrames(pl, s.learnedSkillRowFrames(pl, index, row, row.MaxLevel))
	s.trace("wuji: 变体技能 %s 进技能视图（行 %d）client=%d", configID, index+1, pl.Conn1)
}

// ---- GM ----

// gmWuJiCommand gm wuji <who> [status | learn <武技号> | open [栏 [格数]] | reset]：武技面板
// 读数与测试动作（直接学一个武技、不花武技点开格、面板复位）。
func (s *Server) gmWuJiCommand(nc net.Conn, pl *Player, who string, fields []string) {
	c := s.wujiCatalog()
	if c == nil || c.Len() == 0 {
		fmt.Fprintf(nc, ">gm wuji: 武技目录缺席（数据根 %s）\r", npcfeed.ResolveRoot())
		return
	}
	st := &pl.roleState
	s.wujiEnsureLearned(st, c)
	usage := ">usage: gm wuji " + who + " [status | learn <武技号> | open [栏 [格数]] | reset]\r"
	if len(fields) >= 3 {
		switch fields[2] {
		case "learn":
			if len(fields) < 4 {
				fmt.Fprint(nc, usage)
				return
			}
			id, err := strconv.ParseInt(fields[3], 10, 32)
			def, ok := c.Def(int32(id))
			if err != nil || !ok {
				fmt.Fprintf(nc, ">gm wuji: 没有 %s 这个武技\r", fields[3])
				return
			}
			if !st.WuJiLearned(def.ID) {
				st.WuJi.Learned = append(st.WuJi.Learned, def.ID)
			}
			fmt.Fprintf(nc, ">gm wuji: %s 学会武技 %d（%s，栏 %d）\r", who, def.ID, def.Name, def.Bar)
		case "open":
			// 不花武技点开格：缺省两栏开满；给了格数就按格数（多的收回，花掉的武技点
			// 按现格数重算）。
			bar, count := int32(0), int32(-1)
			if len(fields) >= 4 {
				if value, err := strconv.ParseInt(fields[3], 10, 32); err == nil {
					bar = int32(value)
				}
			}
			if len(fields) >= 5 {
				if value, err := strconv.ParseInt(fields[4], 10, 32); err == nil {
					count = int32(value)
				}
			}
			for b := int32(1); b <= 2; b++ {
				if bar != 0 && bar != b {
					continue
				}
				n := int32(wujidata.BarSlots[b])
				if count >= 0 && count < n {
					n = count
				}
				slots := st.WuJi.Slots[b-1]
				if int32(len(slots)) > n {
					slots = slots[:n]
				}
				for int32(len(slots)) < n {
					slots = append(slots, 0)
				}
				st.WuJi.Slots[b-1] = slots
			}
			spent := int32(0)
			for b := range st.WuJi.Slots {
				for slot := 1; slot <= len(st.WuJi.Slots[b]); slot++ {
					spent += c.SlotNeed(slot)
				}
			}
			st.JingMaiState.WuJiSpent = spent
			_, cur := s.wujiPoints(st)
			s.jingMaiProp(pl, "WuJiPoint", entergen.Int32Value(cur))
			fmt.Fprintf(nc, ">gm wuji: %s 开格 栏1 %d/%d 栏2 %d/%d（武技点已花 %d）\r", who,
				len(st.WuJi.Slots[0]), wujidata.BarSlots[1], len(st.WuJi.Slots[1]), wujidata.BarSlots[2], spent)
		case "reset":
			st.WuJi = rolestate.WuJiState{Learned: c.DefaultLearned()}
			st.JingMaiState.WuJiSpent = 0
			_, cur := s.wujiPoints(st)
			s.jingMaiProp(pl, "WuJiPoint", entergen.Int32Value(cur))
			fmt.Fprintf(nc, ">gm wuji: %s 面板已复位（已学回落默认清单，格子全收回）\r", who)
		case "status":
		default:
			fmt.Fprint(nc, usage)
			return
		}
		if fields[2] != "status" { // 读数只打一行，不动面板
			s.wujiPushPanel(pl, c)
			s.wujiSyncRecord(pl)
			s.wujiApplyVariants(pl, c)
			s.sendRoleSave(pl)
		}
	}
	max, cur := s.wujiPoints(st)
	fmt.Fprintf(nc, ">gm wuji: %s 已学 %d（目录 %d）武技点 %d/%d 栏1%v 栏2%v 激活%v 记录行 %d\r", who,
		len(st.WuJi.Learned), c.Len(), cur, max, st.WuJi.Slots[0], st.WuJi.Slots[1], st.WuJi.Active,
		pl.wujiRecRows)
}
