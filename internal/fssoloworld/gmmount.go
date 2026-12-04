package fssoloworld

// gmmount.go 新坐骑 GM 面（设计书 §十四 M7）：
//
//	gm mount <who> list                 读数：拥有行 / 勾选 / 骑乘态 / 首骑日
//	gm mount <who> give <坐骑号> [天数] 直接落拥有行（绕过道具；缺省永久）
//	gm mount <who> select <坐骑号>      勾选（同 266[2]）
//	gm mount <who> unselect <坐骑号>    取消勾选
//	gm mount <who> ride                 上马（走 266[4] 同一条链，含闸门）
//	gm mount <who> dismount             强制下马（发完整下马帧组）
//	gm mount <who> forget <坐骑号>      删行（在线时发 0x12＋后续行重发）

import (
	"fmt"
	"net"
	"strconv"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/mountdata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// gmMountCommand gm mount <who> <子命令> …。
func (s *Server) gmMountCommand(nc net.Conn, pl *Player, who string, fields []string) {
	if s.mountCatalogOf() == nil {
		fmt.Fprint(nc, ">gm mount: 坐骑目录缺席（数据根缺 share/ride/new_ride.ini）\r")
		return
	}
	if len(fields) < 3 {
		fmt.Fprint(nc, ">usage: gm mount <who> <list|give <坐骑号> [天数]|select <坐骑号>|unselect <坐骑号>|ride|dismount|forget <坐骑号>>\r")
		return
	}
	st := &pl.roleState
	need := func(n int) int32 {
		art, err := strconv.Atoi(fields[n])
		if err != nil {
			return 0
		}
		return int32(art)
	}
	switch fields[2] {
	case "list":
		fmt.Fprintf(nc, ">坐骑目录 %d 头；拥有 %d 行；骑乘 mounted=%v art=%d casting=%v\r",
			s.mountCatalogOf().Count(), len(st.Mounts), pl.ride.mounted, pl.ride.artPack, pl.ride.casting)
		for i, entry := range st.Mounts {
			mount, _ := s.mountCatalogOf().Lookup(entry.ArtPack)
			fmt.Fprintf(nc, "> [%d] %d %s 天数=%d 激活日=%.0f 勾选=%v (%s)\r",
				i, entry.ArtPack, mount.Name, entry.DaysLeft, entry.ActivatedDay, entry.Selected, mount.Kind)
		}
	case "give":
		if len(fields) < 4 {
			fmt.Fprint(nc, ">usage: gm mount <who> give <坐骑号> [天数]\r")
			return
		}
		art := need(3)
		mount, ok := s.mountCatalogOf().Lookup(art)
		if !ok {
			fmt.Fprintf(nc, ">gm mount: %d 不在目录\r", art)
			return
		}
		days := mountdata.Permanent
		if len(fields) >= 5 {
			if n, err := strconv.Atoi(fields[4]); err == nil {
				days = int32(n)
			}
		}
		if !rolestate.MountInsertOwned(st, rolestate.OwnedMount{ArtPack: art, DaysLeft: days}) {
			fmt.Fprintf(nc, ">gm mount: %d 已拥有\r", art)
			return
		}
		row := rolestate.MountIndexOf(st, art)
		if pl.State == PlOnline {
			b := newFrameBuilder(pl)
			ident := b.playerIdent()
			b.add(entergen.RecordAddRowFrame(ident.objectID, ident.ownerID, entergen.RecordNewRide,
				uint16(row), entergen.NewRideRowCells(st.Mounts[row])))
			s.sendFrames(pl, b.frames)
		}
		s.sendRoleSave(pl)
		fmt.Fprintf(nc, ">gm mount: %d（%s，%d 天）已入列\r", art, mount.Name, days)
	case "select", "unselect":
		if len(fields) < 4 {
			fmt.Fprint(nc, ">usage: gm mount <who> select|unselect <坐骑号>\r")
			return
		}
		art := need(3)
		row := rolestate.MountIndexOf(st, art)
		if row < 0 {
			fmt.Fprintf(nc, ">gm mount: %d 未拥有\r", art)
			return
		}
		on := fields[2] == "select"
		st.Mounts[row].Selected = on
		if pl.State == PlOnline {
			b := newFrameBuilder(pl)
			ident := b.playerIdent()
			b.add(entergen.RecordGridFrame(ident.objectID, ident.ownerID, entergen.RecordNewRide,
				uint16(row), entergen.NewRideSelectGrid(on)))
			s.sendFrames(pl, b.frames)
		}
		s.sendRoleSave(pl)
		fmt.Fprintf(nc, ">gm mount: %d 勾选=%v\r", art, on)
	case "ride":
		if pl.State != PlOnline {
			fmt.Fprint(nc, ">gm mount: 目标不在线\r")
			return
		}
		if !rideStartLearned(pl) {
			fmt.Fprint(nc, ">gm mount: 目标未学骑术精通（riding_start），上马链零应答\r")
			return
		}
		s.rideStartRequest(pl)
		fmt.Fprintf(nc, ">gm mount: 上马请求已受理（mounted=%v casting=%v）\r", pl.ride.mounted, pl.ride.casting)
	case "dismount":
		if !pl.ride.mounted {
			fmt.Fprint(nc, ">gm mount: 未在骑乘\r")
			return
		}
		s.rideForceDismount(pl, "gm")
		fmt.Fprint(nc, ">gm mount: 已下马\r")
	case "forget":
		if len(fields) < 4 {
			fmt.Fprint(nc, ">usage: gm mount <who> forget <坐骑号>\r")
			return
		}
		art := need(3)
		row := rolestate.MountIndexOf(st, art)
		if row < 0 {
			fmt.Fprintf(nc, ">gm mount: %d 未拥有\r", art)
			return
		}
		if pl.ride.mounted && pl.ride.artPack == art {
			if pl.State == PlOnline {
				s.rideForceDismount(pl, "gm forget")
			} else {
				pl.ride.mounted, pl.ride.artPack = false, 0
			}
		}
		st.Mounts = append(st.Mounts[:row], st.Mounts[row+1:]...)
		if pl.State == PlOnline {
			b := newFrameBuilder(pl)
			ident := b.playerIdent()
			b.frames = append(b.frames, entergen.RecordDelRowFrame(ident.objectID, ident.ownerID,
				entergen.RecordNewRide, uint16(row)))
			for next := row; next < len(st.Mounts); next++ {
				b.add(entergen.RecordAddRowFrame(ident.objectID, ident.ownerID, entergen.RecordNewRide,
					uint16(next), entergen.NewRideRowCells(st.Mounts[next])))
			}
			s.sendFrames(pl, b.frames)
		}
		s.sendRoleSave(pl)
		fmt.Fprintf(nc, ">gm mount: %d 已删行\r", art)
	default:
		fmt.Fprintf(nc, ">gm mount: 未知子命令 %q\r", fields[2])
	}
}
