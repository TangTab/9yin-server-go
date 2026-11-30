package fssoloworld

// title.go 头衔（称号）链（server2/2433 两线取长，客户端 lua 证据定版）：
//
//	拥有集合＝记录表 title_rec(98) 0x11 行（official2433 三列 [i32 称号ID,
//	    u8 分类, i64 到期毫秒]；分类 1=江湖 2=门派 3=生活 4=临时 5..8 其它。
//	    现行客户端 form_new_title.lua GetTitles(type) 以 col1==type 分页签、
//	    col0 取称号ID——2433 线「col1=佩戴标记」是 fork 客户端口径，不适用）；
//	佩戴位＝玩家属性 TitleID@362（0=未佩戴；客户端 QueryProp("TitleID")，
//	    0x0D 物化档必带防过图丢失，appearance.go）；
//	C2S 295 佩戴/卸下（lua custom_set_title；[295, titleId]，0=卸下；
//	    范围闸 0..500000；server2 口径佩戴须已拥有）；
//	授予播报＝S2C custom 5 custom_addtitle("11812", 称号名)——两套引擎
//	    handler 表 (s2c-custommsg-handler-table-*.tsv) 5=custom_addtitle，
//	    on_addtitle(string_id,...) Format_SetIDName + 参数；systeminfo.idres
//	    11812=恭喜您获得一个新称号 [{@0:title_name}]，参数名 GB18030 下发
//	    （server2 gbkTextForClient 同源）。
//	行变更方言同邮箱：0x12 删行 + 0x11 尾插，服务端切片与客户端行序 1:1；
//	登录 ClientReady 尾/切图 0x0C 重入簇整表重放（行们 + 佩戴位 0x10）；
//	限时称号登录核销（ExpireMs 到期删行、佩戴位落空，2433 语义的登录时
//	    简化版——不做运行期心跳）。
//	目录（titleCatalogOf，origin.go）：数据根装载 share/rule/title.ini +
//	    idres 名录，缺根回落内嵌生成物（internal/titledata）；授予来源＝GM
//	    + 身份领奖（origin.go grantOriginPrize，702 链）。

import (
	"errors"
	"fmt"
	"net"
	"strconv"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
	"golang.org/x/text/encoding/simplifiedchinese"
)

const (
	clientCustomSetTitle int32 = 295     // 佩戴/卸下（[295, titleId]；0=卸下）
	titleIDMax           int32 = 500000  // 称号 ID 空间上限（2433 同口径）
	titleNotifyMsg       int32 = 5       // S2C custom_addtitle（获得播报）
	titleNotifyTextID          = "11812" // systeminfo.idres 新称号文案键
)

// errTitleOwned 已拥有（GM 授予幂等拒绝）。
var errTitleOwned = errors.New("title already owned")

// handleSetTitleCustom C2S 295：卸下（0）只清佩戴位；佩戴须已拥有。
// 行内容不含佩戴位，变更只推 TitleID 单属性 0x10 + 存档。
func (s *Server) handleSetTitleCustom(pl *Player, message entergen.CustomInbound) {
	if !s.requireRoleState(pl, clientCustomSetTitle) {
		return
	}
	if len(message.Values) < 2 {
		s.trace("set title: missing titleId client=%d", pl.Conn1)
		return
	}
	titleID, ok := message.Values[1].ExactInt32()
	if !ok {
		s.trace("set title: bad titleId value client=%d", pl.Conn1)
		return
	}
	if titleID < 0 || titleID > titleIDMax {
		s.trace("set title: reject %d (must be 0-%d) client=%d", titleID, titleIDMax, pl.Conn1)
		return
	}
	if titleID == 0 {
		if pl.roleState.TitleID == 0 {
			return // 幂等
		}
		pl.roleState.TitleID = 0
		s.pushTitleID(pl)
		s.sendRoleSave(pl)
		return
	}
	if findTitleRow(pl.roleState.Titles, titleID) < 0 {
		s.trace("set title: reject %d (not owned) client=%d", titleID, pl.Conn1)
		return
	}
	if pl.roleState.TitleID == titleID {
		return // 幂等
	}
	pl.roleState.TitleID = titleID
	s.pushTitleID(pl)
	s.sendRoleSave(pl)
}

// grantTitle 授予一枚称号：入册 + 单行 0x11 直推 + 11812 播报 + 存档。
// 重复拥有返回 errTitleOwned；ID 范围外报错。分类/名称按内嵌目录回落。
func (s *Server) grantTitle(pl *Player, id int32, expireMs int64, notify bool) error {
	if id <= 0 || id > titleIDMax {
		return fmt.Errorf("titleId must be 1-%d", titleIDMax)
	}
	if findTitleRow(pl.roleState.Titles, id) >= 0 {
		return errTitleOwned
	}
	catalog := s.titleCatalogOf()
	pl.roleState.Titles = append(pl.roleState.Titles, rolestate.TitleRow{
		ID:       id,
		Type:     catalog.TypeOf(id),
		ExpireMs: expireMs,
	})
	row := pl.roleState.Titles[len(pl.roleState.Titles)-1]
	ident := pl.wireIdent()
	frame, err := entergen.TitleRowFrame(ident.objectID, ident.ownerID, row)
	if err != nil {
		s.trace("title row frame failed client=%d: %v", pl.Conn1, err)
	} else {
		s.sendToClient(pl, frame)
	}
	if notify {
		s.pushTitleGainToast(pl, id)
	}
	s.sendRoleSave(pl)
	return nil
}

// removeTitle 删一枚拥有行：0x12 删行 + 切片移除；佩戴中同步清佩戴位
// （先 0x10 后删行——行帧已把佩戴位带走了）。row=-1 未拥有。
func (s *Server) removeTitle(pl *Player, id int32) error {
	idx := findTitleRow(pl.roleState.Titles, id)
	if idx < 0 {
		return fmt.Errorf("title %d not owned", id)
	}
	if pl.roleState.TitleID == id {
		pl.roleState.TitleID = 0
		s.pushTitleID(pl)
	}
	ident := pl.wireIdent()
	s.sendToClient(pl, entergen.TitleDelRowFrame(ident.objectID, ident.ownerID, idx))
	pl.roleState.Titles = append(pl.roleState.Titles[:idx], pl.roleState.Titles[idx+1:]...)
	s.sendRoleSave(pl)
	return nil
}

// clearTitles 清空拥有集（GM）：佩戴位先行，再逐行 0x12（行号倒序删——
// 每删一行后续行号前移；客户端行序与服务端切片 1:1）。
func (s *Server) clearTitles(pl *Player) int {
	if pl.roleState.TitleID != 0 {
		pl.roleState.TitleID = 0
		s.pushTitleID(pl)
	}
	ident := pl.wireIdent()
	n := len(pl.roleState.Titles)
	for idx := n - 1; idx >= 0; idx-- {
		s.sendToClient(pl, entergen.TitleDelRowFrame(ident.objectID, ident.ownerID, idx))
	}
	pl.roleState.Titles = nil
	if n > 0 {
		s.sendRoleSave(pl)
	}
	return n
}

// titleLoginPrepare 登录核销（storeLoadEnter 挂点，早于任何行下发——静默
// 修剪，不发帧）：限时称号到期的行剔除；佩戴位指向被剔行时落空。返回核销数。
func (s *Server) titleLoginPrepare(pl *Player) int {
	if !pl.haveRoleState {
		return 0
	}
	now := time.Now().UnixMilli()
	kept := pl.roleState.Titles[:0]
	removed := 0
	for _, row := range pl.roleState.Titles {
		if row.ExpireMs > 0 && row.ExpireMs <= now {
			removed++
			continue
		}
		kept = append(kept, row)
	}
	if removed == 0 {
		return 0
	}
	pl.roleState.Titles = kept
	if pl.roleState.TitleID != 0 && findTitleRow(pl.roleState.Titles, pl.roleState.TitleID) < 0 {
		pl.roleState.TitleID = 0
	}
	s.trace("title login prepare: expired %d, kept %d client=%d", removed, len(pl.roleState.Titles), pl.Conn1)
	return removed
}

// pushTitleRows 整表重放（登录 ClientReady 尾/切图 0x0C 重入簇——两处客户
// 端记录均已清空，直接重放）。先 0x11 行们、后佩戴位 0x10（data_binder 先
// 看到行再看到佩戴位，server2 pushTitleRecords 同序）。空表且未佩戴零帧。
func (s *Server) pushTitleRows(pl *Player) int {
	if !pl.haveRoleState {
		return 0
	}
	ident := pl.wireIdent()
	frames, err := entergen.TitleRowFrames(ident.objectID, ident.ownerID, pl.roleState.Titles)
	if err != nil {
		s.trace("title frames failed client=%d: %v", pl.Conn1, err)
	} else {
		for _, frame := range frames {
			s.sendToClient(pl, frame)
		}
	}
	sent := len(frames)
	if pl.roleState.TitleID != 0 {
		s.pushTitleID(pl)
		sent++
	}
	return sent
}

// pushTitleID 佩戴位单属性 0x10（TitleID@362）。
func (s *Server) pushTitleID(pl *Player) {
	frame, err := playerPropertyFrame(pl, entergen.NamedProperty("TitleID", entergen.Int32Value(pl.roleState.TitleID)))
	if err != nil {
		s.trace("title id frame failed client=%d: %v", pl.Conn1, err)
		return
	}
	s.sendToClient(pl, frame)
}

// titleToastName 称号播报参数：目录中文名 GB18030（客户端 GBK 文本域），
// 缺目录回落 role_title_<id> 键。705 领身份的 11812 参数同用（origin.go）。
func (s *Server) titleToastName(id int32) string {
	name := fmt.Sprintf("role_title_%d", id)
	if def, ok := s.titleCatalogOf().Lookup(id); ok && def.Name != "" {
		name = def.Name
	}
	if gbk, err := simplifiedchinese.GB18030.NewEncoder().Bytes([]byte(name)); err == nil {
		name = string(gbk)
	}
	return name
}

// pushTitleGainToast 获得播报：S2C custom 5 ["11812", 称号名]（两套引擎
// handler 表 5=custom_addtitle；on_addtitle Format_SetIDName + 参数）。
func (s *Server) pushTitleGainToast(pl *Player, id int32) {
	frame, err := entergen.CustomMessageFrame(titleNotifyMsg,
		entergen.CustomString(titleNotifyTextID), entergen.CustomString(s.titleToastName(id)))
	if err != nil {
		s.trace("title toast frame failed client=%d: %v", pl.Conn1, err)
		return
	}
	s.sendToClient(pl, frame)
}

// findTitleRow 按称号 ID 找行（-1 未拥有）。
func findTitleRow(titles []rolestate.TitleRow, id int32) int {
	for i := range titles {
		if titles[i].ID == id {
			return i
		}
	}
	return -1
}

// ---- GM 子命令（echo 口 gmCommand case "title" 转入）----

// gmTitleCommand gm title <who> <grant|wear|unwear|remove|list|clear>
// [id [分钟]]。grant 分钟缺省=永久（限时到期登录核销）；wear 直写佩戴位
// （客户端 295 同款但绕过在线校验——离线档不可用，echo 目标本就在线）。
func (s *Server) gmTitleCommand(nc net.Conn, pl *Player, who string, fields []string) {
	if len(fields) < 3 {
		fmt.Fprint(nc, ">usage: gm title <who> <grant|wear|unwear|remove|list|clear> [id [minutes]]\r")
		return
	}
	action := fields[2]
	catalog := s.titleCatalogOf()
	switch action {
	case "list":
		fmt.Fprintf(nc, ">worn=%d owned=%d\r", pl.roleState.TitleID, len(pl.roleState.Titles))
		for i, row := range pl.roleState.Titles {
			name, expire := fmt.Sprintf("role_title_%d", row.ID), "perm"
			if def, ok := catalog.Lookup(row.ID); ok && def.Name != "" {
				name = def.Name
			}
			if row.ExpireMs > 0 {
				expire = time.UnixMilli(row.ExpireMs).Format("2006-01-02 15:04")
			}
			worn := ""
			if pl.roleState.TitleID == row.ID {
				worn = " *worn*"
			}
			fmt.Fprintf(nc, ">[%d] id=%d type=%d expire=%s %s%s\r", i, row.ID, row.Type, expire, name, worn)
		}
		return
	case "clear":
		n := s.clearTitles(pl)
		fmt.Fprintf(nc, ">gm title clear %s: removed %d rows, unworn\r", who, n)
		return
	}
	if len(fields) < 4 {
		fmt.Fprint(nc, ">usage: gm title <who> <grant|wear|unwear|remove> <id> [minutes]\r")
		return
	}
	id, err := strconv.ParseInt(fields[3], 10, 32)
	if err != nil || id < 1 || id > int64(titleIDMax) {
		fmt.Fprintf(nc, ">gm title: bad id %q (1-%d)\r", fields[3], titleIDMax)
		return
	}
	id32 := int32(id)
	name := fmt.Sprintf("role_title_%d", id32)
	if def, ok := catalog.Lookup(id32); ok && def.Name != "" {
		name = def.Name
	}
	switch action {
	case "grant":
		expireMs := int64(0)
		if len(fields) >= 5 {
			minutes, merr := strconv.ParseInt(fields[4], 10, 64)
			if merr != nil || minutes < 1 {
				fmt.Fprintf(nc, ">gm title: bad minutes %q\r", fields[4])
				return
			}
			expireMs = time.Now().Add(time.Duration(minutes) * time.Minute).UnixMilli()
		}
		if gerr := s.grantTitle(pl, id32, expireMs, true); gerr != nil {
			fmt.Fprintf(nc, ">gm title grant %s %d: %v\r", who, id32, gerr)
			return
		}
		expire := "perm"
		if expireMs > 0 {
			expire = time.UnixMilli(expireMs).Format("2006-01-02 15:04")
		}
		fmt.Fprintf(nc, ">gm title grant %s: id=%d %s expire=%s (row+toast pushed)\r", who, id32, name, expire)
	case "wear":
		if findTitleRow(pl.roleState.Titles, id32) < 0 {
			fmt.Fprintf(nc, ">gm title wear %s: id=%d not owned\r", who, id32)
			return
		}
		pl.roleState.TitleID = id32
		s.pushTitleID(pl)
		s.sendRoleSave(pl)
		fmt.Fprintf(nc, ">gm title wear %s: id=%d %s\r", who, id32, name)
	case "unwear":
		if pl.roleState.TitleID != id32 {
			fmt.Fprintf(nc, ">gm title unwear %s: worn=%d not %d\r", who, pl.roleState.TitleID, id32)
			return
		}
		pl.roleState.TitleID = 0
		s.pushTitleID(pl)
		s.sendRoleSave(pl)
		fmt.Fprintf(nc, ">gm title unwear %s: ok\r", who)
	case "remove":
		if rerr := s.removeTitle(pl, id32); rerr != nil {
			fmt.Fprintf(nc, ">gm title remove %s: %v\r", who, rerr)
			return
		}
		fmt.Fprintf(nc, ">gm title remove %s: id=%d %s\r", who, id32, name)
	default:
		fmt.Fprintf(nc, ">gm title: unknown action %q\r", action)
	}
}
