package fssoloworld

// bodysize.go 小体格（参考服 cmd/protocol-probe body_size.go + role_info_body_scale.go
// 移植；数据面 internal/bodydata）：
//
//	体型药	msg31 用 size_* 道具（share/rule/body_item.ini）。UseType=1 维持体型 →
//	        BodyType 换成药的体型（须与性别同奇偶：女奇男偶）、体型值减 Add（下限
//	        -100，同体型再吃在原值上累减）；UseType=3 恢复体型 → 回常服体型、体型
//	        值 0（已是常服不白吃）。生效后推一帧体型属性批：BodyType / BodyScale /
//	        BodySize / NewSuit / ClientBodySizeReset=0——ClientBodySizeReset 必须保持
//	        0，客户端把它当「显式要求恢复成人缩放」的请求位。官方属性表里没有
//	        IsLoli（参考服按自己那份表发；本仓不发，客户端按 BodyType 判）。
//	装备	变成小体格（3 萝莉 / 4 正太）时成人四槽（帽 1 / 衣 3 / 裤 4 / 鞋 8）的件
//	        收进 roleState.Body.Stash——不进背包：客户端 RefreshBodyNorEquip 会重载
//	        这四槽、不认成人模型；槽 40 换上新体型套装 s_jianghu_1_g / _b。恢复常服
//	        时套装件摘掉、收起的件按原槽穿回。
//	登录	进场就绪簇之后、体型不是常服的号补推体型属性批（0x0D 的 Type=2 先于
//	        BodyType 解出，首个合成可能先按成人模型建——显式属性纠正它）；旁观者
//	        建档（entergen/bystander.go）按存档体型发 BodyType / BodyScale，变形那
//	        一下经 0x2D 外观增量推给旁观者（参考服只推本人；未真机）。
//	C 面板	C2S 770 [770,"",6]（人物面板打开）后 900ms 再补一帧 BodyScale：面板建好
//	        预览角色后 RefreshBodyNorEquip 会把它重置回 1.0。
//
// 不做的：UseType=2 的 buff 体型（官服表里没有这种药）；御姐 / 壮汉（5 / 6）表里
// 没有药能变、也没有缩放行——逻辑通着，按 1.0 缩放。都在事件循环上跑。

import (
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/bodydata"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/itemdata"
	"github.com/lizhanyin/9yin-server-go/internal/npcfeed"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
	"github.com/lizhanyin/9yin-server-go/internal/rule"
)

const (
	// clientCustomJiuYinzhiGetInfo CLIENT_CUSTOMMSG_JIUYINZHI_GET_INFO：九阴志 /
	// 人物面板的信息查询（分发在 jiuyinzhi.go；子命令 6 人物面板那一路兼作
	// 小体格的 BodyScale 补推）。
	clientCustomJiuYinzhiGetInfo int32 = 770
	// bodyNewSuitSlot 新体型套装槽（装备槽 40，fashion.go fashionSlotNewBase）。
	bodyNewSuitSlot = fashionSlotNewBase
)

var (
	// bodyScaleRedelay C 面板补推 BodyScale 的延迟（参考服 900ms）。
	bodyScaleRedelay = rule.Duration("World", "BodyScaleRedelay", "MS", 900*time.Millisecond, "C 面板补推 BodyScale 的延迟（参考服 900ms）")
)

// bodyAdultSlots 成人模型的四个身体槽（变小体格时收起、恢复时穿回）。
var bodyAdultSlots = []int{entergen.EquipSlotHat, entergen.EquipSlotCloth, entergen.EquipSlotPants, entergen.EquipSlotShoes}

// ---- 目录（进程级缓存，weatherCatalogOf 同款 root 锚定） ----

var (
	bodyMu        sync.Mutex
	bodyRootTried string
	bodyCatalog   *bodydata.Catalog
	// bodyOverride 测试缝：非 nil 时目录直接用它（不读数据根）。
	bodyOverride *bodydata.Catalog
)

// bodyCatalogOf 小体格目录（body_item.ini + player_body.ini）。root 空时每次重试。
func bodyCatalogOf() *bodydata.Catalog {
	bodyMu.Lock()
	defer bodyMu.Unlock()
	if bodyOverride != nil {
		return bodyOverride
	}
	root := npcfeed.ResolveRoot()
	if root == "" {
		return bodydata.LoadRoot("")
	}
	if root == bodyRootTried {
		return bodyCatalog
	}
	bodyRootTried, bodyCatalog = root, bodydata.LoadRoot(root)
	return bodyCatalog
}

// init 把缩放查表接进 entergen（旁观者建档的 BodyScale 与本人的体型帧同源）。
func init() {
	entergen.BodyScaleSource = func(bodyType int32) float32 { return bodyCatalogOf().Scale(bodyType) }
}

// ---- 读数 ----

// bodyNormalType 常服体型号（存档性别 1 男 / 2 女 → 2 / 1）。
func bodyNormalType(st *rolestate.RoleState) int32 {
	return (rolestate.BodyState{}).EffectiveBodyType(st.Sex)
}

// bodyTypeOf 此刻生效的体型号。
func bodyTypeOf(st *rolestate.RoleState) int32 {
	return st.Body.EffectiveBodyType(st.Sex)
}

// bodySizeOf 体型值：存档体型就是当前体型时取存档值，否则 0。
func bodySizeOf(st *rolestate.RoleState, bodyType int32) int32 {
	if st.Body.Type == bodyType {
		return st.Body.Size
	}
	return 0
}

// bodySexWire 存档性别 → 客户端性别位（0 男 / 1 女）。
func bodySexWire(st *rolestate.RoleState) byte {
	if st.Sex == 2 {
		return 1
	}
	return 0
}

// bodyChanged 体型是不是已经离开常服。
func bodyChanged(st *rolestate.RoleState) bool {
	return bodyTypeOf(st) != bodyNormalType(st)
}

// bodyProps 体型属性批（本人 0x10）。NewSuit 只在小体格时带（槽 40 上的件，没穿
// 就给默认套装件）；NewFashion* 是时装槽 41–43 的真实件，不在这里清。
func bodyProps(pl *Player) []entergen.IndexedProperty {
	st := &pl.roleState
	bodyType := bodyTypeOf(st)
	props := []entergen.IndexedProperty{
		entergen.NamedProperty("BodyType", entergen.Int32Value(bodyType)),
		entergen.NamedProperty("BodyScale", entergen.Float32Value(entergen.BodyScaleOf(bodyType))),
		entergen.NamedProperty("BodySize", entergen.Int32Value(bodySizeOf(st, bodyType))),
	}
	if bodydata.Juvenile(bodyType) {
		suit := bodydata.NewSuitConfig(bodyType)
		for i := range st.Equips {
			if st.Equips[i].Slot == bodyNewSuitSlot {
				suit = st.Equips[i].ConfigID
			}
		}
		props = append(props, entergen.NamedProperty("NewSuit", entergen.StringValue(suit)))
	}
	return append(props, entergen.NamedProperty("ClientBodySizeReset", entergen.Int32Value(0)))
}

// pushBody 体型属性批发给本人。
func (s *Server) pushBody(pl *Player) {
	frame, err := playerPropertyFrame(pl, bodyProps(pl)...)
	if err != nil {
		s.trace("body: 体型属性帧编码失败 client=%d: %v", pl.Conn1, err)
		return
	}
	s.sendToClient(pl, frame)
}

// bodyEnterPush 登录进场 / 切图重入：体型不是常服的号补推体型属性批。返回帧数。
func (s *Server) bodyEnterPush(pl *Player) int {
	if !pl.haveRoleState || !bodyChanged(&pl.roleState) {
		return 0
	}
	s.pushBody(pl)
	return 1
}

// ---- 装备收起 / 穿回 ----

// bodyTakeEquip 摘下槽上的件（不进背包，调用方收走）：脱装帧组（槽清位 + 装饰
// 层下的身体槽回推 + 裸身模型）。
func (s *Server) bodyTakeEquip(pl *Player, slot int) (rolestate.EquipItem, bool) {
	st := &pl.roleState
	for i := range st.Equips {
		if st.Equips[i].Slot != slot {
			continue
		}
		equip := st.Equips[i]
		st.Equips = append(st.Equips[:i], st.Equips[i+1:]...)
		s.sendToClient(pl, entergen.ViewRemoveFrame(uint16(equipViewWire), uint16(slot)))
		s.pushFashionSlotModels(pl, slot)
		s.pushEquipSlotModel(pl, slot)
		return equip, true
	}
	return rolestate.EquipItem{}, false
}

// bodyWearEquip 穿上一件（不走背包）：穿戴帧组（槽清位 + 纸娃娃行 + 装饰层下的
// 身体槽回推）。同槽已有的件先摘掉。
func (s *Server) bodyWearEquip(pl *Player, worn rolestate.EquipItem) {
	st := &pl.roleState
	for i := range st.Equips {
		if st.Equips[i].Slot == worn.Slot {
			st.Equips = append(st.Equips[:i], st.Equips[i+1:]...)
			break
		}
	}
	st.Equips = append(st.Equips, worn)
	s.sendToClient(pl, entergen.ViewRemoveFrame(uint16(equipViewWire), uint16(worn.Slot)))
	if push, err := entergen.EquipRowPushFrames(worn); err == nil {
		s.sendFrames(pl, push)
	} else {
		s.trace("body: 纸娃娃行编码失败 %s: %v", worn.ConfigID, err)
	}
	s.pushFashionSlotModels(pl, worn.Slot)
}

// bodyNewSuitRow 新体型套装的装备行（ ItemType / EquipType 取物品目录）。
func (s *Server) bodyNewSuitRow(pl *Player, configID string) (rolestate.EquipItem, bool) {
	st := &pl.roleState
	equipType := "NewSuit"
	itemType := 180
	if entry, ok := s.itemCatalogOf().Lookup(configID); ok {
		itemType = entry.ItemType
		if entry.EquipType != "" {
			equipType = entry.EquipType
		}
	}
	traits := s.itemTraitsOf(configID)
	if traits.ColorLevel == 0 {
		if entry, ok := s.itemCatalogOf().Lookup(configID); ok {
			traits.ColorLevel = entry.ColorLevel
		}
	}
	return rolestate.EquipItem{
		Slot:       bodyNewSuitSlot,
		ConfigID:   configID,
		ItemType:   itemType,
		EquipType:  equipType,
		Seq:        st.NextItemSeq(),
		UID:        st.NewItemUID(time.Now().Unix()),
		ItemTraits: traits,
	}, true
}

// bodyNormalizeEquips 体型变了之后对齐装备：变小体格 → 成人四槽收进 Stash、槽 40
// 换新体型套装；回常服 → 套装件摘掉、收起的件穿回。末尾外观整刷 + 面板 diff。
func (s *Server) bodyNormalizeEquips(pl *Player, bodyType int32) {
	st := &pl.roleState
	s.ensurePanelBaseline(pl)
	touched := false
	if bodydata.Juvenile(bodyType) {
		for _, slot := range bodyAdultSlots {
			if equip, ok := s.bodyTakeEquip(pl, slot); ok {
				st.Body.Stash = append(st.Body.Stash, equip)
				touched = true
			}
		}
		// 槽 40：空着、或挂的是小体格默认套装（换了种）→ 换成本体型的默认套装；
		// 玩家自己穿的别的 NewSuit 件不动。
		suit := s.equipInSlot(st, bodyNewSuitSlot)
		if suit == "" || (strings.HasPrefix(suit, "s_jianghu_1_") && suit != bodydata.NewSuitConfig(bodyType)) {
			if suit != "" {
				s.bodyTakeEquip(pl, bodyNewSuitSlot)
			}
			if worn, ok := s.bodyNewSuitRow(pl, bodydata.NewSuitConfig(bodyType)); ok {
				s.bodyWearEquip(pl, worn)
				touched = true
			}
		}
	} else {
		if strings.HasPrefix(s.equipInSlot(st, bodyNewSuitSlot), "s_jianghu_1_") {
			s.bodyTakeEquip(pl, bodyNewSuitSlot)
			touched = true
		}
		// 收起的件按原槽穿回；槽上已经被占（小体格期间自己穿的）的留在 Stash 里。
		var kept []rolestate.EquipItem
		for _, equip := range st.Body.Stash {
			if s.equipInSlot(st, equip.Slot) == "" {
				s.bodyWearEquip(pl, equip)
				touched = true
			} else {
				kept = append(kept, equip)
			}
		}
		st.Body.Stash = kept
	}
	if !touched {
		return
	}
	s.pushEquipCanUse(pl)
	s.pushEquipAppearance(pl)
	s.pushEquipPanel(pl)
}

// equipInSlot 槽上件的 configID（空槽空串）。
func (s *Server) equipInSlot(st *rolestate.RoleState, slot int) string {
	for i := range st.Equips {
		if st.Equips[i].Slot == slot {
			return st.Equips[i].ConfigID
		}
	}
	return ""
}

// applyBodyChange 体型落定（体型药 / GM 共用）：改存档 → 对齐装备 → 体型帧 →
// 旁观者外观增量 → 落档。
func (s *Server) applyBodyChange(pl *Player, bodyType, size int32) {
	st := &pl.roleState
	st.Body.Type, st.Body.Size = bodyType, size
	s.bodyNormalizeEquips(pl, bodyType)
	s.pushBody(pl)
	s.presenceAppearance(pl)
	s.sendRoleSave(pl)
	s.trace("body: %s 体型 → %d（体型值 %d）client=%d", pl.Name, bodyType, size, pl.Conn1)
}

// ---- 体型药（msg31） ----

// bodyItemUse 一次体型药的预检产物。
type bodyItemUse struct {
	item   bodydata.Item
	target int32 // 落定后的体型
	size   int32 // 落定后的体型值
}

// planBodyItemUse 体型药预检：维持体型的药要与本号性别同奇偶；恢复体型的药在
// 常服上不白吃（整次使用作废）。不是体型药 → ok=false（plan 干净，接着看别的
// 效果面）。
func (s *Server) planBodyItemUse(pl *Player, def *itemdata.Definition) (itemUsePlan, bool) {
	item, ok := bodyCatalogOf().Item(def.ID())
	if !ok {
		return itemUsePlan{}, false
	}
	st := &pl.roleState
	var plan itemUsePlan
	switch item.UseType {
	case bodydata.UseTypeRestore:
		if !bodyChanged(st) {
			s.trace("body: %s 已是常服体型，%s 不白吃 client=%d", pl.Name, item.ConfigID, pl.Conn1)
			plan.skipUse = true
			return plan, false
		}
		plan.body = &bodyItemUse{item: item, target: bodyNormalType(st)}
	case bodydata.UseTypeMaintain:
		if !bodydata.CompatibleWithSex(item.BodyType, bodySexWire(st)) {
			s.trace("body: %s 的性别吃不了 %s（体型 %d）client=%d", pl.Name, item.ConfigID, item.BodyType, pl.Conn1)
			plan.skipUse = true
			return plan, false
		}
		size := int32(0)
		if bodyTypeOf(st) == item.BodyType {
			size = st.Body.Size
		}
		// 减量取表值（真表分 10 / 2 两档：size_01 减 10、size_01_1 减 2）；表里没给
		//（≤ 0）才按默认 10。
		add := item.Add
		if add <= 0 {
			add = bodydata.SizeDefaultAdd
		}
		plan.body = &bodyItemUse{item: item, target: item.BodyType, size: max(size-add, bodydata.SizeFloor)}
	default:
		return itemUsePlan{}, false // buff 体型（UseType=2）不做
	}
	return plan, true
}

// applyBodyItemUse 体型药生效（帧并入本次使用的帧簇）。
func (s *Server) applyBodyItemUse(pl *Player, use *bodyItemUse, b *frameBuilder) {
	b.frames = append(b.frames, s.collectFrames(pl, func() {
		s.applyBodyChange(pl, use.target, use.size)
	})...)
}

// ---- C 面板（C2S 770 子令 6，jiuyinzhi.go 分流过来） ----

// bodyScaleRedelay C 面板打开后 900ms 再补一帧 BodyScale：面板建好预览角色后
// RefreshBodyNorEquip 会把它重置回 1.0。只在体型是小体格 … 壮汉这几档且缩放值有效时发。
// 帧在到点时现编——这 900ms 里人可能切了图，对象号已经换了。
func (s *Server) bodyScaleRedelay(pl *Player) {
	bodyType := bodyTypeOf(&pl.roleState)
	scale := entergen.BodyScaleOf(bodyType)
	if bodyType < bodydata.TypeLoli || bodyType > bodydata.TypeBurly || scale <= 0 {
		return
	}
	s.afterReal(bodyScaleRedelay, func() {
		s.onEventLoop(func() {
			if s.stopped.Load() || pl.State != PlOnline {
				return
			}
			if frame, err := playerPropertyFrame(pl, entergen.NamedProperty("BodyScale", entergen.Float32Value(scale))); err == nil {
				s.sendToClient(pl, frame)
			}
		})
	})
}

// ---- GM ----

// gmBodyCommand gm body <who> [status | set <体型 1-6> | size <-100..0> | reset | list]：
// 小体格读数与测试动作（不耗药）。
func (s *Server) gmBodyCommand(nc net.Conn, pl *Player, who string, fields []string) {
	st := &pl.roleState
	if len(fields) < 3 {
		s.gmBodyStatus(nc, pl, who)
		return
	}
	switch strings.ToLower(fields[2]) {
	case "list":
		for _, item := range bodyCatalogOf().Items() {
			fmt.Fprintf(nc, ">%s：%s 体型 %d 减 %d\r", item.ConfigID, bodyUseTypeName(item.UseType), item.BodyType, item.Add)
		}
		fmt.Fprintf(nc, ">gm body list: %d 条（数据根 %s）\r", bodyCatalogOf().Len(), bodyCatalogOf().Root)
	case "status":
		s.gmBodyStatus(nc, pl, who)
	case "reset":
		s.applyBodyChange(pl, bodyNormalType(st), 0)
		fmt.Fprintf(nc, ">gm body reset: %s 回常服体型 %d\r", who, bodyNormalType(st))
	case "size":
		if len(fields) < 4 {
			fmt.Fprint(nc, ">usage: gm body <who> size <-100..0>\r")
			return
		}
		size, err := strconv.Atoi(fields[3])
		if err != nil || size < bodydata.SizeFloor || size > 0 {
			fmt.Fprintf(nc, ">gm body size: bad value %q（-100..0）\r", fields[3])
			return
		}
		s.applyBodyChange(pl, bodyTypeOf(st), int32(size))
		fmt.Fprintf(nc, ">gm body size: %s 体型值 → %d\r", who, size)
	case "set":
		if len(fields) < 4 {
			fmt.Fprint(nc, ">usage: gm body <who> set <体型 1-6> [体型值 -100..0]\r")
			return
		}
		bodyType, err := strconv.Atoi(fields[3])
		if err != nil || bodyType < 1 || bodyType > 6 || !bodydata.CompatibleWithSex(int32(bodyType), bodySexWire(st)) {
			fmt.Fprintf(nc, ">gm body set: bad body type %q（1 女 / 2 男 / 3 萝莉 / 4 正太 / 5 御姐 / 6 壮汉，须与性别同奇偶）\r", fields[3])
			return
		}
		size := bodySizeOf(st, int32(bodyType))
		if len(fields) >= 5 {
			if n, err := strconv.Atoi(fields[4]); err == nil && n >= bodydata.SizeFloor && n <= 0 {
				size = int32(n)
			}
		}
		s.applyBodyChange(pl, int32(bodyType), size)
		fmt.Fprintf(nc, ">gm body set: %s 体型 → %d（体型值 %d，缩放 %.2f）\r",
			who, bodyType, size, entergen.BodyScaleOf(int32(bodyType)))
	default:
		fmt.Fprint(nc, ">usage: gm body <who> [status | set <体型 1-6> [体型值] | size <-100..0> | reset | list]\r")
	}
}

// gmBodyStatus 读数：体型 / 体型值 / 缩放 / 收起的件。
func (s *Server) gmBodyStatus(nc net.Conn, pl *Player, who string) {
	st := &pl.roleState
	bodyType := bodyTypeOf(st)
	stash := make([]string, 0, len(st.Body.Stash))
	for _, equip := range st.Body.Stash {
		stash = append(stash, fmt.Sprintf("槽%d:%s", equip.Slot, equip.ConfigID))
	}
	fmt.Fprintf(nc, ">gm body %s: 体型 %d（%s）体型值 %d 缩放 %.2f 新体型槽 %q 收起 %v\r",
		who, bodyType, bodydata.NewSuitConfig(bodyType), bodySizeOf(st, bodyType),
		entergen.BodyScaleOf(bodyType), s.equipInSlot(st, bodyNewSuitSlot), stash)
}

// bodyUseTypeName UseType 中文名。
func bodyUseTypeName(useType int32) string {
	switch useType {
	case bodydata.UseTypeMaintain:
		return "维持"
	case bodydata.UseTypeBuff:
		return "buff"
	case bodydata.UseTypeRestore:
		return "恢复"
	}
	return "未知"
}
