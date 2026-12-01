package fssoloworld

// origin.go 身份（Origin）系统·领取奖励链（server2 线移植，消息面/帧序按
// 其真机口径；本仓帧构造/m1 提示族/入包/声望 helpers 全部复用既有件）：
//
//	C2S 700 激活身份 → m1 11800("origin_<id>") + 字符串路由 get_a_new_origin
//	      + Origin_Active/Notify 单行重写
//	C2S 701 设置展示身份 → 只落档（server2 同款无回帧）
//	C2S 702 领取奖励：PrizeGranted 去重（已领仅回 refresh_origin_condition）
//	      → 发奖（物品→称号→声望）→ 落档 → refresh_origin_condition
//	      → Origin_Prized 单行重写
//	C2S 705 领取身份：置 激活+已领 → 字符串路由 get_origin_succeed
//	      → m1 11812(称号名) + Active/Notify/Completed 单行重写
//	C2S 706 请求刷新（打开身份界面）：补全激活 → 四表整表重放
//	      + 声望行重放 → m1 11800("refresh")
//	C2S 784(sub=10) 乱斗门：按 U 打开身份界面的闸——回数字路由
//	      640 [10, index(=3), originID?]（客户端 handler_slots 按槽派发）
//
//	位图四表整表 344 行（0x14 清表 + 64 行/帧分片 0x11），单条变更按行
//	重算整行值覆盖写——entergen/originrecords.go。领奖表数据面在
// internal/origindata（Res share/task/origin 三表，内嵌兜底）；身份全集
// 默认全激活（server2 私服口径，领取条件只影响客户端显示）。

import (
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/origindata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
	"github.com/lizhanyin/9yin-server-go/internal/titledata"
)

// C2S 消息号（client_custom_define.lua 同值；server2 origin_system.go 同源）。
const (
	clientCustomActiveOrigin        int32 = 700 // 激活身份
	clientCustomSetShowOrigin       int32 = 701 // 设置展示身份
	clientCustomGetOriginPrize      int32 = 702 // 领取奖励
	clientCustomGetOrigin           int32 = 705 // 领取身份
	clientCustomRequireNotifyOrigin int32 = 706 // 请求刷新（打开界面）
	clientCustomLuanDou             int32 = 784 // 乱斗门（sub=10 开身份界面）
	luandouOpenReplyID              int32 = 640 // 784 的数字路由回显
)

// ---- 数据目录缓存（装备/内功目录同款三件套 + 测试缝） ----

var (
	titleCatalogMu     sync.Mutex
	titleCatalogCached *titledata.Catalog
	titleCatalogTried  string

	originCatalogMu     sync.Mutex
	originCatalogCached *origindata.Catalog
	originCatalogTried  string
)

// titleCatalogOf 称号目录：数据根装载（share/rule/title.ini + idres 名录；
// 正式 Res / testdata b 层 rep）。全缺返回 nil——TypeOf 回落 1、名称回落
// role_title_<id> 键（nil 安全）。
func (s *Server) titleCatalogOf() *titledata.Catalog {
	roots := skillDataRoots()
	key := strings.Join(roots, "\x00")
	titleCatalogMu.Lock()
	defer titleCatalogMu.Unlock()
	if key == titleCatalogTried {
		return titleCatalogCached
	}
	titleCatalogTried, titleCatalogCached = key, nil
	for _, root := range roots {
		if catalog, err := titledata.LoadRoot(root); err == nil {
			titleCatalogCached = catalog
			s.trace("title catalog loaded from %s（%d 条）", root, catalog.Len())
			break
		}
	}
	if titleCatalogCached == nil {
		s.trace("title catalog unavailable（候选根 %d 个）：分类回落 1、名称回落 role_title_<id>", len(roots))
	}
	return titleCatalogCached
}

// resetTitleCatalog 清称号目录缓存（测试缝）。
func resetTitleCatalog() {
	titleCatalogMu.Lock()
	titleCatalogTried, titleCatalogCached = "", nil
	titleCatalogMu.Unlock()
}

// originCatalogOf 身份目录 + 领奖表（数据根 share/task/origin 四文件：
// 正式 Res / testdata b 层 rep）。全缺返回空面目录（ensureAll 空转、领奖
// 查空表，安全降级）。
func (s *Server) originCatalogOf() *origindata.Catalog {
	roots := skillDataRoots()
	key := strings.Join(roots, "\x00")
	originCatalogMu.Lock()
	defer originCatalogMu.Unlock()
	if key == originCatalogTried {
		return originCatalogCached
	}
	originCatalogTried, originCatalogCached = key, origindata.Load("")
	for _, root := range roots {
		catalog := origindata.Load(root)
		if catalog.Source() != "empty" {
			originCatalogCached = catalog
			break
		}
	}
	s.trace("origin catalog %s（%d 身份）", originCatalogCached.Source(), originCatalogCached.Len())
	return originCatalogCached
}

// resetOriginCatalog 清身份目录缓存（测试缝）。
func resetOriginCatalog() {
	originCatalogMu.Lock()
	originCatalogTried, originCatalogCached = "", nil
	originCatalogMu.Unlock()
	origindata.ResetCache()
}

// ---- 集合小件（[]int32 当 set 用） ----

func intSetHas(set []int32, v int32) bool {
	for _, x := range set {
		if x == v {
			return true
		}
	}
	return false
}

// intSetAdd 幂等追加；返回新集合与是否追加。
func intSetAdd(set []int32, v int32) ([]int32, bool) {
	if intSetHas(set, v) {
		return set, false
	}
	return append(set, v), true
}

// ---- 参数解析 ----

// originIDAt 取第 i 值为身份 id（int 族 ExactInt32；server2 口径还接受
// 字符串数字形态——部分原生表单发 type6/7）。
func originIDAt(message entergen.CustomInbound, i int) (int32, bool) {
	if i >= len(message.Values) {
		return 0, false
	}
	if id, ok := message.Values[i].ExactInt32(); ok {
		return id, true
	}
	if message.Values[i].Type == 6 {
		if id, err := strconv.ParseInt(strings.TrimSpace(message.Values[i].Text), 10, 32); err == nil {
			return int32(id), true
		}
	}
	return 0, false
}

// ---- m1 提示 / 字符串路由 ----

// originNotice m1 系统提示（taskrewards.go 同族形：[1,1,"<textID>",参数…]）。
func (s *Server) originNotice(pl *Player, textID string, args ...entergen.CustomValue) {
	values := append([]entergen.CustomValue{entergen.CustomString(textID)}, args...)
	frame, err := entergen.CustomMessageFrame(1, values...)
	if err != nil {
		s.trace("origin notice %s frame failed client=%d: %v", textID, pl.Conn1, err)
		return
	}
	s.sendToClient(pl, frame)
}

// originStringRoute 字符串路由帧（客户端 custom_handler 按函数名派发：
// get_origin_succeed / get_a_new_origin / refresh_origin_condition）。
func (s *Server) originStringRoute(pl *Player, name string, id int32) {
	frame, err := entergen.KeyedMessageFrame(name, entergen.CustomInt(id))
	if err != nil {
		s.trace("origin route %s frame failed client=%d: %v", name, pl.Conn1, err)
		return
	}
	s.sendToClient(pl, frame)
}

// refreshOriginCondition 702 幂等/成功两态都回：refresh_origin_condition
// (领取条件 id)——客户端条件进度刷新（server2 抓包对齐；缺条件跳过）。
func (s *Server) refreshOriginCondition(pl *Player, originID int32) {
	origin, ok := s.originCatalogOf().Lookup(originID)
	if !ok || len(origin.Get) == 0 {
		return
	}
	s.originStringRoute(pl, "refresh_origin_condition", origin.Get[0])
}

// ---- 位图推送 ----

// pushOriginRecords 四表整表重放（登录 ClientReady 尾/切图 0x0C 重入簇/
// 706 打开界面）。空集合也整表（客户端按「行数」判状态，缺行=未激活）。
func (s *Server) pushOriginRecords(pl *Player) int {
	if !pl.haveRoleState {
		return 0
	}
	ident := pl.wireIdent()
	st := &pl.roleState
	notify := append([]int32{}, st.OriginActivated...)
	for _, id := range st.OriginGotten {
		notify, _ = intSetAdd(notify, id)
	}
	sent := 0
	for _, table := range []struct {
		record uint16
		ids    []int32
	}{
		{entergen.RecordOriginActive, st.OriginActivated},
		{entergen.RecordOriginNotify, notify},
		{entergen.RecordOriginCompleted, st.OriginGotten},
		{entergen.RecordOriginPrized, st.OriginPrized},
	} {
		frames, err := entergen.OriginBitmaskFrames(ident.objectID, ident.ownerID, table.record,
			entergen.OriginBitmaskRows(table.ids))
		if err != nil {
			s.trace("origin bitmask frames failed rec=%d client=%d: %v", table.record, pl.Conn1, err)
			continue
		}
		for _, frame := range frames {
			s.sendToClient(pl, frame)
		}
		sent += len(frames)
	}
	return sent
}

// pushOriginRow 单条状态变化的整行覆盖写（id 所在 32 位行按集合重算）。
func (s *Server) pushOriginRow(pl *Player, record uint16, ids []int32, id int32) {
	ident := pl.wireIdent()
	frame, err := entergen.OriginBitmaskRowFrame(ident.objectID, ident.ownerID, record, id,
		entergen.OriginBitmaskRowValue(id, ids))
	if err != nil {
		s.trace("origin row frame failed rec=%d id=%d client=%d: %v", record, id, pl.Conn1, err)
		return
	}
	s.sendToClient(pl, frame)
}

// pushOriginReputeRows 声望行重放（706 打开界面时随四表恢复；显式行号
// 覆盖写幂等）。
func (s *Server) pushOriginReputeRows(pl *Player) {
	ident := pl.wireIdent()
	for i, repute := range pl.roleState.Reputes {
		frame, err := entergen.TaskReputeRowFrame(ident.objectID, ident.ownerID, uint16(i),
			repute.Name, repute.Count)
		if err != nil {
			s.trace("origin repute row frame failed client=%d: %v", pl.Conn1, err)
			continue
		}
		s.sendToClient(pl, frame)
	}
}

// ensureAllOriginsActivated 补全激活=目录全集（只增不减，不动 Gotten/
// Prized——server2 私服口径：领取条件只影响客户端显示）。返回是否补了。
func (s *Server) ensureAllOriginsActivated(pl *Player) bool {
	if !pl.haveRoleState {
		return false
	}
	changed := false
	for _, id := range s.originCatalogOf().IDs() {
		var added bool
		pl.roleState.OriginActivated, added = intSetAdd(pl.roleState.OriginActivated, id)
		if added {
			changed = true
		}
	}
	return changed
}

// originLoginPrepare 登录挂点（storeLoadEnter）：补全激活 + 落档。
func (s *Server) originLoginPrepare(pl *Player) {
	if s.ensureAllOriginsActivated(pl) {
		s.sendRoleSave(pl)
	}
}

// ---- 授予链 ----

// prizeItemViewID 物品奖励落包的分类页（目录条目带页标用之，缺目录/缺页
// 标回落 1 道具页——与 grantBagItem 实际落页同口径）。
func (s *Server) prizeItemViewID(configID string) int {
	if entry, ok := s.itemCatalogOf().Lookup(configID); ok && entry.ViewID > 0 {
		return entry.ViewID
	}
	return 1
}

// grantOriginPrize 发一单奖励（物品→称号→声望；server2 grantOriginPrize
// 同序）。**整单原子**：先按分类页预检全部物品容量，任一放不下整单不发
// （返回错误，调用方不置 PrizeGranted——玩家腾出背包可重试，杜绝「已领
// 奖但物品没到手」的存档固化）。物品走 grantBagItem（邮件领附件同款：
// 目录缺席照发），称号走 grantTitle（已拥有跳过、含 11812 播报），声望
// repute_* 走任务奖励同款行帧+提示；其余属性（Faculty/MarryScore…）暂
// 只留痕。
func (s *Server) grantOriginPrize(pl *Player, originID int32) error {
	catalog := s.originCatalogOf()
	what := fmt.Sprintf("origin prize %d", originID)
	items := catalog.PrizeItems(originID)
	need := map[int]int{}
	for _, item := range items {
		need[s.prizeItemViewID(item.ConfigID)]++
	}
	for view, n := range need {
		if free := pl.roleState.FreeBagSlots(view); free < n {
			return fmt.Errorf("bag view %d full (need %d slots, free %d)", view, n, free)
		}
	}
	for _, item := range items {
		viewID := s.prizeItemViewID(item.ConfigID)
		if _, push, err := s.grantBagItem(pl, item.ConfigID, int(item.Amount), viewID); err != nil {
			// 预检后仍失败（并发占位等）：留痕不标记——保持可重试。
			s.trace("%s: 物品 %s x%d 未发: %v", what, item.ConfigID, item.Amount, err)
		} else {
			for _, frame := range push {
				s.sendToClient(pl, frame)
			}
		}
		if notice, err := entergen.TaskItemGainNotice(item.ConfigID, int(item.Amount)); err == nil {
			s.sendToClient(pl, notice)
		}
	}
	for _, titleID := range catalog.PrizeTitles(originID) {
		if err := s.grantTitle(pl, titleID, 0, true); err != nil && err != errTitleOwned {
			s.trace("%s: 称号 %d 发放失败: %v", what, titleID, err)
		}
	}
	ident := pl.wireIdent()
	for _, prop := range catalog.PrizeProps(originID) {
		if !strings.HasPrefix(prop.Name, "repute_") {
			s.trace("%s: 属性 %s=%d 暂只留痕（无兼容协议）", what, prop.Name, prop.Value)
			continue
		}
		name := strings.TrimPrefix(prop.Name, "repute_")
		// 行操作驱动：新声望加行（0x11）、已有声望写数值格（0x13），帧由操作日志翻出。
		_, _, _, ops, err := pl.roleState.ReputeAdd(name, prop.Value, rolestate.ReputeFlagTask)
		if err != nil {
			s.trace("%s: 声望 %s 加行失败: %v", what, name, err)
			continue
		}
		frames, err := entergen.RecordOpsFrames(0, ident.objectID, ident.ownerID, entergen.RecordRepute, ops)
		if err != nil {
			s.trace("%s: 声望 %s 行帧失败: %v", what, name, err)
			continue
		}
		for _, frame := range frames {
			s.sendToClient(pl, frame)
		}
		if notice, nerr := entergen.TaskReputeNotice(name, prop.Value); nerr == nil {
			s.sendToClient(pl, notice)
		}
	}
	return nil
}

// originTitleHintArg 705 的 11812 参数：优先该身份 prize_title 首称号名
// （GBK），回落 role_title_<身份id> 键（server2 originTitleHintArg 同源）。
func (s *Server) originTitleHintArg(originID int32) string {
	for _, titleID := range s.originCatalogOf().PrizeTitles(originID) {
		if name := s.titleToastName(titleID); name != "" {
			return name
		}
	}
	return s.titleToastName(originID)
}

// ---- C2S handlers ----

// handleOriginActiveCustom C2S 700：激活身份。
func (s *Server) handleOriginActiveCustom(pl *Player, message entergen.CustomInbound) {
	if !s.requireRoleState(pl, clientCustomActiveOrigin) {
		return
	}
	id, ok := originIDAt(message, 1)
	if !ok || id <= 0 {
		s.trace("origin active: bad id client=%d", pl.Conn1)
		return
	}
	var added bool
	pl.roleState.OriginActivated, added = intSetAdd(pl.roleState.OriginActivated, id)
	if added {
		s.sendRoleSave(pl)
	}
	s.originNotice(pl, "11800", entergen.CustomString(fmt.Sprintf("origin_%d", id)))
	s.originStringRoute(pl, "get_a_new_origin", id)
	s.pushOriginRow(pl, entergen.RecordOriginActive, pl.roleState.OriginActivated, id)
	notify := append([]int32{}, pl.roleState.OriginActivated...)
	for _, g := range pl.roleState.OriginGotten {
		notify, _ = intSetAdd(notify, g)
	}
	s.pushOriginRow(pl, entergen.RecordOriginNotify, notify, id)
}

// handleOriginSetShowCustom C2S 701：设置展示身份（只落档）。
func (s *Server) handleOriginSetShowCustom(pl *Player, message entergen.CustomInbound) {
	if !s.requireRoleState(pl, clientCustomSetShowOrigin) {
		return
	}
	id, ok := originIDAt(message, 1)
	if !ok || id < 0 {
		s.trace("origin show: bad id client=%d", pl.Conn1)
		return
	}
	if pl.roleState.OriginShowID == id {
		return
	}
	pl.roleState.OriginShowID = id
	s.sendRoleSave(pl)
}

// handleOriginGetPrizeCustom C2S 702：领取奖励。已领（PrizeGranted 去重）
// 仅回 refresh_origin_condition；未领发奖 → 置位 → 落档 → 条件刷新 →
// Origin_Prized 行重写。
func (s *Server) handleOriginGetPrizeCustom(pl *Player, message entergen.CustomInbound) {
	if !s.requireRoleState(pl, clientCustomGetOriginPrize) {
		return
	}
	id, ok := originIDAt(message, 1)
	if !ok || id <= 0 {
		s.trace("origin prize: bad id client=%d", pl.Conn1)
		return
	}
	if intSetHas(pl.roleState.OriginPrized, id) {
		s.refreshOriginCondition(pl, id)
		return
	}
	if err := s.grantOriginPrize(pl, id); err != nil {
		// 容量不足等整单未发：不置 PrizeGranted、不落档、不发行/路由——
		// 玩家腾出背包重试即全额到账（持久化口径：领奖位图只记「发齐」）。
		s.trace("origin prize %d abort client=%d: %v", id, pl.Conn1, err)
		return
	}
	pl.roleState.OriginPrized, _ = intSetAdd(pl.roleState.OriginPrized, id)
	s.sendRoleSave(pl)
	s.refreshOriginCondition(pl, id)
	s.pushOriginRow(pl, entergen.RecordOriginPrized, pl.roleState.OriginPrized, id)
}

// handleOriginGetCustom C2S 705：领取身份（置 激活+已领；不发奖——发奖只
// 走 702）。回 get_origin_succeed 路由 + m1 11812（首称号名）+ 三表行重写。
func (s *Server) handleOriginGetCustom(pl *Player, message entergen.CustomInbound) {
	if !s.requireRoleState(pl, clientCustomGetOrigin) {
		return
	}
	id, ok := originIDAt(message, 1)
	if !ok || id <= 0 {
		s.trace("origin get: bad id client=%d", pl.Conn1)
		return
	}
	var changed bool
	pl.roleState.OriginActivated, changed = intSetAdd(pl.roleState.OriginActivated, id)
	var changedGotten bool
	pl.roleState.OriginGotten, changedGotten = intSetAdd(pl.roleState.OriginGotten, id)
	if changed || changedGotten {
		s.sendRoleSave(pl)
	}
	s.originStringRoute(pl, "get_origin_succeed", id)
	s.originNotice(pl, "11812", entergen.CustomString(s.originTitleHintArg(id)))
	notify := append([]int32{}, pl.roleState.OriginActivated...)
	for _, g := range pl.roleState.OriginGotten {
		notify, _ = intSetAdd(notify, g)
	}
	s.pushOriginRow(pl, entergen.RecordOriginActive, pl.roleState.OriginActivated, id)
	s.pushOriginRow(pl, entergen.RecordOriginNotify, notify, id)
	s.pushOriginRow(pl, entergen.RecordOriginCompleted, pl.roleState.OriginGotten, id)
}

// handleOriginRequireNotifyCustom C2S 706：打开身份界面（按 U）——补全
// 激活 → 四表整表重放 + 声望行重放 → m1 11800("refresh")。
func (s *Server) handleOriginRequireNotifyCustom(pl *Player, message entergen.CustomInbound) {
	if !s.requireRoleState(pl, clientCustomRequireNotifyOrigin) {
		return
	}
	if s.ensureAllOriginsActivated(pl) {
		s.sendRoleSave(pl)
	}
	s.pushOriginRecords(pl)
	s.pushOriginReputeRows(pl)
	s.originNotice(pl, "11800", entergen.CustomString("refresh"))
}

// handleLuanDouCustom C2S 784：乱斗门。sub=10（开身份界面）时回数字路由
// 640 [10, index, originID?]——客户端 lua handler 按槽位（ID*2+15）派发，
// on_luandou_msg 在 640；index 常量 3 → form_origin.open_origin_form。
// 其余 sub 静默（未接入的乱斗面）。
func (s *Server) handleLuanDouCustom(pl *Player, message entergen.CustomInbound) {
	if len(message.Values) < 3 {
		return
	}
	sub, ok := message.Values[1].ExactInt32()
	if !ok || sub != 10 {
		return
	}
	index, ok := message.Values[2].ExactInt32()
	if !ok {
		return
	}
	values := []entergen.CustomValue{entergen.CustomInt(sub), entergen.CustomInt(index)}
	if len(message.Values) >= 4 {
		if id, ok := originIDAt(message, 3); ok {
			values = append(values, entergen.CustomInt(id))
		}
	}
	frame, err := entergen.CustomMessageFrame(luandouOpenReplyID, values...)
	if err != nil {
		s.trace("luandou reply frame failed client=%d: %v", pl.Conn1, err)
		return
	}
	s.sendToClient(pl, frame)
}

// ---- GM 子命令（echo 口 gmCommand case "origin" 转入）----

// gmOriginCommand gm origin <who> <list|prize|get|show> [id]。prize/get
// 走 702/705 同一条链（帧序一致，客户端在线直收）；list 只读。
func (s *Server) gmOriginCommand(nc net.Conn, pl *Player, who string, fields []string) {
	if len(fields) < 3 {
		fmt.Fprint(nc, ">usage: gm origin <who> <list|prize|get|show> [id]\r")
		return
	}
	action := fields[2]
	st := &pl.roleState
	if action == "list" {
		catalog := s.originCatalogOf()
		fmt.Fprintf(nc, ">catalog=%s origins=%d activated=%d gotten=%d prized=%d show=%d\r",
			catalog.Source(), catalog.Len(), len(st.OriginActivated), len(st.OriginGotten),
			len(st.OriginPrized), st.OriginShowID)
		for i, id := range st.OriginPrized {
			if i >= 20 {
				fmt.Fprintf(nc, ">… prized %d more\r", len(st.OriginPrized)-i)
				break
			}
			group := ""
			if o, ok := catalog.Lookup(id); ok {
				group = o.Group
			}
			fmt.Fprintf(nc, ">prized [%d] %s\r", id, group)
		}
		return
	}
	if len(fields) < 4 {
		fmt.Fprint(nc, ">usage: gm origin <who> <prize|get|show> <id>\r")
		return
	}
	id, err := strconv.ParseInt(fields[3], 10, 32)
	if err != nil || id < 1 {
		fmt.Fprintf(nc, ">gm origin: bad id %q\r", fields[3])
		return
	}
	id32 := int32(id)
	name := strconv.FormatInt(id, 10)
	if o, ok := s.originCatalogOf().Lookup(id32); ok && o.Group != "" {
		name = o.Group
	}
	switch action {
	case "prize":
		if intSetHas(st.OriginPrized, id32) {
			fmt.Fprintf(nc, ">gm origin prize %s: %d already prized\r", who, id32)
			return
		}
		if err := s.grantOriginPrize(pl, id32); err != nil {
			fmt.Fprintf(nc, ">gm origin prize %s: %d aborted: %v（未置位，腾出背包可重试）\r", who, id32, err)
			return
		}
		st.OriginPrized, _ = intSetAdd(st.OriginPrized, id32)
		s.sendRoleSave(pl)
		fmt.Fprintf(nc, ">gm origin prize %s: id=%d %s granted (items/titles/props frames pushed)\r", who, id32, name)
	case "get":
		var changed, changedGotten bool
		st.OriginActivated, changed = intSetAdd(st.OriginActivated, id32)
		st.OriginGotten, changedGotten = intSetAdd(st.OriginGotten, id32)
		if changed || changedGotten {
			s.sendRoleSave(pl)
		}
		fmt.Fprintf(nc, ">gm origin get %s: id=%d %s (no frames——use client 705 for full flow)\r", who, id32, name)
	case "show":
		st.OriginShowID = id32
		s.sendRoleSave(pl)
		fmt.Fprintf(nc, ">gm origin show %s: id=%d\r", who, id32)
	default:
		fmt.Fprintf(nc, ">gm origin: unknown action %q\r", action)
	}
}
