package fssoloworld

// luacultivation.go 修炼族宿主能力面（script.CultivationHost，api_cultivation.go）
// 的落地：丹药脚本 item/propmodify/*（雪莲果 / 修为丹、易筋丹 / 凤血丹、汇气丹 /
// 真气丹）经它落账；另有玩家对象上修炼族静态属性的查询面（脚本 can_use 用）。
// 只在事件循环上调（物品 on_use / can_use 钩子里，锁外）。
//
// 落状态与发帧分开：脚本调用有 50ms 预算（script.Options.CallTimeout），超时的
// 脚本会被 VM 永久禁用；升级簇的面板重推、真气升层的加成位、存档这类冷路径首次
// 要装载目录 / 建面板，不能在钩子里干。三个写接口都是「状态与轻帧当场落、重活经
// luaPostHook 推迟到钩子跑完之后（同一批帧里）」。不在物品 on_use 钩子里时
// luaPostHook 就地执行，行为与直接调落账函数相同。

import (
	"math"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/jingmai"
	"github.com/lizhanyin/9yin-server-go/internal/script"
)

var _ script.CultivationHost = (*combatWorld)(nil)

// luaPostHook 把 fn 推迟到当前物品 on_use 钩子跑完之后（applyLuaItemUse 在脚本
// 调用返回后、同一批帧的暂存里依次办）；不在物品 on_use 钩子里（或钩子已收尾）
// 就地执行。
func (pl *Player) luaPostHook(fn func()) {
	ls := pl.luaState()
	if !ls.postOpen {
		fn()
		return
	}
	ls.post = append(ls.post, fn)
}

// runLuaPostHooks 办掉物品 on_use 钩子里登记的后手并关上登记口（钩子出错也办：
// 登记的时候状态已经落了，帧不发客户端就停在旧状态）。
func (s *Server) runLuaPostHooks(pl *Player) {
	ls := pl.luaState()
	ls.postOpen = false
	pending := ls.post
	ls.post = nil
	for _, fn := range pending {
		fn()
	}
}

// FacultyInfo nx_faculty_info(player)：主修炼位是内功书（1）、招式（2）还是轻功（3）。
func (w *combatWorld) FacultyInfo(self script.Handle) (kind, level, fill, total, maxLevel int) {
	pl := w.playerOf(self)
	if pl == nil || !pl.haveRoleState {
		return 0, 0, 0, 0, 0
	}
	target, ok := w.s.facultyTargetOf(&pl.roleState)
	if !ok {
		return 0, 0, 0, 0, 0
	}
	return target.kind, target.level, target.fill, target.total, target.maxLevel
}

// AddFaculty nx_add_faculty(player, n)：修为入账。
func (w *combatWorld) AddFaculty(self script.Handle, n int64) int64 {
	pl := w.playerOf(self)
	if pl == nil || !pl.haveRoleState {
		return 0
	}
	return w.s.facultyAdd(pl, n, pl.luaPostHook)
}

// AddFacultyFill nx_add_faculty_fill(player, n)：主修炼位灌注。
func (w *combatWorld) AddFacultyFill(self script.Handle, n int64) int64 {
	pl := w.playerOf(self)
	if pl == nil || !pl.haveRoleState {
		return 0
	}
	return int64(w.s.facultyInfuse(pl, n, pl.luaPostHook))
}

// AddZhenQi nx_add_zhenqi(player, n [, free])：当前修炼经脉的真气。状态走每秒
// 结算 / GM zhenqi / 礼盒特殊行同一个入账口（升层在 sys.Accrue*，当场落），帧与
// 存档推迟。free＝不占今日真气额度（汇气丹「不消耗玩家真气上限」；脚本按物品行
// IsRelateValue 分流）→ AccrueFree。没在修经脉、经脉系统不可用、（占额度的）今日
// 额度用尽或已修到上限 → 0。
func (w *combatWorld) AddZhenQi(self script.Handle, n int64, free bool) int64 {
	pl := w.playerOf(self)
	if pl == nil || !pl.haveRoleState {
		return 0
	}
	s := w.s
	sys := s.jingMaiSystemOf()
	st := &pl.roleState
	if sys == nil || st.JingMaiState.Cur == "" || jingmai.Row(st, st.JingMaiState.Cur) == nil {
		return 0
	}
	before := jingmai.PropsOf(st)
	var res jingmai.Accrual
	if free {
		res = sys.AccrueFree(st, n)
	} else {
		res = sys.Accrue(st, n)
	}
	if res.Applied <= 0 && !res.Capped {
		return 0
	}
	pl.luaPostHook(func() {
		s.jingMaiAccrueFrames(pl, before, res)
		if res.Applied > 0 {
			if res.Leveled {
				pl.jingMai.lastSave = time.Now()
			}
			s.sendRoleSave(pl)
		}
	})
	return res.Applied
}

// facultyAdd 修为入账：潜能不动，夹 int32 上限防溢（溢出丢弃），推修炼资源批；
// 存档走 later。返回实入账（已满 / 非正数 0，不动状态）。
func (s *Server) facultyAdd(pl *Player, amount int64, later func(func())) int64 {
	st := &pl.roleState
	if amount <= 0 {
		return 0
	}
	if later == nil {
		later = func(fn func()) { fn() }
	}
	add := max(min(amount, int64(math.MaxInt32)-int64(st.Faculty)), 0)
	if add <= 0 {
		s.trace("faculty: 修为已满 %d，+%d 丢弃 client=%d", st.Faculty, amount, pl.Conn1)
		return 0
	}
	st.Faculty += int32(add)
	s.sendFacultyState(pl)
	later(func() { s.sendRoleSave(pl) })
	s.trace("faculty: 修为 +%d → %d client=%d", add, st.Faculty, pl.Conn1)
	return add
}

// facultyProp 玩家对象上修炼族的静态属性（nx_query_property；战斗面板与运行态
// 之外的面）：修为余额 Faculty、主修炼位 FacultyName 与它的进度三值
// CurLevel / CurFillValue / TotalFillValue、当前修炼经脉 CurJingMai。进度三值跟主
// 修炼位（内功书 / 招式 / 轻功同一读写面 facultyTargetOf，与 nx_faculty_info 同值）；
// 主修炼位没选或选的东西没学时取不到（false）。
func (o *playerObject) facultyProp(name string) (script.Value, bool) {
	st := &o.pl.roleState
	switch name {
	case "Faculty":
		return script.Int(int64(st.Faculty)), true
	case "FacultyName":
		return script.String(st.FacultyName), true
	case "CurJingMai":
		return script.String(st.JingMaiState.Cur), true
	case "CurLevel", "CurFillValue", "TotalFillValue":
		target, ok := o.s.facultyTargetOf(st)
		if !ok {
			return script.Nil(), false
		}
		switch name {
		case "CurLevel":
			return script.Int(int64(target.level)), true
		case "CurFillValue":
			return script.Int(int64(target.fill)), true
		}
		return script.Int(int64(target.total)), true
	}
	return script.Nil(), false
}
