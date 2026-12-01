package fssoloworld

// bagtoolbox.go 背包扩容包（script=Bag：优质物品包/玉匣子/材料包/任务包）
// 受理链。扩容＝扩展页锚点行（entergen/baganchor.go），不是「背包数字
// 变大」：
//
//   - 格数＝share/rule/newtoolbox.ini [BagCapacity] 按包行 **Level** 档
//     （0=2..8=18..11=24——desc 文案「扩展出18格」与 Level=8 同源，
//     desc_<id>_<Level> 键的档位后缀即此）；
//   - 扩哪页＝包行 ViewID（ITEMBAG ViewID=1 扩道具页、EQUIPBAG=2 装备页、
//     STUFF/TASK 同理——存放页与扩展页恒同页）；
//   - 有效期＝包行 ValidTime×ValidType（2=天、1=小时）。**无 ValidTime＝
//     永久包**（部署根 129 个 Bag 行里 100 多行如此：裁缝配方/商城的
//     ITEMBAG/EQUIPBAG_001~006 等；Expires=0）。限时同包叠加有效期（desc
//     「拖入到相同的包裹道具上可叠加」）；永久同包再吃无效果，不受理不消耗。
//     一律绝对到期计时——「按小时计时包裹下线时不计算有效期」未实现
//     （现表无 ValidType=1 的行）。
//   - 两条入口：msg31 右击使用（itemuse.go）与 msg30 拖入扩展格
//     （equip.go moveBagPackToExt——2433 标 not implemented 的缺口）。
//
// 未接余量：过期锚点仍占扩展格（让位/修理 repairaddbag.ini 都没做——过期
// 锚点登录不下发，玩家看不见它却占着位，再放新包会「扩展格已满」零应答，
// 怎么处置待裁决）；运行期到期整刷（登录滤除已过期锚点；到期当下仍在的
// 扩展格到下次进场收回）；扩展格内物品的存放受理（msg30 目标格>BaseCap
// 的移动仍按越界拒）。

import (
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/fskit"
	"github.com/lizhanyin/9yin-server-go/internal/itemdata"
	"github.com/lizhanyin/9yin-server-go/internal/mpq/res"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

var (
	bagToolboxMu    sync.Mutex
	bagToolboxTried string
	bagToolboxSlots map[int]int // [BagCapacity] 档位 → 格数
	bagToolboxCap   int         // 每页扩展格数（AddToolBoxCap，钳到扩展页容量）
)

// bagToolboxOf 扩容配置（进程级缓存，bookGateOf 同款模式）。
func bagToolboxOf() (map[int]int, int) {
	roots := skillDataRoots()
	key := strings.Join(roots, "\x00")
	bagToolboxMu.Lock()
	defer bagToolboxMu.Unlock()
	if key != bagToolboxTried {
		bagToolboxTried = key
		bagToolboxSlots, bagToolboxCap = nil, clampBagExtCap(2)
		for _, root := range roots {
			raw, err := res.ReadFile(filepath.Join(root, "share", "rule", "newtoolbox.ini"))
			if err != nil {
				continue
			}
			slots, extCap := parseBagToolbox(raw)
			if len(slots) > 0 {
				bagToolboxSlots, bagToolboxCap = slots, clampBagExtCap(extCap)
				break
			}
		}
	}
	return bagToolboxSlots, bagToolboxCap
}

// clampBagExtCap 扩展格数钳到扩展页容量（entergen 建扩展页 cap=2：配置若
// 更大，多出的锚点没有行位可放）。
func clampBagExtCap(extCap int) int {
	if extCap > entergen.BagExtSlotCapacity() {
		return entergen.BagExtSlotCapacity()
	}
	return extCap
}

// parseBagToolbox [Capacity] AddToolBoxCap + [BagCapacity] 档位表。
func parseBagToolbox(raw []byte) (map[int]int, int) {
	slots, extCap := map[int]int{}, 2
	_ = fskit.ParseItems(raw, func(sec, key, value string) error {
		switch sec {
		case "Capacity":
			if key == "AddToolBoxCap" {
				extCap = atoiPositive(value, 2)
			}
		case "BagCapacity":
			// 档位键 0..11（0 档＝2 格也有效）；值须为正，非数字键跳过。
			level, numeric := 0, key != ""
			for _, c := range key {
				if c < '0' || c > '9' {
					numeric = false
					break
				}
				level = level*10 + int(c-'0')
			}
			if boost := atoiPositive(value, 0); numeric && boost > 0 {
				slots[level] = boost
			}
		}
		return nil
	})
	return slots, extCap
}

func atoiPositive(value string, fallback int) int {
	n := 0
	for _, c := range strings.TrimSpace(value) {
		if c < '0' || c > '9' {
			return fallback
		}
		n = n*10 + int(c-'0')
	}
	if n <= 0 {
		return fallback
	}
	return n
}

// bagPackBoostOf 扩容包的格数（逻辑类 Bag 且 Level 档在 [BagCapacity] 表内；
// 非扩容包 0）。类判定走类树（itemclass.go），类树缺席按 script=Bag 回落。
func (s *Server) bagPackBoostOf(def *itemdata.Definition) int {
	if !classIsA(def.Script(), "Bag", func(script string) bool { return script == "Bag" }) {
		return 0
	}
	slots, _ := bagToolboxOf()
	return slots[def.Int("Level")]
}

// bagPackPageOf 扩容包扩哪页（包行 ViewID 1..4；0=无效）。
func bagPackPageOf(def *itemdata.Definition) int {
	if page := def.Int("ViewID"); page >= 1 && page <= 4 {
		return page
	}
	return 0
}

// bagPackValiditySeconds 包行有效期秒数（ValidTime×ValidType：1=小时、其余
// =天）；无 ValidTime＝永久包，返回 0。
func bagPackValiditySeconds(def *itemdata.Definition) int64 {
	value := int64(def.Int("ValidTime"))
	if value <= 0 {
		return 0
	}
	if def.Int("ValidType") == 1 {
		return value * 3600
	}
	return value * 86400
}

// bagAnchorIndex 同包锚点下标（页与 ConfigID 都同；无 -1）。
func bagAnchorIndex(anchors []rolestate.BagAnchor, page int, configID string) int {
	for i := range anchors {
		if anchors[i].Page == page && anchors[i].ConfigID == configID {
			return i
		}
	}
	return -1
}

// bagAnchorFeasible 扩容落锚可行性（效果预检用，防「受理后无效果＝扣件
// 白吃」）：配置在场，且同包可叠加有效期或有空扩展格。
func (s *Server) bagAnchorFeasible(pl *Player, def *itemdata.Definition, page int) bool {
	slots, extCap := bagToolboxOf()
	if len(slots) == 0 || page <= 0 {
		return false
	}
	taken := 0
	for _, anchor := range pl.roleState.BagAnchors {
		if anchor.Page != page {
			continue
		}
		if anchor.ConfigID == def.ID() {
			// 限时包叠加有效期；永久包已落锚＝再吃无效果。
			return bagPackValiditySeconds(def) > 0
		}
		taken++ // 过期锚点也算占位（让位/修理未接，见文件头）
	}
	return taken < extCap
}

// applyBagAnchor 落锚（msg31/拖入共用）：限时同包叠加有效期，否则占首个
// 空扩展格；满/页无效/无效果零帧。只改内存态并返回整刷帧——**不存档**，
// 调用方把扣件等状态改完后再统一 sendRoleSave（落锚先于扣件存档会把
// 包留在档里：重登后锚点与包并存）。调用方在事件循环上。
func (s *Server) applyBagAnchor(pl *Player, def *itemdata.Definition, page int) [][]byte {
	st := &pl.roleState
	slots, extCap := bagToolboxOf()
	if slots == nil {
		s.trace("bag toolbox: newtoolbox.ini 缺席 client=%d", pl.Conn1)
		return nil
	}
	boost := s.bagPackBoostOf(def)
	if boost <= 0 || page <= 0 {
		return nil
	}
	now := time.Now().Unix()
	validity := bagPackValiditySeconds(def)
	configID := def.ID()
	if index := bagAnchorIndex(st.BagAnchors, page, configID); index >= 0 {
		if validity <= 0 {
			return nil // 永久同包已落锚：无效果（预检已挡）
		}
		// 同包叠加有效期（已过期也续：从当前时刻起算）。
		base := st.BagAnchors[index].Expires
		if base < now {
			base = now
		}
		st.BagAnchors[index].Expires = base + validity
		s.trace("bag toolbox: %s 叠加有效期至 %d client=%d", configID, st.BagAnchors[index].Expires, pl.Conn1)
	} else {
		taken := map[int]bool{}
		for _, anchor := range st.BagAnchors {
			if anchor.Page == page {
				taken[anchor.Slot] = true
			}
		}
		free := 0
		for slot := 1; slot <= extCap; slot++ {
			if !taken[slot] {
				free = slot
				break
			}
		}
		if free == 0 {
			s.trace("bag toolbox: %s 扩展格已满（页 %d）client=%d", configID, page, pl.Conn1)
			return nil
		}
		// 永久包 Expires=0（不能写 now+0＝当下即过期，登录会被滤掉）。
		expires := int64(0)
		if validity > 0 {
			expires = now + validity
		}
		st.BagAnchors = append(st.BagAnchors, rolestate.BagAnchor{
			Page: page, Slot: free, ConfigID: configID, Boost: boost, Expires: expires,
		})
		s.trace("bag toolbox: %s 落锚 页%d 格%d +%d 格 至 %d client=%d",
			configID, page, free, boost, expires, pl.Conn1)
	}
	refresh, err := entergen.BagAnchorPageFrames(st.BagAnchors, page, now)
	if err != nil {
		s.trace("bag toolbox: 锚点帧编码失败: %v", err)
		return nil
	}
	return refresh
}

// moveBagPackToExt msg30 拖入扩展格（dstView∈{3,122,124,126}）：扩容包
// 落锚＋扣件（删行对）；非扩容包/页不符/无效果零应答（与背包页间移动的
// 拒收口径一致）。slot 报点不作锚位依据（首个空扩展格；同包叠加）。
func (s *Server) moveBagPackToExt(pl *Player, srcView, srcSlot, dstView, dstSlot int32) {
	st := &pl.roleState
	srcPage := bagViewIDOfWire(srcView)
	dstPage := entergen.BagExtPageOf(uint16(dstView))
	if srcPage == 0 || dstPage == 0 {
		s.trace("bag toolbox: 拖入扩展格视图异常 %d→%d client=%d", srcView, dstView, pl.Conn1)
		return
	}
	index := bagRowIndex(st, srcPage, int(srcSlot))
	if index < 0 {
		s.trace("bag toolbox: 背包 %d.%d 无件 client=%d", srcPage, srcSlot, pl.Conn1)
		return
	}
	item := st.BagItems[index]
	def, ok := s.itemCatalogOf().Definition(item.ConfigID)
	if !ok || s.bagPackBoostOf(def) <= 0 {
		s.trace("bag toolbox: %s 非扩容包，扩展格拒收 client=%d", item.ConfigID, pl.Conn1)
		return
	}
	if page := bagPackPageOf(def); page != dstPage {
		s.trace("bag toolbox: %s 应扩页 %d，拖入页 %d 拒收 client=%d", item.ConfigID, page, dstPage, pl.Conn1)
		return
	}
	if !s.bagAnchorFeasible(pl, def, dstPage) {
		s.trace("bag toolbox: %s 无效果（永久同包已落锚/扩展格已满），拖入拒收 client=%d", item.ConfigID, pl.Conn1)
		return
	}
	refresh := s.applyBagAnchor(pl, def, dstPage)
	if len(refresh) == 0 {
		return
	}
	s.sendFrames(pl, s.consumeItemFrame(pl, index, srcView, srcSlot)) // 堆叠/删行对与 msg31 同一条扣件路径
	s.sendFrames(pl, refresh)
	s.sendRoleSave(pl) // 扣件之后：档里锚点在、包不在
	s.trace("bag toolbox: 拖入 %s → 扩展页 %d client=%d", item.ConfigID, dstPage, pl.Conn1)
}
