package fssoloworld

// luahost.go Lua 宿主侧（internal/script 扩展面）在九阴世界的落地：玩家的
// 临时数据 / 记录表 / 容器面、辅助对象（技能 / buff）的临时数据与记录表、
// 任务流（TaskHost）、对象号反查（IDResolver）。
//
// 全部只在事件循环上运行（VM 回调由持锁协程同步调起；宿主约定 VM 只在事件
// 循环上用，见 script/callback.go）。
//
// 玩家记录表（task_define.lua 列定义）与客户端三张任务表同一事实源：
//
//	Task_Accepted  行＝roleState.TaskAccepted 下标；列 id/line/server/submit_scene/
//	               submit_npc/title/status/track（+8 step、9 time）
//	Task_Record    行＝每个有进度行的已接任务按目录步数拼接（npcTaskRecordRows 同
//	               口径）；列 id/subtype/index/order/curnum/maxnum/key/scene/trackinfo
//	               （+9 flags）。脚本写 curnum（列 4）落进度行并推 0x13；脚本追加
//	               的非目录步行进会话覆盖表（StateTaskRec 一类：只服务端自己用）
//	Task_Completed  行＝roleState.TaskCompleted 下标；列 0＝任务号；追加＝置完成位
//	Repute_Record  声望表（ReputeAdd）
//	其余名字       会话记录表（pl.lua.records）：不落库、不发帧
//
// 任务流写入（接取 / 自动提交 / 触发）一律**推迟**到当前钩子跑完之后：任务钩子
// 在 taskMu 里被调，nx_accept_task 再进 npcTaskLocked 会自锁（sync.Mutex 不
// 可重入）；AfterFunc(0) → onEventLoop 把它挪到锁外的下一拍。

import (
	"strconv"
	"sync"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/script"
	"github.com/lizhanyin/9yin-server-go/internal/taskdata"
)

// luaSession 玩家的 Lua 会话态（连接生命周期，不落库）。
type luaSession struct {
	data       map[string]script.DataEntry // nx_*_data 临时数据
	records    map[string][][]script.Value // 脚本写的非镜像记录表
	viewed     map[int]bool                // 脚本开过的视窗（find_viewport）
	containers map[string]script.Handle    // 容器句柄缓存（名 → 句柄）
	items      map[int64]script.Handle     // 背包行句柄缓存（Seq → 句柄）
	equips     map[int]script.Handle       // 装备行句柄缓存（下标 → 句柄）
	// objects 本会话登记过的宿主侧对象（容器 / 物品 / 新建物品），下线时整批注销
	//（releaseLuaObjects；否则 luaObjs 只增不减）。
	objects map[script.Handle]bool
	// post / postOpen 物品 on_use 钩子里宿主接口登记的后手（发帧一类重活，钩子跑完
	// 再办；luacultivation.go luaPostHook）。postOpen 只在物品 on_use 钩子内为真。
	post     []func()
	postOpen bool
}

func (pl *Player) luaState() *luaSession {
	if pl.lua.data == nil {
		pl.lua.data = map[string]script.DataEntry{}
	}
	if pl.lua.records == nil {
		pl.lua.records = map[string][][]script.Value{}
	}
	if pl.lua.viewed == nil {
		pl.lua.viewed = map[int]bool{}
	}
	if pl.lua.containers == nil {
		pl.lua.containers = map[string]script.Handle{}
	}
	if pl.lua.items == nil {
		pl.lua.items = map[int64]script.Handle{}
	}
	if pl.lua.equips == nil {
		pl.lua.equips = map[int]script.Handle{}
	}
	if pl.lua.objects == nil {
		pl.lua.objects = map[script.Handle]bool{}
	}
	return &pl.lua
}

// luaDefer 把一段要动任务状态的工作推迟到当前钩子之后（见文件头）：先等本次
// 脚本调用收尾（VM.CallDone——事件循环没在跑时 onEventLoop 会就地执行，不等
// 的话会和还在回调里的协程撞进同一个 Lua 状态），再投回事件循环、在 taskMu
// 下跑 fn。
func (s *Server) luaDefer(pl *Player, fn func()) {
	done := s.combatLua().vm.CallDone()
	time.AfterFunc(0, func() {
		if done != nil {
			<-done
		}
		s.onEventLoop(func() {
			if pl.State != PlOnline || !pl.haveRoleState {
				return
			}
			s.npcTaskLocked(pl, fn)
		})
	})
}

// luaDeferPlain 推迟到当前钩子之后、不包 npcTaskLocked（fn 自带锁的用这个）。
func (s *Server) luaDeferPlain(pl *Player, fn func()) {
	done := s.combatLua().vm.CallDone()
	time.AfterFunc(0, func() {
		if done != nil {
			<-done
		}
		s.onEventLoop(func() {
			if pl.State != PlOnline || !pl.haveRoleState {
				return
			}
			fn()
		})
	})
}

// releaseLuaObjects 玩家下线：注销本会话登记的宿主侧对象、清会话态（npcTaskLocked
// 不碰——下线链上不再有脚本调用）。
func (s *Server) releaseLuaObjects(pl *Player) {
	st := pl.luaState()
	for h := range st.objects {
		s.luaObjs.remove(h)
	}
	pl.lua = luaSession{}
}

// ---- 玩家：临时数据 ----

// TempData 玩家临时数据表。
func (o *playerObject) TempData() map[string]script.DataEntry { return o.pl.luaState().data }

// TempData 辅助对象（技能 / buff / 容器 / 物品）的临时数据表。
func (o *auxObject) TempData() map[string]script.DataEntry {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.data == nil {
		o.data = map[string]script.DataEntry{}
	}
	return o.data
}

// TempData NPC 的临时数据表。
func (o *npcObject) TempData() map[string]script.DataEntry {
	f := o.f
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.luaData == nil {
		f.luaData = map[string]script.DataEntry{}
	}
	return f.luaData
}

// ---- 玩家：记录表 ----

// 镜像记录表名。
const (
	luaRecAccepted  = "Task_Accepted"
	luaRecRecord    = "Task_Record"
	luaRecCompleted = "Task_Completed"
	luaRecRepute    = "Repute_Record"
)

// luaOverlayBase Task_Record 会话覆盖表的行号起点：脚本追加的非目录步行从这
// 里起号，和镜像行（目录步行，随任务接取 / 推进增减）不重叠——脚本先前拿到的
// 行号不会因为后来接了个任务就指到别的行上去。
const luaOverlayBase = 1 << 20

// taskRecordRow 任务在客户端目标表里的起始行（-1＝没有进度行）。
func (s *Server) luaTaskRecordStart(pl *Player, taskID uint32) (start int, count int) {
	catalog := s.npcTaskCatalogOf()
	if catalog == nil {
		return -1, 0
	}
	if st, n, ok := npcTaskRecordRows(pl, catalog, taskID); ok {
		return int(st), n
	}
	return -1, 0
}

// luaTaskRecordRows 目标表镜像行总数。
func (s *Server) luaTaskRecordRows(pl *Player) int {
	catalog := s.npcTaskCatalogOf()
	if catalog == nil {
		return 0
	}
	total := 0
	for _, id := range pl.roleState.TaskAccepted {
		if pl.roleState.TaskTrackOf(id) != nil {
			total += len(catalog.StepsForTask(int(id)))
		}
	}
	return total
}

// luaAcceptedValues 已接表一行的值（task_define.lua 列）。
func (s *Server) luaAcceptedValues(pl *Player, row int) ([]script.Value, bool) {
	if row < 0 || row >= len(pl.roleState.TaskAccepted) {
		return nil, false
	}
	st := &pl.roleState
	id := pl.roleState.TaskAccepted[row]
	track := st.TaskTrackOf(id)
	status, step := 0, 0
	if track != nil {
		step = track.Step
		if task, ok := s.npcTaskCatalogOf().TaskByID(int(id)); ok && entergen.TaskSubmittable(track, task.Steps) {
			status = int(entergen.TaskStatusCanSubmit)
		}
	}
	line, submitScene, submitNpc, title, acceptNpc := 0, 0, "", "", ""
	if task, ok := s.npcTaskCatalogOf().TaskByID(int(id)); ok {
		line, submitScene, submitNpc, title, acceptNpc = task.Line, task.SubmitScene, task.SubmitNpc, task.TitleKey, task.AcceptNpc
	}
	trackFlag := int64(0)
	if track != nil && track.Tracked {
		trackFlag = 1
	}
	when := int64(0)
	if track != nil {
		when = track.Time
	}
	return []script.Value{script.Int(int64(id)), script.Int(int64(line)), script.String(""), script.Int(int64(submitScene)),
		script.String(submitNpc), script.String(title), script.Int(int64(status)), script.Int(trackFlag),
		script.Int(int64(step)), script.Int(when), script.String(acceptNpc)}, true
}

// luaRecordValues 目标表一行的值（镜像行）。
func (s *Server) luaRecordValues(pl *Player, row int) ([]script.Value, bool) {
	catalog := s.npcTaskCatalogOf()
	if catalog == nil {
		return nil, false
	}
	start := 0
	for _, id := range pl.roleState.TaskAccepted {
		track := pl.roleState.TaskTrackOf(id)
		if track == nil {
			continue
		}
		steps := catalog.StepsForTask(int(id))
		if row < start+len(steps) {
			k := row - start
			step := steps[k]
			cur := 0
			if k < len(track.Cur) {
				cur = track.Cur[k]
			}
			scene := step.Scene
			if step.NullScene {
				scene = ""
			}
			flags := int64(0)
			if cur >= npcTaskStepMax(step) {
				flags = int64(entergen.TaskRecordFlagDone)
			}
			link := ""
			if step.HasLink {
				link = taskStepLink(int(id), step, k)
			}
			return []script.Value{script.Int(int64(id)), script.Int(int64(step.Subtype)), script.Int(int64(step.Index)),
				script.Int(int64(step.Order)), script.Int(int64(cur)), script.Int(int64(npcTaskStepMax(step))),
				script.String(step.Key), script.String(scene), script.String(step.TrackInfo), script.Int(flags),
				script.String(link)}, true
		}
		start += len(steps)
	}
	return nil, false
}

// taskStepLink 目标行的超链接串「<任务号>_<子类型>_<Key>」。
func taskStepLink(taskID int, step taskdata.Step, k int) string {
	key := step.Key
	if key == "" {
		return ""
	}
	return strconv.Itoa(taskID) + "_" + strconv.Itoa(step.Subtype) + "_" + key
}

// overlayRows 会话覆盖表（脚本追加的非镜像行）。
func (pl *Player) overlayRows(record string) [][]script.Value {
	return pl.luaState().records[record]
}

// playerRecordRows 记录表行数（镜像 + 覆盖）。
func (s *Server) playerRecordRows(pl *Player, record string) int {
	switch record {
	case luaRecAccepted:
		return len(pl.roleState.TaskAccepted)
	case luaRecRecord:
		return s.luaTaskRecordRows(pl) + len(pl.overlayRows(record))
	case luaRecCompleted:
		return len(pl.roleState.TaskCompleted)
	case luaRecRepute:
		return len(pl.roleState.Reputes)
	}
	return len(pl.overlayRows(record))
}

// HasRecord 记录表存在。
func (o *playerObject) HasRecord(record string) bool {
	switch record {
	case luaRecAccepted, luaRecRecord, luaRecCompleted, luaRecRepute:
		return true
	}
	_, ok := o.pl.luaState().records[record]
	return ok
}

// RecordNames 玩家身上的记录表名。
func (o *playerObject) RecordNames() []string {
	return []string{luaRecAccepted, luaRecRecord, luaRecCompleted, luaRecRepute}
}

// AddRecordRow 追加一行；返回行号。
func (o *playerObject) AddRecordRow(record string, values []script.Value) int {
	s, pl := o.s, o.pl
	switch record {
	case luaRecRecord:
		// 目录步行由任务流维护；脚本追加的进会话覆盖表。
		pl.luaState().records[record] = append(pl.luaState().records[record], cloneValues(values))
		return luaOverlayBase + len(pl.luaState().records[record]) - 1
	case luaRecCompleted:
		ids := make([]int, 0, len(values))
		for _, v := range values {
			if n := v.IntValue(); n > 0 && n == int64(uint32(n)) {
				ids = append(ids, int(n))
			}
		}
		out := s.taskFrameSink(pl)
		s.triggerTaskDone(pl, out, ids, "")
		s.sendTaskFrames(pl, out)
		return len(pl.roleState.TaskCompleted) - 1
	case luaRecAccepted:
		// 已接表只能经 nx_accept_task / 任务流写。
		o.s.traceOnceLua("rec:Task_Accepted", "Task_Accepted 只能经 nx_accept_task 追加行")
		return -1
	case luaRecRepute:
		if len(values) < 2 {
			return -1
		}
		flag := int32(2)
		if len(values) >= 3 {
			flag = int32(values[2].IntValue())
		}
		s.triggerReputeAdd(pl, values[0].Text, int32(values[1].IntValue()), strconv.Itoa(int(flag)))
		return len(pl.roleState.Reputes) - 1
	}
	rows := append(pl.overlayRows(record), cloneValues(values))
	pl.luaState().records[record] = rows
	return len(rows) - 1
}

// QueryRecord 取一格。
func (o *playerObject) QueryRecord(record string, row, col int) (script.Value, bool) {
	s, pl := o.s, o.pl
	switch record {
	case luaRecAccepted:
		values, _ := s.luaAcceptedValues(pl, row)
		return cellOf([][]script.Value{values}, 0, col) // ok 为假时 values 为 nil，cellOf 越界回 false
	case luaRecRecord:
		if row >= luaOverlayBase {
			return cellOf(pl.overlayRows(record), row-luaOverlayBase, col)
		}
		values, _ := s.luaRecordValues(pl, row)
		return cellOf([][]script.Value{values}, 0, col) // ok 为假时 values 为 nil，cellOf 越界回 false
	case luaRecCompleted:
		if row < 0 || row >= len(pl.roleState.TaskCompleted) {
			return script.Nil(), false
		}
		if col == 0 {
			return script.Int(int64(pl.roleState.TaskCompleted[row])), true
		}
		return script.Int(0), true
	case luaRecRepute:
		if row < 0 || row >= len(pl.roleState.Reputes) {
			return script.Nil(), false
		}
		r := pl.roleState.Reputes[row]
		switch col {
		case 0:
			return script.String(r.Name), true
		case 1:
			return script.Int(int64(r.Count)), true
		case 2:
			return script.Int(int64(r.Flag)), true
		}
		return script.Nil(), false
	}
	return cellOf(pl.overlayRows(record), row, col)
}

// cellOf 从行切片取一格（越界 false）。
func cellOf(rows [][]script.Value, row, col int) (script.Value, bool) {
	if row < 0 || row >= len(rows) || col < 0 || col >= len(rows[row]) {
		return script.Nil(), false
	}
	return rows[row][col], true
}

// FindRecordValue 在 col 列找值。
func (o *playerObject) FindRecordValue(record string, col int, v script.Value) int {
	s, pl := o.s, o.pl
	switch record {
	case luaRecAccepted, luaRecRecord, luaRecCompleted, luaRecRepute:
		n := s.luaTaskRecordRows(pl)
		if record != luaRecRecord {
			n = s.playerRecordRows(pl, record)
		}
		for row := 0; row < n; row++ {
			if got, ok := o.QueryRecord(record, row, col); ok && valueEqual(got, v) {
				return row
			}
		}
		if record == luaRecRecord {
			for k, values := range pl.overlayRows(record) {
				if col < len(values) && valueEqual(values[col], v) {
					return luaOverlayBase + k
				}
			}
		}
		return -1
	}
	for row, values := range pl.overlayRows(record) {
		if col < len(values) && valueEqual(values[col], v) {
			return row
		}
	}
	return -1
}

// valueEqual 记录格比较：数值按数比、其余按串比。
func valueEqual(a, b script.Value) bool {
	if a.Kind == script.KindString || a.Kind == script.KindWide || b.Kind == script.KindString || b.Kind == script.KindWide {
		return a.Text == b.Text
	}
	return a.Number() == b.Number()
}

// SetRecordValue 写一格。
func (o *playerObject) SetRecordValue(record string, row, col int, v script.Value) bool {
	s, pl := o.s, o.pl
	switch record {
	case luaRecRecord:
		// 只有 curnum（列 4）落在目录步行上有意义：写进度行并推 0x13。
		if row >= luaOverlayBase {
			rows := pl.overlayRows(record)
			return setCell(rows, row-luaOverlayBase, col, v)
		}
		if col != entergen.RecordColCurNum {
			o.s.traceOnceLua("rec:set:"+record, "Task_Record 只有 curnum（列 4）可写，列 %d 忽略", col)
			return false
		}
		return s.luaSetTaskCur(pl, row, int(v.Number()))
	case luaRecAccepted:
		if col == 7 || col == 8 || col == 9 {
			o.s.traceOnceLua("rec:set:"+record, "Task_Accepted 的 track/step/time 由任务流维护，列 %d 忽略", col)
			return false
		}
		return false
	case luaRecCompleted, luaRecRepute:
		return false
	}
	return setCell(pl.overlayRows(record), row, col, v)
}

// setCell 写覆盖表一格（越界 false）。
func setCell(rows [][]script.Value, row, col int, v script.Value) bool {
	if row < 0 || row >= len(rows) {
		return false
	}
	for len(rows[row]) <= col {
		rows[row] = append(rows[row], script.Nil())
	}
	rows[row][col] = v
	return true
}

// luaSetTaskCur 写目标行的 curnum：按镜像行号找到任务与步，写 Cur 并推帧。
func (s *Server) luaSetTaskCur(pl *Player, row int, cur int) bool {
	catalog := s.npcTaskCatalogOf()
	if catalog == nil {
		return false
	}
	start := 0
	for _, id := range pl.roleState.TaskAccepted {
		track := pl.roleState.TaskTrackOf(id)
		if track == nil {
			continue
		}
		steps := catalog.StepsForTask(int(id))
		if row < start+len(steps) {
			k := row - start
			for len(track.Cur) <= k {
				track.Cur = append(track.Cur, 0)
			}
			track.Cur[k] = cur
			ident := pl.entergenIdentity()
			if frame, err := entergen.TaskRecordGridFrame(ident.ObjectID, ident.OwnerID, uint16(row),
				entergen.GridInt(entergen.RecordColCurNum, uint32(max(cur, 0)))); err == nil {
				s.sendToClient(pl, frame)
			}
			return true
		}
		start += len(steps)
	}
	return false
}

// RemoveRecordRow 删一行。
func (o *playerObject) RemoveRecordRow(record string, row int) bool {
	pl := o.pl
	switch record {
	case luaRecRecord:
		if row < luaOverlayBase {
			o.s.traceOnceLua("rec:del:"+record, "Task_Record 的目录步行由任务流维护，不能删")
			return false
		}
		rows := pl.overlayRows(record)
		k := row - luaOverlayBase
		if k < 0 || k >= len(rows) {
			return false
		}
		pl.luaState().records[record] = append(rows[:k], rows[k+1:]...)
		return true
	case luaRecAccepted, luaRecCompleted, luaRecRepute:
		o.s.traceOnceLua("rec:del:"+record, "%s 由任务流维护，不能删行", record)
		return false
	}
	rows := pl.overlayRows(record)
	if row < 0 || row >= len(rows) {
		return false
	}
	pl.luaState().records[record] = append(rows[:row], rows[row+1:]...)
	return true
}

// ClearRecord 清空。
func (o *playerObject) ClearRecord(record string) bool {
	switch record {
	case luaRecAccepted, luaRecRecord, luaRecCompleted, luaRecRepute:
		o.s.traceOnceLua("rec:clear:"+record, "%s 由任务流维护，不能清空", record)
		return false
	}
	o.pl.luaState().records[record] = nil
	return true
}

// RowValues 一行的全部格。
func (o *playerObject) RowValues(record string, row int) ([]script.Value, bool) {
	s, pl := o.s, o.pl
	switch record {
	case luaRecAccepted:
		return s.luaAcceptedValues(pl, row)
	case luaRecRecord:
		if row >= luaOverlayBase {
			return rowOf(pl.overlayRows(record), row-luaOverlayBase)
		}
		return s.luaRecordValues(pl, row)
	case luaRecCompleted, luaRecRepute:
		n := s.playerRecordRows(pl, record)
		if row < 0 || row >= n {
			return nil, false
		}
		cols := 1
		if record == luaRecRepute {
			cols = 3
		}
		values := make([]script.Value, 0, cols)
		for col := 0; col < cols; col++ {
			v, _ := o.QueryRecord(record, row, col)
			values = append(values, v)
		}
		return values, true
	}
	return rowOf(pl.overlayRows(record), row)
}

// rowOf 取覆盖表一行。
func rowOf(rows [][]script.Value, row int) ([]script.Value, bool) {
	if row < 0 || row >= len(rows) {
		return nil, false
	}
	return rows[row], true
}

// RecordCols 列数。
func (o *playerObject) RecordCols(record string) int {
	switch record {
	case luaRecAccepted:
		return 10
	case luaRecRecord:
		return 11
	case luaRecCompleted:
		return 1
	case luaRecRepute:
		return 3
	}
	return -1
}

// RecordRows 行数。
func (o *playerObject) RecordRows(record string) int { return o.s.playerRecordRows(o.pl, record) }

// cloneValues 复制一行值。
func cloneValues(values []script.Value) []script.Value {
	return append([]script.Value(nil), values...)
}

// luaTraceKeys 宿主侧一次性留痕的键（进程级）。
var (
	luaTraceMu   sync.Mutex
	luaTraceKeys = map[string]bool{}
)

// traceOnceLua 宿主侧一次性留痕。
func (s *Server) traceOnceLua(key, format string, args ...any) {
	luaTraceMu.Lock()
	seen := luaTraceKeys[key]
	if !seen {
		luaTraceKeys[key] = true
	}
	luaTraceMu.Unlock()
	if !seen {
		s.trace("lua host: "+format, args...)
	}
}
