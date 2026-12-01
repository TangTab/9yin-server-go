package fssoloworld

// binglu.go 兵录（binglu_rank_rec）：击杀累计升级 / C2S 943 扩充上限 / GM 设置。
// 规则移植参考服 G:\pojie\ai\9yin-go-server2 cmd/protocol-probe/binglu.go，
// 行帧按官服形态重做（entergen/binglurec.go），配置与规则面在 internal/bingludata。
//
//   - 进度：玩家击杀结算时按手持武器的 ItemType 对应行记一次进度，达到
//     BingLuLevelInfo.ini 的需求（参考服口径＝击杀数）升级、进度清零；变更
//     即 0x13 原位写该行三列。
//   - 扩充上限：C2S 943 [943, 0, "", <兵器名>, 0]（form_binglu.lua
//     on_btn_add_max_level_click → custom_modify_binglu）——按
//     BingLuExpandInfo.ini 把记录上限列提到 new_max_level。条件 106646 是
//     Type 19 功能门、由客户端 CanSatisfyCondition 预检，服务端不重复校验、
//     不扣修为（参考服同口径；官服无扩充值帧样本）。
//   - 伤害加成（DamAdd）只由客户端 BingLuManager 面板显示，战斗结算未接
//     （参考服同样未接）。
//
// 存档：roleState.BingLu（rolestate/binglu.go）；升级 / 扩充 / GM 改动即
// sendRoleSave，未升级的进度随其它存档一并落库。

import (
	"errors"
	"fmt"
	"net"
	"strconv"
	"sync"

	"github.com/lizhanyin/9yin-server-go/internal/bingludata"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// clientCustomModifyBinglu CLIENT_CUSTOMMSG_MODIFY_BINGLU（share/client_custom_define.lua）。
const clientCustomModifyBinglu int32 = 943

// bingluSubAddMaxLevel 子消息 0：扩充等级上限（form_binglu.lua）。
const bingluSubAddMaxLevel int32 = 0

// bingluCatalogCache 兵录配置的进程级缓存（skillCatalogCache 同款）。
var bingluCatalogCache struct {
	mu      sync.Mutex
	loaded  bool
	catalog *bingludata.Catalog
}

// bingluCatalogOf 兵录配置（惰性装载一次）：首个含 share/skill/binglu 的数据
// 根胜出；全缺返回 nil（兵录不推进，只 trace 一次）。
func (s *Server) bingluCatalogOf() *bingludata.Catalog {
	bingluCatalogCache.mu.Lock()
	defer bingluCatalogCache.mu.Unlock()
	if !bingluCatalogCache.loaded {
		bingluCatalogCache.loaded = true
		var lastErr error
		for _, root := range skillDataRoots() {
			catalog, err := bingludata.Load(root)
			if err == nil {
				bingluCatalogCache.catalog = catalog
				s.trace("binglu catalog loaded from %s", root)
				break
			}
			lastErr = err
		}
		if bingluCatalogCache.catalog == nil {
			s.trace("binglu catalog unavailable（击杀不累计兵录）: %v", lastErr)
		}
	}
	return bingluCatalogCache.catalog
}

// bingluWeaponItemType 手持武器（武器槽 22）的 ItemType；空手为 0。
func (s *Server) bingluWeaponItemType(pl *Player) int {
	for _, equip := range pl.roleState.Equips {
		if equip.Slot == entergen.EquipSlotWeapon && equip.ConfigID != "" {
			return s.itemTypeWithCatalog(equip.ItemType, equip.ConfigID)
		}
	}
	return 0
}

// bingluWrite 兵录写行的唯一入口（行操作驱动）：rolestate.BingLuSet 让记录表
// 写三列（按官方列型校验）并把行投回档，帧由操作日志翻出——与
// BingLuRowGridFrame 同字节（0x13 写三列）。
func (s *Server) bingluWrite(id wireIdent, st *rolestate.RoleState, row int, entry rolestate.BingLuRow) ([][]byte, error) {
	ops, err := st.BingLuSet(row, entry)
	if err != nil {
		return nil, err
	}
	return entergen.RecordOpsFrames(0, id.objectID, id.ownerID, entergen.RecordBingLuRank, ops)
}

// pushBingLuRow 兵录单行原位更新（0x13 写三列）。
func (s *Server) pushBingLuRow(pl *Player, row int, entry rolestate.BingLuRow) error {
	frames, err := s.bingluWrite(pl.wireIdent(), &pl.roleState, row, entry)
	if err != nil {
		return err
	}
	for _, frame := range frames {
		s.sendToClient(pl, frame)
	}
	return nil
}

// bingluKillProgress 击杀结算：按手持武器行记一次进度，达到需求即升级。
// 配置缺席 / 无兵录的兵器（笛子、非兵器类型）/ 已到上限 → 零动作。
// 返回是否记了进度。
func (s *Server) bingluKillProgress(pl *Player, sink *frameSink) bool {
	catalog := s.bingluCatalogOf()
	if catalog == nil {
		return false
	}
	row := bingludata.RowForItemType(s.bingluWeaponItemType(pl))
	if !bingludata.HasRecord(row) {
		return false
	}
	entry := pl.roleState.BingLuRowAt(row)
	maxLevel := catalog.MaxLevel(row, entry.Max)
	need := catalog.Need(row, entry.Level)
	if entry.Level >= maxLevel || need <= 0 {
		return false
	}
	entry.Fill++
	leveled := entry.Fill >= need
	if leveled {
		entry.Level++
		entry.Fill = 0
	}
	frames, err := s.bingluWrite(sink.ident, &pl.roleState, row, entry)
	if err != nil {
		s.trace("binglu row %d write failed client=%d: %v", row, pl.Conn1, err)
		return false
	}
	for _, frame := range frames {
		sink.pri(frame, nil)
	}
	if leveled {
		s.sendRoleSave(pl)
		s.trace("binglu level up client=%d row=%d(%s) level=%d/%d", pl.Conn1, row, bingludata.RowName(row), entry.Level, maxLevel)
	}
	return true
}

// handleModifyBinglu C2S 943 [943, sub, item_id, binglu_type, add_item_num]。
// 只接子消息 0（扩充上限）；其余子消息（1 提灌加级 / 2 回收）未接，只 trace。
func (s *Server) handleModifyBinglu(pl *Player, message entergen.CustomInbound) {
	if !s.requireRoleState(pl, clientCustomModifyBinglu) {
		return
	}
	if len(message.Values) < 4 {
		s.trace("binglu modify expects (943, sub, item_id, type, num), got %d values client=%d", len(message.Values), pl.Conn1)
		return
	}
	sub, ok := message.Values[1].ExactInt32()
	if !ok {
		s.trace("binglu modify: sub message is not an integer client=%d", pl.Conn1)
		return
	}
	weaponName := ""
	if message.Values[3].Type == 6 || message.Values[3].Type == 7 {
		weaponName = message.Values[3].Text
	}
	if sub != bingluSubAddMaxLevel {
		s.trace("binglu modify unhandled sub=%d type=%q client=%d", sub, weaponName, pl.Conn1)
		return
	}
	if err := s.expandBingluMaxLevel(pl, weaponName); err != nil {
		s.trace("binglu expand %q rejected client=%d: %v", weaponName, pl.Conn1, err)
	}
}

// expandBingluMaxLevel 子消息 0：该行等级已到当前上限时，按
// BingLuExpandInfo.ini 把记录上限列提到 new_max_level，推 0x13 并落库。
// 客户端只在 CurLevel == MaxLevel 时亮按钮（form_binglu.lua），服务端同闸。
func (s *Server) expandBingluMaxLevel(pl *Player, weaponName string) error {
	row, known := bingludata.RowByName(weaponName)
	if !known || !bingludata.HasRecord(row) {
		return fmt.Errorf("unknown binglu type %q", weaponName)
	}
	catalog := s.bingluCatalogOf()
	if catalog == nil {
		return errors.New("binglu config unavailable")
	}
	entry := pl.roleState.BingLuRowAt(row)
	maxLevel := catalog.MaxLevel(row, entry.Max)
	if entry.Level < maxLevel {
		return fmt.Errorf("%s level %d below max %d", bingludata.RowName(row), entry.Level, maxLevel)
	}
	expansion, ok := catalog.Expansion(maxLevel)
	if !ok {
		return fmt.Errorf("%s no expansion for max level %d", bingludata.RowName(row), maxLevel)
	}
	entry.Max = expansion.NewMaxLevel
	pl.roleState.SetBingLuRow(row, entry)
	if err := s.pushBingLuRow(pl, row, entry); err != nil {
		return err
	}
	s.sendRoleSave(pl)
	s.trace("binglu expand client=%d row=%d(%s) max_level=%d->%d use_faculty=%d",
		pl.Conn1, row, bingludata.RowName(row), maxLevel, entry.Max, expansion.UseFaculty)
	return nil
}

// resolveBingluRow GM 参数（行号或兵器名）→ 行号；笛子占位行与未知名报错。
func resolveBingluRow(text string) (int, error) {
	if n, err := strconv.Atoi(text); err == nil {
		if bingludata.HasRecord(n) {
			return n, nil
		}
		return 0, fmt.Errorf("兵录行号 %d 不存在（0..8,10,11）", n)
	}
	row, ok := bingludata.RowByName(text)
	if !ok || !bingludata.HasRecord(row) {
		return 0, fmt.Errorf("未知兵器名 %q（可用：unarmed,blade,sword,dagger,dblade,dsword,ddagger,lstaff,sstaff,hidden,newweapon）", text)
	}
	return row, nil
}

// gmBingluCommand gm binglu <who> <list|set|max>：
//
//	list                         逐行读数（等级/进度/需求/上限/伤害加成）
//	set <行|名> <等级> <进度> [上限]  设置单行（上限 0＝未扩充）
//	max [行|名]                   单行或全部升满（等级=有效上限、进度清零）
func (s *Server) gmBingluCommand(nc net.Conn, pl *Player, who string, fields []string) {
	if len(fields) < 3 {
		fmt.Fprint(nc, ">usage: gm binglu <who> <list|set|max> [args]\r")
		return
	}
	catalog := s.bingluCatalogOf()
	if catalog == nil {
		fmt.Fprint(nc, ">gm binglu: 兵录配置不可用（数据根缺 share/skill/binglu）\r")
		return
	}
	switch fields[2] {
	case "list":
		fmt.Fprintf(nc, ">weapon itemtype=%d row=%s\r", s.bingluWeaponItemType(pl),
			bingludata.RowName(bingludata.RowForItemType(s.bingluWeaponItemType(pl))))
		for row := 0; row < bingludata.RowCount; row++ {
			entry := pl.roleState.BingLuRowAt(row)
			maxLevel := catalog.MaxLevel(row, entry.Max)
			fmt.Fprintf(nc, ">[%d] %-9s level=%d fill=%d/%d max=%d damAdd=%d\r", row, bingludata.RowName(row),
				entry.Level, entry.Fill, catalog.Need(row, entry.Level), maxLevel, catalog.DamAdd(row, entry.Level))
		}
	case "max":
		rows := []int{}
		if len(fields) >= 4 {
			row, err := resolveBingluRow(fields[3])
			if err != nil {
				fmt.Fprintf(nc, ">gm binglu max: %v\r", err)
				return
			}
			rows = append(rows, row)
		} else {
			for row := 0; row < bingludata.RowCount; row++ {
				if bingludata.HasRecord(row) {
					rows = append(rows, row)
				}
			}
		}
		for _, row := range rows {
			entry := pl.roleState.BingLuRowAt(row)
			entry.Level, entry.Fill = catalog.MaxLevel(row, entry.Max), 0
			pl.roleState.SetBingLuRow(row, entry)
			if err := s.pushBingLuRow(pl, row, entry); err != nil {
				fmt.Fprintf(nc, ">frame error: %v\r", err)
				return
			}
			fmt.Fprintf(nc, ">gm binglu max %s: [%d] %s level=%d max=%d\r", who, row, bingludata.RowName(row), entry.Level, entry.Max)
		}
		s.sendRoleSave(pl)
	case "set":
		if len(fields) < 6 {
			fmt.Fprint(nc, ">usage: gm binglu <who> set <行|名> <curLevel> <fillValue> [maxLevel]\r")
			return
		}
		row, err := resolveBingluRow(fields[3])
		if err != nil {
			fmt.Fprintf(nc, ">gm binglu set: %v\r", err)
			return
		}
		level, err1 := strconv.Atoi(fields[4])
		fill, err2 := strconv.Atoi(fields[5])
		if err1 != nil || err2 != nil || level < 0 || fill < 0 || level > 0xFFFF || fill > 0xFFFF {
			fmt.Fprintf(nc, ">gm binglu set: 等级/进度须为 0..65535 的整数（%q / %q）\r", fields[4], fields[5])
			return
		}
		entry := rolestate.BingLuRow{Level: level, Fill: fill}
		if len(fields) >= 7 {
			maxLevel, err := strconv.Atoi(fields[6])
			if err != nil || maxLevel < 0 || maxLevel > 0xFFFF {
				fmt.Fprintf(nc, ">gm binglu set: 上限须为 0..65535 的整数（%q）\r", fields[6])
				return
			}
			entry.Max = maxLevel
		}
		pl.roleState.SetBingLuRow(row, entry)
		if err := s.pushBingLuRow(pl, row, entry); err != nil {
			fmt.Fprintf(nc, ">frame error: %v\r", err)
			return
		}
		s.sendRoleSave(pl)
		fmt.Fprintf(nc, ">gm binglu set %s: [%d] %s level=%d fill=%d max=%d(eff %d)\r", who, row, bingludata.RowName(row),
			entry.Level, entry.Fill, entry.Max, catalog.MaxLevel(row, entry.Max))
	default:
		fmt.Fprintf(nc, ">gm binglu: unknown action %q（list|set|max）\r", fields[2])
	}
}
