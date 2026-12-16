package fssoloworld

// C2S msg36 整理背包：[36, src_view, beginpos, endpos]（CLIENT_CUSTOMMSG_
// ARANGEITEM；客户端 form_bag_new 整理按钮 / goods_grid.view_grid_arrange_item
// 恒发「当前页视图号, 1, 1024」）。口径＝官服抓包 资料\队伍.pcapng（端口
// 7073，五次全在道具页视图 2）：应答只有两类帧，没有任何完成提示——
//
//	并堆  0x10 视图对象(页, 目标行) Amount=并入后 → 0x19(页, 源行) →
//	      0x10 视图对象(页, 0) Amount=0（官服每并一行都带的怪帧：删源行后对
//	      空位 0 补推一次数量；照发）；
//	挪位  0x2B(页, 源格, 目标格) ServerViewChange＝交换两格；后续 m31 / m34
//	      上行的行号逐条对得上交换后的落位。
//
// 官服的落位次序按内部键排（同一会话里稳定，但和物品属性 / 获取时间都对不
// 上，复现不了），净效果＝并堆后从第 1 格起压紧。本仓按原格序压紧：只发
// 要动的行，不发官服那种两边都空的空交换。装备 / 宝物逐件成行不并
// （equipmentRow 口径）；目标行吞不下整行不并（bagRowCanAbsorb）；已绑的行
// 不并进未绑行。读条进行中不受理（收尾帧钉着受理时的格号）。

import (
	"slices"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// arrangeMergeFrames 并入一行的三帧（官服序）：目标行 Amount → 删源行 →
// 视图 0 行 Amount=0。
func arrangeMergeFrames(wire uint16, dst, src, total int) ([][]byte, error) {
	amount := func(slot, n int) ([]byte, error) {
		return entergen.ObjectPropertyFrame(uint32(wire), uint32(slot), 1,
			[]entergen.IndexedProperty{entergen.NamedProperty("Amount", entergen.Int32Value(int32(n)))})
	}
	head, err := amount(dst, total)
	if err != nil {
		return nil, err
	}
	zero, err := amount(0, 0)
	if err != nil {
		return nil, err
	}
	return [][]byte{head, entergen.ViewRemoveFrame(wire, uint16(src)), zero}, nil
}

// handleArrangeItem C2S 36 [36, src_view, beginpos, endpos]：页内 [begin, end]
// 先并堆、后压紧，帧序同官服。
func (s *Server) handleArrangeItem(pl *Player, message entergen.CustomInbound) {
	// 读条尾段的解锁 / 删行帧按受理时的格号备好（itemuse.go）：读条中整理会把别的行
	// 挪到那个格上，收尾就删到它——读条进行中静默（m31 同口径）。
	if pl.itemUseBusy() {
		s.trace("arrange: 读条进行中忽略 client=%d", pl.Conn1)
		return
	}
	st := &pl.roleState
	if len(message.Values) < 4 {
		s.trace("arrange: 畸形 values=%d client=%d", len(message.Values), pl.Conn1)
		return
	}
	srcView, ok1 := message.Values[1].ExactInt32()
	begin, ok2 := message.Values[2].ExactInt32()
	end, ok3 := message.Values[3].ExactInt32()
	if !ok1 || !ok2 || !ok3 {
		s.trace("arrange: 非整型参数 client=%d", pl.Conn1)
		return
	}
	page := bagViewIDOfWire(srcView)
	if page == 0 {
		// 扩展页（扩容包锚点）/ 仓库 / 其它容器不受理：抓包只有背包分类页。
		s.trace("arrange: 未受理的视图 %d client=%d", srcView, pl.Conn1)
		return
	}
	wire := uint16(srcView)
	lo, hi := max(int(begin), 1), min(int(end), 90) // 格号 1..90（resolveBagSlot 同口径）
	// pageRows 页内范围的行下标，按格号升序（官服并堆＝最小格做目标行、源行
	// 按格号递增；压紧也按这个序走）。
	pageRows := func() []int {
		var order []int
		for i := range st.BagItems {
			item := st.BagItems[i]
			if item.ViewID == page && item.Slot >= lo && item.Slot <= hi {
				order = append(order, i)
			}
		}
		slices.SortFunc(order, func(a, b int) int { return st.BagItems[a].Slot - st.BagItems[b].Slot })
		return order
	}
	stackable := func(item rolestate.BagItem) bool {
		return !s.equipmentRow(item.ConfigID, item.EquipType)
	}

	var frames [][]byte
	// 并堆：前面的行做目标行，后面同 configID 且吞得下的行整行并进来。已绑的行不并进
	// 未绑行（绑定位记在行上，并过去就丢了；未绑并进已绑是官服口径——抓包 #3 目标行
	// BindStatus=1、源行没有）。
	merged := make([]bool, len(st.BagItems))
	merges := 0
	order := pageRows()
mergeLoop:
	for a := 0; a < len(order); a++ {
		i := order[a]
		if merged[i] || !stackable(st.BagItems[i]) {
			continue
		}
		for b := a + 1; b < len(order); b++ {
			j := order[b]
			if merged[j] || st.BagItems[j].ConfigID != st.BagItems[i].ConfigID ||
				(st.BagItems[j].Bind != 0 && st.BagItems[i].Bind == 0) ||
				!stackable(st.BagItems[j]) || !s.bagRowCanAbsorb(&st.BagItems[i], st.BagItems[j].Amount) {
				continue
			}
			batch, err := arrangeMergeFrames(wire, st.BagItems[i].Slot, st.BagItems[j].Slot,
				st.BagItems[i].Amount+st.BagItems[j].Amount)
			if err != nil {
				// 帧先成组、后动状态：已并的行帧与状态对得上，照发；只是不再往下并。
				s.trace("arrange: 并堆帧构造失败 client=%d: %v", pl.Conn1, err)
				break mergeLoop
			}
			frames = append(frames, batch...)
			st.BagItems[i].Amount += st.BagItems[j].Amount
			merged[j] = true
			merges++
		}
	}
	if merges > 0 {
		kept := st.BagItems[:0]
		for i := range st.BagItems {
			if !merged[i] {
				kept = append(kept, st.BagItems[i])
			}
		}
		st.BagItems = kept
	}

	// 压紧：按格号升序，每行落到从 lo 起下一个空格。轮到某行时它前面的行都已
	// 落到更小的格，后面的行格号都比它大——落点必空，0x2B 的另一边是空格。
	moves := 0
	next := lo
	for _, i := range pageRows() {
		if st.BagItems[i].Slot == next {
			next++
			continue
		}
		frames = append(frames, entergen.ViewSwapFrame(wire, uint16(st.BagItems[i].Slot), uint16(next)))
		st.BagItems[i].Slot = next
		next++
		moves++
	}
	if len(frames) == 0 {
		return
	}
	s.sendFrames(pl, frames)
	s.sendRoleSave(pl)
	s.trace("arrange: 视图 %d [%d,%d] 并 %d 行、挪 %d 行 client=%d", srcView, lo, hi, merges, moves, pl.Conn1)
}
