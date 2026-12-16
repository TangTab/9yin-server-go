package fssoloworld

// attire_test.go 梳妆阁图纸：目录与帧层取面、C2S 692 保存形象（帧序 / 校验 / 解绑 /
// 套装尾段）、C2S 61 显示档位、存档往返、登录与切图重入推 blend_collect_rec、穿脱带着
// 图纸走、GM。合成数据树（tool_item.ini 的 Tab_ 节 + itemartstatic）。

import (
	"bytes"
	"encoding/binary"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

const (
	attireClothModel = `obj\char\b_jianghu001\b_cloth001`
	attireHatModel   = `obj\char\b_FBjianghu003\b_FBhelmet003`
	attireGCloth     = `obj\char\g_jianghu002\g_cloth002`
)

// writeAttireTree 在宝物合成树（有 share/item/equipment.ini）上补梳妆阁的表：五张
// 图纸（男女衣 / 帽各一、一张外观包不在 itemartstatic 里的男鞋）、一张非图纸类型、
// 一张非 Tab_ 前缀的节；外观包四节。
func writeAttireTree(t *testing.T) string {
	t.Helper()
	root := writeTreasureHostTree(t)
	files := map[string]string{
		"share/item/tool_item.ini": strings.Join([]string{
			"[Tab_b_cloth0001]", "ItemType=602", "ArtPack=1401", "Name=布衣图纸（男）", "Photo=icon\\item\\tab_b_cloth0001", "",
			"[Tab_b_helmet0001]", "ItemType=601", "ArtPack=1304", "Name=大侠帽图纸（男）", "",
			"[Tab_g_cloth0001]", "ItemType=602", "ArtPack=1402", "Name=布衣图纸（女）", "",
			"[Tab_g_helmet0001]", "ItemType=601", "ArtPack=1305", "",
			"[Tab_b_shoes0001]", "ItemType=604", "ArtPack=9999", "",
			"[Tab_b_other]", "ItemType=999", "ArtPack=1401", "",
			"[tab_b_lower]", "ItemType=602", "ArtPack=1401", "",
			"[not_blueprint]", "ItemType=602", "ArtPack=1401", "",
		}, "\n"),
		"share/item/itemartstatic.ini": strings.Join([]string{
			"[1304]", "MaleModel=" + attireHatModel, "FemaleModel=obj\\char\\g_FBjianghu003\\g_FBhelmet003", "",
			"[1401]", "MaleModel=" + attireClothModel, "FemaleModel=obj\\char\\g_jianghu001\\g_cloth001", "",
			"[1402]", "MaleModel=obj\\char\\b_jianghu002\\b_cloth002", "FemaleModel=" + attireGCloth, "",
			"[1305]", "MaleModel=obj\\char\\b_helmet005", "FemaleModel=obj\\char\\g_helmet005", "",
		}, "\n"),
	}
	// 大侠帽（官服戴帽抓包那件：ItemType 140、ArtPack 1304）。
	files["share/item/equipment.ini"] = "[treasure_abc]\nEquipType=Treasure\nItemType=146\nLevel=64\nTersureType=4\n" +
		"[helmet_daxia_30301]\nEquipType=Hat\nItemType=140\nArtPack=1304\nLevel=31\n[gn_Procon_001]\nEquipType=\nItemType=0\n"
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

// attireFixture 男号，身上 衣（槽 3）/ 帽（槽 1）、背包装备页一件衣，各有 UID。
func attireFixture(t *testing.T) (*Server, *Player) {
	t.Helper()
	t.Setenv("NINEYIN_DATA_ROOT", writeAttireTree(t))
	resetEquipCatalog()
	resetAttireCatalog()
	t.Cleanup(func() { resetEquipCatalog(); resetAttireCatalog() })
	s := newNpcTestServer(t)
	pl := s.players.AddPlayer(9, 0, "")
	pl.State, pl.haveRoleState = PlOnline, true
	pl.posSaveAt = time.Now().Add(time.Hour)
	pl.roleState.Sex = 1
	pl.roleState.Equips = []rolestate.EquipItem{
		{Slot: 3, ConfigID: "cloth_b0001", EquipType: "Cloth", ItemType: 141, Seq: 101, UID: "u-cloth"},
		{Slot: 1, ConfigID: "helmet_daxia_30301", EquipType: "Hat", ItemType: 140, Seq: 102, UID: "u-hat"},
	}
	pl.roleState.BagItems = []rolestate.BagItem{
		{Slot: 5, ConfigID: "pants_b0001", EquipType: "Pants", ItemType: 1001, ViewID: 2, Seq: 103, UID: "u-pants", Amount: 1},
	}
	s.registerAttire()
	s.registerEquipPanel()
	// 记账的号只有收藏过的图纸绑得上：夹具是记账的号（建号打标），按 gm attire grantall 的
	// 口径把本性别图纸全收藏（收藏记账与存量号口径见 attireaccount_test.go / attirewear_test.go）。
	pl.roleState.AttireCollectStrict = true
	pl.roleState.AttireCollected = map[string]int32{}
	for _, id := range s.attireCatalogOf().IDsForSex(1) {
		pl.roleState.AttireCollected[id] = 1
	}
	return s, pl
}

// attireMsg [id, useType, "info"] 线形。
func attireMsg(id, useType int32, info string) entergen.CustomInbound {
	return entergen.CustomInbound{Values: []entergen.CustomInboundValue{
		{Type: 2, Int32: id}, {Type: 2, Int32: useType}, {Type: 6, Text: info},
	}}
}

// attireFramesOf 捕获一次调用的全部下行帧。
func attireFramesOf(t *testing.T, pl *Player, run func()) [][]byte {
	t.Helper()
	return captureTreasureFrames(t, pl, run)
}

// attireRecordRows 下行帧里 record=179（blend_collect_rec）的行数合计。
func attireRecordRows(frames [][]byte, record uint16) int {
	total := 0
	for _, f := range frames {
		if len(f) >= 16 && f[0] == 0x11 && binary.LittleEndian.Uint16(f[10:]) == record {
			total += int(binary.LittleEndian.Uint16(f[14:]))
		}
	}
	return total
}

// attireViewRows 0x18 行帧（view, idx）序。
func attireViewRows(frames [][]byte) [][2]uint16 {
	var out [][2]uint16
	for _, f := range frames {
		if len(f) >= 7 && f[0] == 0x18 {
			out = append(out, [2]uint16{binary.LittleEndian.Uint16(f[1:]), binary.LittleEndian.Uint16(f[3:])})
		}
	}
	return out
}

func TestAttireCatalogAndHooks(t *testing.T) {
	s, pl := attireFixture(t)
	catalog := s.attireCatalogOf()
	if catalog == nil {
		t.Fatal("图纸目录应可装载")
	}
	if catalog.Len() != 5 || catalog.Skipped() != 1 {
		t.Fatalf("图纸数=%d 跳过=%d, want 5/1（Tab_ 节里非图纸类型的计入跳过；前缀不符的节不进目录也不计数）", catalog.Len(), catalog.Skipped())
	}
	if _, ok := catalog.Get("Tab_b_other"); ok {
		t.Fatal("非图纸类型的 Tab_ 节不应入目录")
	}
	if ids := catalog.IDsForSex(1); strings.Join(ids, ",") != "Tab_b_cloth0001,Tab_b_helmet0001,Tab_b_shoes0001" {
		t.Fatalf("男图纸=%v", ids)
	}
	if ids := catalog.IDsForSex(2); strings.Join(ids, ",") != "Tab_g_cloth0001,Tab_g_helmet0001" {
		t.Fatalf("女图纸=%v", ids)
	}
	// 帧层取面已登记：整推按性别（OWN 取存档的收藏件数，这里一张没收藏 → 全 0）；行帧 /
	// 模型按图纸取外观包。
	frames, err := entergen.BlendCollectFramesFor(pl.entergenIdentity(), 1, nil)
	if err != nil || attireRecordRows(frames, 179) != 3 {
		t.Fatalf("男号 blend_collect_rec 行数异常：%v %v", err, frames)
	}
	if frames, err := entergen.BlendCollectFramesFor(pl.entergenIdentity(), 2, nil); err != nil || attireRecordRows(frames, 179) != 2 {
		t.Fatalf("女号 blend_collect_rec 行数异常：%v", err)
	}
	pl.roleState.Equips[0].Blend = "Tab_b_cloth0001"
	if got := entergen.EquipSlotModel(&pl.roleState, entergen.EquipSlotCloth); got != attireClothModel {
		t.Fatalf("图纸模型取面：%q", got)
	}
	// 没绑图纸的帽：装备自己的外观包（1304）。
	if got := entergen.EquipSlotModel(&pl.roleState, entergen.EquipSlotHat); got != attireHatModel {
		t.Fatalf("装备 ArtPack 模型：%q", got)
	}
	row, err := entergen.EquipRowFrame(pl.roleState.Equips[0])
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(row, []byte("Tab_b_cloth0001")) {
		t.Fatalf("纸娃娃行应带 ReplaceID：%x", row)
	}
	// 帽行（没绑图纸）带 ArtPack=1304（官方属性表 ArtPack 下标 + i32 值）。
	row, err = entergen.EquipRowFrame(pl.roleState.Equips[1])
	if err != nil {
		t.Fatal(err)
	}
	artPack, ok := clientdata.PlayerProperty("ArtPack")
	if !ok {
		t.Fatal("官方属性表无 ArtPack")
	}
	want := binary.LittleEndian.AppendUint16(nil, uint16(artPack.Index))
	want = binary.LittleEndian.AppendUint32(want, 1304)
	if !bytes.Contains(row, want) {
		t.Fatalf("帽行应带 ArtPack=1304：%x", row)
	}
}

func TestAttireEquipBlend692(t *testing.T) {
	s, pl := attireFixture(t)
	frames := attireFramesOf(t, pl, func() {
		s.handleAttireEquipBlend(pl, attireMsg(692, 0, "Tab_b_cloth0001,u-cloth,Tab_b_helmet0001,u-hat"))
	})
	st := &pl.roleState
	if st.Equips[0].Blend != "Tab_b_cloth0001" || st.Equips[1].Blend != "Tab_b_helmet0001" {
		t.Fatalf("绑定后: %+v %+v", st.Equips[0].ItemTraits, st.Equips[1].ItemTraits)
	}
	// 帧序：衣 0x19(1,3)+0x18 → 帽 0x19(1,1)+0x18 → 外观 0x10 → 377。
	rows := attireViewRows(frames)
	if len(rows) != 2 || rows[0] != [2]uint16{1, 3} || rows[1] != [2]uint16{1, 1} {
		t.Fatalf("纸娃娃行帧序=%v", rows)
	}
	var ops []byte
	for _, f := range frames {
		ops = append(ops, f[0])
	}
	if string(ops) != string([]byte{0x19, 0x18, 0x19, 0x18, 0x10, 0x1E}) {
		t.Fatalf("帧类型序=%x", ops)
	}
	// 行上的图纸来源：ReplaceID=图纸 ConfigID（窄串值）、ReplacePack=外观包节号（i32）。
	replaceID, _ := clientdata.PlayerProperty("ReplaceID")
	replacePack, _ := clientdata.PlayerProperty("ReplacePack")
	for i, want := range []struct {
		cfg string
		art int32
	}{{"Tab_b_cloth0001", 1401}, {"Tab_b_helmet0001", 1304}} {
		row := frames[i*2+1]
		needle := binary.LittleEndian.AppendUint16(nil, uint16(replaceID.Index))
		needle = binary.LittleEndian.AppendUint32(needle, uint32(len(want.cfg)+1))
		if !bytes.Contains(row, append(needle, want.cfg...)) {
			t.Fatalf("纸娃娃行 %d 应带 ReplaceID=%s：%x", i, want.cfg, row)
		}
		if !bytes.Contains(row, binary.LittleEndian.AppendUint32(binary.LittleEndian.AppendUint16(nil, uint16(replacePack.Index)), uint32(want.art))) {
			t.Fatalf("纸娃娃行 %d 应带 ReplacePack=%d：%x", i, want.art, row)
		}
	}
	appearance := frames[4]
	if !bytes.Contains(appearance, []byte(attireClothModel)) || !bytes.Contains(appearance, []byte(attireHatModel)) {
		t.Fatalf("外观 0x10 应带图纸衣模型与帽模型：%x", appearance)
	}
	if idx := frameIndexOfCustom(frames, 377); idx != 5 {
		t.Fatalf("377 文案帧位=%d", idx)
	}
	if vals := customInts(frames[5]); len(vals) < 4 || vals[0] != 377 || vals[1] != 0 || vals[2] != 0 || vals[3] != 0 || !bytes.Contains(frames[5], []byte("16596")) {
		t.Fatalf("377 值=%v", vals)
	}
	// 再发同样的：值没变 → 只回 377。
	frames = attireFramesOf(t, pl, func() {
		s.handleAttireEquipBlend(pl, attireMsg(692, 1, "Tab_b_cloth0001,u-cloth"))
	})
	if len(frames) != 1 || frameIndexOfCustom(frames, 377) != 0 {
		t.Fatalf("重复保存应只回 377：%x", frames)
	}
	// 背包件：行 EquipType 是真值时按它判部位——裤位件绑衣图纸拒；时装（ItemType 同为
	// 141、EquipType=FashionCoat）客户端列表滤掉、服务端同样拒；没有 EquipType 的旧档行
	// 按装备种类（141 → 衣）判。
	st.BagItems = append(st.BagItems,
		rolestate.BagItem{Slot: 6, ConfigID: "festival_cloth_b01", EquipType: "FashionCoat", ItemType: 141, ViewID: 2, Seq: 104, UID: "u-fashion", Amount: 1},
		rolestate.BagItem{Slot: 7, ConfigID: "cloth_b0002", ItemType: 141, ViewID: 2, Seq: 105, UID: "u-legacy", Amount: 1},
	)
	for _, info := range []string{"Tab_b_cloth0001,u-pants", "Tab_b_cloth0001,u-fashion", "Tab_b_helmet0001,u-legacy"} {
		frames = attireFramesOf(t, pl, func() { s.handleAttireEquipBlend(pl, attireMsg(692, 2, info)) })
		if len(frames) != 0 {
			t.Fatalf("info=%q 应拒：%x", info, frames)
		}
	}
	for i := range st.BagItems {
		if st.BagItems[i].Blend != "" {
			t.Fatalf("被拒后背包件 %s 不应带图纸：%q", st.BagItems[i].UID, st.BagItems[i].Blend)
		}
	}
	frames = attireFramesOf(t, pl, func() { s.handleAttireEquipBlend(pl, attireMsg(692, 2, "Tab_b_cloth0001,u-legacy")) })
	legacy := treasureRowOf(pl, "cloth_b0002")
	// 背包行推送三元组（0x19 预清 + 0x18 行 + 0x19 镜像页清位）+ 377；身上没变不刷外观。
	if legacy == nil || legacy.Blend != "Tab_b_cloth0001" || len(frames) != 4 ||
		frames[0][0] != 0x19 || frames[1][0] != 0x18 || frames[2][0] != 0x19 || frameIndexOfCustom(frames, 377) != 3 ||
		!bytes.Contains(frames[1], []byte("Tab_b_cloth0001")) {
		t.Fatalf("旧档行（无 EquipType）按种类应可绑并重推背包行：blend=%q frames=%x", legacy.Blend, frames)
	}
	if frameContains(frames, []byte(attireClothModel)) {
		t.Fatal("背包件绑定不应刷外观（身上没变）")
	}
}

func TestAttireEquipBlendValidation(t *testing.T) {
	s, pl := attireFixture(t)
	st := &pl.roleState
	// 性别不符 / uid 不存在 / 部位不符 / 未知图纸：都不动、不回帧。
	for _, info := range []string{
		"Tab_g_cloth0001,u-cloth",  // 女图纸
		"Tab_b_cloth0001,u-ghost",  // uid 不存在
		"Tab_b_helmet0001,u-cloth", // 帽图纸绑衣
		"Tab_b_missing,u-cloth",    // 未知图纸
		"Tab_b_shoes0001,u-cloth",  // 外观包不在 itemartstatic 里
		"",                         // 空
		"Tab_b_cloth0001",          // 落单的 cfg（没有 uid）
	} {
		frames := attireFramesOf(t, pl, func() { s.handleAttireEquipBlend(pl, attireMsg(692, 0, info)) })
		if len(frames) != 0 || st.Equips[0].Blend != "" {
			t.Fatalf("info=%q 应全拒：%x blend=%q", info, frames, st.Equips[0].Blend)
		}
	}
	// 一对有效 + 一对无效：有效的照绑，整单仍回 377。
	frames := attireFramesOf(t, pl, func() {
		s.handleAttireEquipBlend(pl, attireMsg(692, 0, "Tab_b_cloth0001,u-cloth,Tab_g_cloth0001,u-hat"))
	})
	if st.Equips[0].Blend != "Tab_b_cloth0001" || st.Equips[1].Blend != "" || frameIndexOfCustom(frames, 377) < 0 {
		t.Fatalf("部分受理异常：%q %q %x", st.Equips[0].Blend, st.Equips[1].Blend, frames)
	}
	// 解绑（空 cfg）：行重推（ReplaceID 没了）、外观回装备自己的模型、落档。
	frames = attireFramesOf(t, pl, func() { s.handleAttireEquipBlend(pl, attireMsg(692, 2, ",u-cloth")) })
	if st.Equips[0].Blend != "" {
		t.Fatalf("解绑后=%q", st.Equips[0].Blend)
	}
	if rows := attireViewRows(frames); len(rows) != 1 || rows[0] != [2]uint16{1, 3} {
		t.Fatalf("解绑应只重推衣行：%v", rows)
	}
	if frameContains(frames, []byte("Tab_b_cloth0001")) {
		t.Fatal("解绑后的行不应再带 ReplaceID")
	}
	if !bytes.Contains(frames[len(frames)-2], []byte("obj\\char\\b_jianghu001\\b_cloth001")) {
		t.Fatal("解绑后外观应回布衣自己的模型")
	}
	// 套装尾段（非精修）：尾段留痕不受理——配对照绑、回 377、不落槽（精修见 TestAttireSuitSave）。
	frames = attireFramesOf(t, pl, func() {
		s.handleAttireEquipBlend(pl, attireMsg(692, 2, "Tab_b_cloth0001,u-cloth;0;1"))
	})
	if st.Equips[0].Blend != "Tab_b_cloth0001" || frameIndexOfCustom(frames, 377) < 0 {
		t.Fatalf("套装尾段不应影响图纸对：%q %x", st.Equips[0].Blend, frames)
	}
	// use_type 3（select_jh_suit）：非精修不受理 → 不动件不回帧（精修见 TestAttireSelectSuit）。
	frames = attireFramesOf(t, pl, func() { s.handleAttireEquipBlend(pl, attireMsg(692, 3, "2")) })
	if st.Equips[1].Blend != "" || len(frames) != 0 {
		t.Fatalf("套装序号不应动件：%q %x", st.Equips[1].Blend, frames)
	}
	if pairs, tail := attireParsePairs("a,b,c,d,"); len(pairs) != 2 || pairs[1] != [2]string{"c", "d"} || tail != "" {
		t.Fatalf("尾逗号解析=%v %q", pairs, tail)
	}
}

// 61 切档（官服 大号 / 小号服装切换 抓包）：ShowEquipType 单值帧在前；身体部位只在与切档前
// 不同时才各发一帧模型单值帧（序帽 / 衣 / 裤 / 鞋，帧序明细见 displaymode_test
// TestDisplayModeSwitchFrames）。这一身没有任何装饰层，切档外观不变 → 只有 1 帧；同值 / 越界
// 零帧。
func TestShowEquipType61(t *testing.T) {
	s, pl := attireFixture(t)
	frames := attireFramesOf(t, pl, func() { s.handleShowEquipType(pl, attireMsg(61, 2, "")) })
	if pl.roleState.ShowEquipType != 2 || len(frames) != 1 || frames[0][0] != 0x10 {
		t.Fatalf("61 后档位=%d 帧=%x", pl.roleState.ShowEquipType, frames)
	}
	if props := cardFrameProps(t, frames[0]); len(props) != 1 || props["ShowEquipType"] != "2" {
		t.Fatalf("首帧应是 ShowEquipType 单值帧：%v", props)
	}
	if frames = attireFramesOf(t, pl, func() { s.handleShowEquipType(pl, attireMsg(61, 2, "")) }); len(frames) != 0 {
		t.Fatal("同值不应再发帧")
	}
	if frames = attireFramesOf(t, pl, func() { s.handleShowEquipType(pl, attireMsg(61, 7, "")) }); len(frames) != 0 || pl.roleState.ShowEquipType != 2 {
		t.Fatal("越界应忽略")
	}
	if frames = attireFramesOf(t, pl, func() { s.handleShowEquipType(pl, attireMsg(61, 0, "")) }); len(frames) != 1 || pl.roleState.ShowEquipType != 0 {
		t.Fatal("回 0 应发 ShowEquipType 单值帧（外观没变，不发部位帧）")
	}
}

func TestAttireStateRoundTrip(t *testing.T) {
	state := rolestate.RoleState{Sex: 1, ShowEquipType: 2}
	state.Equips = []rolestate.EquipItem{{Slot: 3, ConfigID: "cloth_b0001", EquipType: "Cloth", ItemType: 141, ItemTraits: rolestate.ItemTraits{Skin: "cloth_b0003", Blend: "Tab_b_cloth0001"}}}
	raw, err := rolestate.MarshalRoleState(state)
	if err != nil {
		t.Fatal(err)
	}
	back, err := rolestate.UnmarshalRoleState(raw)
	if err != nil {
		t.Fatal(err)
	}
	if back.ShowEquipType != 2 || back.Equips[0].Blend != "Tab_b_cloth0001" || back.Equips[0].Skin != "cloth_b0003" {
		t.Fatalf("往返后：%d %+v", back.ShowEquipType, back.Equips[0].ItemTraits)
	}
	if strings.Contains(raw, `"blend":`) && !strings.Contains(raw, `"blend":"Tab_b_cloth0001"`) {
		t.Fatal("Blend 键名应稳定（blend）")
	}
}

func TestAttireLoginAndReentryPush(t *testing.T) {
	s, pl := attireFixture(t)
	pl.roleState.AttireSuits[1] = "Tab_b_cloth0001,Tab_b_helmet0001"
	// 精修套装槽 blend_collect_suit 走挂载计划行族——登录的 0x0B 前段（PreReadyFrames）：
	// 恒四行（含空槽），存档的套装在第 1 行。
	pre, err := entergen.PreReadyFrames(s.enterContext(pl, false), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if got := attireRecordRows(pre, 180); got != 4 {
		t.Fatalf("登录前段 blend_collect_suit 行数=%d, want 4", got)
	}
	if rows := attireSuitRowsText(pre); len(rows) != 4 || rows[1] != "Tab_b_cloth0001,Tab_b_helmet0001" || rows[0] != "" || rows[3] != "" {
		t.Fatalf("登录前段 blend_collect_suit 各行=%q", rows)
	}
	// 图纸表 blend_collect_rec 在就绪段（ReadyFrames）。
	frames, err := entergen.ReadyFrames(s.enterContext(pl, false), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if got := attireRecordRows(frames, 179); got != 3 {
		t.Fatalf("登录就绪簇 blend_collect_rec 行数=%d, want 3（男号）", got)
	}
	if got := attireRecordRows(frames, 180); got != 0 {
		t.Fatalf("就绪段不含挂载计划行族，blend_collect_suit 行数=%d, want 0", got)
	}
	frames = attireFramesOf(t, pl, func() { s.reentryReady(pl, &sceneSwitchState{source: "attire-test"}) })
	if got := attireRecordRows(frames, 179); got != 3 {
		t.Fatalf("切图重入 blend_collect_rec 行数=%d, want 3", got)
	}
	if got := attireRecordRows(frames, 180); got != 4 {
		t.Fatalf("切图重入 blend_collect_suit 行数=%d, want 4", got)
	}
}

// attireSuitRowsText 一组帧里 blend_collect_suit 整推（0x11 rec 180）各行的串（按行序拼接）。
func attireSuitRowsText(frames [][]byte) []string {
	var out []string
	for _, f := range frames {
		if len(f) < 16 || f[0] != 0x11 || binary.LittleEndian.Uint16(f[10:]) != 180 {
			continue
		}
		rows, body := int(binary.LittleEndian.Uint16(f[14:])), f[16:]
		for i := 0; i < rows && len(body) >= 4; i++ {
			n := int(binary.LittleEndian.Uint32(body))
			if n < 1 || len(body) < n+3 {
				break
			}
			out = append(out, string(body[4:4+n-1]))
			body = body[4+n:]
		}
	}
	return out
}

// attireGrid 0x13 改格帧里的一格窄串。
type attireGrid struct {
	record, row uint16
	column      byte
	text        string
}

// attireGrids 一组帧里全部 0x13 改格帧的窄串格。
func attireGrids(frames [][]byte) []attireGrid {
	var out []attireGrid
	for _, f := range frames {
		if len(f) < 22 || f[0] != 0x13 {
			continue
		}
		n := int(binary.LittleEndian.Uint32(f[17:]))
		out = append(out, attireGrid{binary.LittleEndian.Uint16(f[10:]), binary.LittleEndian.Uint16(f[14:]), f[16], string(f[21 : 21+n-1])})
	}
	return out
}

// 精修套装路径——带 ";index;flag" 尾段的保存：送来的配对是全量形象（没配对到的可融合槽位
// 解绑），flag 1 另存进第 index 槽并推 blend_collect_suit 改格帧（排在 377 之后）；非精修
// 留痕（配对照绑、不落槽、不改格）；flag 0 / 槽号越界不落槽；解绑落槽＝清空该槽。
func TestAttireSuitSave(t *testing.T) {
	s, pl := attireFixture(t)
	st := &pl.roleState
	frames := attireFramesOf(t, pl, func() {
		s.handleAttireEquipBlend(pl, attireMsg(692, 2, "Tab_b_cloth0001,u-cloth,Tab_b_helmet0001,u-hat;0;1"))
	})
	if st.AttireSuits != [4]string{} || len(attireGrids(frames)) != 0 || st.Equips[0].Blend != "Tab_b_cloth0001" || st.Equips[1].Blend != "Tab_b_helmet0001" {
		t.Fatalf("非精修：配对照绑、不落槽、不改格：%+v %x", st.AttireSuits, frames)
	}
	st.Vip.End[rolestate.VipTypeJingXiu] = time.Now().Add(time.Hour).Unix()
	frames = attireFramesOf(t, pl, func() {
		s.handleAttireEquipBlend(pl, attireMsg(692, 2, "Tab_b_cloth0001,u-cloth;0;1"))
	})
	// 帽没配对到 → 解绑（行重推 + 外观）→ 377 → 改格帧。
	var ops []byte
	for _, f := range frames {
		ops = append(ops, f[0])
	}
	if string(ops) != string([]byte{0x19, 0x18, 0x10, 0x1E, 0x13}) {
		t.Fatalf("帧类型序=%x", ops)
	}
	if st.Equips[1].Blend != "" || st.AttireSuits[0] != "Tab_b_cloth0001" {
		t.Fatalf("精修：帽解绑、槽 0 落存：%q %+v", st.Equips[1].Blend, st.AttireSuits)
	}
	if grids := attireGrids(frames); len(grids) != 1 || grids[0] != (attireGrid{180, 0, 0, "Tab_b_cloth0001"}) {
		t.Fatalf("改格帧=%+v", grids)
	}
	// flag 0（下拉切换「应用」）：不落槽；值没变只回 377。
	frames = attireFramesOf(t, pl, func() {
		s.handleAttireEquipBlend(pl, attireMsg(692, 2, "Tab_b_cloth0001,u-cloth;2;0"))
	})
	if st.AttireSuits[2] != "" || len(frames) != 1 || frames[0][0] != 0x1E {
		t.Fatalf("flag 0 不落槽：%q %x", st.AttireSuits[2], frames)
	}
	// 槽号越界：不落槽，其余照常。
	frames = attireFramesOf(t, pl, func() {
		s.handleAttireEquipBlend(pl, attireMsg(692, 2, "Tab_b_cloth0001,u-cloth;4;1"))
	})
	if st.AttireSuits != [4]string{"Tab_b_cloth0001", "", "", ""} || len(attireGrids(frames)) != 0 {
		t.Fatalf("槽 4 越界不落槽：%+v %x", st.AttireSuits, frames)
	}
	// 解绑落槽＝清空该槽：衣行重推 + 外观 + 377 + 改格（空串）。
	frames = attireFramesOf(t, pl, func() {
		s.handleAttireEquipBlend(pl, attireMsg(692, 2, ",u-cloth;0;1"))
	})
	if st.AttireSuits[0] != "" || st.Equips[0].Blend != "" {
		t.Fatalf("清空槽 0：%q %q", st.AttireSuits[0], st.Equips[0].Blend)
	}
	if grids := attireGrids(frames); len(grids) != 1 || grids[0] != (attireGrid{180, 0, 0, ""}) {
		t.Fatalf("清空改格帧=%+v", grids)
	}
	// 尾段畸形（不是两段整数）：按普通保存处理，不落槽。
	frames = attireFramesOf(t, pl, func() {
		s.handleAttireEquipBlend(pl, attireMsg(692, 2, "Tab_b_cloth0001,u-cloth;x;1"))
	})
	if st.AttireSuits[0] != "" || len(attireGrids(frames)) != 0 || st.Equips[0].Blend != "Tab_b_cloth0001" {
		t.Fatalf("尾段畸形不落槽：%q %x", st.AttireSuits[0], frames)
	}
}

// 主界面套装栏选套装（use_type 3，info 只有槽号）：存档的套装套到身上——没配到的可融合槽位
// 解绑，件重推 + 外观整刷，不回 377、不改格；再选一次零帧；空槽 / 槽号畸形 / 非精修不动件。
func TestAttireSelectSuit(t *testing.T) {
	s, pl := attireFixture(t)
	st := &pl.roleState
	st.AttireSuits[2] = "Tab_b_helmet0001"
	frames := attireFramesOf(t, pl, func() { s.handleAttireEquipBlend(pl, attireMsg(692, 3, "2")) })
	if len(frames) != 0 || st.Equips[1].Blend != "" {
		t.Fatalf("非精修选套装不动件：%x %q", frames, st.Equips[1].Blend)
	}
	st.Vip.End[rolestate.VipTypeJingXiu] = time.Now().Add(time.Hour).Unix()
	s.handleAttireEquipBlend(pl, attireMsg(692, 2, "Tab_b_cloth0001,u-cloth"))
	frames = attireFramesOf(t, pl, func() { s.handleAttireEquipBlend(pl, attireMsg(692, 3, "2")) })
	if st.Equips[1].Blend != "Tab_b_helmet0001" || st.Equips[0].Blend != "" {
		t.Fatalf("选槽 2：帽绑上、衣解绑：%q %q", st.Equips[1].Blend, st.Equips[0].Blend)
	}
	if rows := attireViewRows(frames); len(rows) != 2 || rows[0] != [2]uint16{1, 1} || rows[1] != [2]uint16{1, 3} {
		t.Fatalf("帽行、衣行重推：%v", rows)
	}
	if frameIndexOfCustom(frames, 377) >= 0 || len(attireGrids(frames)) != 0 || !frameContains(frames, []byte(attireHatModel)) {
		t.Fatalf("选套装不回 377、不改格、刷外观：%x", frames)
	}
	if frames = attireFramesOf(t, pl, func() { s.handleAttireEquipBlend(pl, attireMsg(692, 3, "2")) }); len(frames) != 0 {
		t.Fatalf("再选同一套装值没变应零帧：%x", frames)
	}
	for _, text := range []string{"0", "4", "-1", "x"} {
		if frames = attireFramesOf(t, pl, func() { s.handleAttireEquipBlend(pl, attireMsg(692, 3, text)) }); len(frames) != 0 || st.Equips[1].Blend != "Tab_b_helmet0001" {
			t.Fatalf("use_type=3 info=%q 不动件：%x", text, frames)
		}
	}
	// 套装里的图纸没有可绑的件（部位没穿件）：跳过，其余照绑。
	st.AttireSuits[3] = "Tab_b_cloth0001,Tab_b_helmet0001"
	s.handleAttireEquipBlend(pl, attireMsg(692, 2, ",u-hat"))
	st.Equips = st.Equips[:1] // 只剩衣
	if frames = attireFramesOf(t, pl, func() { s.handleAttireEquipBlend(pl, attireMsg(692, 3, "3")) }); st.Equips[0].Blend != "Tab_b_cloth0001" {
		t.Fatalf("选槽 3：衣绑上、帽没件跳过：%q %x", st.Equips[0].Blend, frames)
	}
}

// 穿脱带着图纸走：绑在衣上的图纸随件进背包（背包行带 ReplaceID）、再穿回仍在。
func TestAttireBlendTravelsWithItem(t *testing.T) {
	s, pl := attireFixture(t)
	s.handleAttireEquipBlend(pl, attireMsg(692, 0, "Tab_b_cloth0001,u-cloth"))
	s.handleMoveItem(pl, moveMsg(1, 3, 121, 0))
	bag := treasureRowOf(pl, "cloth_b0001")
	if bag == nil || bag.Blend != "Tab_b_cloth0001" || bag.UID != "u-cloth" {
		t.Fatalf("脱下后背包件=%+v", bag)
	}
	row, err := entergen.BagItemPushFrames(*bag)
	if err != nil {
		t.Fatal(err)
	}
	if !frameContains(row, []byte("Tab_b_cloth0001")) {
		t.Fatalf("背包行应带图纸来源：%x", row)
	}
	s.handleMoveItem(pl, moveMsg(121, int32(bag.Slot), 1, 0))
	if len(pl.roleState.Equips) != 2 || pl.roleState.Equips[len(pl.roleState.Equips)-1].Blend != "Tab_b_cloth0001" {
		t.Fatalf("穿回后=%+v", pl.roleState.Equips)
	}
}

// attireGMConn GM 控制台的假连接（只收写）。
type attireGMConn struct{ bytes.Buffer }

func (c *attireGMConn) Read([]byte) (int, error)         { return 0, net.ErrClosed }
func (c *attireGMConn) Close() error                     { return nil }
func (c *attireGMConn) LocalAddr() net.Addr              { return nil }
func (c *attireGMConn) RemoteAddr() net.Addr             { return nil }
func (c *attireGMConn) SetDeadline(time.Time) error      { return nil }
func (c *attireGMConn) SetReadDeadline(time.Time) error  { return nil }
func (c *attireGMConn) SetWriteDeadline(time.Time) error { return nil }

func TestGmAttire(t *testing.T) {
	s, pl := attireFixture(t)
	nc := &attireGMConn{}
	s.gmAttire(pl, nc, []string{"attire", "lizy86", "list"})
	if out := nc.String(); !strings.Contains(out, "图纸 5 张") || !strings.Contains(out, "u-cloth") || !strings.Contains(out, "u-hat") {
		t.Fatalf("list=%s", out)
	}
	s.gmAttire(pl, nc, []string{"attire", "lizy86", "bind", "u-hat", "Tab_b_helmet0001"})
	if pl.roleState.Equips[1].Blend != "Tab_b_helmet0001" {
		t.Fatalf("bind 后=%q", pl.roleState.Equips[1].Blend)
	}
	s.gmAttire(pl, nc, []string{"attire", "who", "unbind", "u-hat"})
	if pl.roleState.Equips[1].Blend != "" || !strings.Contains(nc.String(), "已重推") {
		t.Fatalf("unbind 后=%q out=%s", pl.roleState.Equips[1].Blend, nc.String())
	}
}

func TestGmAttireRejects(t *testing.T) {
	s, pl := attireFixture(t)
	nc := &attireGMConn{}
	s.gmAttire(pl, nc, []string{"attire", "lizy86", "bind", "u-hat", "Tab_b_cloth0001"})
	if out := nc.String(); !strings.Contains(out, "部位不符") || pl.roleState.Equips[1].Blend != "" {
		t.Fatalf("部位不符应拒：%s", out)
	}
	s.gmAttire(pl, nc, []string{"attire", "lizy86", "bind", "u-cloth", "Tab_b_shoes0001"})
	if out := nc.String(); !strings.Contains(out, "没有外观模型") || pl.roleState.Equips[0].Blend != "" {
		t.Fatalf("没有外观模型应拒：%s", out)
	}
	pl.roleState.Sex = 2
	pl.roleState.Equips = nil
	s.gmAttire(pl, nc, []string{"attire", "lizy86", "unbind", "u-hat"})
	if out := nc.String(); !strings.Contains(out, "不在身上") {
		t.Fatalf("不存在件应报错：%s", out)
	}
}

// 线型容差（guide / jingmai 同口径）：info 串宽串（7）也认、use_type / 档位被编成
// double（5）也认；带小数的数值不认。
func TestAttireWireTolerance(t *testing.T) {
	s, pl := attireFixture(t)
	wide := entergen.CustomInbound{Values: []entergen.CustomInboundValue{
		{Type: 2, Int32: 692}, {Type: 5, Float64: 0}, {Type: 7, Text: "Tab_b_cloth0001,u-cloth"},
	}}
	frames := attireFramesOf(t, pl, func() { s.handleAttireEquipBlend(pl, wide) })
	if pl.roleState.Equips[0].Blend != "Tab_b_cloth0001" || frameIndexOfCustom(frames, 377) < 0 {
		t.Fatalf("宽串 + double use_type 应受理：%q %x", pl.roleState.Equips[0].Blend, frames)
	}
	fractional := entergen.CustomInbound{Values: []entergen.CustomInboundValue{
		{Type: 2, Int32: 692}, {Type: 5, Float64: 0.5}, {Type: 6, Text: ",u-cloth"},
	}}
	frames = attireFramesOf(t, pl, func() { s.handleAttireEquipBlend(pl, fractional) })
	if pl.roleState.Equips[0].Blend != "Tab_b_cloth0001" || len(frames) != 0 {
		t.Fatalf("带小数的 use_type 应整条拒：%q %x", pl.roleState.Equips[0].Blend, frames)
	}
	asDouble := entergen.CustomInbound{Values: []entergen.CustomInboundValue{{Type: 2, Int32: 61}, {Type: 5, Float64: 2}}}
	frames = attireFramesOf(t, pl, func() { s.handleShowEquipType(pl, asDouble) })
	if pl.roleState.ShowEquipType != 2 || len(frames) != 1 || frames[0][0] != 0x10 {
		t.Fatalf("double 档位应受理：%d %x", pl.roleState.ShowEquipType, frames)
	}
}

// gm flush 前的清表：本性别图纸数那么多行、从尾行倒序 0x12。挂载计划行族（兵录 /
// vip_info_rec / blend_collect_suit）不在重放范围内，不能清（清了不重推）——只清图纸表。
func TestAttireFlushPreclear(t *testing.T) {
	s, pl := attireFixture(t)
	frames := attireFramesOf(t, pl, func() { s.attireRepushPreclear(pl) })
	if len(frames) != 3 {
		t.Fatalf("男号 3 张图纸应 3 帧清表：%d", len(frames))
	}
	for i, f := range frames {
		if len(f) != 14 || f[0] != 0x12 || binary.LittleEndian.Uint16(f[10:]) != 179 || binary.LittleEndian.Uint16(f[12:]) != uint16(2-i) {
			t.Fatalf("清表帧 %d：%x", i, f)
		}
	}
	pl.roleState.Sex = 2
	if frames = attireFramesOf(t, pl, func() { s.attireRepushPreclear(pl) }); len(frames) != 2 {
		t.Fatalf("女号 2 张图纸应 2 帧清表：%d", len(frames))
	}
}
