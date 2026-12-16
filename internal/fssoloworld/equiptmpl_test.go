package fssoloworld

// equiptmpl_test.go GM 定制（模板）装备生成的端到端：合成数据根（词条池/
// 招式包/兵器限制三源）跑生成三命令——烙印（默认包＋生成词条写进实例）、
// 入包帧序（0x19+0x18+0x11 target=1 词条行）、招式词条的三重过滤（已学 /
// 1 成档 / 兵器口径）、面板与招式包的实例权威防双计（真实 share 树）。

import (
	"encoding/binary"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/equipdata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// writeEquipTmplTree 合成数据根：equipment / senior_weapon_rand / skillpack /
// skill_use_limit / skill_new / desc3 六表。招式包候选矩阵：
//
//	3001 learned_a      1成 无声明（无 desc3）→ 只在降级（不过滤）时可见
//	3002 learned_b      2成                → 永不出现（档位过滤）
//	3003 never_learned  1成                → 永不出现（已学过滤）
//	3004 sw_skill       1成 UseLimit=5→105 → 武器 105 专属
//	3005 fist_skill     1成 无声明＋desc3 无 → 护腕口径（徒手）
//	3006 anqi_skill     1成 UseLimit=7→111 → 护腕口径（暗器）
func writeEquipTmplTree(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	files := map[string]string{
		"share/item/equipment.ini": "[ssword_60501]\n" +
			"EquipType=Weapon\nItemType=105\nColorLevel=6\nLevel=51\nIsCanBuild=1\n" +
			"Hardiness=100\nMaxHardiness=100\nMaxBuildCount=6\nMinMeleeDamage=22\n" +
			"[wrist_60501]\n" +
			"EquipType=Wrist\nItemType=145\nColorLevel=6\nLevel=51\nIsCanBuild=1\nMaxBuildCount=6\nPhyDef=105\n" +
			"@PropModifyPackRec=95006\n@SkillModifyPackRec=88001\n" +
			"[cloth_60501]\n" +
			"EquipType=Cloth\nItemType=150\nColorLevel=6\nLevel=51\nIsCanBuild=1\nMaxBuildCount=6\nPhyDef=60\n" +
			"@PropModifyPackRec=95026\n",
		"share/item/senior_weapon_rand.ini": "[ssword_60501]\nr=13049,13050,13052\n",
		"share/modifypack/skillpack.ini": skillPackINI("3001", "learned_a", "0.1") +
			skillPackINI("3002", "learned_b", "0.2") +
			skillPackINI("3003", "never_learned", "0.1") +
			skillPackINI("3004", "sw_skill", "0.1") +
			skillPackINI("3005", "fist_skill", "0.1") +
			skillPackINI("3006", "anqi_skill", "0.1"),
		"share/skill/skill_use_limit.ini": "[5]\nr=0,ItemType,105,==,\n[7]\nr=0,ItemType,111,==,\n",
		"share/skill/skill_new.ini":       "[sw_skill]\nUseLimit=5\n[anqi_skill]\nUseLimit=7\n",
		"text/chineses/desc3.idres":       "desc_CS_fist_skill_1=兵器限制：<font color=\"#FFB428\">无</font><br>套路属性：测试\n",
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

func skillPackINI(id, skill, tier string) string {
	return "[" + id + "]\nComment=测试\nPackCategory=5\nr=" + skill + ",PhyDamageMul," + tier + ",0\n"
}

// equipTmplFixture 合成根的服＋玩家（已学 learned_a/b、sw/fist/anqi 技）。
func equipTmplFixture(t *testing.T) (*Server, *Player) {
	t.Helper()
	t.Setenv("NINEYIN_DATA_ROOT", writeEquipTmplTree(t))
	resetEquipCatalog()
	t.Cleanup(resetEquipCatalog)
	s := newNpcTestServer(t)
	pl := s.players.AddPlayer(9, 0, "")
	pl.State, pl.haveRoleState = PlOnline, true
	pl.posSaveAt = time.Now().Add(time.Hour)
	for _, skill := range []string{"learned_a", "learned_b", "sw_skill", "fist_skill", "anqi_skill"} {
		pl.roleState.Skills = append(pl.roleState.Skills, rolestate.StarterSkill{ConfigID: skill, Level: 1})
	}
	return s, pl
}

// captureEquipTmplFrames 捕获一次调用的全部下行帧（outSink 暂存）。
func captureEquipTmplFrames(t *testing.T, pl *Player, run func()) [][]byte {
	t.Helper()
	var sink [][]byte
	prev := pl.outSink
	pl.outSink = &sink
	run()
	pl.outSink = prev
	return sink
}

func TestRollSkillAffixesScopes(t *testing.T) {
	s, pl := equipTmplFixture(t)
	if s.equipCatalogOf() == nil {
		t.Fatal("合成根的装备目录没装上")
	}
	// 武器 105：唯一候选 3004（UseLimit 精确声明）。
	got, err := s.rollSkillAffixes(pl, 3, &equipSkillScope{weaponType: 105})
	if err != nil || !reflect.DeepEqual(got, []string{"3004", "3004", "3004"}) {
		t.Fatalf("武器 105 = %v, %v; want [3004 3004 3004]（有放回）", got, err)
	}
	// 武器 102：无声明 102 的候选 → 报错。
	if _, err := s.rollSkillAffixes(pl, 3, &equipSkillScope{weaponType: 102}); err == nil ||
		!strings.Contains(err.Error(), "单剑") {
		t.Fatalf("武器 102 应报错并带类型名: %v", err)
	}
	// 护腕口径：只出徒手（3005）与暗器（3006）；3001 无任何依据被排除。
	seen := map[string]bool{}
	for i := 0; i < 60; i++ {
		got, err := s.rollSkillAffixes(pl, 1, &equipSkillScope{armor: true})
		if err != nil {
			t.Fatalf("护腕口径: %v", err)
		}
		switch got[0] {
		case "3005", "3006":
			seen[got[0]] = true
		default:
			t.Fatalf("护腕口径出现 %q, want 3005/3006", got[0])
		}
	}
	if !seen["3005"] || !seen["3006"] {
		t.Fatalf("60 次应同时见到徒手与暗器候选: %v", seen)
	}
	// 降级：没有任何兵器限制数据时不按兵器过滤（3001 也成为候选，不报错）。
	equipTmplMu.Lock()
	saved := equipSkillGateCchd
	equipSkillGateCchd = &equipSkillGate{} // 三源全缺
	equipTmplMu.Unlock()
	t.Cleanup(func() {
		equipTmplMu.Lock()
		equipSkillGateCchd = saved
		equipTmplMu.Unlock()
	})
	if _, err := s.rollSkillAffixes(pl, 1, &equipSkillScope{armor: true}); err != nil {
		t.Fatalf("降级（数据全缺）不该报错: %v", err)
	}
}

func TestEquipTemplateWeapon(t *testing.T) {
	s, pl := equipTmplFixture(t)
	frames := captureEquipTmplFrames(t, pl, func() {
		if _, err := s.equipTemplateWeapon(pl, 105, "cook", ""); err != nil {
			t.Fatal(err)
		}
	})
	item := lastBagItem(pl, "ssword_60501")
	if item == nil || item.ViewID != 2 {
		t.Fatalf("厨师双剑没进装备背包: %+v", pl.roleState.BagItems)
	}
	// 池只有 3 个 id：6 条不重复抽＝全池。
	if !unorderedEqual(item.Props, []string{"13049", "13050", "13052"}) {
		t.Errorf("属性词条 = %v, want 全池 [13049 13050 13052]", item.Props)
	}
	if len(item.Skills) != 0 {
		t.Errorf("厨师不带招式词条: %v", item.Skills)
	}
	if item.ColorLevel != 6 || item.MaxBuildCount != 6 || item.BuildCount != 0 || item.BuildRule != 0 {
		t.Errorf("实例属性面 = %+v, want 品质 6 / 开光 0/6（新件没开过；合成根没有开光规则表，定不出链头）", item.ItemTraits)
	}
	if item.ItemType != 105 || item.EquipType != "Weapon" {
		t.Errorf("行数据 = itemType %d equipType %q（装备模板补全）", item.ItemType, item.EquipType)
	}
	checkAffixRecordFrames(t, frames, 121, item, 3, 0)

	// 铁匠：3 属性＋3 招式（武器 105 下唯一套路 sw_skill 只有实招池 3004，虚 / 怒回落到同一包，烙印去重成一条）。
	captureEquipTmplFrames(t, pl, func() {
		if _, err := s.equipTemplateWeapon(pl, 105, "smith", ""); err != nil {
			t.Fatal(err)
		}
	})
	smith := lastBagItem(pl, "ssword_60501")
	if !reflect.DeepEqual(smith.Skills, []string{"3004"}) {
		t.Errorf("铁匠招式词条 = %v, want [3004]（去重）", smith.Skills)
	}
}

func TestEquipTemplateArmor(t *testing.T) {
	s, pl := equipTmplFixture(t)
	frames := captureEquipTmplFrames(t, pl, func() {
		if _, err := s.equipTemplateArmor(pl, "cloth"); err != nil {
			t.Fatal(err)
		}
	})
	item := lastBagItem(pl, "cloth_60501")
	if item == nil {
		t.Fatal("防具没入包")
	}
	want := append([]string{"95026"}, equipTmplArmorProps...) // 模板默认包在前
	if !reflect.DeepEqual(item.Props, want) {
		t.Errorf("防具词条 = %v, want 默认包＋固定五条 %v", item.Props, want)
	}
	checkAffixRecordFrames(t, frames, 121, item, len(want), 0)
}

func TestEquipTemplateBracer(t *testing.T) {
	s, pl := equipTmplFixture(t)
	frames := captureEquipTmplFrames(t, pl, func() {
		if _, err := s.equipTemplateBracer(pl); err != nil {
			t.Fatal(err)
		}
	})
	item := lastBagItem(pl, "wrist_60501")
	if item == nil {
		t.Fatal("护腕没入包")
	}
	wantProps := append([]string{"95006"}, equipTmplBracerProps...)
	if !reflect.DeepEqual(item.Props, wantProps) {
		t.Errorf("护腕属性词条 = %v, want %v", item.Props, wantProps)
	}
	// 默认招式包 88001 在前；生成的三条只可能来自 3005/3006（去重后 1-2 条）。
	if len(item.Skills) < 2 || item.Skills[0] != "88001" {
		t.Errorf("护腕招式词条 = %v, want 88001 在前＋徒手/暗器候选", item.Skills)
	}
	for _, id := range item.Skills[1:] {
		if id != "3005" && id != "3006" {
			t.Errorf("护腕招式词条 %q 越权（只许徒手/暗器）", id)
		}
	}
	checkAffixRecordFrames(t, frames, 121, item, len(item.Props), len(item.Skills))
}

func TestGMEquipTemplateCommand(t *testing.T) {
	s, pl := equipTmplFixture(t)
	server, client := net.Pipe()
	defer server.Close()
	defer client.Close()
	// echo 行方言是 \r 结尾（不是 \n）；net.Pipe 无缓冲，读取 goroutine 先起，
	// 写侧才不阻塞。字节块通道逐块交主测侧累积。
	chunkCh := make(chan []byte, 16)
	go func() {
		buf := make([]byte, 512)
		for {
			n, err := client.Read(buf)
			if n > 0 {
				chunk := make([]byte, n)
				copy(chunk, buf[:n])
				chunkCh <- chunk
			}
			if err != nil {
				close(chunkCh)
				return
			}
		}
	}()
	waitFor := func(needle string) string {
		deadline := time.After(3 * time.Second)
		var out []byte
		for {
			select {
			case chunk, ok := <-chunkCh:
				if !ok {
					t.Fatalf("管道关闭，等 %q 超前中断: %q", needle, out)
				}
				out = append(out, chunk...)
				if strings.Contains(string(out), needle) {
					return string(out)
				}
			case <-deadline:
				t.Fatalf("等 %q 超时，已收 %q", needle, out)
			}
		}
	}
	s.gmEquipTemplate(pl, server, []string{"equiptmpl", "x", "armor", "cloth"})
	out := waitFor("(saved)")
	if !strings.Contains(out, "已生成防具模板[衣服]") || !strings.Contains(out, "槽位") {
		t.Fatalf("回执 = %q", out)
	}
	if lastBagItem(pl, "cloth_60501") == nil {
		t.Fatal("命令没把防具放进背包")
	}
	// 非法参数走 usage。
	s.gmEquipTemplate(pl, server, []string{"equiptmpl", "x", "nope"})
	if out := waitFor("usage"); !strings.Contains(out, "gm equiptmpl") {
		t.Fatalf("非法参数应回 usage: %q", out)
	}
}

// TestEquipPanelInstanceAuthority 面板防双计（真实 share 树）：实例已烙词条
// （＝模板默认包）时面板与只按模板算一致——同一包不因「实例＋模板」算两次。
func TestEquipPanelInstanceAuthority(t *testing.T) {
	f := equipFixture(t)
	s, pl := f.s, f.pl
	s.equipCatalogOf()
	var picked equipdata.Item
	equipCatalogCached.Each(func(item equipdata.Item) bool {
		if picked.ConfigID == "" && len(item.Packs) > 0 && item.EquipType == "Weapon" {
			picked = item
		}
		return picked.ConfigID == ""
	})
	if picked.ConfigID == "" {
		t.Skip("数据根里没有带属性包的武器")
	}
	book := derefBookOrZero(runningBookOf(&pl.roleState))
	plain := rolestate.RoleState{Equips: []rolestate.EquipItem{{Slot: 22, ConfigID: picked.ConfigID}}}
	stamped := rolestate.RoleState{Equips: []rolestate.EquipItem{{Slot: 22, ConfigID: picked.ConfigID,
		ItemTraits: rolestate.ItemTraits{Props: append([]string(nil), picked.Packs...)}}}}
	before := entergen.PanelOf(plain, book).Snapshot()
	after := entergen.PanelOf(stamped, book).Snapshot()
	if !reflect.DeepEqual(before, after) {
		t.Errorf("烙印件面板 = %v, want 与模板口径一致 %v（防双计）", after.Sources(), before.Sources())
	}
}

// TestEquippedSkillPacksInstanceAuthority 招式包防双计：实例已烙（＝模板包）
// 时 equippedSkillPacks 与纯模板口径一致。
func TestEquippedSkillPacksInstanceAuthority(t *testing.T) {
	f := equipFixture(t)
	s := f.s
	if s.skillPacksOf() == nil {
		t.Skip("数据根没有 skillpack.ini")
	}
	item, ok := s.equipCatalogOf().Item("blade_40302_sell03")
	if !ok || len(item.SkillPacks) == 0 {
		t.Skip("模板 blade_40302_sell03 没有招式包")
	}
	plain := rolestate.RoleState{Equips: []rolestate.EquipItem{{Slot: 22, ConfigID: "blade_40302_sell03"}}}
	stamped := rolestate.RoleState{Equips: []rolestate.EquipItem{{Slot: 22, ConfigID: "blade_40302_sell03",
		ItemTraits: rolestate.ItemTraits{Skills: append([]string(nil), item.SkillPacks...)}}}}
	if got, want := s.equippedSkillPacks(&stamped), s.equippedSkillPacks(&plain); !reflect.DeepEqual(got, want) {
		t.Errorf("烙印件的招式包 = %v, want 与模板口径一致 %v（防双计）", got, want)
	}
	if got := s.equippedSkillPacks(&plain); !reflect.DeepEqual(got, item.SkillPacks) {
		t.Errorf("纯模板口径 = %v, want %v", got, item.SkillPacks)
	}
}

// ---- 小工具 ----

// lastBagItem 最后一件该 ConfigID 的背包行。
func lastBagItem(pl *Player, configID string) *rolestate.BagItem {
	var found *rolestate.BagItem
	for i := range pl.roleState.BagItems {
		if pl.roleState.BagItems[i].ConfigID == configID {
			item := pl.roleState.BagItems[i]
			found = &item
		}
	}
	return found
}

func unorderedEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	seen := map[string]int{}
	for _, v := range a {
		seen[v]++
	}
	for _, v := range b {
		seen[v]--
		if seen[v] < 0 {
			return false
		}
	}
	return true
}

// checkAffixRecordFrames 入包帧序里的词条记录行：0x11、target=1、objectID=
// 装备页视图 121、ownerID=槽位、单列值＝词条 id（属性行数＝props，招式行数＝
// skills）。
func checkAffixRecordFrames(t *testing.T, frames [][]byte, view uint16, item *rolestate.BagItem, props, skills int) {
	t.Helper()
	rows := map[uint16]int{}
	values := map[uint16]map[uint32]bool{}
	for _, f := range frames {
		if len(f) < 20 || f[0] != 0x11 || f[1] != 1 {
			continue
		}
		if got := binary.LittleEndian.Uint32(f[2:]); got != uint32(view) {
			t.Fatalf("0x11 objectID = %d, want %d", got, view)
		}
		if got := binary.LittleEndian.Uint32(f[6:]); got != uint32(item.Slot) {
			t.Fatalf("0x11 ownerID = %d, want 槽位 %d", got, item.Slot)
		}
		record := binary.LittleEndian.Uint16(f[10:])
		rows[record]++ // 重复 id（64137×2）也各占一行
		if values[record] == nil {
			values[record] = map[uint32]bool{}
		}
		values[record][binary.LittleEndian.Uint32(f[16:])] = true
	}
	propRec := clientdata.MustRecordIndexByName("PropModifyPackRec")
	skillRec := clientdata.MustRecordIndexByName("SkillModifyPackRec")
	if got := rows[propRec]; got != props {
		t.Errorf("属性词条记录行 = %d, want %d（值集 %v）", got, props, values[propRec])
	}
	if got := rows[skillRec]; got != skills {
		t.Errorf("招式词条记录行 = %d, want %d（值集 %v）", got, skills, values[skillRec])
	}
	for _, id := range item.Props {
		if !values[propRec][parseUint32(t, id)] {
			t.Errorf("属性词条 %s 没有对应记录行", id)
		}
	}
	for _, id := range item.Skills {
		if !values[skillRec][parseUint32(t, id)] {
			t.Errorf("招式词条 %s 没有对应记录行", id)
		}
	}
}

func parseUint32(t *testing.T, s string) uint32 {
	t.Helper()
	v, err := strconv.ParseUint(s, 10, 32)
	if err != nil {
		t.Fatal(err)
	}
	return uint32(v)
}
