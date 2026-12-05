package fssoloworld

// jingmai_test.go 经脉宿主接线（jingmai.go）：目录登记、C2S 150/161/160 受理
// 帧序、每秒结算、GM 读数与动作、登录按内功层补开穴位。断言面是可读化的
// 帧序（jmText）。
//
// 夹具与 internal/jingmai 同形：jm_a（1~9 级，MaxHPAdd/StaAdd 随级倍增，100
// 真气/级）、jm_b（1 级）；穴位 xw_1001 由内功 ng_x 5 层开通；奇珍 q_t1
//（jm_a，StaAdd；碎银档 0 穴位最大 1 档，药引 10000 文/件）。

import (
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/fivedim"
	"github.com/lizhanyin/9yin-server-go/internal/jingmai"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

func jingMaiHostFixtureFiles() map[string]string {
	varprop, packs := "", ""
	for lv := 1; lv <= 9; lv++ {
		varprop += "[" + strconv.Itoa(101000+lv) + "]\nLevel=" + strconv.Itoa(lv) + "\n@PropModifyPackRec=" + strconv.Itoa(99+lv) + "\n"
		packs += "[" + strconv.Itoa(99+lv) + "]\nr=,MaxHPAdd," + strconv.Itoa(10*lv) + ",0\nr=,StaAdd," + strconv.Itoa(2*lv) + ",0\n"
	}
	varprop += "[102001]\nLevel=1\n@PropModifyPackRec=201\n"
	packs += "[201]\nr=,MaxHPAdd,30,0\nr=,MaxParryAdd,5,0\n"
	levels := ""
	for lv := 1; lv <= 9; lv++ {
		levels += "r=" + strconv.Itoa(lv) + "," + strconv.Itoa(100*lv) + ",43,\n"
	}
	return map[string]string{
		"share/skill/jingmai/jingmai.ini": "[jm_a]\nItemType=1003\nName=甲经\nStaticData=1\nscript=JingMai\n" +
			"[jm_b]\nItemType=1003\nName=乙经\nStaticData=2\nscript=JingMai\n",
		"share/skill/jingmai/jingmai_static.ini":        "[1]\nMinVarPropNo=101001\nMaxVarPropNo=101009\n[2]\nMinVarPropNo=102001\nMaxVarPropNo=102001\n",
		"share/skill/jingmai/jingmai_varprop.ini":       varprop,
		"share/faculty/wuxuelevelinfo.ini":              "[jm_a]\n" + levels + "[jm_b]\nr=1,60,43,\n",
		"share/skill/xuewei/xuewei.ini":                 "[xw_1001]\nItemType=1004\nName=穴一\nStaticData=7\nscript=XueWei\n",
		"share/skill/xuewei/xuewei_activerule.ini":      "[ng_x]\nr=5;xw_1001\n",
		"share/skill/xuewei/xuewei_static.ini":          "[7]\nMinVarPropNo=1010107\nMaxVarPropNo=1010107\n",
		"share/skill/jingmai/wuji.ini":                  "[wuji_info]\nResetCost=100000\n[xuewei_wuji]\nxw_1001=2\n",
		"share/modifypack/proppack.ini":                 packs,
		"share/skill/jingmai/zhenqi.ini":                "[power_zhenqi]\n0=100000\n1=89040\n[zhenqi_modify]\ndamage_ratio=0.1\nvip_ratio=5\n",
		"share/skill/jingmai/tonic_step.ini":            "[1]\nStaAdd=1\nMaxHPAdd=10\n[3]\nStaAdd=3\n[5]\nStaAdd=5\n",
		"share/skill/jingmai/tonic_suiyin_max_info.ini": "[jm_a]\nr=0,1,q_t1\nr=10,3,q_t1\nr=20,5,q_t1\nTonicList=q_t1\n",
		"share/skill/jingmai/tonic_yinzi_max_info.ini":  "[jm_a]\nr=0,3,q_t1\nr=13,5,q_t1\n",
		"share/item/tool_item.ini": "[q_t1]\nscript=Tonic\nName=测试珍宝\njingmai=jm_a\npropadd=StaAdd\nuseprice=10000\nToolUseEffect=qizhen_t1\n" +
			"[q_t2]\nscript=Tonic\nName=未开通经脉的珍宝\njingmai=jm_b\npropadd=MaxHPAdd\nuseprice=10000\n",
	}
}

// withJingMaiHost 夹具服务器＋玩家，经脉目录改从夹具数据根装载。
func withJingMaiHost(t *testing.T) *skillFixture {
	t.Helper()
	return withJingMaiHostFiles(t, jingMaiHostFixtureFiles())
}

// withJingMaiHostFiles 同上，数据根的文件由调用方给（在夹具上加表的用例：
// itemxuewei_test.go）。
func withJingMaiHostFiles(t *testing.T, files map[string]string) *skillFixture {
	t.Helper()
	f := newSkillFixture(t)
	root := t.TempDir()
	for name, body := range files {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	oldRoots := jingMaiRoots
	jingMaiRoots = func() []string { return []string{root} }
	resetJingMaiSystem()
	t.Cleanup(func() {
		jingMaiRoots = oldRoots
		resetJingMaiSystem()
	})
	if f.s.jingMaiSystemOf() == nil {
		t.Fatal("夹具经脉目录装载失败")
	}
	if jingmai.Default() == nil || fivedim.Meridian() == nil || fivedim.Default() == nil || fivedim.Default().Count() != 10 {
		t.Fatal("经脉系统没登记为缺省（经脉本体 / 五维经脉来源 / 档目录）")
	}
	// 客户端认定的面板＝登录整推后的这一份（paneldelta.go）：此后的经脉重推只
	// 推相对它的变化位。
	f.s.markPanelSynced(f.pl)
	return f
}

// jmText 下行帧 → 可读串：0x10 帧记 P{名=值,…}（视图对象帧前缀 V<视图>/<行>），
// 0x1E 记 m<号>(…)，0x18 记 row<视图>/<行>，0x11 / 0x12 记录行记 rec±[对象/
// 属主 表 行]，其余记 op。
func jmText(t *testing.T, frames [][]byte) []string {
	t.Helper()
	le16 := func(b []byte, off int) int { return int(binary.LittleEndian.Uint16(b[off:])) }
	le32 := func(b []byte, off int) uint32 { return binary.LittleEndian.Uint32(b[off:]) }
	out := make([]string, 0, len(frames))
	for _, frame := range frames {
		if len(frame) == 0 {
			out = append(out, "<空帧>")
			continue
		}
		switch frame[0] {
		case 0x10:
			prefix := fmt.Sprintf("P[%d/%d]", le32(frame, 2), le32(frame, 6))
			if frame[1] == 1 {
				prefix = fmt.Sprintf("V%d/%d", le32(frame, 2), le32(frame, 6))
			}
			var props []string
			for i, off := 0, 12; i < le16(frame, 10); i++ {
				entry, ok := clientdata.PropertyByIndex(le16(frame, off))
				if !ok {
					t.Fatalf("未知属性 idx=%d", le16(frame, off))
				}
				off += 2
				var value string
				switch entry.Type {
				case clientdata.WireByte:
					value = strconv.Itoa(int(frame[off]))
					off++
				case clientdata.WireWord:
					value = strconv.Itoa(le16(frame, off))
					off += 2
				case clientdata.WireInt32:
					value = strconv.Itoa(int(int32(le32(frame, off))))
					off += 4
				case clientdata.WireInt64:
					value = strconv.FormatInt(int64(binary.LittleEndian.Uint64(frame[off:])), 10)
					off += 8
				case clientdata.WireFloat32:
					value = fmt.Sprintf("%.3f", float32(le32(frame, off)))
					off += 4
				case clientdata.WireString:
					length := int(le32(frame, off))
					value = string(frame[off+4 : off+4+length-1])
					off += 4 + length
				case clientdata.WireObject:
					value = fmt.Sprintf("o:%d/%d", le32(frame, off), le32(frame, off+4))
					off += 8
				default:
					t.Fatalf("属性 %s 未覆盖的线型 %v", entry.Name, entry.Type)
				}
				props = append(props, entry.Name+"="+value)
			}
			out = append(out, prefix+"{"+strings.Join(props, ",")+"}")
		case 0x1E:
			message, err := entergen.ParseCustomMessage(frame)
			if err != nil || len(message.Values) == 0 {
				t.Fatalf("自定义帧解码失败: %v", err)
			}
			parts := make([]string, 0, len(message.Values)-1)
			for _, value := range message.Values[1:] {
				switch value.Type {
				case 2:
					parts = append(parts, fmt.Sprintf("i:%d", value.Int32))
				case 3:
					parts = append(parts, fmt.Sprintf("l:%d", value.Int64))
				case 6:
					parts = append(parts, "s:"+value.Text)
				case 8:
					parts = append(parts, fmt.Sprintf("o:%d/%d", binary.LittleEndian.Uint32(value.Raw[:]), binary.LittleEndian.Uint32(value.Raw[4:])))
				default:
					parts = append(parts, fmt.Sprintf("tag%d", value.Type))
				}
			}
			out = append(out, fmt.Sprintf("m%d(%s)", message.Values[0].Int32, strings.Join(parts, ",")))
		case 0x18:
			out = append(out, fmt.Sprintf("row%d/%d", le16(frame, 1), le16(frame, 3)))
		case 0x11:
			out = append(out, fmt.Sprintf("rec+[%d/%d %d 行%d]", le32(frame, 2), le32(frame, 6), le16(frame, 10), le16(frame, 12)))
		case 0x12:
			out = append(out, fmt.Sprintf("rec-[%d/%d %d 行%d]", le32(frame, 2), le32(frame, 6), le16(frame, 10), le16(frame, 12)))
		case 0x19:
			out = append(out, "bag-")
		case 0x15:
			out = append(out, fmt.Sprintf("view%d", le16(frame, 1)))
		default:
			out = append(out, fmt.Sprintf("op%02X", frame[0]))
		}
	}
	return out
}

func assertJM(t *testing.T, frames [][]byte, want string) {
	t.Helper()
	if got := strings.Join(jmText(t, frames), " | "); got != want {
		t.Errorf("帧序不符:\n got: %s\nwant: %s", got, want)
	}
}

// jingMaiGM 跑一条 gm jingmai 子命令，回 echo 行。
func jingMaiGM(t *testing.T, s *Server, pl *Player, args ...string) string {
	t.Helper()
	client, server := net.Pipe()
	defer client.Close()
	done := make(chan string, 1)
	go func() {
		out, _ := io.ReadAll(client)
		done <- string(out)
	}()
	s.gmJingMaiCommand(server, pl, "tester", append([]string{"jingmai", "tester"}, args...))
	server.Close()
	return <-done
}

func fiveGM(t *testing.T, s *Server, pl *Player) string {
	t.Helper()
	client, server := net.Pipe()
	defer client.Close()
	done := make(chan string, 1)
	go func() {
		out, _ := io.ReadAll(client)
		done <- string(out)
	}()
	s.gmFiveCommand(server, pl, "tester")
	server.Close()
	return <-done
}

func cultivateMessage(sub int32, id string) entergen.CustomInbound {
	return entergen.CustomInbound{Values: []entergen.CustomInboundValue{
		{Type: 2, Int32: clientCustomJingMaiCultivate}, {Type: 2, Int32: sub}, {Type: 6, Text: id},
	}}
}

func activeMessage(sub int32, id string) entergen.CustomInbound {
	return entergen.CustomInbound{Values: []entergen.CustomInboundValue{
		{Type: 2, Int32: clientCustomJingMaiActive}, {Type: 2, Int32: sub}, {Type: 6, Text: id},
	}}
}

// TestJingMaiHostCultivate 开通 → 设修炼（自动激活）→ 取消 / 再激活 → 停修
// → 刷新。帧序照官服（完整引导-女 t=566.68 激活、t=578.55 设修炼）。
func TestJingMaiHostCultivate(t *testing.T) {
	f := withJingMaiHost(t)
	s, pl := f.s, f.pl
	if got := jingMaiGM(t, s, pl, "open", "jm_a"); !strings.Contains(got, "新开通 1 条（共 1 条，总等级 1）") {
		t.Fatalf("open 回执 = %q", got)
	}
	assertJM(t, f.take(), "row45/1 | V45/1{MaxLevel=9} | P[1/1]{JingMaiTotalLevel=1}")
	if got := jingMaiGM(t, s, pl, "open", "jm_a"); !strings.Contains(got, "新开通 0 条") {
		t.Fatalf("重复 open 回执 = %q", got)
	}
	assertJM(t, f.take(), "")

	// 设修炼：CurJingMai / LastJingMai → m1「开始修炼」→ 首次自动激活（表行 →
	// m1「经脉已激活」→ 相对客户端认定面板变化的位 → 当前血蓝）。jm_a 1 级：
	// StaAdd 2（体魄的 ×7 进 MaxHP 的 X 位：0 → 14，VaDef 0 → 1）、MaxHPAdd = 直写
	// 10（0 → 10）；没变的推导位（MaxMP 55）不再推。生存态就地建：满血 24、蓝 55。
	s.dispatchCustom(pl, cultivateMessage(1, "jm_a"))
	assertJM(t, f.take(), "P[1/1]{CurJingMai=jm_a} | P[1/1]{LastJingMai=jm_a} | m1(i:1,s:8203,s:jm_a) | "+
		"rec+[1/1 162 行0] | m1(i:1,s:8207,s:jm_a) | P[1/1]{MaxHP=14} | P[1/1]{VaDef=1}"+
		" | P[1/1]{StaAdd=2} | P[1/1]{MaxHPAdd=10} | "+vitalsText(100, 24, 100, 55))

	// 取消激活：变化的位回到无经脉的值（归 0 的照推）→ 当前血蓝 → 删表行。
	s.dispatchCustom(pl, activeMessage(2, "jm_a"))
	assertJM(t, f.take(), "P[1/1]{MaxHP=0} | P[1/1]{VaDef=0} | P[1/1]{StaAdd=0} | P[1/1]{MaxHPAdd=0} | "+
		vitalsText(100, 24, 100, 55)+" | rec-[1/1 162 行0]")
	// 再激活：变化的位 → 当前血蓝 → 表行 → 提示。
	s.dispatchCustom(pl, activeMessage(1, "jm_a"))
	assertJM(t, f.take(), "P[1/1]{MaxHP=14} | P[1/1]{VaDef=1} | P[1/1]{StaAdd=2} | P[1/1]{MaxHPAdd=10} | "+
		vitalsText(100, 24, 100, 55)+" | rec+[1/1 162 行0] | m1(i:1,s:8207,s:jm_a)")
	// 未开通的经脉：零应答。
	s.dispatchCustom(pl, activeMessage(1, "jm_ghost"))
	s.dispatchCustom(pl, cultivateMessage(1, "jm_ghost"))
	assertJM(t, f.take(), "")

	// 停修炼。
	s.dispatchCustom(pl, cultivateMessage(1, ""))
	assertJM(t, f.take(), "P[1/1]{CurJingMai=}")
	// 刷新真气：八件套。
	s.dispatchCustom(pl, cultivateMessage(2, ""))
	assertJM(t, f.take(), "P[1/1]{CurJingMai=,LastJingMai=jm_a,JingMaiTotalLevel=1,jmActCount=3,"+
		"ZhenQiDayValue=0,ZQPLValue=100000,ZQActlValue=0,ZQUnUsedValue=0}")
	// 畸形：零应答。
	s.dispatchCustom(pl, entergen.CustomInbound{Values: []entergen.CustomInboundValue{{Type: 2, Int32: clientCustomJingMaiCultivate}}})
	s.dispatchCustom(pl, activeMessage(7, "jm_a"))
	assertJM(t, f.take(), "")
}

// TestJingMaiHostTick 每秒结算：43 真气/分，攒满一批（10 点 ≈ 14 秒）才入账并
// 推帧；攒够 100 点升 2 级（Level/TotalFillValue → 总等级 → 得真气提示 →
// 真气属性 → m435 → 加成位）。
func TestJingMaiHostTick(t *testing.T) {
	f := withJingMaiHost(t)
	s, pl := f.s, f.pl
	jingMaiGM(t, s, pl, "open", "jm_a")
	s.dispatchCustom(pl, cultivateMessage(1, "jm_a"))
	f.take()
	sys := s.jingMaiSystemOf()
	// 没攒满一批：只攒零头，零帧。
	for i := 0; i < 13; i++ {
		s.jingMaiTickPlayer(pl, sys)
	}
	if pl.jingMai.credit >= float64(jingMaiTickBatch) {
		t.Fatalf("13 秒零头 = %v", pl.jingMai.credit)
	}
	assertJM(t, f.take(), "")
	s.jingMaiTickPlayer(pl, sys)
	assertJM(t, f.take(), "V45/1{CurFillValue=10} | m1(i:2,s:8065,s:jm_a,i:10) | "+
		"P[1/1]{ZhenQiDayValue=10,ZhenQiDayLast=99990} | m435(i:2)")
	// 走全表 tick（PlOnline ＋ 有存档才结算）。
	pl.State = PlOffline
	s.jingMaiTick()
	assertJM(t, f.take(), "")
	pl.State = PlOnline
	flush := func() [][]byte {
		t.Helper()
		for i := 0; i < 20; i++ {
			s.jingMaiTickPlayer(pl, sys)
			if frames := f.take(); len(frames) > 0 {
				return frames
			}
		}
		t.Fatal("20 秒内没攒满一批")
		return nil
	}
	for batch := 0; batch < 8; batch++ {
		flush()
	}
	if row := jingmai.Row(&pl.roleState, "jm_a"); row.Fill != 90 || row.Level != 1 {
		t.Fatalf("9 批后行 = %+v", *row)
	}
	// 第 10 批攒满 100 升层。
	// 升层：StaAdd 2 → 4、MaxHPAdd 10 → 20（MaxHP 14 → 28、VaDef 1 → 2）→ 总上限
	// 48，当前血保留 24（50%）。只推这四个变化的位。
	assertJM(t, flush(), "V45/1{CurFillValue=0,Level=2,TotalFillValue=200} | P[1/1]{JingMaiTotalLevel=2} | "+
		"m1(i:2,s:8065,s:jm_a,i:10) | P[1/1]{ZhenQiDayValue=100,ZhenQiDayLast=99900} | m435(i:2) | "+
		"P[1/1]{MaxHP=28} | P[1/1]{VaDef=2} | P[1/1]{StaAdd=4} | P[1/1]{MaxHPAdd=20} | "+vitalsText(50, 24, 100, 55))
	if row := jingmai.Row(&pl.roleState, "jm_a"); row.Level != 2 || row.Fill != 0 || row.VarPropNo != 101002 {
		t.Fatalf("升层后行 = %+v", *row)
	}
	// 停修后零头作废、不再结算。
	s.dispatchCustom(pl, cultivateMessage(1, ""))
	f.take()
	s.jingMaiTickPlayer(pl, sys)
	if pl.jingMai.credit != 0 {
		t.Fatalf("停修后零头 = %v", pl.jingMai.credit)
	}
	assertJM(t, f.take(), "")
}

// TestJingMaiHostTonic 服用奇珍：C2S 160 与 GM 同一条路。帧序照官服 t=640.68：
// 扣钱 → 背包扣件 → plug_record → m1 花费 → m1 效果 → m434 → m24 → 加成位。
func TestJingMaiHostTonic(t *testing.T) {
	f := withJingMaiHost(t)
	s, pl := f.s, f.pl
	st := &pl.roleState
	jingMaiGM(t, s, pl, "open", "jm_a")
	s.dispatchCustom(pl, cultivateMessage(1, "jm_a"))
	f.take()
	use := func(item string, capital, count int32) {
		s.dispatchCustom(pl, entergen.CustomInbound{Values: []entergen.CustomInboundValue{
			{Type: 2, Int32: clientCustomTonicUse}, {Type: 2, Int32: tonicSubUse},
			{Type: 6, Text: item}, {Type: 2, Int32: capital}, {Type: 2, Int32: count},
		}})
	}
	// 没有道具 / 钱不够：零应答、不动状态。
	use("q_t1", tonicCapitalSilver, 1)
	if st.Money != 0 || len(st.JingMaiState.Tonics) != 0 {
		t.Fatalf("无道具服用改了状态: money=%d tonics=%v", st.Money, st.JingMaiState.Tonics)
	}
	assertJM(t, f.take(), "")

	// GM give：发 2 件与 20000 文药引钱 → 随后走 C2S 160 同路。珍宝随机恒取
	// 最小（进程级系统，用例内换、结束恢复）。
	sys := s.jingMaiSystemOf()
	sys.Rand = func(n int64) int64 { return 0 }
	t.Cleanup(func() { sys.Rand = nil })
	got := jingMaiGM(t, s, pl, "tonic", "q_t1", "suiyin", "2", "give")
	if !strings.Contains(got, "q_t1 ×2（最大档 1）→ StaAdd=1(q_t1)") {
		t.Fatalf("tonic 回执 = %q", got)
	}
	text := strings.Join(jmText(t, f.take()), " | ")
	// 发道具：背包行三元组（预清 → 行 → 清）；发钱：CapitalType1。随后是 C2S 160
	// 同路的整簇（官服 t=640.680 序：背包扣件 → 扣钱 → plug_record → m1 ×2 →
	// m434 → m24 特效原名 → 加成位）。
	const givePrefix = "bag- | row2/1 | bag- | P[1/1]{CapitalType1=20000} | "
	// 珍宝 StaAdd +1 → 体魄加成 2 → 3：MaxHP 14 → 21、VaDef 1 → 2；总上限 31，当前
	// 血保留 24（77%）。只推这三个变化的位。
	useCluster := "bag- | row2/1 | bag- | bag- | bag- | P[1/1]{CapitalType1=0} | rec+[45/1 419 行0] | " +
		"m1(i:1,s:8214,i:20000) | m1(i:1,s:82145,s:StaAdd,i:1) | m434() | m24(o:1/1,i:40,s:qizhen_t1) | " +
		"P[1/1]{MaxHP=21} | P[1/1]{VaDef=2} | P[1/1]{StaAdd=3} | " + vitalsText(77, 24, 100, 55)
	if text != givePrefix+useCluster {
		t.Fatalf("give＋服用帧序 = %s", text)
	}
	if len(st.JingMaiState.Tonics) != 1 || st.JingMaiState.Tonics[0] != (rolestate.TonicRecord{JingMai: "jm_a", Prop: "StaAdd", Value: 1, Item: "q_t1"}) {
		t.Fatalf("珍宝记录 = %+v", st.JingMaiState.Tonics)
	}
	if st.Money != 0 || len(st.BagItems) != 0 {
		t.Fatalf("服用后 money=%d bag=%d", st.Money, len(st.BagItems))
	}
	// 再服一次（银子档、1 件）：记录重写＝删 1 行加 1 行；银子档只换更好的。
	st.Money, st.OfficialSilver = 10000, 10000
	_, push, err := s.grantBagItem(pl, "q_t1", 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	s.sendFrames(pl, push)
	f.take()
	use("q_t1", tonicCapitalSilverCard, 1)
	text = strings.Join(jmText(t, f.take()), " | ")
	rest := text
	for _, want := range []string{
		"bag-", "P[1/1]{CapitalType2=0}", "rec-[45/1 419 行0]", "rec+[45/1 419 行0]",
		"m1(i:1,s:8214,i:10000)", "m1(i:1,s:82145,s:StaAdd,i:1)", "m434()", "m24(o:1/1,i:40,s:qizhen_t1)",
	} {
		if i := strings.Index(rest, want); i < 0 {
			t.Fatalf("银子档帧序缺 %q: %s", want, rest)
		} else {
			rest = rest[i+len(want):]
		}
	}
	// 未开通经脉的珍宝：拒绝。
	use("q_t2", tonicCapitalSilver, 1)
	assertJM(t, f.take(), "")
	// 银票（货币 4）本服没有：拒绝。
	use("q_t1", tonicCapitalBindCard, 1)
	assertJM(t, f.take(), "")
}

// TestJingMaiHostGM GM 读数与动作：info / list / level / actlimit / power /
// zhenqi / gm five。
func TestJingMaiHostGM(t *testing.T) {
	f := withJingMaiHost(t)
	s, pl := f.s, f.pl
	st := &pl.roleState
	if got := fiveGM(t, s, pl); !strings.Contains(got, "running=无 base=0/0/0/0/0 equip=0/0/0/0/0 neigong=0/0/0/0/0 jingmai=0/0/0/0/0 total=0/0/0/0/0 add=0/0/0/0/0 applied=0") {
		t.Fatalf("gm five = %q", got)
	}
	jingMaiGM(t, s, pl, "open", "all")
	f.take()
	if len(st.JingMai) != 2 {
		t.Fatalf("open all 开通 %d 条", len(st.JingMai))
	}
	s.dispatchCustom(pl, cultivateMessage(1, "jm_a"))
	f.take()
	if got := fiveGM(t, s, pl); !strings.Contains(got, "jingmai=0/0/0/0/2 total=0/0/0/0/2 add=0/0/0/0/2 applied=1 missing=0 deferred=0") {
		t.Fatalf("gm five = %q", got)
	}
	if got := jingMaiGM(t, s, pl, "info"); !strings.Contains(got, "cur=jm_a active=[jm_a]/3 totalLevel=2 zhenqi=today 0/100000 last 100000 extra 0 bank 0 xuewei=0 tonics=0 wuji=0/0 bonus=StaAdd,MaxHPAdd") {
		t.Fatalf("info = %q", got)
	}
	if got := jingMaiGM(t, s, pl, "list"); got != ">jm_a 1/9 active fill=0/100 cap=9\r>jm_b 1/1 - fill=0/60 cap=1\r" {
		t.Fatalf("list = %q", got)
	}
	// 直设周天 5：升层帧 → 总等级 → 已激活的加成位。
	if got := jingMaiGM(t, s, pl, "level", "jm_a", "5"); !strings.Contains(got, "jm_a 周天 5（层上限 9）") {
		t.Fatalf("level = %q", got)
	}
	// 周天 5：StaAdd 2 → 10、MaxHPAdd 10 → 50（MaxHP 14 → 70、VaDef 1 → 5）→ 总上限
	// 120，当前血保留 24（20%）。
	assertJM(t, f.take(), "V45/1{CurFillValue=0,Level=5,TotalFillValue=500} | P[1/1]{JingMaiTotalLevel=6} | "+
		"P[1/1]{MaxHP=70} | P[1/1]{VaDef=5} | P[1/1]{StaAdd=10} | P[1/1]{MaxHPAdd=50} | "+vitalsText(20, 24, 100, 55))
	// 实力等级 → 配额档（zhenqi.ini：1 级 89040）：钉住实力点数后实力 / 称号
	// 两帧 ＋ 配额与今日剩余（powerlevel.go；单属性帧，不再推八件套）。
	if got := jingMaiGM(t, s, pl, "power", "1"); !strings.Contains(got, "实力 1 级 → 每日真气配额 89040") {
		t.Fatalf("power = %q", got)
	}
	assertJM(t, f.take(), "P[1/1]{PowerLevel=1} | P[1/1]{LevelTitle=title001} | P[1/1]{ZQPLValue=89040} | P[1/1]{ZhenQiDayLast=89040}")
	// 真气入账 10 点：进度 → 今日已得与剩余（追加额度 10 后剩余回到配额）→ m435
	// → 八件套（ZQActlValue=10）。
	if got := jingMaiGM(t, s, pl, "zhenqi", "10"); !strings.Contains(got, "入账 10（周天 5，进度 10/500）") {
		t.Fatalf("zhenqi = %q", got)
	}
	assertJM(t, f.take(), "V45/1{CurFillValue=10} | m1(i:2,s:8065,s:jm_a,i:10) | P[1/1]{ZhenQiDayValue=10,ZhenQiDayLast=89040} | m435(i:2) | "+
		"P[1/1]{CurJingMai=jm_a,LastJingMai=jm_a,JingMaiTotalLevel=6,jmActCount=3,ZhenQiDayValue=10,ZQPLValue=89040,ZQActlValue=10,ZQUnUsedValue=0}")
	// 条数上限收到 1：多出的激活从后往前摘（加成位归零 → 表重写 → jmActCount）。
	s.dispatchCustom(pl, activeMessage(1, "jm_b"))
	f.take()
	if got := jingMaiGM(t, s, pl, "actlimit", "1"); !strings.Contains(got, "active=[jm_a]") {
		t.Fatalf("actlimit = %q", got)
	}
	// 摘掉 jm_b（MaxHPAdd 30、MaxParryAdd 5）：两个加成位归到只剩 jm_a 的值；推导
	// 位没变（jm_b 不给五维），不出帧。
	assertJM(t, f.take(), "P[1/1]{MaxHPAdd=50} | P[1/1]{MaxParryAdd=0} | "+
		vitalsText(20, 24, 100, 55)+
		" | rec-[1/1 162 行1] | rec-[1/1 162 行0] | rec+[1/1 162 行0] | P[1/1]{jmActCount=1}")
	// 开穴：每穴一条 View44 行；穴位冲开的奖励＝武技点两帧（MaxWuJiPoint →
	// WuJiPoint）。
	if got := jingMaiGM(t, s, pl, "xuewei", "xw_1001"); !strings.Contains(got, "新打通 1 穴（共 1 穴）") {
		t.Fatalf("xuewei = %q", got)
	}
	assertJM(t, f.take(), "row44/1 | P[1/1]{MaxWuJiPoint=2} | P[1/1]{WuJiPoint=2}")
	if got := jingMaiGM(t, s, pl, "info"); !strings.Contains(got, "xuewei=1 tonics=0 wuji=2/2 ") {
		t.Fatalf("info = %q", got)
	}
	if got := jingMaiGM(t, s, pl, "wujispent", "1"); !strings.Contains(got, "已花 1 → WuJiPoint=1/2") {
		t.Fatalf("wujispent = %q", got)
	}
	assertJM(t, f.take(), "P[1/1]{MaxWuJiPoint=2} | P[1/1]{WuJiPoint=1}")
	// 重复打通：零应答，武技点不变。
	jingMaiGM(t, s, pl, "xuewei", "xw_1001")
	assertJM(t, f.take(), "")
	if got := jingMaiGM(t, s, pl, "bogus"); !strings.HasPrefix(got, ">usage: gm jingmai") {
		t.Fatalf("usage = %q", got)
	}
}

// TestJingMaiHostLoginPrepare 登录按内功层数补开穴位（不发帧）；内功升级后
// 走同一条规则并推 View44 行。
func TestJingMaiHostLoginPrepare(t *testing.T) {
	f := withJingMaiHost(t)
	s, pl := f.s, f.pl
	st := &pl.roleState
	st.NeiGong = []rolestate.NeiGongBook{{ConfigID: "ng_x", Level: 4}}
	s.jingMaiLoginPrepare(pl)
	s.jingMaiOnNeiGongChanged(pl)
	if len(st.JingMaiState.XueWei) != 0 {
		t.Fatalf("4 层不该开穴: %v", st.JingMaiState.XueWei)
	}
	assertJM(t, f.take(), "")
	st.NeiGong[0].Level = 5
	s.jingMaiLoginPrepare(pl)
	if len(st.JingMaiState.XueWei) != 1 || st.JingMaiState.XueWei[0] != "xw_1001" {
		t.Fatalf("5 层该开 xw_1001: %v", st.JingMaiState.XueWei)
	}
	assertJM(t, f.take(), "")
	s.jingMaiOnNeiGongChanged(pl)
	assertJM(t, f.take(), "")
	// 内功升级回调：补开并推 View44 追加行（行号＝已有穴位数＋1）＋武技点。
	st.JingMaiState.XueWei = nil
	s.jingMaiOnNeiGongChanged(pl)
	if len(st.JingMaiState.XueWei) != 1 {
		t.Fatalf("内功升级回调没开穴: %v", st.JingMaiState.XueWei)
	}
	assertJM(t, f.take(), "row44/1 | P[1/1]{MaxWuJiPoint=2} | P[1/1]{WuJiPoint=2}")
	// 已开过：零应答。
	s.jingMaiOnNeiGongChanged(pl)
	assertJM(t, f.take(), "")
}

// TestJingMaiHostLoginPrepareBufferRows 登录按目录补齐经脉行的 buff 位：这三列
// 2026-12-04 才开始随层写，更早的存档里没有——jm_a 3 层行登录后带上（夹具里
// 只有 3 层档带 buff 位）；没有 buff 位的层上残留的旧值清空；不发帧，重复调用
// 幂等。
func TestJingMaiHostLoginPrepareBufferRows(t *testing.T) {
	files := jingMaiHostFixtureFiles()
	files["share/skill/jingmai/jingmai_varprop.ini"] = strings.Replace(files["share/skill/jingmai/jingmai_varprop.ini"],
		"[101003]\nLevel=3\n@PropModifyPackRec=102\n",
		"[101003]\nLevel=3\n@PropModifyPackRec=102\nBufferID=buf_jm_a\nBufferLevel=1\nBufferCondition=202468\n", 1)
	f := withJingMaiHostFiles(t, files)
	s, pl := f.s, f.pl
	st := &pl.roleState
	st.JingMai = []rolestate.Meridian{
		{ConfigID: "jm_a", StaticData: 1, Level: 3, VarPropNo: 101003, Total: 300},
		{ConfigID: "jm_b", StaticData: 2, BufferID: "stale", BufferLevel: 2, BufferCondition: "1"},
	}
	s.jingMaiLoginPrepare(pl)
	assertJM(t, f.take(), "")
	a, b := st.JingMai[0], st.JingMai[1]
	if a.BufferID != "buf_jm_a" || a.BufferLevel != 1 || a.BufferCondition != "202468" {
		t.Fatalf("jm_a 3 层行应补上 buff 位: %+v", a)
	}
	if a.Level != 3 || a.VarPropNo != 101003 || a.Total != 300 {
		t.Fatalf("补 buff 位不应动其它列: %+v", a)
	}
	if b.BufferID != "" || b.BufferLevel != 0 || b.BufferCondition != "" || b.Level != 0 {
		t.Fatalf("jm_b 1 层档没有 buff 位，旧值应清空且层数不动: %+v", b)
	}
	s.jingMaiLoginPrepare(pl)
	if st.JingMai[0] != a || st.JingMai[1] != b {
		t.Fatalf("重复调用应幂等: %+v", st.JingMai)
	}
	assertJM(t, f.take(), "")
}
