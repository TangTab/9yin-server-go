package fssoloworld

// wuji_test.go 武技面板（wuji.go）：打开面板的整推、开格（武技点）、穿戴（整栏重推 +
// 穿戴记录 196 + 激活位图 + 变体技能行）、清格 / 清栏 / 重置格（修为）、激活互斥、进场
// 记录行数、变体行的 CanUse、C2S 150 分流、GM。

import (
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
	"github.com/lizhanyin/9yin-server-go/internal/wujidata"
)

// 合成表（武技号 1–7：位图只有 0 行）：
//
//	1 / 2  连招（栏 1）              3 / 4  增强（栏 2；3 把一招换成两个变体，4 的「替换
//	                                      技能」不带 wuji_ 前缀——照表里 431 那一行）
//	5 / 6  特效（栏 3，激活分组 1）   7      特效（分组 2）
//
// 默认学会 1 2 3；格价 1–2 免、3 起 1 / 1 / 2 / 4 / 8 / 8；清栏 30000 / 重置格 100000 /
// 清格 5000（修为）。
const wujiSynthInfo = "// 栏\n[wuji_wear_type]\n1=1\n2=1\n3=2\n4=3\n" +
	"\n[wuji_learn]\n1=wj_a,1,0,0\n2=wj_b,1,0,0\n3=wj_e,3,0,0\n4=wj_f,3,0,0\n" +
	"5=fwz_a,4,0,0\n6=fwz_b,4,0,0\n7=fwz_c,4,0,0\n\n[wuji_default_learn]\nLearn=1,2,3\n"

const wujiSynthConfig = "[wuji_info]\nResetWuJi=30000\nResetSlot=100000\nResetSingle=5000\n" +
	"[wujibox_need]\n1=0\n2=0\n3=1\n4=1\n5=2\n6=4\n7=8\n8=8\n"

const wujiRecLine = "rec+[1/1 196 行0]"

type wujiFixture struct {
	*skillFixture
	variants [2]string // 武技 3 换出来的两个变体技能（技能目录里真有的 wuji_ 技能、夹具里可用）
}

func newWuJiFixture(t *testing.T) *wujiFixture {
	t.Helper()
	f := withJingMaiHost(t)
	catalog := f.s.skillCatalog()
	if catalog == nil {
		t.Fatal("夹具没有技能目录")
	}
	var variants [2]string
	for _, id := range catalog.IDs() {
		if !strings.HasPrefix(id, "wuji_") {
			continue
		}
		def, err := catalog.Definition(id, 1)
		if err != nil || !f.s.skillUsable(&f.pl.roleState, strconv.Itoa(def.UseLimit)) {
			continue
		}
		if variants[0] == "" {
			variants[0] = id
		} else {
			variants[1] = id
			break
		}
	}
	if variants[1] == "" {
		t.Fatal("技能目录里找不到两个可用的技能当变体")
	}
	wujidata.Override(wujidata.Parse([]byte(wujiSynthInfo), []byte(wujiSynthConfig), []byte(
		"[wuji_action]\n5=1\n6=1\n7=2\n[wuji_group]\n1=5,6\n2=7\n[wuji_replace_skill]\n3=base_skill,113900,"+
			variants[0]+",113900,"+variants[1]+"\n4=CS_slzp_lzs03,115694,CS_slzp_lzs03_hide\n")))
	t.Cleanup(wujidata.ResetCache)
	return &wujiFixture{skillFixture: f, variants: variants}
}

// wujiSay 模拟客户端 C2S 150 [150, 子令, 参数…]（数值按客户端的 double 编码），返回
// 应答摘要。
func wujiSay(t *testing.T, f *skillFixture, sub int, args ...float64) []string {
	t.Helper()
	values := []entergen.CustomInboundValue{customInt(int32(sub))}
	for _, a := range args {
		values = append(values, customDouble(a))
	}
	f.s.handleJingMaiCultivate(f.pl, customMsg(150, values...))
	return jmText(t, f.take())
}

func wujiJoin(lines []string) string { return strings.Join(lines, " | ") }

// wujiGM 跑一条 gm wuji 子命令，回 echo 行。
func wujiGM(t *testing.T, f *wujiFixture, args ...string) string {
	t.Helper()
	client, server := net.Pipe()
	defer client.Close()
	done := make(chan string, 1)
	go func() {
		out, _ := io.ReadAll(client)
		done <- string(out)
	}()
	f.s.gmWuJiCommand(server, f.pl, "tester", append([]string{"wuji", "tester"}, args...))
	server.Close()
	return <-done
}

// 打开面板：清两栏 → 已学位图 → 有格子的栏按格列出（0＝空格）→ 激活位图。
func TestWuJiOpenPanel(t *testing.T) {
	f := newWuJiFixture(t)
	if got := wujiJoin(wujiSay(t, f.skillFixture, 21)); got !=
		"m435(i:8,i:1) | m435(i:8,i:2) | m435(i:6,i:0,i:7) | m435(i:5,i:3,i:0,i:0)" {
		t.Fatalf("空面板 = %q", got)
	}
	// 第一次打开把默认学会清单落档。
	if learned := f.pl.roleState.WuJi.Learned; len(learned) != 3 {
		t.Fatalf("默认学会 = %v, want 1 2 3", learned)
	}
	f.pl.roleState.WuJi.Slots = [2][]int32{{0, 1}, {0}}
	if got := wujiJoin(wujiSay(t, f.skillFixture, 21)); got !=
		"m435(i:8,i:1) | m435(i:8,i:2) | m435(i:6,i:0,i:7) | m435(i:4,i:1,i:0,i:1) | m435(i:4,i:2,i:0) | m435(i:5,i:3,i:0,i:0)" {
		t.Fatalf("开过格的面板 = %q", got)
	}
}

// 开格：只能解下一格；头两格免武技点，之后按 wujibox_need 扣。
func TestWuJiOpenBox(t *testing.T) {
	f := newWuJiFixture(t)
	st := &f.pl.roleState
	if got := wujiJoin(wujiSay(t, f.skillFixture, 22, 2, 0)); got != "m435(i:8,i:2) | m435(i:4,i:2,i:0)" {
		t.Fatalf("开第一格 = %q", got)
	}
	if got := wujiJoin(wujiSay(t, f.skillFixture, 22, 2, 1)); got != "m435(i:8,i:2) | m435(i:4,i:2,i:0,i:0)" {
		t.Fatalf("开第二格 = %q", got)
	}
	if got := wujiSay(t, f.skillFixture, 22, 2, 2); len(got) != 0 {
		t.Fatalf("没有武技点不该开第三格: %q", wujiJoin(got))
	}
	for _, args := range [][]float64{{2, 4}, {3, 0}} { // 不是下一格 / 栏号不对
		if got := wujiSay(t, f.skillFixture, 22, args...); len(got) != 0 {
			t.Fatalf("开格 %v 不该受理: %q", args, wujiJoin(got))
		}
	}
	// 冲开一个穴（夹具 [xuewei_wuji] 给 2 点）：第三、四格各扣 1 点，第五格要 2 点不够。
	st.JingMaiState.XueWei = []string{"xw_1001"}
	if got := wujiJoin(wujiSay(t, f.skillFixture, 22, 2, 2)); got !=
		"P[1/1]{WuJiPoint=1} | m435(i:8,i:2) | m435(i:4,i:2,i:0,i:0,i:0)" {
		t.Fatalf("开第三格 = %q", got)
	}
	if got := wujiJoin(wujiSay(t, f.skillFixture, 22, 2, 3)); got !=
		"P[1/1]{WuJiPoint=0} | m435(i:8,i:2) | m435(i:4,i:2,i:0,i:0,i:0,i:0)" {
		t.Fatalf("开第四格 = %q", got)
	}
	if got := wujiSay(t, f.skillFixture, 22, 2, 4); len(got) != 0 || st.JingMaiState.WuJiSpent != 2 {
		t.Fatalf("武技点花光不该再开格: %q 已花 %d", wujiJoin(got), st.JingMaiState.WuJiSpent)
	}
	// 栏 2 是 64 格（客户端 form_wuxue_skill 的 16 × 4，不是旧窗的 8 × 3）：第 25 格照样
	// 能开，第 65 格不收。夹具只有一个穴给点，拿负的「已花」攒出 102 点。
	st.JingMaiState.WuJiSpent = -100
	st.WuJi.Slots[1] = make([]int32, 24)
	if got := wujiSay(t, f.skillFixture, 22, 2, 24); len(got) != 2 || len(st.WuJi.Slots[1]) != 25 {
		t.Fatalf("栏 2 第 25 格 = %q 栏2 %d 格", wujiJoin(got), len(st.WuJi.Slots[1]))
	}
	st.WuJi.Slots[1] = make([]int32, wujidata.BarSlots[2])
	if got := wujiSay(t, f.skillFixture, 22, 2, 64); len(got) != 0 || len(st.WuJi.Slots[1]) != wujidata.BarSlots[2] {
		t.Fatalf("栏 2 第 65 格不该开: %q", wujiJoin(got))
	}
}

// 穿戴：整栏重推 → 第二栏的进穿戴记录 196 → 激活位图重推（穿着的算激活着）→ 换出来的
// 变体技能各补一行（行 → MaxLevel → CanUse）；记录变化按旧行数倒序删后重推；同一个
// 武技换格不重复；第一栏的穿戴不碰记录也不碰激活位图。
func TestWuJiWear(t *testing.T) {
	f := newWuJiFixture(t)
	st := &f.pl.roleState
	st.WuJi.Slots = [2][]int32{{0}, {0, 0}}
	base := len(st.Skills)
	got := wujiJoin(wujiSay(t, f.skillFixture, 23, 2, 3, 0))
	want := fmt.Sprintf("m435(i:8,i:2) | m435(i:4,i:2,i:3,i:0) | %s | m435(i:5,i:3,i:0,i:4) | row40/%d | V40/%d{MaxLevel=%d} | V40/%d{CanUse=1} | "+
		"row40/%d | V40/%d{MaxLevel=%d} | V40/%d{CanUse=1}", wujiRecLine, base+1, base+1, st.Skills[base].MaxLevel,
		base+1, base+2, base+2, st.Skills[base+1].MaxLevel, base+2)
	if got != want {
		t.Fatalf("穿 3 =\n got: %s\nwant: %s", got, want)
	}
	if skillIndexOf(st, f.variants[0]) != base || skillIndexOf(st, f.variants[1]) != base+1 {
		t.Fatalf("变体技能应紧挨着追加在技能视图末尾: %d / %d", skillIndexOf(st, f.variants[0]), skillIndexOf(st, f.variants[1]))
	}
	// 再穿 4（先学会；它的「替换技能」不带 wuji_ 前缀，不当变体）：记录倒序删旧行 → 两行
	// 整推，没有新的技能行、没有 CanUse 变化；激活位图 3、4 都在。
	st.WuJi.Learned = append(st.WuJi.Learned, 4)
	if got := wujiJoin(wujiSay(t, f.skillFixture, 23, 2, 4, 1)); got !=
		"m435(i:8,i:2) | m435(i:4,i:2,i:3,i:4) | rec-[1/1 196 行0] | "+wujiRecLine+" | m435(i:5,i:3,i:0,i:12)" {
		t.Fatalf("穿 4 = %q", got)
	}
	if len(st.Skills) != base+2 {
		t.Fatalf("穿 4 不该加技能行: %d", len(st.Skills))
	}
	// 3 挪到第二格：顶掉的 4 让位，3 不重复；记录按新格序重推（4、3）。
	if got := wujiJoin(wujiSay(t, f.skillFixture, 23, 2, 3, 1)); got !=
		"m435(i:8,i:2) | m435(i:4,i:2,i:0,i:3) | rec-[1/1 196 行1] | rec-[1/1 196 行0] | "+wujiRecLine+" | m435(i:5,i:3,i:0,i:4)" {
		t.Fatalf("3 换格 = %q", got)
	}
	if slots := st.WuJi.Slots[1]; len(slots) != 2 || slots[0] != 0 || slots[1] != 3 {
		t.Fatalf("换格后第二栏 = %v, want [0 3]", slots)
	}
	// 第一栏穿 1：只推第一栏，不碰记录。
	if got := wujiJoin(wujiSay(t, f.skillFixture, 23, 1, 1, 0)); got != "m435(i:8,i:1) | m435(i:4,i:1,i:1)" {
		t.Fatalf("穿 1 = %q", got)
	}
	// 栏不对（栏 3 的 7 往栏 2 穿、栏 2 的 3 往栏 1 穿）/ 格没解锁 / 没学的：不收。
	st.WuJi.Learned = []int32{1, 2, 3} // 4 忘掉：按没学的试
	for _, args := range [][]float64{{2, 7, 0}, {1, 3, 0}, {2, 3, 5}, {2, 4, 0}} {
		if got := wujiSay(t, f.skillFixture, 23, args...); len(got) != 0 {
			t.Fatalf("穿戴 %v 不该受理: %q", args, wujiJoin(got))
		}
	}
	if slots := st.WuJi.Slots[1]; len(slots) != 2 || slots[0] != 0 || slots[1] != 3 {
		t.Fatalf("被拒的穿戴不该改格子: %v", slots)
	}
}

// 清一格 / 清一栏 / 重置格：花修为（不够只提示「修为不足」），空的不动不收费；重置把
// 花掉的武技点退还；第二栏的变体行 CanUse 跟着收回。
func TestWuJiClearAndReset(t *testing.T) {
	f := newWuJiFixture(t)
	st := &f.pl.roleState
	st.WuJi.Slots = [2][]int32{{0, 0}, {3, 4, 0}}
	st.WuJi.Learned = append(st.WuJi.Learned, 4)
	base := len(st.Skills)
	wujiSay(t, f.skillFixture, 23, 2, 3, 0)
	wujiSay(t, f.skillFixture, 23, 2, 4, 1)
	st.Faculty = 4999
	if got := wujiJoin(wujiSay(t, f.skillFixture, 28, 2, 0)); got != "m1(i:2,s:8059)" || st.WuJi.Slots[1][0] != 3 {
		t.Fatalf("修为不够清格 = %q 栏2 %v", got, st.WuJi.Slots[1])
	}
	st.Faculty = 10000
	if got := wujiJoin(wujiSay(t, f.skillFixture, 28, 2, 0)); got != fmt.Sprintf(
		"P[1/1]{Faculty=5000} | m435(i:8,i:2) | m435(i:4,i:2,i:0,i:4,i:0) | rec-[1/1 196 行1] | rec-[1/1 196 行0] | %s | "+
			"m435(i:5,i:3,i:0,i:8) | V40/%d{CanUse=0} | V40/%d{CanUse=0}", wujiRecLine, base+1, base+2) {
		t.Fatalf("清格 =\n got: %s", got)
	}
	// 空格再清、整栏本来就空再清（下面单独测重置）：不动、不收钱、零帧。
	for _, args := range [][]float64{{28, 2, 0}, {24, 1}} {
		if got := wujiSay(t, f.skillFixture, int(args[0]), args[1:]...); len(got) != 0 || st.Faculty != 5000 || st.WuJi.Slots[0][1] != 0 {
			t.Fatalf("空格再清 %v 不该有动作: %q 修为 %d 栏1 %v", args, wujiJoin(got), st.Faculty, st.WuJi.Slots[0])
		}
	}
	st.Faculty = 29999
	if got := wujiJoin(wujiSay(t, f.skillFixture, 24, 2)); got != "m1(i:2,s:8059)" || !wujiBarWorn(st.WuJi.Slots[1]) {
		t.Fatalf("修为不够清栏 = %q 栏2 %v", got, st.WuJi.Slots[1])
	}
	st.Faculty = 40000
	if got := wujiJoin(wujiSay(t, f.skillFixture, 24, 2)); got !=
		"P[1/1]{Faculty=10000} | m435(i:8,i:2) | m435(i:4,i:2,i:0,i:0,i:0) | rec-[1/1 196 行0] | m435(i:5,i:3,i:0,i:0)" {
		t.Fatalf("清栏 = %q", got)
	}
	// 整栏已空再清：不动不收费。
	if got := wujiSay(t, f.skillFixture, 24, 2); len(got) != 0 || st.Faculty != 10000 {
		t.Fatalf("空栏再清不该收钱: %q 修为 %d", wujiJoin(got), st.Faculty)
	}
	// 重置全部格：100000 修为，两栏格子全收回、武技点退还。
	st.Faculty = 99999
	if got := wujiJoin(wujiSay(t, f.skillFixture, 27)); got != "m1(i:2,s:8059)" || len(st.WuJi.Slots[1]) != 3 {
		t.Fatalf("修为不够重置格 = %q 栏2 %v", got, st.WuJi.Slots[1])
	}
	st.JingMaiState.XueWei = []string{"xw_1001"}
	st.JingMaiState.WuJiSpent = 1
	st.Faculty = 200000
	if got := wujiJoin(wujiSay(t, f.skillFixture, 27)); got !=
		"P[1/1]{Faculty=100000} | P[1/1]{WuJiPoint=2} | m435(i:8,i:1) | m435(i:8,i:2) | m435(i:5,i:3,i:0,i:0)" {
		t.Fatalf("重置格 = %q", got)
	}
	if len(st.WuJi.Slots[0]) != 0 || len(st.WuJi.Slots[1]) != 0 || st.JingMaiState.WuJiSpent != 0 || f.pl.wujiRecRows != 0 {
		t.Fatalf("重置后栏1 %v 栏2 %v 已花 %d 记录行 %d", st.WuJi.Slots[0], st.WuJi.Slots[1], st.JingMaiState.WuJiSpent, f.pl.wujiRecRows)
	}
	// 没有格子再重置：不动不收费。
	if got := wujiSay(t, f.skillFixture, 27); len(got) != 0 || st.Faculty != 100000 {
		t.Fatalf("没格子再重置不该收钱: %q 修为 %d", wujiJoin(got), st.Faculty)
	}
}

// 激活：位图按 1<<(号−1)；同组互斥、别组并存；第二栏穿着的也在位图里；取消到空整段重推
// （全零）；不在 [wuji_action] 里的 / 没学的不能激活。
func TestWuJiActivate(t *testing.T) {
	f := newWuJiFixture(t)
	st := &f.pl.roleState
	const active = "m435(i:5,i:3,i:0,i:"
	st.WuJi.Learned = []int32{1, 2, 3, 5, 6}
	for _, tc := range []struct {
		sub  int
		id   float64
		want string
	}{
		{25, 5, active + "16)"}, // 1<<4
		{25, 5, ""},             // 已激活：没变化不发
		{25, 6, active + "32)"}, // 同组互斥：6 顶掉 5
	} {
		if got := wujiSay(t, f.skillFixture, tc.sub, tc.id); wujiJoin(got) != tc.want || len(st.WuJi.Active) > 1 {
			t.Fatalf("激活 %d = %q 激活集 %v, want %q", int(tc.id), wujiJoin(got), st.WuJi.Active, tc.want)
		}
	}
	// 没学的（7）不能激活；学了：分组 2 与分组 1 并存。
	if got := wujiSay(t, f.skillFixture, 25, 7); len(got) != 0 {
		t.Fatalf("没学的不该激活: %q", wujiJoin(got))
	}
	st.WuJi.Learned = append(st.WuJi.Learned, 7)
	if got := wujiJoin(wujiSay(t, f.skillFixture, 25, 7)); got != active+"96)" { // 32 | 64
		t.Fatalf("别组并存 = %q", got)
	}
	// 第二栏穿着 3（1<<2）：进位图（开格、穿戴走协议，变体行在这一步补齐）。
	wujiSay(t, f.skillFixture, 22, 2, 0)
	wujiSay(t, f.skillFixture, 23, 2, 3, 0)
	if got := wujiJoin(wujiSay(t, f.skillFixture, 25, 5)); got != active+"84)" { // 64 | 16 | 4
		t.Fatalf("穿着 + 激活 = %q", got)
	}
	// 不在 [wuji_action] 里的（栏 1 / 栏 2 的）不能激活。
	if got := wujiSay(t, f.skillFixture, 25, 3); len(got) != 0 {
		t.Fatalf("栏 2 的武技不该走激活: %q", wujiJoin(got))
	}
	if got := wujiJoin(wujiSay(t, f.skillFixture, 26, 5)); got != active+"68)" { // 64 | 4
		t.Fatalf("取消 5 = %q", got)
	}
	// 摘掉 3（清一格）后取消到空：位图整段重推（全零）。
	st.Faculty = 10000
	wujiSay(t, f.skillFixture, 28, 2, 0)
	if got := wujiJoin(wujiSay(t, f.skillFixture, 26, 7)); got != active+"0)" {
		t.Fatalf("取消到空 = %q", got)
	}
	if got := wujiSay(t, f.skillFixture, 26, 7); len(got) != 0 {
		t.Fatalf("没激活的再取消不该发: %q", wujiJoin(got))
	}
}

// 进场：记录海按格序推 SecondWearWuJiRec，wujiEnterSync 记下行数；之后清格按这个行数
// 倒序删再重推。
func TestWuJiEnterRecord(t *testing.T) {
	f := newWuJiFixture(t)
	st := &f.pl.roleState
	st.WuJi.Slots[1] = []int32{3, 0, 4}
	frames, err := entergen.MountSequenceFrames(f.s.enterContext(f.pl, true))
	if err != nil {
		t.Fatal(err)
	}
	pushed := 0
	for _, frame := range frames {
		if frame[0] == 0x11 && binary.LittleEndian.Uint16(frame[10:]) == wujiRecord() {
			pushed += int(binary.LittleEndian.Uint16(frame[14:]))
		}
	}
	if pushed != 2 {
		t.Fatalf("记录海推了 %d 行 SecondWearWuJiRec, want 2（空格不列）", pushed)
	}
	f.s.wujiEnterSync(f.pl)
	if f.pl.wujiRecRows != 2 {
		t.Fatalf("进场后记的行数 = %d, want 2", f.pl.wujiRecRows)
	}
	st.Faculty = 10000
	if got := wujiJoin(wujiSay(t, f.skillFixture, 28, 2, 0)); got !=
		"P[1/1]{Faculty=5000} | m435(i:8,i:2) | m435(i:4,i:2,i:0,i:0,i:4) | rec-[1/1 196 行1] | rec-[1/1 196 行0] | "+wujiRecLine+
			" | m435(i:5,i:3,i:0,i:8)" {
		t.Fatalf("进场后清格 = %q", got)
	}
}

// 变体行的 CanUse：没穿的武技变体不可用（登录建行与运行期同一口径），穿了才可用；
// 不是变体的技能不看这一层。
func TestWuJiVariantUsable(t *testing.T) {
	f := newWuJiFixture(t)
	st := &f.pl.roleState
	st.WuJi.Slots[1] = []int32{0}
	variant := rolestate.StarterSkill{ConfigID: f.variants[0], Level: 1}
	if f.s.skillRowUsable(*st, variant) {
		t.Fatal("没穿的武技变体不该可用")
	}
	if info, ok := f.s.skillRowInfo(*st, variant); !ok || info.Usable {
		t.Fatalf("登录建行口径：没穿的变体 Usable 应为假（ok=%t usable=%t）", ok, info.Usable)
	}
	// 表里唯一不带 wuji_ 前缀的替换技能（4 的 CS_slzp_lzs03_hide：本体招式的伴生隐藏招式）
	// 不归武技管——没穿 4 也可用，穿 4 也不把它当变体补进行。
	if !f.s.wujiVariantUsable(st, "CS_slzp_lzs03_hide") {
		t.Fatal("不带 wuji_ 前缀的替换技能不该按武技变体管")
	}
	catalog := f.s.skillCatalog()
	for _, id := range catalog.IDs() { // 目录里随便一个不是变体的技能
		if id == f.variants[0] || id == f.variants[1] {
			continue
		}
		def, err := catalog.Definition(id, 1)
		if err != nil {
			continue
		}
		want := f.s.skillUsable(st, strconv.Itoa(def.UseLimit))
		if got := f.s.skillRowUsable(*st, rolestate.StarterSkill{ConfigID: id, Level: 1}); got != want {
			t.Fatalf("不是变体的技能 %s 可用性 = %t, want %t", id, got, want)
		}
		break
	}
	wujiSay(t, f.skillFixture, 23, 2, 3, 0)
	if !f.s.skillRowUsable(*st, variant) {
		t.Fatal("穿上的武技变体应可用")
	}
	if info, ok := f.s.skillRowInfo(*st, variant); !ok || !info.Usable {
		t.Fatalf("穿上后 Usable 应为真（ok=%t）", ok)
	}
}

// 分流与缺参：缺参数 / 非数值参数不收；表外的子令只留痕；默认学会不盖已有的清单。
func TestWuJiDispatch(t *testing.T) {
	f := newWuJiFixture(t)
	st := &f.pl.roleState
	for _, values := range [][]entergen.CustomInboundValue{
		{customInt(22)}, // 解锁格缺格下标
		{customInt(23), customInt(2), customInt(3)}, // 穿戴缺格
		{customInt(25), customStr("x")},             // 激活的武技号不是数值
		{customInt(29)},                             // 表外子令
		{customInt(1), customInt(0)},                // 经脉子令不经武技
	} {
		f.s.handleJingMaiCultivate(f.pl, customMsg(150, values...))
		if got := f.take(); len(got) != 0 {
			t.Fatalf("150 %v 不该有应答: %q", values, wujiJoin(jmText(t, got)))
		}
	}
	if len(st.WuJi.Learned) != 3 {
		t.Fatalf("受理 150 时该落默认学会清单: %v", st.WuJi.Learned)
	}
	st.WuJi.Learned = []int32{1}
	wujiSay(t, f.skillFixture, 21)
	if learned := st.WuJi.Learned; len(learned) != 1 {
		t.Fatalf("已有已学清单不该被默认清单盖掉: %v", learned)
	}
}

// 目录缺席（数据根没有武技表）：150/21 不回。
func TestWuJiNoCatalog(t *testing.T) {
	f := withJingMaiHost(t)
	wujidata.Override(wujidata.Parse(nil, nil, nil))
	t.Cleanup(wujidata.ResetCache)
	if got := wujiSay(t, f, 21); len(got) != 0 {
		t.Fatalf("目录缺席不该回: %q", wujiJoin(got))
	}
}

// GM：读数、直接学会、不花武技点开格、复位。
func TestGmWuJiCommand(t *testing.T) {
	f := newWuJiFixture(t)
	st := &f.pl.roleState
	if out := wujiGM(t, f, "status"); !strings.Contains(out, "已学 3（目录 7）武技点 0/0 栏1[] 栏2[] 激活[] 记录行 0") {
		t.Fatalf("status = %q", out)
	}
	if got := f.take(); len(got) != 0 {
		t.Fatalf("status 不该推帧: %q", wujiJoin(jmText(t, got)))
	}
	if out := wujiGM(t, f, "learn", "4"); !strings.Contains(out, "学会武技 4（wj_f，栏 2）") {
		t.Fatalf("learn = %q", out)
	}
	if got := wujiJoin(jmText(t, f.take())); got != "m435(i:8,i:1) | m435(i:8,i:2) | m435(i:6,i:0,i:15) | m435(i:5,i:3,i:0,i:0)" {
		t.Fatalf("learn 后面板 = %q", got)
	}
	if out := wujiGM(t, f, "learn", "99"); !strings.Contains(out, "没有 99 这个武技") {
		t.Fatalf("learn 越界 = %q", out)
	}
	f.take()
	// 开格：指定栏与格数（第三格要 1 点，直接记成已花）；缺省两栏开满。
	if out := wujiGM(t, f, "open", "2", "3"); !strings.Contains(out, "开格 栏1 0/8 栏2 3/64（武技点已花 1）") {
		t.Fatalf("open = %q", out)
	}
	if got := wujiJoin(jmText(t, f.take())); got != "P[1/1]{WuJiPoint=0} | m435(i:8,i:1) | m435(i:8,i:2) | m435(i:6,i:0,i:15) | "+
		"m435(i:4,i:2,i:0,i:0,i:0) | m435(i:5,i:3,i:0,i:0)" {
		t.Fatalf("open 后面板 = %q", got)
	}
	// 开满：栏 2 四页 64 格（客户端 form_wuxue_skill 的 WUJI_EFFECT_NUM × WUJI_PAGE_TOTAL_NUM，
	// 与真表 wujibox_need 的 64 档对上）；夹具格价只到第 8 档，之后按 0。
	if out := wujiGM(t, f, "open"); !strings.Contains(out, "开格 栏1 8/8 栏2 64/64（武技点已花 48）") {
		t.Fatalf("open 两栏 = %q", out)
	}
	f.take()
	// 复位：已学回落默认清单、格子全收回。
	if out := wujiGM(t, f, "reset"); !strings.Contains(out, "面板已复位") ||
		!strings.Contains(out, "已学 3（目录 7）") {
		t.Fatalf("reset = %q", out)
	}
	if got := wujiJoin(jmText(t, f.take())); got != "P[1/1]{WuJiPoint=0} | m435(i:8,i:1) | m435(i:8,i:2) | m435(i:6,i:0,i:7) | m435(i:5,i:3,i:0,i:0)" {
		t.Fatalf("reset 后面板 = %q", got)
	}
	if len(st.WuJi.Slots[0]) != 0 || len(st.WuJi.Slots[1]) != 0 || st.JingMaiState.WuJiSpent != 0 {
		t.Fatalf("reset 后栏1 %v 栏2 %v 已花 %d", st.WuJi.Slots[0], st.WuJi.Slots[1], st.JingMaiState.WuJiSpent)
	}
	for _, args := range [][]string{{"learn"}, {"nope"}} {
		if out := wujiGM(t, f, args...); !strings.HasPrefix(out, ">usage: gm wuji tester [status | learn <武技号> | open [栏 [格数]] | reset]") {
			t.Fatalf("用法 %v = %q", args, out)
		}
	}
}
