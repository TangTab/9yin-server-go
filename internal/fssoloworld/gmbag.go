package fssoloworld

// gmbag.go GM 背包面（面板 GM 控制台「背包」子页；echo `gm bag`）：列目标背包、
// 删物品。
//
//	gm bag <who>                            列背包：每格一行 + 计数尾行
//	gm bag <who> del <view> <slot> [count]  删一格（count 缺省 / 0＝整组）
//
// 格位地址用线缆视图号——与客户端丢弃 msg34 [34, view, slot, count] 同一套，四个
// 分类页与四个扩展页各不重号：2 道具 / 121 装备 / 123 材料 / 125 任务上是背包行
// （roleState.BagItems），3 / 122 / 124 / 126 上是扩容包（扩展页锚点，
// roleState.BagAnchors）。同一页的「格 1」在两边可以各有一个，按页号寻址会撞。
//
// 行协议（`|` 分隔十六列；文本列里的 `|` 换成全角）：
//
//	view|slot|configID|name|amount|maxAmount|bind|colorLevel|equipType|level|
//	hardiness|maxHardiness|remainSec|flags|uid|seq
//
// flags 是字母串：A＝扩容包（扩展页锚点），D＝不可丢弃（LogicPack CantDelete，
// 玩家自己删不掉）。
//
// equipType / level / hardiness / maxHardiness 是行帧只给装备页（视图 121）的那几位，
// 只有装备页的行给，且按行帧口径（entergen.BagEquipRowValues：耐久未记回落 100 / 100）
// ——面板显示的就是客户端看到的；别的分类页的行帧不带这几位，行上留空。colorLevel 各页
// 都给：装备页按行帧口径（未记回落 1），别的页给存档值（行帧不带）。扩容包行的
// hardiness / maxHardiness 是包行上的剩余 / 总时长（小时），同行帧。remainSec 只对
// 计时的扩容包有意义（其余 0）。
//
// 删除走客户端丢弃同一条扣件链（consumeItemCountFrame：行有余量发减堆三元组，
// 删净发删行对），客户端格子即时同步，随后存档。GM 不受 CantDelete 拦——玩家
// 自己删不掉的任务物正是要 GM 来清。扩容包只多一条：它扩出来的格里必须已经
// 没有物品（包一删客户端就把那几排格子收起，留在里面的东西玩家看不见了）；
// 不要求已过期（过期包玩家自己就能删）。

import (
	"fmt"
	"net"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/itemdata"
	"github.com/lizhanyin/9yin-server-go/internal/mpq/res"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// gmBagUsage gm bag 的用法行（缺参 / 未知子动作 / 参数不成数字）。
const gmBagUsage = ">usage: gm bag <who> | gm bag <who> del <view> <slot> [count]（view：2 道具 / 121 装备 / 123 材料 / 125 任务＝背包行，3 / 122 / 124 / 126＝扩容包；count 缺省＝整组）\r"

// gmBagRow 背包的一行（行协议的取值面）。
type gmBagRow struct {
	view, slot              int    // 线缆视图号 / 格
	configID, name          string // name＝显示名（没有给空，面板回落 configID）
	amount, maxAmount       int
	bind, colorLevel        int
	equipType               string
	level                   int
	hardiness, maxHardiness int
	remainSec               int64
	flags                   string
	uid                     string
	seq                     int64
}

// line 行协议一行。
func (r gmBagRow) line() string {
	f := []string{
		strconv.Itoa(r.view), strconv.Itoa(r.slot), gmBagText(r.configID), gmBagText(r.name),
		strconv.Itoa(r.amount), strconv.Itoa(r.maxAmount), strconv.Itoa(r.bind), strconv.Itoa(r.colorLevel),
		gmBagText(r.equipType), strconv.Itoa(r.level), strconv.Itoa(r.hardiness), strconv.Itoa(r.maxHardiness),
		strconv.FormatInt(r.remainSec, 10), r.flags, gmBagText(r.uid), strconv.FormatInt(r.seq, 10),
	}
	return strings.Join(f, "|")
}

// gmBagText 行协议的文本列：`|` 换成全角、换行去掉（带上会把一行拆坏 / 截断）。
func gmBagText(s string) string {
	return strings.ReplaceAll(strings.Join(strings.Fields(s), " "), "|", "｜")
}

// gmBagLabel 回执里的件名：`名（configID）`；没有显示名（或显示名就是
// configID）只给 configID。
func gmBagLabel(configID, name string) string {
	name = strings.TrimSpace(name)
	if name == "" || name == configID {
		return configID
	}
	return name + "（" + configID + "）"
}

var (
	gmItemNameMu    sync.Mutex
	gmItemNameRoot  string
	gmItemNameKnown = map[string]string{} // 字表里查到的：小写 configID → 显示名
	gmItemNameMiss  = map[string]bool{}   // 字表里没有的（记下，不再为它重扫）
)

// gmItemDisplayNames 一批 configID 的显示名（text/chineses/stringname.idres，键
// 不分大小写）：回「查到的」那部分。进程里只留用得上的条目——整张字表近二十万
// 行，按需取子集（botIDresSubset 整档扫一遍）；来问的键都是老面孔时不再读盘。
// 数据根没有字表＝全部记为查不到。事件循环上调用，头一回问到的键才付一次扫描。
func gmItemDisplayNames(want map[string]bool) map[string]string {
	root := gmItemNameRootOf()
	gmItemNameMu.Lock()
	defer gmItemNameMu.Unlock()
	if root != gmItemNameRoot { // 数据根换了（环境变量 / 测试缝）：缓存重来
		gmItemNameRoot = root
		gmItemNameKnown, gmItemNameMiss = map[string]string{}, map[string]bool{}
	}
	ask := map[string]bool{}
	for id := range want {
		if _, known := gmItemNameKnown[id]; known || gmItemNameMiss[id] {
			continue
		}
		ask[id] = true
	}
	if len(ask) > 0 {
		found := map[string]string{}
		if root != "" {
			found = botIDresSubset(filepath.Join(root, "text", "chineses", "stringname.idres"), ask)
		}
		for id := range ask {
			if name := found[id]; name != "" {
				gmItemNameKnown[id] = name
			} else {
				gmItemNameMiss[id] = true
			}
		}
	}
	out := make(map[string]string, len(want))
	for id := range want {
		if name, ok := gmItemNameKnown[id]; ok {
			out[id] = name
		}
	}
	return out
}

// gmItemNameRootOf 带显示名字表的数据根（候选序同 skillDataRoots：显式数据根
// → 仓内 testdata）；都没有回空串。
func gmItemNameRootOf() string {
	for _, root := range skillDataRoots() {
		if st, err := res.Stat(filepath.Join(root, "text", "chineses", "stringname.idres")); err == nil && !st.IsDir() {
			return root
		}
	}
	return ""
}

// resetGMItemNames 清显示名字表缓存（测试缝）。
func resetGMItemNames() {
	gmItemNameMu.Lock()
	gmItemNameRoot, gmItemNameKnown, gmItemNameMiss = "", map[string]string{}, map[string]bool{}
	gmItemNameMu.Unlock()
}

// gmBagItemName 回执里的件名：口径同 gm items 检索表（gmItemDisplayName——内联中文名
// 优先、码名查字表），字表那一份只取这一个键（gmItemDisplayNames，进程级缓存）。整份
// 清单在 gmBagRows 里成批查，不走这里。目录缺席（nil）/ 目录外回空串（Lookup 自己判 nil）。
func gmBagItemName(catalog *itemdata.Catalog, configID string) string {
	entry, _ := catalog.Lookup(configID)
	names := map[string]string{}
	if found := gmItemDisplayNames(map[string]bool{strings.ToLower(configID): true})[strings.ToLower(configID)]; found != "" {
		names[configID] = found
	}
	return gmItemDisplayName(entry, names)
}

// gmBagRows 目标背包的全部行：四个分类页各按「背包行（格升序）→ 扩容包（扩展
// 格升序）」。事件循环上调用（或测试直调）。
func (s *Server) gmBagRows(st *rolestate.RoleState) []gmBagRow {
	catalog := s.itemCatalogOf()
	now := time.Now().Unix()
	rows := make([]gmBagRow, 0, len(st.BagItems)+len(st.BagAnchors))
	var unnamed []int         // 内联名不是中文、要查字表的行下标
	want := map[string]bool{} // 它们的 configID（小写）
	add := func(row gmBagRow) {
		rows = append(rows, row)
		if !gmItemNameIsCJK(row.name) {
			want[strings.ToLower(row.configID)] = true
			unnamed = append(unnamed, len(rows)-1)
		}
	}
	for page := 1; page <= 4; page++ {
		items := make([]rolestate.BagItem, 0, 8)
		for _, item := range st.BagItems {
			if item.ViewID == page {
				items = append(items, item)
			}
		}
		sort.Slice(items, func(i, j int) bool { return items[i].Slot < items[j].Slot })
		for _, item := range items {
			inline, _ := catalog.Lookup(item.ConfigID)
			row := gmBagRow{
				view: int(entergen.BagViewOf(page)), slot: item.Slot, configID: item.ConfigID,
				name: inline.Name, amount: item.Amount, maxAmount: item.MaxAmount,
				bind: item.Bind, colorLevel: item.ColorLevel, uid: item.UID, seq: item.Seq,
			}
			if def, ok := catalog.Definition(item.ConfigID); ok { // 不可丢弃：客户端丢弃闸门查的同一位
				if logic, has := def.Logic(); has && logic.CantDelete > 0 {
					row.flags = "D"
				}
			}
			if page == 2 { // 行帧只给装备页的那几位（品质 / 部位 / 等级 / 耐久）：按行帧口径给
				row.equipType, row.colorLevel, row.level, row.hardiness, row.maxHardiness = entergen.BagEquipRowValues(item)
			}
			add(row)
		}
		anchors := make([]rolestate.BagAnchor, 0, 2)
		for _, anchor := range st.BagAnchors {
			if anchor.Page == page {
				anchors = append(anchors, anchor)
			}
		}
		sort.Slice(anchors, func(i, j int) bool { return anchors[i].Slot < anchors[j].Slot })
		for _, anchor := range anchors {
			inline, _ := catalog.Lookup(anchor.ConfigID)
			add(gmBagRow{
				view: int(entergen.BagExtViewOf(page)), slot: anchor.Slot, configID: anchor.ConfigID,
				name: inline.Name, amount: 1, maxAmount: 1,
				bind: anchor.Bind, colorLevel: anchor.ColorLevel, level: anchor.Level,
				hardiness: anchor.Hardness(now), maxHardiness: anchor.MaxHardiness,
				remainSec: anchor.RemainSeconds(now), flags: "A", uid: anchor.UID,
			})
		}
	}
	if len(want) > 0 { // 成批查一次字表（同一件堆叠多行 / 多行同模板只算一个键）
		names := gmItemDisplayNames(want)
		for _, i := range unnamed {
			if name := names[strings.ToLower(rows[i].configID)]; name != "" {
				rows[i].name = name
			}
		}
	}
	return rows
}

// gmBagCommand echo `gm bag`（gmcmd.go 的 case "bag"；目标已解析、在事件循环上）。
func (s *Server) gmBagCommand(nc net.Conn, pl *Player, who string, fields []string) {
	if len(fields) == 2 {
		rows := s.gmBagRows(&pl.roleState)
		var per [4]int
		anchors := 0
		for _, row := range rows {
			if strings.Contains(row.flags, "A") {
				anchors++
				continue
			}
			if page := bagViewIDOfWire(int32(row.view)); page >= 1 && page <= 4 {
				per[page-1]++
			}
		}
		for _, row := range rows {
			fmt.Fprintf(nc, ">%s\r", row.line())
		}
		fmt.Fprintf(nc, ">gm bag %s: 物品 %d 行（道具 %d 装备 %d 材料 %d 任务 %d）扩容包 %d\r",
			who, per[0]+per[1]+per[2]+per[3], per[0], per[1], per[2], per[3], anchors)
		return
	}
	if fields[2] != "del" {
		fmt.Fprint(nc, gmBagUsage)
		return
	}
	view, slot, count, ok := parseGMBagDel(fields)
	if !ok {
		fmt.Fprint(nc, gmBagUsage)
		return
	}
	if page := entergen.BagExtPageOf(uint16(view)); page != 0 {
		s.gmBagDeleteAnchor(nc, pl, who, page, slot)
		return
	}
	page := bagViewIDOfWire(int32(view))
	if page == 0 {
		fmt.Fprint(nc, ">gm bag: 视图号不对——背包行在 2 道具 / 121 装备 / 123 材料 / 125 任务，扩容包在 3 / 122 / 124 / 126\r")
		return
	}
	st := &pl.roleState
	index := bagRowIndex(st, page, slot)
	if index < 0 {
		fmt.Fprintf(nc, ">gm bag: 视图 %d 格 %d 没有物品\r", view, slot)
		return
	}
	item := st.BagItems[index]
	amount := max(item.Amount, 1) // 老行的 0 件当 1 件：整组删就是删行
	if count == 0 {
		count = amount
	}
	if count < 1 || count > amount {
		fmt.Fprintf(nc, ">gm bag: %s 有 %d 件，数量须在 1–%d（不带数量＝整组）\r", item.ConfigID, amount, amount)
		return
	}
	s.trace("gm bag: %s 删 %s ×%d view=%d slot=%d", who, item.ConfigID, count, view, slot)
	s.sendFrames(pl, s.consumeItemCountFrame(pl, index, int32(view), int32(slot), count))
	s.sendRoleSave(pl)
	label := gmBagLabel(item.ConfigID, gmBagItemName(s.itemCatalogOf(), item.ConfigID))
	if left := amount - count; left > 0 {
		fmt.Fprintf(nc, ">gm bag %s: 已删 %s ×%d，剩 %d（视图 %d 格 %d）\r", who, label, count, left, view, slot)
	} else {
		fmt.Fprintf(nc, ">gm bag %s: 已删 %s ×%d（视图 %d 格 %d）\r", who, label, count, view, slot)
	}
}

// parseGMBagDel `del <view> <slot> [count]`：三个数都要是整数，视图号落在
// 线缆视图的取值范围（转 uint16 不回绕）。格与数量不在这里夹——由「有没有
// 东西」「有几件」按实际状态答。
func parseGMBagDel(fields []string) (view, slot, count int, ok bool) {
	if len(fields) < 5 || len(fields) > 6 {
		return 0, 0, 0, false
	}
	nums := make([]int, 0, 3)
	for _, text := range fields[3:] {
		n, err := strconv.Atoi(text)
		if err != nil {
			return 0, 0, 0, false
		}
		nums = append(nums, n)
	}
	if nums[0] < 0 || nums[0] > 65535 {
		return 0, 0, 0, false
	}
	if len(nums) == 3 {
		return nums[0], nums[1], nums[2], true
	}
	return nums[0], nums[1], 0, true
}

// gmBagDeleteAnchor 删扩展页上的一个扩容包（gm bag del 打到 3 / 122 / 124 / 126
// 上）：它扩出的格里必须没有物品。帧与客户端过期自删同一条（扩展页该格 0x19）。
func (s *Server) gmBagDeleteAnchor(nc net.Conn, pl *Player, who string, page, slot int) {
	st := &pl.roleState
	index := -1
	for i := range st.BagAnchors {
		if st.BagAnchors[i].Page == page && st.BagAnchors[i].Slot == slot {
			index = i
			break
		}
	}
	view := int(entergen.BagExtViewOf(page))
	if index < 0 {
		fmt.Fprintf(nc, ">gm bag: 视图 %d 格 %d 没有扩容包\r", view, slot)
		return
	}
	anchor := st.BagAnchors[index]
	catalog := s.itemCatalogOf()
	anchorLabel := gmBagLabel(anchor.ConfigID, gmBagItemName(catalog, anchor.ConfigID))
	for _, item := range st.BagItems {
		if item.ViewID == page && anchor.Covers(item.Slot) {
			fmt.Fprintf(nc, ">gm bag: 扩容包 %s 扩出的格子 %d–%d 里还有物品：%s（格 %d）——先删它\r",
				anchorLabel, anchor.BeginPos(), anchor.EndPos(),
				gmBagLabel(item.ConfigID, gmBagItemName(catalog, item.ConfigID)), item.Slot)
			return
		}
	}
	st.BagAnchors = append(st.BagAnchors[:index], st.BagAnchors[index+1:]...)
	s.scheduleAnchorTick(pl)
	s.sendFrames(pl, [][]byte{entergen.BagAnchorRemoveFrames(page, slot)})
	s.sendRoleSave(pl)
	s.trace("gm bag: %s 删扩容包 %s page=%d slot=%d boost=%d", who, anchor.ConfigID, page, slot, anchor.Boost)
	fmt.Fprintf(nc, ">gm bag %s: 已删扩容包 %s，收回 %d 格（视图 %d 格 %d）\r",
		who, anchorLabel, anchor.Boost, view, slot)
}
