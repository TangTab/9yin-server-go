package fssoloworld

// treasure_test.go 异宝宿主端到端：入包烙印、688 火浣台操作（锁定 / 洗炼 / 重制 /
// 精炼 / 副套路）的帧序与状态、碎银与火浣台消耗、存档 JSON 往返。合成数据树，
// 不依赖真实客户端资源。

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
	"github.com/lizhanyin/9yin-server-go/internal/treasure"
)

// writeTreasureHostTree 合成数据根（randomequiprule 七表 + proppack / skillpack +
// equipment）。精炼 64 档：QLV 74 / Step 1 / ReqLevel 70 / 火浣台 2。副套路定价：
// 稀有度 ≤2 → costID 1（槽 1 开通 10 个），>2 → costID 2。
func writeTreasureHostTree(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	files := map[string]string{
		"share/item/equipment.ini": "[treasure_abc]\nEquipType=Treasure\nItemType=146\nLevel=64\nTersureType=4\n" +
			"[treasure_31111]\nEquipType=Treasure\nItemType=146\nLevel=64\nTersureType=4\n" +
			"[gn_Procon_001]\nEquipType=\nItemType=0\n",
		"share/rule/randomequiprule/propstore.ini": "[0]\nPropName=MaxHPAdd\n[4]\nPropName=MaxParryAdd\n[14]\nPropName=PhyVaProbAdd\n",
		"share/rule/randomequiprule/skillstore.ini": "" +
			"[0]\nSubSkill=CS_a_01,PhyDamageAdd\nTaoLu=CS_a\nLimitListNo=10101\n" +
			"[1]\nSubSkill=CS_a_02,PhyDamageAdd\nTaoLu=CS_a\nLimitListNo=10101\n" +
			"[2]\nSubSkill=CS_a_03,PhyDamageAdd\nTaoLu=CS_a\nLimitListNo=10101\n" +
			"[3]\nSubSkill=CS_b_01,PhyDamageAdd\nTaoLu=CS_b\nLimitListNo=10101\n" +
			"[4]\nSubSkill=CS_b_02,PhyDamageAdd\nTaoLu=CS_b\nLimitListNo=10101\n",
		"share/rule/randomequiprule/limitelist.ini":       "[10101]\nr=10,20\nr=11,21\nr=12,22\n",
		"share/rule/randomequiprule/hhttreasuretaolu.ini": "[taolu]\nCS_a=2264\nCS_b=2265\n[taolu_quality]\n1=CS_a,CS_b\n[special_cost]\n2264=5\n[normal_cost]\n1=3\n",
		"share/rule/randomequiprule/tersureaddtaolu.ini": "" +
			"[base_info]\nopen_cost_num=-1,2,1;2,99,2\nset_cost_num=-1,2,1;2,99,2\nsecond_taolu_counts=4\n" +
			"grand_prop_list=0,4;14,4\ngrand_prop_ex_list=14;0\n[special_cost_list]\nr1=CS_b\n" +
			"[cost_id]\n1=1,10;2,3;3,2;4,5\n2=1,30;2,9;3,6;4,15\n",
		"share/rule/randomequiprule/sdupgradetersure.ini":       "[64]\nReqLevel=70\nQLV=74\nStep=1\nStuffNum=2\n",
		"share/rule/randomequiprule/skillrefreshstorehhtmp.ini": "[Other]\nr=2264\nr=2265\n",
		"share/rule/randomequiprule/skillrefreshstorehhtjh.ini": "[Other]\nr=2265\n",
		"share/modifypack/proppack.ini": "" +
			"[1512]\nr=,MaxHPAdd,120,0\n[1513]\nr=,MaxHPAdd,130,0\n[19763]\nr=,PhyVaProbAdd,1,0,0\n[19764]\nr=,PhyVaProbAdd,2,0,0\n",
		"share/modifypack/skillpack.ini": "[5001]\nPackCategory=5\nr=CS_a_01,PhyDamageMul,0.1,0\n[5003]\nPackCategory=5\nr=CS_b_01,PhyDamageMul,0.1,0\n",
	}
	for rel, content := range files {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func treasureFixture(t *testing.T) (*Server, *Player) {
	t.Helper()
	t.Setenv("NINEYIN_DATA_ROOT", writeTreasureHostTree(t))
	resetEquipCatalog()
	resetTreasureTables()
	t.Cleanup(func() { resetEquipCatalog(); resetTreasureTables() })
	s := newNpcTestServer(t)
	pl := s.players.AddPlayer(9, 0, "")
	pl.State, pl.haveRoleState = PlOnline, true
	pl.posSaveAt = time.Now().Add(time.Hour)
	return s, pl
}

// captureTreasureFrames 捕获一次调用的全部下行帧。
func captureTreasureFrames(t *testing.T, pl *Player, run func()) [][]byte {
	t.Helper()
	var sink [][]byte
	prev := pl.outSink
	pl.outSink = &sink
	run()
	pl.outSink = prev
	return sink
}

func tersureMsg(sub, view, index int32, args ...int32) entergen.CustomInbound {
	values := []entergen.CustomInboundValue{{Type: 2, Int32: 688}, {Type: 2, Int32: sub}, {Type: 2, Int32: view}, {Type: 2, Int32: index}}
	for _, a := range args {
		values = append(values, entergen.CustomInboundValue{Type: 2, Int32: a})
	}
	return entergen.CustomInbound{Values: values}
}

// customInts 0x1E 数值路由帧的 int 值序列（首值＝消息号）。
func customInts(frame []byte) []int32 {
	if len(frame) < 3 || frame[0] != 0x1E {
		return nil
	}
	n := int(binary.LittleEndian.Uint16(frame[1:]))
	out := make([]int32, 0, n)
	off := 3
	for i := 0; i < n && off < len(frame); i++ {
		switch frame[off] {
		case 2:
			if off+5 > len(frame) {
				return out
			}
			out = append(out, int32(binary.LittleEndian.Uint32(frame[off+1:])))
			off += 5
		case 3, 5, 8:
			off += 9
		case 4:
			off += 5
		case 6:
			off += 5 + int(binary.LittleEndian.Uint32(frame[off+1:]))
		default:
			return out
		}
	}
	return out
}

func findCustom(frames [][]byte, messageID int32) ([]int32, bool) {
	for _, f := range frames {
		if vals := customInts(f); len(vals) > 0 && vals[0] == messageID {
			return vals, true
		}
	}
	return nil, false
}

func frameIndexOf(frames [][]byte, op byte) int {
	for i, f := range frames {
		if len(f) > 0 && f[0] == op {
			return i
		}
	}
	return -1
}

// pingIndexOf 物品对象属性通知（0x10 且 isViewObject=1、obj/own 寻址匹配）的下标。
func pingIndexOf(frames [][]byte, obj, own uint32) int {
	for i, f := range frames {
		if len(f) >= 12 && f[0] == 0x10 && f[1] == 1 && binary.LittleEndian.Uint32(f[2:]) == obj && binary.LittleEndian.Uint32(f[6:]) == own {
			return i
		}
	}
	return -1
}

// treasureInBag 背包装备页（wire 121）slot 1 放一件已掷词条的宝物。
func treasureInBag(s *Server, pl *Player, configID string) {
	tables := s.treasureTables()
	traits := s.itemTraitsOf(configID)
	tables.Apply(configID, &traits)
	pl.roleState.BagItems = append(pl.roleState.BagItems, rolestate.BagItem{
		Slot: 1, ConfigID: configID, ItemType: treasure.ItemTypeTreasure, EquipType: "Treasure", ViewID: 2, Seq: 1, UID: "u1",
		ItemTraits: traits,
	})
}

func TestGrantTreasureStampsRows(t *testing.T) {
	s, pl := treasureFixture(t)
	item, push, err := s.grantBagItemTraits(pl, "treasure_abc", 1, 2, rolestate.ItemTraits{}, func(item *rolestate.BagItem) {
		item.ItemType, item.EquipType = treasure.ItemTypeTreasure, "Treasure"
	})
	if err != nil {
		t.Fatal(err)
	}
	if item.Treasure == nil || len(item.Treasure.RandomProps) != treasure.AffixCount || len(item.Treasure.RandomSkills) < 3 {
		t.Fatalf("入包未烙印权威行: %+v", item.Treasure)
	}
	// 战斗轨 Props ＝ 每条有同值包的显示行映射到的包（合成树只有两族有包，随机
	// 可能一个都没掷到——按不变式比对，并多发几件确保覆盖到有包的情形）。
	sawPacks := false
	for n := 0; n < 30; n++ {
		it, _, err := s.grantBagItemTraits(pl, "treasure_abc", 1, 2, rolestate.ItemTraits{}, func(item *rolestate.BagItem) {
			item.ItemType, item.EquipType = treasure.ItemTypeTreasure, "Treasure"
		})
		if err != nil {
			t.Fatal(err)
		}
		var want []string
		for _, p := range it.Treasure.RandomProps {
			if id := s.treasureTables().PropPackOf(p.ID, p.Value); id != "" {
				want = append(want, id)
			}
		}
		if len(it.Props) != len(want) {
			t.Fatalf("战斗轨 Props = %v, want %v", it.Props, want)
		}
		if len(want) > 0 {
			sawPacks = true
		}
	}
	if !sawPacks {
		t.Fatal("30 件里没有一件掷到有战斗包的词条族")
	}
	randomProp := clientdata.MustRecordIndexByName("RandomPropRec")
	randomSkill := clientdata.MustRecordIndexByName("RandomSkillRec")
	modify := clientdata.MustRecordIndexByName("PropModifyPackRec")
	sawProp, sawSkill := false, false
	for _, f := range push {
		if f[0] != 0x11 {
			continue
		}
		switch binary.LittleEndian.Uint16(f[10:12]) {
		case randomProp:
			sawProp = true
		case randomSkill:
			sawSkill = true
		case modify:
			t.Fatal("宝物入包不该发 PropModifyPackRec")
		}
	}
	if !sawProp || !sawSkill {
		t.Fatalf("入包帧应带 RandomPropRec/RandomSkillRec: %v %v", sawProp, sawSkill)
	}
	// 非宝物不烙。
	plain, _, err := s.grantBagItemTraits(pl, "gn_Procon_001", 1, 1, rolestate.ItemTraits{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if plain.Treasure != nil {
		t.Fatal("非宝物不该有 Treasure 态")
	}
}

func TestTersureMaxValuesLockAndRecast(t *testing.T) {
	s, pl := treasureFixture(t)
	treasureInBag(s, pl, "treasure_abc")
	st := &pl.roleState.BagItems[0]
	ts := st.Treasure
	before := append([]rolestate.TreasureProp(nil), ts.RandomProps...)

	// sub 2：514，每条属性行 + 每条主套路招式行一个值。
	frames := captureTreasureFrames(t, pl, func() { s.handleTersureCustom(pl, tersureMsg(treasure.SubGetMaxValue, 121, 1)) })
	vals, ok := findCustom(frames, customShowTersureMaxVal)
	if !ok || len(vals) != 1+len(ts.RandomProps)+len(ts.RandomSkills) {
		t.Fatalf("514 应答错: %v %v", vals, ok)
	}

	// sub 6：锁第 0 行 → 0x13 col2=1 → 515 sub 4。
	frames = captureTreasureFrames(t, pl, func() { s.handleTersureCustom(pl, tersureMsg(treasure.SubPropLock, 121, 1, 0)) })
	if ts.RandomProps[0].Lock != 1 {
		t.Fatal("锁定未写入权威行")
	}
	grid := frameIndexOf(frames, 0x13)
	reply := frameIndexOf(frames, 0x1e)
	if grid < 0 || reply < 0 || grid > reply || frames[grid][1] != 1 || frames[grid][16] != 2 {
		t.Fatalf("锁定应先发 0x13(target=1, col2) 再回 515: %d 帧", len(frames))
	}
	if vals, _ := findCustom(frames, customShowTersureResult); len(vals) != 2 || vals[1] != 4 {
		t.Fatalf("锁定应答应 515 sub 4: %v", vals)
	}

	// sub 8：洗炼预览 → 清表 + 预览行 → 515 sub 2；权威行不动。
	frames = captureTreasureFrames(t, pl, func() { s.handleTersureCustom(pl, tersureMsg(treasure.SubLockRefresh, 121, 1)) })
	if len(ts.Temp) == 0 || frameIndexOf(frames, 0x14) != 0 {
		t.Fatalf("洗炼预览应先清表再补行: %d 帧 temp=%d", len(frames), len(ts.Temp))
	}
	if frameIndexOf(frames, 0x1e) < 0 {
		t.Fatal("洗炼预览应回 515")
	}
	if got := ts.RandomProps; got[0].ID != before[0].ID || got[0].Value != before[0].Value {
		t.Fatal("预览不该改权威行")
	}

	// sub 9：替换 → 0x19/0x18 重建 + 记录行 + 0x10 ping → 515 sub 7；前两条保留。
	frames = captureTreasureFrames(t, pl, func() { s.handleTersureCustom(pl, tersureMsg(treasure.SubSaveLockValue, 121, 1)) })
	ping, reply := frameIndexOf(frames, 0x10), frameIndexOf(frames, 0x1e)
	if ping < 0 || reply < 0 || ping > reply {
		t.Fatalf("替换应重建后补 ping 再回 515: ping=%d reply=%d", ping, reply)
	}
	if binary.LittleEndian.Uint32(frames[ping][2:]) != 121 || binary.LittleEndian.Uint32(frames[ping][6:]) != 1 {
		t.Fatalf("ping 寻址错: % x", frames[ping])
	}
	if frameIndexOf(frames, 0x19) < 0 || frameIndexOf(frames, 0x18) < 0 {
		t.Fatal("替换应重建视图（0x19 清槽 + 0x18 行）")
	}
	if vals, _ := findCustom(frames, customShowTersureResult); len(vals) != 2 || vals[1] != 7 {
		t.Fatalf("替换应答应 515 sub 7: %v", vals)
	}
	if ts.RandomProps[0].ID != before[0].ID || ts.RandomProps[0].Value != before[0].Value || ts.RandomProps[0].Lock != 1 {
		t.Fatalf("洗炼应保留前两条与锁定行: %v", ts.RandomProps)
	}
	if pl.treasure.reset != nil {
		t.Fatal("替换后预览应清")
	}
	// 没有待确认预览时 sub 9 静默。
	frames = captureTreasureFrames(t, pl, func() { s.handleTersureCustom(pl, tersureMsg(treasure.SubSaveLockValue, 121, 1)) })
	if len(frames) != 0 {
		t.Fatalf("无预览的替换不该发帧: %d", len(frames))
	}
}

func TestTersureValueResetCostsMoney(t *testing.T) {
	s, pl := treasureFixture(t)
	treasureInBag(s, pl, "treasure_abc")
	ts := pl.roleState.BagItems[0].Treasure
	// 碎银不足：不预览，提示 treasure_recast_failed。
	pl.roleState.Money = 10
	frames := captureTreasureFrames(t, pl, func() { s.handleTersureCustom(pl, tersureMsg(treasure.SubRefresh, 121, 1)) })
	if len(ts.Temp) != 0 || pl.roleState.Money != 10 {
		t.Fatalf("余额不足不该重制: temp=%d money=%d", len(ts.Temp), pl.roleState.Money)
	}
	if !bytes.Contains(bytes.Join(frames, nil), []byte("treasure_recast_failed")) {
		t.Fatalf("余额不足应提示: %d 帧", len(frames))
	}
	// 足够：扣 100、预览、515 sub 0；再确定 → 515 sub 1。
	pl.roleState.Money = 1000
	frames = captureTreasureFrames(t, pl, func() { s.handleTersureCustom(pl, tersureMsg(treasure.SubRefresh, 121, 1)) })
	if pl.roleState.Money != 1000-treasure.ValueResetCost || len(ts.Temp) == 0 {
		t.Fatalf("重制应扣 %d 碎银并写预览: money=%d temp=%d", treasure.ValueResetCost, pl.roleState.Money, len(ts.Temp))
	}
	if vals, _ := findCustom(frames, customShowTersureResult); len(vals) != 2 || vals[1] != 0 {
		t.Fatalf("重制应答应 515 sub 0: %v", vals)
	}
	props := append([]rolestate.TreasureProp(nil), ts.RandomProps...)
	frames = captureTreasureFrames(t, pl, func() { s.handleTersureCustom(pl, tersureMsg(treasure.SubSave, 121, 1)) })
	if vals, _ := findCustom(frames, customShowTersureResult); len(vals) != 2 || vals[1] != 1 {
		t.Fatalf("确定应答应 515 sub 1: %v", vals)
	}
	for i := range props {
		if ts.RandomProps[i].ID != props[i].ID {
			t.Fatalf("重制不该换族: %v → %v", props, ts.RandomProps)
		}
	}
}

func TestTersureUpgradeConsumesFireWash(t *testing.T) {
	s, pl := treasureFixture(t)
	// 先放火浣台再放宝物：追加行可能重分配切片，之后按下标取的指针才是活的。
	for i := 0; i < 2; i++ {
		if _, _, err := s.grantBagItem(pl, treasure.FireWashConfigID, 1, 1); err != nil {
			t.Fatal(err)
		}
	}
	treasureInBag(s, pl, "treasure_abc")
	// 扣件会删背包行使其后行前移：每次取指针都重新按 ConfigID 定位（与宿主 rebind 同理）。
	treasureTraits := func() *rolestate.ItemTraits {
		for i := range pl.roleState.BagItems {
			if pl.roleState.BagItems[i].ConfigID == "treasure_abc" {
				return &pl.roleState.BagItems[i].ItemTraits
			}
		}
		t.Fatal("宝物行不见了")
		return nil
	}
	traits := treasureTraits()
	ts := traits.Treasure
	// 实例未记等级 → 取装备目录 equipment.ini 的 Level=64。
	if got := s.treasureLevel(traits, "treasure_abc"); got != 64 {
		t.Fatalf("宝物等级应取装备目录 64, 得 %d", got)
	}
	count := func() int {
		n := 0
		for _, row := range pl.roleState.BagItems {
			if row.ConfigID == treasure.FireWashConfigID {
				n += row.Amount
			}
		}
		return n
	}
	// 火浣台不够：不动、提示 1843。
	frames := captureTreasureFrames(t, pl, func() { s.handleTersureCustom(pl, tersureMsg(treasure.SubUpgrade, 121, 2)) })
	_ = frames
	if count() != 2 {
		t.Fatalf("目标不是宝物时不该扣火浣台: %d", count())
	}
	// 足够：扣 2、写 QLV/Step/ReqLevel、516。
	frames = captureTreasureFrames(t, pl, func() { s.handleTersureCustom(pl, tersureMsg(treasure.SubUpgrade, 121, 1)) })
	if count() != 0 {
		t.Fatalf("精炼应扣 2 个火浣台，余 %d", count())
	}
	if traits = treasureTraits(); traits.Level != 74 || ts.TersureLevel != 1 || ts.TersureReqLevel != 70 {
		t.Fatalf("精炼后等级/进程档/限制错: %d %d %d", traits.Level, ts.TersureLevel, ts.TersureReqLevel)
	}
	if ping, reply := frameIndexOf(frames, 0x10), frameIndexOf(frames, 0x1e); ping < 0 || reply < 0 || ping > reply {
		t.Fatalf("精炼应重建 + ping 再回 516: %d 帧", len(frames))
	}
	if _, ok := findCustom(frames, customUpdateTersureUpg); !ok {
		t.Fatal("精炼应回 516")
	}
	// 已是最高档：再精炼拒绝。
	frames = captureTreasureFrames(t, pl, func() { s.handleTersureCustom(pl, tersureMsg(treasure.SubUpgrade, 121, 1)) })
	if !bytes.Contains(bytes.Join(frames, nil), []byte("treasure_recast_failed")) {
		t.Fatal("74 级无规则应提示失败")
	}
}

func TestTersureSecondTaoluLifecycleAndSave(t *testing.T) {
	s, pl := treasureFixture(t)
	treasureInBag(s, pl, "treasure_abc")
	ts := pl.roleState.BagItems[0].Treasure
	// 稀有度钉在 ≤2（开通槽 1 收 10 个的那一档）：掷出的词条里去掉凑得成三件套的 4 号——
	// 0＋4 或 14＋4 凑齐会升到 3 级、按 30 个收，余量断言就跟着掷点偶发（实测 137/20000）。
	props := ts.RandomProps[:0]
	for _, prop := range ts.RandomProps {
		if prop.ID != 4 {
			props = append(props, prop)
		}
	}
	ts.RandomProps = props
	if _, _, err := s.grantBagItem(pl, treasure.FireWashConfigID, 30, 1); err != nil {
		t.Fatal(err)
	}
	mainBefore := treasure.MainSkillRowCount(ts.RandomSkills)
	// 开通跳槽拒绝。
	frames := captureTreasureFrames(t, pl, func() { s.handleTersureCustom(pl, tersureMsg(treasure.SubAddTaolu, 121, 1, 1, 1, 2)) })
	if ts.SecondTaoLuCounts != 0 {
		t.Fatal("跳槽开通应拒绝")
	}
	// 开通槽 1：扣 10 → 736。
	frames = captureTreasureFrames(t, pl, func() { s.handleTersureCustom(pl, tersureMsg(treasure.SubAddTaolu, 121, 1, 1, 1, 1)) })
	if ts.SecondTaoLuCounts != 1 || ts.SecondTaoLuActive != 1 {
		t.Fatalf("开通槽 1 失败: %+v", ts)
	}
	if _, ok := findCustom(frames, customUpdateTersureTaolu); !ok {
		t.Fatal("开通应回 736")
	}
	fireWash := 0
	for _, row := range pl.roleState.BagItems {
		if row.ConfigID == treasure.FireWashConfigID {
			fireWash += row.Amount
		}
	}
	if fireWash != 20 {
		t.Fatalf("开通应扣 10 个火浣台，余 %d", fireWash)
	}
	// 指定古谱 CS_b 到槽 1：预览行带槽号 → 515 sub 15 arg 1。
	frames = captureTreasureFrames(t, pl, func() { s.handleTersureCustom(pl, tersureMsg(treasure.SubSetSecondTaolu, 121, 1, 2265, 1)) })
	slot, pending := treasure.SecondTaoluPending(ts.Temp)
	if slot != 1 || len(pending) != 2 {
		t.Fatalf("指定预览错: slot=%d rows=%d", slot, len(pending))
	}
	if vals, _ := findCustom(frames, customShowTersureResult); len(vals) != 3 || vals[1] != 15 || vals[2] != 1 {
		t.Fatalf("指定应答应 515 sub 15 arg 1: %v", vals)
	}
	// 替换：落库并激活 → 515 sub 15 arg 0。
	frames = captureTreasureFrames(t, pl, func() { s.handleTersureCustom(pl, tersureMsg(treasure.SubSaveSecond, 121, 1)) })
	if ts.SecondTaoLuActive != 1 || len(ts.RandomSkills) != int(mainBefore)+2 {
		t.Fatalf("替换后行集错: %v", ts.RandomSkills)
	}
	for _, row := range ts.RandomSkills[mainBefore:] {
		if row.TaoLuType != 1 {
			t.Fatalf("副套路行应标槽 1: %+v", row)
		}
	}
	if vals, _ := findCustom(frames, customShowTersureResult); len(vals) != 3 || vals[2] != 0 {
		t.Fatalf("替换应答应 515 sub 15 arg 0: %v", vals)
	}
	// 封存 / 还原 → 737。
	frames = captureTreasureFrames(t, pl, func() { s.handleTersureCustom(pl, tersureMsg(treasure.SubStoreSecond, 121, 1)) })
	if ts.SecondTaoLuDisabled != 1 {
		t.Fatal("封存未写入")
	}
	if _, ok := findCustom(frames, customRestoreTersureTaolu); !ok {
		t.Fatal("封存应回 737")
	}
	// 存档往返：权威行与养成态保留，预览行不落盘。
	data, err := json.Marshal(pl.roleState)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(data, []byte(`"type"`)) && bytes.Contains(data, []byte(`"revisePower"`)) {
		t.Fatal("预览行不该进存档")
	}
	back, err := rolestate.UnmarshalRoleState(string(data))
	if err != nil {
		t.Fatal(err)
	}
	got := back.BagItems[0].Treasure
	if got == nil || len(got.RandomSkills) != len(ts.RandomSkills) || got.SecondTaoLuCounts != 1 ||
		got.SecondTaoLuActive != 1 || got.SecondTaoLuDisabled != 1 || len(got.Temp) != 0 {
		t.Fatalf("存档往返丢态: %+v", got)
	}
	// 战斗轨随 ItemTraits 往返；实例等级也在（参考仓快照漏存 Level 的缺陷）。
	if len(back.BagItems[0].Skills) != len(pl.roleState.BagItems[0].Skills) || len(back.BagItems[0].Props) != len(pl.roleState.BagItems[0].Props) {
		t.Fatalf("战斗轨往返错: %v vs %v", back.BagItems[0].ItemTraits, pl.roleState.BagItems[0].ItemTraits)
	}
}

func TestTersureWornTreasureRebuildsDollView(t *testing.T) {
	s, pl := treasureFixture(t)
	treasureInBag(s, pl, "treasure_abc")
	item := pl.roleState.BagItems[0]
	pl.roleState.BagItems = nil
	item.Slot = 25
	pl.roleState.Equips = []rolestate.EquipItem{{Slot: 25, ConfigID: item.ConfigID, ItemType: item.ItemType, EquipType: "Treasure", Seq: 1, UID: "u1", ItemTraits: item.ItemTraits}}
	s.markPanelSynced(pl)
	ts := pl.roleState.Equips[0].Treasure
	pl.roleState.Equips[0].ItemTraits.Props = []string{"1512"}

	// 洗炼预览不重建；替换后重建纸娃娃视图（view 1 slot 25）+ ping + 面板 diff。
	s.handleTersureCustom(pl, tersureMsg(treasure.SubLockRefresh, 1, 25))
	frames := captureTreasureFrames(t, pl, func() { s.handleTersureCustom(pl, tersureMsg(treasure.SubSaveLockValue, 1, 25)) })
	ping := pingIndexOf(frames, 1, 25)
	if ping < 0 {
		t.Fatalf("穿戴件替换后应补 view1/slot25 的 ping: %d 帧", len(frames))
	}
	remove, add := frameIndexOf(frames, 0x19), frameIndexOf(frames, 0x18)
	if remove < 0 || add < 0 || remove > add || add > ping {
		t.Fatal("穿戴件应重建纸娃娃视图（0x19 清槽 + 0x18 行）再 ping")
	}
	if vals, _ := findCustom(frames, customShowTersureResult); len(vals) != 2 || vals[1] != 7 {
		t.Fatalf("替换应答应 515 sub 7: %v", vals)
	}
	_ = ts
}

func TestTersureUnknownTargetAndPlaceholders(t *testing.T) {
	s, pl := treasureFixture(t)
	// 不是宝物：提示失败。
	pl.roleState.BagItems = []rolestate.BagItem{{Slot: 1, ConfigID: "gn_Procon_001", ViewID: 1}}
	frames := captureTreasureFrames(t, pl, func() { s.handleTersureCustom(pl, tersureMsg(treasure.SubUpgrade, 2, 1)) })
	if !bytes.Contains(bytes.Join(frames, nil), []byte("treasure_recast_failed")) {
		t.Fatal("非宝物应提示失败")
	}
	// 占位应答。
	frames = captureTreasureFrames(t, pl, func() { s.handleTersureCustom(pl, tersureMsg(treasure.SubRepair, 121, 1)) })
	if vals, _ := findCustom(frames, customShowTersureResult); len(vals) != 2 || vals[1] != 14 {
		t.Fatalf("修复占位应 515 sub 14: %v", vals)
	}
	frames = captureTreasureFrames(t, pl, func() { s.handleTersureCustom(pl, tersureMsg(treasure.SubNorAddTaolu, 121, 1)) })
	if _, ok := findCustom(frames, customTersureNorAddTaolu); !ok {
		t.Fatal("普通副套路占位应 764")
	}
	// 放入/取出表单零应答；镜像页 176 寻址到装备背包。
	frames = captureTreasureFrames(t, pl, func() { s.handleTersureCustom(pl, tersureMsg(treasure.SubLock, 176, 1)) })
	if len(frames) != 0 {
		t.Fatalf("放入表单不该发帧: %d", len(frames))
	}
}

func TestTreasureLoginPrepareHeals(t *testing.T) {
	s, pl := treasureFixture(t)
	// 存量宝物：无权威行 → 重掷；战斗轨按规则表对齐。
	pl.roleState.BagItems = []rolestate.BagItem{{Slot: 1, ConfigID: "treasure_abc", ItemType: 146, EquipType: "Treasure", ViewID: 2, Seq: 1}}
	s.treasureLoginPrepare(pl)
	got := pl.roleState.BagItems[0].Treasure
	if got == nil || len(got.RandomProps) != treasure.AffixCount {
		t.Fatalf("登录自愈应重掷: %+v", got)
	}
	// 战斗轨按权威行对齐（合成树只有两族有包，单次可能掷不到：按不变式比对）。
	var want []string
	for _, p := range got.RandomProps {
		if id := s.treasureTables().PropPackOf(p.ID, p.Value); id != "" {
			want = append(want, id)
		}
	}
	if len(pl.roleState.BagItems[0].Props) != len(want) {
		t.Fatalf("战斗轨 Props = %v, want %v", pl.roleState.BagItems[0].Props, want)
	}
	// 再跑一次不重掷。
	props := append([]rolestate.TreasureProp(nil), got.RandomProps...)
	s.treasureLoginPrepare(pl)
	if props[0].ID != got.RandomProps[0].ID || props[2].ID != got.RandomProps[2].ID || props[1].Value != got.RandomProps[1].Value {
		t.Fatal("合法行不该重掷")
	}
	_ = entergen.ViewRemoveFrame
}
