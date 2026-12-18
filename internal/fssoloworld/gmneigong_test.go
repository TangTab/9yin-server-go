package fssoloworld

// gmneigong_test.go gm neigong（gmneigong.go）单测：list 读数行方言（名字回落 / 老行上限
// 回落目录满层 / 运行标记 / 空表头 / 不写回）；learn 新学（满层 / 按显示名 / 夹到满层 /
// 不分大小写 / max：建行的层 / 上限 / 层需求 / 内力 / 档行，学书簇帧序，点数与开穴跟推，
// 不发 OnLearnNeiGong、不弹升层通知，存档一次）；已是（不动不发不存）；改层（档位重取 /
// 上限低于新层抬上来 / 运行书的 MaxSP 与 buff 两帧 / 非运行书不推图标 / 主修炼位在修先
// 停修 / 非主修炼位不动修炼态）；降层（摘常驻 buff——行上 buff 位推空值、槽串推空串，上限
// 只抬不降，新手保护回与脱、保护回来时江湖模式回和平）；非法入参与未知 / 重名 / 经脉开通
// 心法；无目录；从 EchoConsole 整条走的接线。
//
// 夹具树（经脉宿主 withJingMaiHost 上叠内功目录）：
//
//	ng_x 甲功（武当，阴柔）五层，点数 1…5；开穴规则 [ng_x] r=5;xw_1001（宿主自带）
//	    L1 无 buff        L2 buf_fx ×1      L3 buf_fx ×2      L4 / L5 buf_fx2 ×1
//	    StrAdd 1…5；层需求曲线 200 / 10950 / 14300 / 18000 / 22000
//	ng_y 乙功（江湖，阳刚）三层，点数 10 / 11 / 12，无曲线
//	ng_z 丙功（峨眉，太极）三层，点数 20 / 21 / 22
//	ng_dup1 / ng_dup2 同名「重名功」（丐帮 / 少林），各两层
//	ng_jm_01 阴跷脉开通心法——不算内功，不在目录
//	buf_fx 静态号 4242（0x1092）、buf_fx2 4343（0x10F7）

import (
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/eventbus"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// withGmNeiGongHost 夹具数据根＋内功目录就位（NINEYIN_DATA_ROOT 锚到夹具根；结束后还原
// 目录缓存）。
func withGmNeiGongHost(t *testing.T) *skillFixture {
	t.Helper()
	f := withJingMaiHost(t)
	root := jingMaiRoots()[0]
	appendFile := func(rel, extra string) {
		t.Helper()
		path := filepath.Join(root, rel)
		raw, _ := os.ReadFile(path) // 宿主没有的表＝新建
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, append(raw, extra...), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	var varprop strings.Builder
	row := func(no, level, point int, extra ...string) {
		fmt.Fprintf(&varprop, "[%d]\nLevel=%d\nNeiGongLevel=%d\n", no, level, point)
		for _, e := range extra {
			varprop.WriteString(e + "\n")
		}
	}
	row(700, 1, 1, "StrAdd=1")
	row(701, 2, 2, "BufferID=buf_fx", "BufferLevel=1", "StrAdd=2")
	row(702, 3, 3, "BufferID=buf_fx", "BufferLevel=2", "StrAdd=3")
	row(703, 4, 4, "BufferID=buf_fx2", "BufferLevel=1", "StrAdd=4")
	row(704, 5, 5, "BufferID=buf_fx2", "BufferLevel=1", "StrAdd=5")
	for i, base := range []int{801, 901} {
		for lv := 1; lv <= 3; lv++ {
			row(base+lv-1, lv, 10*(i+1)+lv-1)
		}
	}
	row(1001, 1, 30)
	row(1002, 2, 31)
	row(1101, 1, 40)
	row(1102, 2, 41)
	row(1201, 1, 50)
	appendFile("share/faculty/wuxuebaseinfo.ini", "[ng_x]\nnWuXing=6\n[ng_y]\nnWuXing=7\n[ng_z]\nnWuXing=5\n"+
		"[ng_dup1]\nnWuXing=7\n[ng_dup2]\nnWuXing=6\n[ng_jm_01]\nnWuXing=6\n")
	appendFile("share/faculty/wuxuelevelinfo.ini", "[ng_x]\nr=1,200,172\nr=2,10950,172\nr=3,14300,172\nr=4,18000,172\nr=5,22000,172\n")
	appendFile("share/skill/neigong/neigong.ini", ""+
		"[mind_ng_x]\nQName=ng_x\nName=甲功\nStaticData=7\nSchool=ng_wd\n"+
		"[mind_ng_y]\nQName=ng_y\nName=乙功\nStaticData=8\nSchool=ng_jh\n"+
		"[mind_ng_z]\nQName=ng_z\nName=丙功\nStaticData=9\nSchool=ng_em\n"+
		"[mind_ng_dup1]\nQName=ng_dup1\nName=重名功\nStaticData=10\nSchool=ng_gb\n"+
		"[mind_ng_dup2]\nQName=ng_dup2\nName=重名功\nStaticData=11\nSchool=ng_sl\n"+
		"[mind_ng_jm_01]\nQName=ng_jm_01\nName=阴跷脉开通心法\nStaticData=12\nSchool=ng_jh\n")
	appendFile("share/skill/neigong/neigong_static.ini", "[7]\nMinVarPropNo=700\nMaxVarPropNo=704\nBelongType=ng_mp_yr\n"+
		"[8]\nMinVarPropNo=801\nMaxVarPropNo=803\nBelongType=ng_mp_yg\n"+
		"[9]\nMinVarPropNo=901\nMaxVarPropNo=903\nBelongType=ng_mp_tj\n"+
		"[10]\nMinVarPropNo=1001\nMaxVarPropNo=1002\n[11]\nMinVarPropNo=1101\nMaxVarPropNo=1102\n[12]\nMinVarPropNo=1201\nMaxVarPropNo=1201\n")
	appendFile("share/skill/neigong/neigong_varprop.ini", varprop.String())
	appendFile("share/skill/buff_new.ini", "[buf_fx]\nStaticData=4242\n[buf_fx2]\nStaticData=4343\n")
	t.Setenv("NINEYIN_DATA_ROOT", root)
	resetNeiGongCatalog()
	t.Cleanup(resetNeiGongCatalog)
	if f.s.neiGongCatalogOf() == nil {
		t.Fatal("夹具内功目录装载失败")
	}
	if got := len(f.s.neiGongCatalogOf().Books()); got != 5 {
		t.Fatalf("夹具目录应 5 门（经脉开通心法不在内），得 %d", got)
	}
	return f
}

// ngReady 夹具玩家的档设成 rows（运行内功 running、主修炼位 faculty），按登录装载的收尾
// 重建书档 / 点数缓存 / 面板基线，新手保护同步一次；期间发的帧丢掉。
func ngReady(t *testing.T, f *skillFixture, rows []rolestate.NeiGongBook, running, faculty string) {
	t.Helper()
	st := &f.pl.roleState
	st.NeiGong = slices.Clone(rows)
	st.CurNeiGong, st.FacultyName = running, faculty
	refreshNeiGongBooks(f.s.neiGongCatalogOf(), st)
	f.s.jingMaiLoginPrepare(f.pl)
	f.s.markPanelSynced(f.pl)
	f.s.syncFreshManProtect(f.pl)
	f.take()
}

// gmNG 直调 gm neigong 命令体，回 echo 方言的应答文本（不含 gmCommand 收尾的 >end）。
func gmNG(t *testing.T, s *Server, pl *Player, args ...string) string {
	t.Helper()
	client, server := net.Pipe()
	defer client.Close()
	done := make(chan string, 1)
	go func() {
		out, _ := io.ReadAll(client)
		done <- string(out)
	}()
	s.gmNeiGongCommand(server, pl, "tester", append([]string{"neigong", "tester"}, args...))
	server.Close()
	return <-done
}

// ngSaves 计数存档（roleSaveObserver 观测缝；用例结束还原）。
func ngSaves(t *testing.T) *int {
	t.Helper()
	saves := 0
	prev := roleSaveObserver
	roleSaveObserver = func([]byte) { saves++ }
	t.Cleanup(func() { roleSaveObserver = prev })
	return &saves
}

// ngBook 档里一本书的拷贝（没有＝零值）。
func ngBook(st *rolestate.RoleState, configID string) rolestate.NeiGongBook {
	for i := range st.NeiGong {
		if st.NeiGong[i].ConfigID == configID {
			return st.NeiGong[i]
		}
	}
	return rolestate.NeiGongBook{}
}

// ngLine 帧文本里第一个含 sub 的下标（没有 -1）。
func ngLine(lines []string, sub string) int {
	return slices.IndexFunc(lines, func(l string) bool { return strings.Contains(l, sub) })
}

// ngPrefix 玩家属性帧的文本前缀 P[对象/属主]{。
// ngNoStore 回执的存档后缀：本夹具（newNpcTestServer）内网没有 store 连接，存档帧发不出去，
// 回执如实注明；存档帧「发没发」由 ngSaves 计数钉。store 连着时是「已存档」。
const ngNoStore = "；存档未发：store 未连接）"

func ngPrefix(pl *Player) string {
	id := pl.wireIdent()
	return fmt.Sprintf("P[%d/%d]{", id.objectID, id.ownerID)
}

func TestGmNeiGongList(t *testing.T) {
	f := withGmNeiGongHost(t)
	ngReady(t, f, []rolestate.NeiGongBook{
		{ConfigID: "ng_x", StaticData: 7, Level: 3, MaxLevel: 5},
		{ConfigID: "ng_y", StaticData: 8, Level: 1},              // 老行没记上限：按目录满层显示
		{ConfigID: "ng_ghost", Level: 2},                         // 目录缺行：只写 configID、上限 0、无阵营
		{ConfigID: "ng_z", StaticData: 9, Level: 2, MaxLevel: 2}, // 上限记的低于目录满层：照存档行
	}, "ng_y", "ng_x")
	want := ">gm neigong tester: 已学 4 门（行号 = View43 行；L=层 M=上限；「运行」= 当前运行内功）\r" +
		"> [1] 甲功（ng_x） L3/5 阴\r" +
		"> [2] 乙功（ng_y） L1/3 阳 运行\r" +
		"> [3] ng_ghost L2/0 -\r" +
		"> [4] 丙功（ng_z） L2/2 太极\r"
	if got := gmNG(t, f.s, f.pl, "list"); got != want {
		t.Fatalf("gm neigong list 应答不符:\n got: %q\nwant: %q", got, want)
	}
	if got := f.pl.roleState.NeiGong[1].MaxLevel; got != 0 {
		t.Fatalf("读数不写回老行的上限: MaxLevel=%d", got)
	}
	if got := f.pl.roleState.NeiGong[3].MaxLevel; got != 2 {
		t.Fatalf("读数不改写记了的上限: MaxLevel=%d", got)
	}
	if len(f.take()) != 0 {
		t.Fatalf("读数不发帧")
	}
	// 空表：只有表头。没运行内功、行里又没书号的坏行：不标运行。
	ngReady(t, f, nil, "", "")
	if got := gmNG(t, f.s, f.pl, "list"); got != ">gm neigong tester: 已学 0 门（行号 = View43 行；L=层 M=上限；「运行」= 当前运行内功）\r" {
		t.Fatalf("空表应答: %q", got)
	}
	ngReady(t, f, []rolestate.NeiGongBook{{}}, "", "")
	if got := gmNG(t, f.s, f.pl, "list"); got != ">gm neigong tester: 已学 1 门（行号 = View43 行；L=层 M=上限；「运行」= 当前运行内功）\r"+
		"> [1]  L0/0 -\r" {
		t.Fatalf("没书号的坏行不应标运行: %q", got)
	}
}

// TestGmNeiGongLearnNew 没学的：建行＋学书簇＋点数 / 开穴跟推，存档一次；不发 OnLearnNeiGong、
// 不弹升层通知。按 configID / 显示名、层数留空＝满层、超出夹到满层、不分大小写、max。
func TestGmNeiGongLearnNew(t *testing.T) {
	f := withGmNeiGongHost(t)
	s, pl := f.s, f.pl
	ngReady(t, f, []rolestate.NeiGongBook{{ConfigID: "ng_z", StaticData: 9, Level: 1, MaxLevel: 3}}, "ng_z", "ng_z")
	// OnLearnNeiGong 的探针：总线直接订阅（学书才发——GM 赋予不该带出它）。
	var learned []string
	s.events().OnEvent(eventClassPlayer, eventOnLearnNeiGong, func(_ *Server, _, _ eventbus.PersistID, args eventbus.VarList) {
		learned = append(learned, args.String(0))
	})
	saves := ngSaves(t)

	// 满层：层 / 上限 / 层需求与内力按逐层升上去的终态，档行随（StaticData, 5）重取。
	out := gmNG(t, s, pl, "learn", "ng_x")
	if want := ">gm neigong tester: learn 甲功（ng_x）新学 L5/M5（满层" + ngNoStore + "\r"; out != want {
		t.Fatalf("回执:\n got: %q\nwant: %q", out, want)
	}
	book := ngBook(&pl.roleState, "ng_x")
	wantBook := rolestate.NeiGongBook{ConfigID: "ng_x", ItemType: bookItemType, Level: 5, MaxLevel: 5, StaticData: 7, WuXing: 6,
		Total: 22000, Power: 200, MaxPower: 200, StrAdd: 5, BuffID: "buf_fx2", BuffLevel: 1, BuffStaticData: 4343,
		VarPropNo: 704, NeiGongLevel: 5}
	if book != wantBook {
		t.Fatalf("书档:\n got: %+v\nwant: %+v", book, wantBook)
	}
	if len(pl.roleState.NeiGong) != 2 || pl.roleState.CurNeiGong != "ng_z" {
		t.Fatalf("应追加在末尾、不改运行内功: %+v cur=%s", pl.roleState.NeiGong, pl.roleState.CurNeiGong)
	}
	// 学书簇：View43 追加行 → m141 → m1 9491 → 九阴志来历行 → m98 860 → 点数 / 开穴跟推。
	frames := f.take()
	lines := jmText(t, frames)
	if len(lines) < 6 {
		t.Fatalf("帧太少: %s", strings.Join(lines, " | "))
	}
	row := decodeViewRow(t, frames[0])
	for _, want := range []string{"ConfigID=ng_x", "ItemType=1002", "Level=5", "StaticData=7", "MaxLevel=5", "CurFillValue=0",
		"TotalFillValue=22000", "PowerValue=200", "MaxPowerValue=200", "WuXing=6", "VarPropNo=704", "NeiGongLevel=5",
		"StrAdd=5", "BufferID=buf_fx2", "BufferLevel=1"} {
		if !slices.Contains(strings.Split(row, "|"), want) {
			t.Errorf("View43 追加行缺 %s: %s", want, row)
		}
	}
	if lines[1] != "m141(s:ng_x,s:NeiGong)" || lines[2] != "m1(i:2,s:9491,s:ng_x)" ||
		!strings.HasPrefix(lines[3], "rec+[") || lines[4] != "m98(i:860)" {
		t.Fatalf("学书簇帧序: %s", strings.Join(lines[:5], " | "))
	}
	if notes := pl.roleState.WuxueNotes; len(notes) != 1 || notes[0].Kind != wuxueNoteNeiGong || notes[0].Name != "ng_x" {
		t.Fatalf("九阴志来历行应记一行内功: %+v", notes)
	}
	if !containsFrame(frames[5:], playerPropFrame(t, "YinLevel", entergen.Int32Value(5))) {
		t.Errorf("新书点数应跟推 YinLevel=5: %s", strings.Join(lines[5:], " | "))
	}
	if !slices.Contains(pl.roleState.JingMaiState.XueWei, "xw_1001") {
		t.Errorf("到 5 层应按开穴规则打通 xw_1001: %v", pl.roleState.JingMaiState.XueWei)
	}
	if hasLinePrefix(lines, "m1(i:1,s:8006,") || hasLinePrefix(lines, "m98(i:861)") || hasLinePrefix(lines, "m24(") {
		t.Errorf("赋予不弹升层通知: %s", strings.Join(lines, " | "))
	}
	if *saves != 1 {
		t.Fatalf("应存档一次: %d", *saves)
	}
	if len(learned) != 0 {
		t.Fatalf("赋予不该发 OnLearnNeiGong: %v", learned)
	}
	// 探针本身是通的：手发事件收得到。
	s.firePlayerEvent(pl, eventOnLearnNeiGong, eventbus.VarList{"ng_x"})
	f.take()
	if !slices.Equal(learned, []string{"ng_x"}) {
		t.Fatalf("探针没装上（手发 OnLearnNeiGong 应收到 ng_x）: %v", learned)
	}

	// 按显示名、指定层：没曲线的书层需求走自然曲线 700＋200×(层−1)，内力每层 +20。
	if out = gmNG(t, s, pl, "learn", "乙功", "2"); out != ">gm neigong tester: learn 乙功（ng_y）新学 L2/M3（2 层"+ngNoStore+"\r" {
		t.Fatalf("按显示名回执: %q", out)
	}
	if book = ngBook(&pl.roleState, "ng_y"); book.Level != 2 || book.MaxLevel != 3 || book.Total != 900 ||
		book.Power != 140 || book.MaxPower != 140 || book.NeiGongLevel != 11 || book.VarPropNo != 802 || book.BuffID != "" {
		t.Fatalf("乙功书档: %+v", book)
	}
	if lines = jmText(t, f.take()); len(lines) < 5 || lines[0] != "row43/3" || lines[2] != "m1(i:2,s:9491,s:ng_y)" {
		t.Fatalf("乙功学书簇: %s", strings.Join(lines, " | "))
	}
	// 超出满层：夹到满层，回执注明；configID 不分大小写、去空白；max＝满层。
	if out = gmNG(t, s, pl, "learn", "ng_dup1", "99"); out != ">gm neigong tester: learn 重名功（ng_dup1）新学 L2/M2（99 层，超出按满层"+ngNoStore+"\r" {
		t.Fatalf("夹到满层回执: %q", out)
	}
	if book = ngBook(&pl.roleState, "ng_dup1"); book.Level != 2 || book.NeiGongLevel != 31 {
		t.Fatalf("重名功（丐帮）书档: %+v", book)
	}
	f.take()
	if out = gmNG(t, s, pl, "learn", "NG_Dup2", "MAX"); out != ">gm neigong tester: learn 重名功（ng_dup2）新学 L2/M2（满层"+ngNoStore+"\r" {
		t.Fatalf("不分大小写 / max 回执: %q", out)
	}
	if book = ngBook(&pl.roleState, "ng_dup2"); book.Level != 2 || book.NeiGongLevel != 41 {
		t.Fatalf("重名功（少林）书档: %+v", book)
	}
	if *saves != 4 {
		t.Fatalf("四次新学各存一次: %d", *saves)
	}
}

func TestGmNeiGongLearnKept(t *testing.T) {
	f := withGmNeiGongHost(t)
	s, pl := f.s, f.pl
	ngReady(t, f, []rolestate.NeiGongBook{{ConfigID: "ng_x", StaticData: 7, Level: 3, MaxLevel: 5, Fill: 77}}, "ng_x", "ng_x")
	saves := ngSaves(t)
	for _, arg := range []string{"learn ng_x 3", "learn 甲功 3", "learn NG_X 3"} {
		if out := gmNG(t, s, pl, strings.Fields(arg)...); out != ">gm neigong tester: learn 甲功（ng_x）已是 L3/M5\r" {
			t.Fatalf("%s 回执: %q", arg, out)
		}
	}
	if book := ngBook(&pl.roleState, "ng_x"); book.Level != 3 || book.Fill != 77 {
		t.Fatalf("已是：层与进度不动: %+v", book)
	}
	if got := len(f.take()); got != 0 || *saves != 0 {
		t.Fatalf("已是：不发帧、不存档（帧 %d 存档 %d）", got, *saves)
	}
}

// TestGmNeiGongLearnRaise 已学的升层：进度归零、层需求 / 内力 / 档位按新层；行级增量 →
// 怒气上限 → 行档位补充 → 面板族 → 运行书的 buff 两帧；不弹升层通知；上限低于新层的抬上来；
// 非运行书不推 MaxSP 与图标；主修炼位是这本书且在修的先停修（状态帧 → 退演武姿态 →
// m191 13/23，排在行帧之前）、进度面按新层重推；改的不是主修炼位则修炼态不动。
func TestGmNeiGongLearnRaise(t *testing.T) {
	t.Run("运行书跨 buff 档", func(t *testing.T) {
		f := withGmNeiGongHost(t)
		s, pl := f.s, f.pl
		ngReady(t, f, []rolestate.NeiGongBook{
			{ConfigID: "ng_x", StaticData: 7, Level: 1, MaxLevel: 5, Fill: 50},
			{ConfigID: "ng_z", StaticData: 9, Level: 1, MaxLevel: 3},
		}, "ng_x", "ng_x")
		saves := ngSaves(t)
		var learned []string
		s.events().OnEvent(eventClassPlayer, eventOnLearnNeiGong, func(_ *Server, _, _ eventbus.PersistID, args eventbus.VarList) {
			learned = append(learned, args.String(0))
		})
		if out := gmNG(t, s, pl, "learn", "ng_x", "3"); out != ">gm neigong tester: learn 甲功（ng_x）改层 L1→3/M5（3 层"+ngNoStore+"\r" {
			t.Fatalf("回执: %q", out)
		}
		book := ngBook(&pl.roleState, "ng_x")
		if book.Level != 3 || book.Fill != 0 || book.MaxLevel != 5 || book.Total != 14300 || book.Power != 160 ||
			book.MaxPower != 160 || book.StrAdd != 3 || book.BuffID != "buf_fx" || book.BuffLevel != 2 ||
			book.BuffStaticData != 4242 || book.VarPropNo != 702 || book.NeiGongLevel != 3 {
			t.Fatalf("升层后书档: %+v", book)
		}
		lines := jmText(t, f.take())
		// 行级增量打头（层 / 进度 / 层需求 / 内力 / 档点数）。
		if len(lines) == 0 || lines[0] != "V43/1{Level=3,MaxLevel=5,CurFillValue=0,TotalFillValue=14300,PowerValue=160,MaxPowerValue=160,NeiGongLevel=3}" {
			t.Fatalf("行级增量应打头: %s", strings.Join(lines, " | "))
		}
		row := ngLine(lines, "V43/1{VarPropNo=702,StrAdd=3,StaAdd=0,DexAdd=0,IngAdd=0,SpiAdd=0,BufferID=buf_fx,BufferLevel=2}")
		slot := ngLine(lines, "{BufferInfo4=1092,")
		icon := ngLine(lines, "m169(s:buf_fx,")
		maxSP := ngLine(lines, "{MaxSP=")
		if row < 1 || slot < 0 || icon != slot+1 || maxSP < 1 || maxSP > row {
			t.Fatalf("升层簇缺帧或次序不对（MaxSP %d / 行档位 %d / 槽串 %d / m169 %d）: %s", maxSP, row, slot, icon, strings.Join(lines, " | "))
		}
		if want := fmt.Sprintf("{BufferInfo4=1092,%d,%d,2,0,0}", pl.wireIdent().objectID, pl.wireIdent().ownerID); !strings.HasPrefix(lines[slot], ngPrefix(pl)) || !strings.HasSuffix(lines[slot], want) {
			t.Errorf("槽串 = %s, want …%s", lines[slot], want)
		}
		// 面板族（当前血蓝 / 加成位 / 推导位）夹在行档位帧与槽串帧之间。
		panel := false
		for _, l := range lines[row+1 : slot] {
			panel = panel || strings.HasPrefix(l, ngPrefix(pl))
		}
		if !panel {
			t.Errorf("槽串帧前没有面板族: %s", strings.Join(lines, " | "))
		}
		// 主修炼位就是这本书：进度面按新层重推。
		if !slices.Contains(lines, ngPrefix(pl)+"CurLevel=3,CurFillValue=0,TotalFillValue=14300,FillSpeed=0}") {
			t.Errorf("进度面应按新层重推: %s", strings.Join(lines, " | "))
		}
		if hasLinePrefix(lines, "m1(i:1,s:8006,") || hasLinePrefix(lines, "m98(i:861)") || hasLinePrefix(lines, "m24(") {
			t.Errorf("改层不弹升层通知: %s", strings.Join(lines, " | "))
		}
		if *saves != 1 {
			t.Fatalf("应存档一次: %d", *saves)
		}
		if len(learned) != 0 {
			t.Fatalf("改层不该发 OnLearnNeiGong: %v", learned)
		}
	})
	t.Run("同 buff 升档", func(t *testing.T) {
		f := withGmNeiGongHost(t)
		ngReady(t, f, []rolestate.NeiGongBook{{ConfigID: "ng_x", StaticData: 7, Level: 2, MaxLevel: 5}}, "ng_x", "ng_x")
		gmNG(t, f.s, f.pl, "learn", "ng_x", "3")
		if book := ngBook(&f.pl.roleState, "ng_x"); book.BuffID != "buf_fx" || book.BuffLevel != 2 {
			t.Fatalf("书档: %+v", book)
		}
		lines := jmText(t, f.take())
		slot, icon := ngLine(lines, "{BufferInfo4=1092,"), ngLine(lines, "m169(s:buf_fx,")
		if slot < 0 || icon != slot+1 || !strings.HasSuffix(lines[slot], fmt.Sprintf("%d,%d,2,0,0}", f.pl.wireIdent().objectID, f.pl.wireIdent().ownerID)) {
			t.Errorf("buff 没换只升档：槽串等级 2 → m169 照推: %s", strings.Join(lines, " | "))
		}
		if !slices.Contains(lines, "V43/1{VarPropNo=702,StrAdd=3,StaAdd=0,DexAdd=0,IngAdd=0,SpiAdd=0,BufferID=buf_fx,BufferLevel=2}") {
			t.Errorf("行档位帧应带新的 BufferLevel: %s", strings.Join(lines, " | "))
		}
	})
	t.Run("上限低于新层的抬上来", func(t *testing.T) {
		f := withGmNeiGongHost(t)
		ngReady(t, f, []rolestate.NeiGongBook{{ConfigID: "ng_x", StaticData: 7, Level: 2, MaxLevel: 2}}, "ng_z", "ng_z")
		if out := gmNG(t, f.s, f.pl, "learn", "ng_x", "4"); out != ">gm neigong tester: learn 甲功（ng_x）改层 L2→4/M4（4 层"+ngNoStore+"\r" {
			t.Fatalf("回执: %q", out)
		}
		if book := ngBook(&f.pl.roleState, "ng_x"); book.MaxLevel != 4 || book.BuffID != "buf_fx2" || book.BuffStaticData != 4343 {
			t.Fatalf("书档: %+v", book)
		}
		if lines := jmText(t, f.take()); len(lines) == 0 || lines[0] != "V43/1{Level=4,MaxLevel=4,CurFillValue=0,TotalFillValue=18000,PowerValue=180,MaxPowerValue=180,NeiGongLevel=4}" {
			t.Fatalf("行级增量应带新上限: %s", strings.Join(lines, " | "))
		}
	})
	t.Run("非运行书不推图标", func(t *testing.T) {
		f := withGmNeiGongHost(t)
		// 改的是第 2 行的书（行号跟着书走，不是恒 1）。
		ngReady(t, f, []rolestate.NeiGongBook{
			{ConfigID: "ng_z", StaticData: 9, Level: 1, MaxLevel: 3},
			{ConfigID: "ng_x", StaticData: 7, Level: 1, MaxLevel: 5},
		}, "ng_z", "ng_z")
		gmNG(t, f.s, f.pl, "learn", "ng_x", "2")
		lines := jmText(t, f.take())
		if len(lines) == 0 || lines[0] != "V43/2{Level=2,MaxLevel=5,CurFillValue=0,TotalFillValue=10950,PowerValue=140,MaxPowerValue=140,NeiGongLevel=2}" {
			t.Fatalf("行级增量应打头: %s", strings.Join(lines, " | "))
		}
		// 行档位帧照带新的 buff 位；运行内功不是它——没有 MaxSP、槽串、m169，也不动主修炼位。
		if !slices.Contains(lines, "V43/2{VarPropNo=701,StrAdd=2,StaAdd=0,DexAdd=0,IngAdd=0,SpiAdd=0,BufferID=buf_fx,BufferLevel=1}") {
			t.Errorf("行档位帧应带 BufferID / BufferLevel: %s", strings.Join(lines, " | "))
		}
		for _, absent := range []string{"{MaxSP=", "BufferInfo4=", "m169(", "CurLevel=", "FacultyState="} {
			if ngLine(lines, absent) >= 0 {
				t.Errorf("非运行书不该出 %s: %s", absent, strings.Join(lines, " | "))
			}
		}
		if !slices.Contains(lines, ngPrefix(f.pl)+"YinLevel=2}") {
			t.Errorf("点数应跟推: %s", strings.Join(lines, " | "))
		}
	})
	t.Run("同 buff 同档升层", func(t *testing.T) {
		f := withGmNeiGongHost(t)
		ngReady(t, f, []rolestate.NeiGongBook{{ConfigID: "ng_x", StaticData: 7, Level: 4, MaxLevel: 5}}, "ng_x", "ng_x")
		gmNG(t, f.s, f.pl, "learn", "ng_x", "5")
		lines := jmText(t, f.take())
		// 档位行照推（层需求点数变了），buff 没变：不带 BufferID / BufferLevel，也不推槽串与图标。
		if !slices.Contains(lines, "V43/1{VarPropNo=704,StrAdd=5,StaAdd=0,DexAdd=0,IngAdd=0,SpiAdd=0}") {
			t.Errorf("档位行应按新层推、不带 buff 位: %s", strings.Join(lines, " | "))
		}
		for _, absent := range []string{"BufferID=", "BufferInfo4=", "m169("} {
			if ngLine(lines, absent) >= 0 {
				t.Errorf("buff 没变不该出 %s: %s", absent, strings.Join(lines, " | "))
			}
		}
	})
	t.Run("非运行书降到无 buff 层", func(t *testing.T) {
		f := withGmNeiGongHost(t)
		ngReady(t, f, []rolestate.NeiGongBook{
			{ConfigID: "ng_z", StaticData: 9, Level: 3, MaxLevel: 3},
			{ConfigID: "ng_x", StaticData: 7, Level: 2, MaxLevel: 5},
		}, "ng_z", "ng_z")
		gmNG(t, f.s, f.pl, "learn", "ng_x", "1")
		if book := ngBook(&f.pl.roleState, "ng_x"); book.BuffID != "" || book.BuffLevel != 0 || book.BuffStaticData != 0 {
			t.Fatalf("书行的旧 buff 应摘掉: %+v", book)
		}
		// 行上的旧 buff 位推空值清掉；运行内功不是它：不动槽串（空串也不推）、不出图标。
		lines := jmText(t, f.take())
		if !slices.Contains(lines, "V43/2{VarPropNo=700,StrAdd=1,StaAdd=0,DexAdd=0,IngAdd=0,SpiAdd=0,BufferID=,BufferLevel=0}") {
			t.Errorf("行档位帧应带清空的 buff 位: %s", strings.Join(lines, " | "))
		}
		for _, absent := range []string{"BufferInfo4=", "m169(", "FacultyState="} {
			if ngLine(lines, absent) >= 0 {
				t.Errorf("非运行书摘 buff 不该出 %s: %s", absent, strings.Join(lines, " | "))
			}
		}
	})
	t.Run("主修炼位在修先停修", func(t *testing.T) {
		f := withGmNeiGongHost(t)
		s, pl := f.s, f.pl
		ngReady(t, f, []rolestate.NeiGongBook{{ConfigID: "ng_x", StaticData: 7, Level: 2, MaxLevel: 5, Fill: 100}}, "ng_x", "ng_x")
		st := &pl.roleState
		st.FacultyState, st.FacultyStyle, st.FacultyFillSpeed = facultyStateConvert, facultyStyleNormal, 172
		gmNG(t, s, pl, "learn", "ng_x", "3")
		if st.FacultyState != facultyStateNone || st.FacultyFillSpeed != 0 || st.FacultyName != "ng_x" || ngBook(st, "ng_x").Fill != 0 {
			t.Fatalf("应停修（主修炼位不动、进度归零）: state=%d style=%d speed=%d name=%s", st.FacultyState, st.FacultyStyle, st.FacultyFillSpeed, st.FacultyName)
		}
		lines := jmText(t, f.take())
		state, m13, m23, row := ngLine(lines, "FacultyState=0"), ngLine(lines, "m191(i:13,"), ngLine(lines, "m191(i:23,"), ngLine(lines, "V43/1{Level=3,")
		if state < 0 || m13 <= state || m23 != m13+1 || row <= m23 {
			t.Fatalf("停修帧序应为 状态帧 → m191 13 → m191 23 → 行帧（%d / %d / %d / %d）: %s", state, m13, m23, row, strings.Join(lines, " | "))
		}
		if hasLinePrefix(lines, "m191(i:14,") || hasLinePrefix(lines, "LogicState=") {
			t.Errorf("普通内修停修不弹「继续修炼」窗、不退演武姿态: %s", strings.Join(lines, " | "))
		}
	})
	t.Run("演武中改层退姿态", func(t *testing.T) {
		f := withGmNeiGongHost(t)
		s, pl := f.s, f.pl
		ngReady(t, f, []rolestate.NeiGongBook{{ConfigID: "ng_x", StaticData: 7, Level: 2, MaxLevel: 5}}, "ng_x", "ng_x")
		pl.roleState.FacultyState, pl.roleState.FacultyStyle = facultyStateConvert, facultyStyleAct
		pl.combat.mu.Lock()
		s.ensureVitalsLocked(&pl.combat, pl)
		pl.combat.live.logic = logicFaculty
		pl.combat.mu.Unlock()
		gmNG(t, s, pl, "learn", "ng_x", "3")
		lines := jmText(t, f.take())
		state, pose, m13 := ngLine(lines, "FacultyState=0"), ngLine(lines, ngPrefix(pl)+"LogicState=0}"), ngLine(lines, "m191(i:13,")
		if state < 0 || pose <= state || m13 <= pose {
			t.Fatalf("演武停修帧序应为 状态帧 → LogicState=0 → m191 13（%d / %d / %d）: %s", state, pose, m13, strings.Join(lines, " | "))
		}
	})
	t.Run("非主修炼位不动修炼态", func(t *testing.T) {
		f := withGmNeiGongHost(t)
		s, pl := f.s, f.pl
		ngReady(t, f, []rolestate.NeiGongBook{
			{ConfigID: "ng_x", StaticData: 7, Level: 1, MaxLevel: 5},
			{ConfigID: "ng_z", StaticData: 9, Level: 1, MaxLevel: 3, Fill: 30},
		}, "ng_z", "ng_z")
		st := &pl.roleState
		st.FacultyState, st.FacultyStyle, st.FacultyFillSpeed = facultyStateConvert, facultyStyleNormal, 172
		gmNG(t, s, pl, "learn", "ng_x", "3")
		if st.FacultyState != facultyStateConvert || st.FacultyStyle != facultyStyleNormal || st.FacultyFillSpeed != 172 || ngBook(st, "ng_z").Fill != 30 {
			t.Fatalf("改的不是主修炼位：修炼态不动: state=%d style=%d speed=%d", st.FacultyState, st.FacultyStyle, st.FacultyFillSpeed)
		}
		lines := jmText(t, f.take())
		for _, absent := range []string{"m191(", "FacultyState=", "CurLevel="} {
			if ngLine(lines, absent) >= 0 {
				t.Errorf("不该出 %s: %s", absent, strings.Join(lines, " | "))
			}
		}
	})
}

// TestPushBookLevelUpGuard pushBookLevelUp 的行号闸：0（facultySlotOf 的「没这本书」）与越界
// 行号不发也不越界——GM 命令体在事件循环上、没有 recover，越界会把 world 带走。
func TestPushBookLevelUpGuard(t *testing.T) {
	f := withGmNeiGongHost(t)
	ngReady(t, f, []rolestate.NeiGongBook{{ConfigID: "ng_x", StaticData: 7, Level: 2, MaxLevel: 5}}, "ng_x", "ng_x")
	f.s.pushBookLevelUp(f.pl, 0, true)
	f.s.pushBookLevelUp(f.pl, 2, true)
	f.s.pushBookLevelUp(f.pl, 65535, false)
	if got := len(f.take()); got != 0 {
		t.Fatalf("行号对不上书不该发帧: %d 帧", got)
	}
}

// TestGmNeiGongLearnProtectPKMode 降层让新手保护回来时人还站在江湖模式：回和平（保护中的
// 目标别人打不了 8551、自己却还打得了）；保护没回来（没结算过的号）不动模式。
func TestGmNeiGongLearnProtectPKMode(t *testing.T) {
	f := withGmNeiGongHost(t)
	s, pl := f.s, f.pl
	st := &pl.roleState
	st.FreshManSettled = true
	ngReady(t, f, []rolestate.NeiGongBook{{ConfigID: "ng_x", StaticData: 7, Level: 5, MaxLevel: 5}}, "ng_x", "ng_x")
	st.PKMode = 2
	gmNG(t, s, pl, "learn", "ng_x", "2")
	if st.PKMode != 1 || pl.freshManProtect != 1 {
		t.Fatalf("保护回来了应回和平: PKMode=%d protect=%d", st.PKMode, pl.freshManProtect)
	}
	if lines := jmText(t, f.take()); !slices.Contains(lines, ngPrefix(pl)+"PKMode=1}") || ngLine(lines, "FreshManProtect=1}") < 0 {
		t.Errorf("应先推保护位、再推和平模式: %s", strings.Join(lines, " | "))
	}

	// 没结算过的号不会回到保护里：江湖模式不动、不发模式帧。
	ngReady(t, f, []rolestate.NeiGongBook{{ConfigID: "ng_x", StaticData: 7, Level: 5, MaxLevel: 5}}, "ng_x", "ng_x")
	st.FreshManSettled, st.PKMode = false, 2
	gmNG(t, s, pl, "learn", "ng_x", "2")
	if st.PKMode != 2 || ngLine(jmText(t, f.take()), "PKMode=") >= 0 {
		t.Fatalf("保护没回来不该动攻击模式: PKMode=%d", st.PKMode)
	}
}

// TestGmNeiGongLearnLower 降层：进度归零、层需求 / 内力 / 档位按新层；常驻 buff 跟着降档，
// 降到起 buff 的层以下摘掉（行上 buff 位推空值、槽串推空串、不出 m169）；上限只抬不降；
// 新手保护回与脱。
func TestGmNeiGongLearnLower(t *testing.T) {
	f := withGmNeiGongHost(t)
	s, pl := f.s, f.pl
	pl.roleState.FreshManSettled = true // 结算过的号：没有内功到 5 层就在保护里
	ngReady(t, f, []rolestate.NeiGongBook{{ConfigID: "ng_x", StaticData: 7, Level: 5, MaxLevel: 5, Fill: 9}}, "ng_x", "ng_x")
	st := &pl.roleState
	prefix := ngPrefix(pl)
	if pl.freshManProtect != 0 {
		t.Fatalf("夹具：5 层应已脱离新手保护: %d", pl.freshManProtect)
	}

	// 5 → 2：buf_fx2 ×1 换成 buf_fx ×1，槽串与图标跟着换；没有书达标 → 回新手保护。
	if out := gmNG(t, s, pl, "learn", "ng_x", "2"); out != ">gm neigong tester: learn 甲功（ng_x）改层 L5→2/M5（2 层"+ngNoStore+"\r" {
		t.Fatalf("回执: %q", out)
	}
	if book := ngBook(st, "ng_x"); book.Level != 2 || book.Fill != 0 || book.MaxLevel != 5 || book.Total != 10950 ||
		book.Power != 140 || book.MaxPower != 140 || book.StrAdd != 2 || book.BuffID != "buf_fx" || book.BuffLevel != 1 ||
		book.BuffStaticData != 4242 || book.VarPropNo != 701 || book.NeiGongLevel != 2 {
		t.Fatalf("降到 2 层后书档: %+v", book)
	}
	lines := jmText(t, f.take())
	if len(lines) == 0 || lines[0] != "V43/1{Level=2,MaxLevel=5,CurFillValue=0,TotalFillValue=10950,PowerValue=140,MaxPowerValue=140,NeiGongLevel=2}" {
		t.Fatalf("行级增量应打头: %s", strings.Join(lines, " | "))
	}
	slot, icon := ngLine(lines, "{BufferInfo4=1092,"), ngLine(lines, "m169(s:buf_fx,")
	if slot < 0 || icon != slot+1 || !strings.HasSuffix(lines[slot], fmt.Sprintf("%d,%d,1,0,0}", pl.wireIdent().objectID, pl.wireIdent().ownerID)) {
		t.Errorf("换 buff 档：槽串（等级 1）→ m169: %s", strings.Join(lines, " | "))
	}
	for _, want := range []string{"V43/1{VarPropNo=701,StrAdd=2,StaAdd=0,DexAdd=0,IngAdd=0,SpiAdd=0,BufferID=buf_fx,BufferLevel=1}",
		prefix + "YinLevel=2}", prefix + "FreshManProtect=1}"} {
		if !slices.Contains(lines, want) {
			t.Errorf("缺帧 %s: %s", want, strings.Join(lines, " | "))
		}
	}
	if pl.freshManProtect != 1 {
		t.Fatalf("降回门槛内应回到新手保护: %d", pl.freshManProtect)
	}

	// 2 → 1：这一层没有常驻 buff——书行的 buff 摘掉（行上 buff 位推空值），槽串推空串、不出 m169。
	if out := gmNG(t, s, pl, "learn", "ng_x", "1"); out != ">gm neigong tester: learn 甲功（ng_x）改层 L2→1/M5（1 层"+ngNoStore+"\r" {
		t.Fatalf("回执: %q", out)
	}
	if book := ngBook(st, "ng_x"); book.Level != 1 || book.Total != 200 || book.Power != 120 || book.MaxPower != 120 ||
		book.StrAdd != 1 || book.BuffID != "" || book.BuffLevel != 0 || book.BuffStaticData != 0 || book.VarPropNo != 700 {
		t.Fatalf("降到 1 层后书档: %+v", book)
	}
	lines = jmText(t, f.take())
	if len(lines) == 0 || lines[0] != "V43/1{Level=1,MaxLevel=5,CurFillValue=0,TotalFillValue=200,PowerValue=120,MaxPowerValue=120,NeiGongLevel=1}" {
		t.Fatalf("行级增量应打头: %s", strings.Join(lines, " | "))
	}
	for _, want := range []string{"V43/1{VarPropNo=700,StrAdd=1,StaAdd=0,DexAdd=0,IngAdd=0,SpiAdd=0,BufferID=,BufferLevel=0}", prefix + "BufferInfo4=}", prefix + "YinLevel=1}"} {
		if !slices.Contains(lines, want) {
			t.Errorf("缺帧 %s: %s", want, strings.Join(lines, " | "))
		}
	}
	if ngLine(lines, "m169(") >= 0 {
		t.Errorf("摘 buff：不出 m169: %s", strings.Join(lines, " | "))
	}

	// 回满层：buff 回来、脱离新手保护。
	if out := gmNG(t, s, pl, "learn", "ng_x"); out != ">gm neigong tester: learn 甲功（ng_x）改层 L1→5/M5（满层"+ngNoStore+"\r" {
		t.Fatalf("回执: %q", out)
	}
	if book := ngBook(st, "ng_x"); book.BuffID != "buf_fx2" || book.BuffStaticData != 4343 || book.Power != 200 {
		t.Fatalf("回满层书档: %+v", book)
	}
	lines = jmText(t, f.take())
	if !slices.Contains(lines, "m169(s:buf_fx2,"+fmt.Sprintf("o:%d/%d)", pl.wireIdent().objectID, pl.wireIdent().ownerID)) ||
		!slices.Contains(lines, prefix+"FreshManProtect=0}") {
		t.Errorf("回满层：挂回 buf_fx2、脱离新手保护: %s", strings.Join(lines, " | "))
	}
}

// TestGmNeiGongLearnRejects 非法入参（缺参 / 多参 / 层数不是 ≥ 1 的整数 / 未知 / 重名 / 经脉
// 开通心法 / 未知子命令）：回执说明原因，档不动、不发帧、不存档；无目录降级。
func TestGmNeiGongLearnRejects(t *testing.T) {
	f := withGmNeiGongHost(t)
	s, pl := f.s, f.pl
	ngReady(t, f, []rolestate.NeiGongBook{{ConfigID: "ng_x", StaticData: 7, Level: 3, MaxLevel: 5, Fill: 20}}, "ng_x", "ng_x")
	before := slices.Clone(pl.roleState.NeiGong)
	saves := ngSaves(t)
	usage := ">usage: gm neigong <who> <list | learn <configID|书名> [层数|max]>\r"
	learnUsage := ">usage: gm neigong <who> learn <configID|书名> [层数|max]\r"
	badLevel := ">gm neigong: 层数须是 ≥ 1 的整数或 max（留空＝满层；超出满层的按满层）\r"
	for _, c := range []struct{ args, want string }{
		{"", usage},
		{"learn", learnUsage},
		{"learn ng_x 3 4", learnUsage},
		{"learn ng_x 0", badLevel},
		{"learn ng_x -1", badLevel},
		{"learn ng_x 1.5", badLevel},
		{"learn ng_x abc", badLevel},
		{"learn ng_x 五", badLevel},
		{"learn 没这门", ">gm neigong: 未知内功 \"没这门\"（gm ngbooks 列全部内功）\r"},
		{"learn 重名功", ">gm neigong: 同名内功 \"重名功\" 有 2 门（ng_dup1 / ng_dup2），填 configID\r"},
		{"learn ng_jm_01", ">gm neigong: 未知内功 \"ng_jm_01\"（gm ngbooks 列全部内功）\r"},
		{"forget ng_x", ">gm neigong: unknown sub \"forget\"\r"},
	} {
		if out := gmNG(t, s, pl, strings.Fields(c.args)...); out != c.want {
			t.Errorf("gm neigong %q 应答:\n got: %q\nwant: %q", c.args, out, c.want)
		}
	}
	if out := gmNG(t, s, pl, "learn", ""); out != learnUsage {
		t.Errorf("空书名应答: %q", out)
	}
	if !slices.Equal(before, pl.roleState.NeiGong) {
		t.Errorf("拒收不该动档: %+v", pl.roleState.NeiGong)
	}
	if got := len(f.take()); got != 0 || *saves != 0 {
		t.Errorf("拒收不该发帧、不该存档（帧 %d 存档 %d）", got, *saves)
	}

	// 无目录：learn 回原因；list 照列（名字回落 configID、上限取存档行、无阵营）。
	neiGongCatalogMu.Lock()
	oldTried, oldCached := neiGongCatalogTried, neiGongCatalogCached
	neiGongCatalogTried, neiGongCatalogCached = strings.Join(skillDataRoots(), "\x00"), nil
	neiGongCatalogMu.Unlock()
	t.Cleanup(func() {
		neiGongCatalogMu.Lock()
		neiGongCatalogTried, neiGongCatalogCached = oldTried, oldCached
		neiGongCatalogMu.Unlock()
	})
	if out := gmNG(t, s, pl, "learn", "ng_x"); out != ">gm neigong: 没有内功目录（数据根缺 share/skill/neigong）\r" {
		t.Errorf("无目录应答: %q", out)
	}
	if out := gmNG(t, s, pl, "list"); out != ">gm neigong tester: 已学 1 门（行号 = View43 行；L=层 M=上限；「运行」= 当前运行内功）\r"+
		"> [1] ng_x L3/5 - 运行\r" {
		t.Errorf("无目录读数: %q", out)
	}
}

// TestGmNeiGongDispatch 从 echo 入口整条走：gmcmd.go 的 case 接线、目标解析、收尾 >end。
func TestGmNeiGongDispatch(t *testing.T) {
	withNgPointTree(t)
	_, pl, frames, gm := newGmDebugFixture(t)
	if out := gm("neigong"); !strings.HasPrefix(out, ">usage: gm <state|set|money|") || !strings.Contains(out, "|ngpoint|neigong|") || !strings.HasSuffix(out, "\r>end\r") {
		t.Fatalf("裸 gm neigong 走总用法行（命令名在列）: %q", out)
	}
	usage := ">usage: gm neigong <who> <list | learn <configID|书名> [层数|max]>\r>end\r"
	if out := gm("neigong", "acct"); out != usage {
		t.Fatalf("只带目标应答: %q", out)
	}
	if out := gm("neigong", "acct", "learn", "ng_em_001", "30"); out != ">gm neigong acct: learn 气桩功（ng_em_001）新学 L30/M36（30 层；存档未发：store 未连接）\r>end\r" {
		t.Fatalf("learn 应答: %q", out)
	}
	// 这套夹具的建号档没有内功行：新书落在第 1 行。
	if book := ngBook(&pl.roleState, "ng_em_001"); book.Level != 30 || book.MaxLevel != 36 || len(pl.roleState.NeiGong) != 1 {
		t.Fatalf("书档: %+v（共 %d 行）", book, len(pl.roleState.NeiGong))
	}
	if lines := jmText(t, *frames); len(lines) < 3 || lines[0] != "row43/1" || lines[1] != "m141(s:ng_em_001,s:NeiGong)" {
		t.Fatalf("下发帧: %s", strings.Join(lines, " | "))
	}
	if out := gm("neigong", "acct", "list"); out != ">gm neigong acct: 已学 1 门（行号 = View43 行；L=层 M=上限；「运行」= 当前运行内功）\r"+
		"> [1] 气桩功（ng_em_001） L30/36 阴\r>end\r" {
		t.Fatalf("list 应答: %q", out)
	}
	if out := gm("neigong", "nobody", "list"); out != ">gm neigong: player \"nobody\" not found\r>end\r" {
		t.Fatalf("目标不在线应答: %q", out)
	}
}
