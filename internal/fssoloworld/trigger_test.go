package fssoloworld

// trigger_test.go 触发器管线宿主接线（trigger.go / events.go）：总线事件 →
// 触发器 Fire → 九阴行为（开脉 / 邮件 / 入包 / GM 白名单属性），单发台账、配置
// 合并、GM。
//
// 夹具在 bookFixture 之上（经脉 jm_a / jm_b、内功 ng_x / ng_jh_201 / ng_z、
// 内功书产物 book_a…）加阴跷 / 阳跷两脉（StaticData 13 / 14，各 1 层，档行挂
// 包 201），玩家已学 ng_x 1 层。断言面：roleState 落点 + 下行帧的 op 序
//（0x18 View 行 / 0x10 属性 / 0x1E 自定义消息 / 0x11 记录行 / 0x19 背包）。

import (
	"bytes"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/eventbus"
	"github.com/lizhanyin/9yin-server-go/internal/jingmai"
	"github.com/lizhanyin/9yin-server-go/internal/mpq/res"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// withTriggerHost 触发器宿主夹具。triggerXML 非空＝写成临时文件并经 NINEYIN_TRIGGER
// 指定；空＝数据根 ini/event/trigger_default.xml 放仓内 testdata 那份（缺省规则）。
func withTriggerHost(t *testing.T, triggerXML string) *skillFixture {
	t.Helper()
	f := bookFixture(t, false)
	root := jingMaiRoots()[0]
	rewrite := func(rel, body string) {
		if err := os.WriteFile(filepath.Join(root, rel), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	appendFile := func(rel, extra string) {
		path := filepath.Join(root, rel)
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		rewrite(rel, string(raw)+extra)
	}
	rewrite(filepath.Join("share", "skill", "jingmai", "jingmai.ini"),
		"[jm_a]\nItemType=1003\nName=甲经\nStaticData=1\nscript=JingMai\n"+
			"[jm_b]\nItemType=1003\nName=乙经\nStaticData=2\nscript=JingMai\n"+
			"[jm_yinqiao]\nItemType=1003\nName=阴跷脉\nStaticData=13\nscript=JingMai\n"+
			"[jm_yangqiao]\nItemType=1003\nName=阳跷脉\nStaticData=14\nscript=JingMai\n")
	rewrite(filepath.Join("share", "skill", "jingmai", "jingmai_static.ini"),
		"[1]\nMinVarPropNo=101001\nMaxVarPropNo=101009\n[2]\nMinVarPropNo=102001\nMaxVarPropNo=102001\n"+
			"[13]\nMinVarPropNo=113001\nMaxVarPropNo=113001\n[14]\nMinVarPropNo=114001\nMaxVarPropNo=114001\n")
	appendFile(filepath.Join("share", "skill", "jingmai", "jingmai_varprop.ini"),
		"[113001]\nLevel=1\n@PropModifyPackRec=201\n[114001]\nLevel=1\n@PropModifyPackRec=201\n")
	resetJingMaiSystem()
	t.Cleanup(resetJingMaiSystem)
	if f.s.jingMaiSystemOf() == nil {
		t.Fatal("夹具经脉目录（含阴跷 / 阳跷）装载失败")
	}
	// 配置：triggerXML 非空＝写成临时文件经 NINEYIN_TRIGGER 指定；空＝把仓内
	// testdata/ini/event/trigger_default.xml 原样拷进夹具根的同一相对路径（服务端
	// 只认数据根 ini/event/，没有内嵌回落）——缺省规则顺带把真文件跑一遍。先清掉
	// 环境变量，不受开发机影响。
	t.Setenv("NINEYIN_TRIGGER", "")
	if triggerXML != "" {
		path := filepath.Join(t.TempDir(), "trigger.xml")
		if err := os.WriteFile(path, []byte(triggerXML), 0o644); err != nil {
			t.Fatal(err)
		}
		t.Setenv("NINEYIN_TRIGGER", path)
	} else {
		raw, err := res.ReadFile(filepath.Join("..", "..", "testdata", triggerRelPath))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(root, "ini", "event"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, triggerRelPath), raw, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	resetTriggerRules()
	t.Cleanup(resetTriggerRules)
	f.s.triggerReset()
	f.take()
	return f
}

func opsOf(frames [][]byte) string {
	var b strings.Builder
	for _, f := range frames {
		b.WriteString(fmt.Sprintf("%02x", f[0]))
	}
	return b.String()
}

// customID 0x1E 自定义消息帧的消息号（byte 4）。
func customID(frame []byte) byte { return frame[4] }

func gmTrigger(t *testing.T, s *Server, pl *Player, args ...string) string {
	t.Helper()
	client, server := net.Pipe()
	defer client.Close()
	done := make(chan string, 1)
	go func() {
		out, _ := io.ReadAll(client)
		done <- string(out)
	}()
	s.gmTriggerCommand(server, pl, "tester", append([]string{"trigger", "tester"}, args...))
	server.Close()
	return <-done
}

// 开通一脉的帧簇：View45 行 → MaxLevel → m141 [id,"JingMai"] → m1 [2,"8303",id]
// → 总等级帧（jingMaiOpen 自带）。
func assertOpenedFrames(t *testing.T, frames [][]byte, ids ...string) {
	t.Helper()
	ops := opsOf(frames)
	for i, id := range ids {
		cluster := frames[i*5 : i*5+5]
		if got := opsOf(cluster); got != "18101e1e10" {
			t.Errorf("%s：开脉帧 op 序 = %s，want 18101e1e10（行/MaxLevel/m141/m1/总等级）", id, got)
			continue
		}
		m141, m1 := cluster[2], cluster[3]
		if customID(m141) != 141 || !bytes.Contains(m141, []byte(id)) || !bytes.Contains(m141, []byte("JingMai")) {
			t.Errorf("%s：m141 应为 [id,\"JingMai\"]：% x", id, m141)
		}
		if customID(m1) != 1 || !bytes.Contains(m1, []byte("8303")) || !bytes.Contains(m1, []byte(id)) {
			t.Errorf("%s：m1 应为 [2,\"8303\",id]：% x", id, m1)
		}
	}
	if len(frames) != 5*len(ids) {
		t.Errorf("开脉应 %d 帧，got %d：%s", 5*len(ids), len(frames), ops)
	}
}

// jingMaiRowFrames 帧集里 View45 的加行帧数（开脉才发）。
func jingMaiRowFrames(frames [][]byte) int {
	n := 0
	for _, f := range frames {
		if f[0] == 0x18 && len(f) >= 3 && uint16(f[1])|uint16(f[2])<<8 == entergen.ViewportJingMai {
			n++
		}
	}
	return n
}

// 学会江湖内功（ng_jh_ 族，非坐忘功）→ 缺省触发器开阴跷 / 阳跷：两脉 View45 行
// 落档、每脉帧簇、总等级帧、单发台账；坐忘功与门派内功不开；再学一门不重发。
func TestTriggerLearnJiangHuOpensQiao(t *testing.T) {
	f := withTriggerHost(t, "")
	s, pl := f.s, f.pl
	st := &pl.roleState
	if len(st.JingMai) != 0 || jingmai.TotalLevel(st) != 0 {
		t.Fatalf("夹具起点应无已开通经脉：%+v", st.JingMai)
	}

	// 坐忘功（ng_jh_001）：族对但被排除 → 不开、零帧、不记台账。
	if n := s.firePlayerEvent(pl, eventOnLearnNeiGong, eventbus.VarList{"ng_jh_001"}); n == 0 {
		t.Fatal("OnLearnNeiGong 应有源触发器在听")
	}
	if frames := f.take(); len(frames) != 0 || len(st.JingMai) != 0 || len(st.TriggerFired) != 0 {
		t.Fatalf("坐忘功不应开跷脉：frames=%d jingmai=%d ledger=%v", len(frames), len(st.JingMai), st.TriggerFired)
	}
	// 门派内功（ng_x，family=ng）：族不对 → 不开。
	s.firePlayerEvent(pl, eventOnLearnNeiGong, eventbus.VarList{"ng_x"})
	if frames := f.take(); len(frames) != 0 || len(st.JingMai) != 0 {
		t.Fatalf("门派内功不应开跷脉：frames=%d jingmai=%+v", len(frames), st.JingMai)
	}

	// 江湖内功 ng_jh_201（无妄神功）→ 开两脉。
	s.firePlayerEvent(pl, eventOnLearnNeiGong, eventbus.VarList{"ng_jh_201"})
	frames := f.take()
	yin, yang := jingmai.Row(st, "jm_yinqiao"), jingmai.Row(st, "jm_yangqiao")
	if yin == nil || yang == nil {
		t.Fatalf("阴跷 / 阳跷应已开通：%+v", st.JingMai)
	}
	if yin.Level != 1 || yin.StaticData != 13 || yin.VarPropNo != 113001 || yang.VarPropNo != 114001 {
		t.Fatalf("开通行应按目录落 1 层档：%+v %+v", yin, yang)
	}
	// 行 → MaxLevel → m141 → m1 → 总等级 ×2（两脉各 1 层：1 → 2）。
	if len(frames) != 10 {
		t.Fatalf("开脉应 10 帧（两簇各 5 帧），got %d：% x", len(frames), frames)
	}
	assertOpenedFrames(t, frames, "jm_yinqiao", "jm_yangqiao")
	for i, want := range []int32{1, 2} {
		if got := playerPropFrame(t, "JingMaiTotalLevel", entergen.Int32Value(want)); !bytes.Equal(frames[i*5+4], got) {
			t.Errorf("第 %d 脉后的总等级帧 = % x，want % x", i+1, frames[i*5+4], got)
		}
	}
	if len(st.TriggerFired) != 1 || st.TriggerFired[0] != "qiao_on_jianghu" {
		t.Fatalf("单发台账应记 qiao_on_jianghu：%v", st.TriggerFired)
	}

	// 再学一门江湖内功（ng_jh_202）：单发闸拦下，零帧。
	s.firePlayerEvent(pl, eventOnLearnNeiGong, eventbus.VarList{"ng_jh_202"})
	if extra := f.take(); len(extra) != 0 || len(st.JingMai) != 2 {
		t.Fatalf("单发触发器不应重发：frames=%d jingmai=%d", len(extra), len(st.JingMai))
	}
	if tr := s.triggerByID("qiao_on_jianghu"); tr == nil || tr.Fires != 1 {
		t.Fatalf("qiao_on_jianghu.Fires 应为 1：%+v", tr)
	}
}

// 经内功书使用链触发：瞬时使用的读条尾段里，书行 / 学会提示之后跟开脉帧簇；
// 抬上限（已学的书）不发 OnLearnNeiGong。
func TestTriggerLearnViaItemUse(t *testing.T) {
	f := withTriggerHost(t, "")
	s, pl := f.s, f.pl
	st := &pl.roleState

	st.BagItems = []rolestate.BagItem{bookRow(6, "book_a", 2), bookRow(7, "book_b", 3)}
	s.dispatchCustom(pl, useMsg(2, 6, 1))
	frames := f.take()
	if len(st.NeiGong) != 2 || st.NeiGong[1].ConfigID != "ng_jh_201" {
		t.Fatalf("应学会 ng_jh_201：%+v", st.NeiGong)
	}
	if jingmai.Row(st, "jm_yinqiao") == nil || jingmai.Row(st, "jm_yangqiao") == nil {
		t.Fatal("使用链学江湖内功应开阴跷 / 阳跷")
	}
	// 开脉簇在扣件对之前（帧并入读条尾段，排在书行 / 学会提示 / 点数帧之后）：
	// 书行(18) → m141 → m1 → 点数/实力帧(10…) → 两簇开脉 → 扣件对。
	ops := opsOf(frames)
	if !strings.HasSuffix(ops, "18101e1e1018101e1e101919") || strings.Count(ops, "18101e1e10") != 2 {
		t.Fatalf("尾段应以两簇开脉帧 + 扣件对收尾：%s", ops)
	}
	if len(st.TriggerFired) != 1 || st.TriggerFired[0] != "qiao_on_jianghu" {
		t.Fatalf("台账 = %v", st.TriggerFired)
	}

	// 进阶书：已学的 ng_jh_201 抬上限（1 → 2）——不发 OnLearnNeiGong，触发器不动。
	s.dispatchCustom(pl, useMsg(2, 7, 1))
	extra := f.take()
	if st.NeiGong[1].MaxLevel != 2 {
		t.Fatalf("进阶书应抬上限到 2：%+v", st.NeiGong[1])
	}
	if strings.Contains(opsOf(extra), "18101e1e10") {
		t.Fatalf("抬上限不应重发开脉簇：%s", opsOf(extra))
	}
	if tr := s.triggerByID("qiao_on_jianghu"); tr.Fires != 1 {
		t.Fatalf("抬上限不应触发：%d", tr.Fires)
	}
}

// 存量档补开：已学江湖内功却没开跷脉的号，登录就绪（OnReady）补开；once=false
// 每次登录都评估，但 open 对已开通的脉不动、零帧。
func TestTriggerBackfillOnReady(t *testing.T) {
	f := withTriggerHost(t, "")
	s, pl := f.s, f.pl
	st := &pl.roleState
	st.NeiGong = append(st.NeiGong, rolestate.NeiGongBook{ConfigID: "ng_jh_201", Level: 1, MaxLevel: 3})

	s.clientReady(pl)
	frames := f.take()
	if jingmai.Row(st, "jm_yinqiao") == nil || jingmai.Row(st, "jm_yangqiao") == nil {
		t.Fatal("存量号登录就绪应补开阴跷 / 阳跷")
	}
	if n := jingMaiRowFrames(frames); n != 2 {
		t.Fatalf("就绪簇尾应推两条 View45 开脉行，got %d", n)
	}
	if len(st.TriggerFired) != 0 {
		t.Fatalf("once=false 的触发器不记台账：%v", st.TriggerFired)
	}
	s.clientReady(pl)
	f.take()
	if len(st.JingMai) != 2 {
		t.Fatalf("重登不应重复开通：%d", len(st.JingMai))
	}

	// 只学过坐忘功的号：不补。
	st.JingMai, st.NeiGong = nil, []rolestate.NeiGongBook{{ConfigID: "ng_jh_001", Level: 1}}
	s.clientReady(pl)
	if frames := f.take(); jingMaiRowFrames(frames) != 0 || len(st.JingMai) != 0 {
		t.Fatalf("只学过坐忘功不应补开：view45 行 %d jingmai=%d", jingMaiRowFrames(frames), len(st.JingMai))
	}
}

// 阈值邮件：点数事件带参评估（未到不发）；每件物品一封；单发台账拦重发；登录
// 就绪按玩家属性重估一次补发（清台账后再登录才再发）。
func TestTriggerPointsThresholdMail(t *testing.T) {
	f := withTriggerHost(t, `<trigger>
  <trigger id="points_20" source="player:OnNeiGongPointsChanged" desc="点数到 20">
    <condition kind="arg" prop="points" op="&gt;=" value="20"/>
    <behavior kind="mail" op="send" prop="内功小有所成" text="百尺竿头">
      <item id="book_a" num="2"/>
      <item id="book_b" num="1"/>
    </behavior>
  </trigger>
  <trigger id="points_10_login" source="player:OnReady" desc="登录按属性重估">
    <condition kind="prop" prop="PhaseNeiGongLevel" op="&gt;=" value="10"/>
    <behavior kind="mail" op="send" prop="点数达标" text="内功点数已过 10"/>
  </trigger>
</trigger>`)
	s, pl := f.s, f.pl
	st := &pl.roleState

	// 事件参数 10：未到 20，不发。
	s.firePlayerEvent(pl, eventOnNeiGongPointsChanged, eventbus.VarList{int32(10), int32(0), int32(0), int32(0)})
	if len(st.Letters) != 0 || len(f.take()) != 0 {
		t.Fatal("点数 10 不应发信")
	}
	// 事件参数 25：发两封（每件物品一封：客户端只读附件第一个 Object）。
	s.firePlayerEvent(pl, eventOnNeiGongPointsChanged, eventbus.VarList{int32(25), int32(1), int32(2), int32(3)})
	frames := f.take()
	if len(st.Letters) != 2 || len(frames) != 2 || opsOf(frames) != "1111" {
		t.Fatalf("应发两封信、两帧 0x11：letters=%d ops=%s", len(st.Letters), opsOf(frames))
	}
	first := st.Letters[0]
	if first.Title != "内功小有所成" || first.Content != "百尺竿头" ||
		!strings.Contains(first.Appendix, `Config="book_a"`) || !strings.Contains(first.Appendix, `Amount="2"`) ||
		!strings.Contains(st.Letters[1].Appendix, `Config="book_b"`) {
		t.Fatalf("信件字段 / 附件错位：%+v %+v", first, st.Letters[1])
	}
	if recordIndexOf(frames[0]) != entergen.RecordRecvLetter {
		t.Fatalf("信件帧应为 RecvLetterRec 行：% x", frames[0])
	}
	if len(st.TriggerFired) != 1 || st.TriggerFired[0] != "points_20" {
		t.Fatalf("台账 = %v", st.TriggerFired)
	}
	// 再发同样的事件：单发闸拦下。
	s.firePlayerEvent(pl, eventOnNeiGongPointsChanged, eventbus.VarList{int32(30), int32(1), int32(2), int32(3)})
	if extra := f.take(); len(st.Letters) != 2 || len(extra) != 0 {
		t.Fatalf("单发触发器不应重发：letters=%d frames=%d", len(st.Letters), len(extra))
	}

	// 登录就绪：玩家真实点数（ng_x 1 层 1 点）不到 10 → 不发。
	s.clientReady(pl)
	f.take()
	if len(st.Letters) != 2 {
		t.Fatalf("真实点数 1 不应触发 points_10_login：letters=%d", len(st.Letters))
	}
	// 学了 ng_jh_201（1 层 10 点）后真实点数 11：登录就绪按属性重估 → 发一次；
	// 再登录不重发；清台账后再登录才再发。
	st.NeiGong = append(st.NeiGong, rolestate.NeiGongBook{ConfigID: "ng_jh_201", Level: 1, MaxLevel: 3})
	s.clientReady(pl)
	f.take()
	if len(st.Letters) != 3 || st.Letters[2].Title != "点数达标" || st.Letters[2].Appendix != "" {
		t.Fatalf("登录应按属性补发一封纯文本信：%+v", st.Letters)
	}
	s.clientReady(pl)
	f.take()
	if len(st.Letters) != 3 {
		t.Fatalf("再登录不应重发：letters=%d", len(st.Letters))
	}
	triggerFiredRemove(st, "points_10_login")
	s.clientReady(pl)
	f.take()
	if len(st.Letters) != 4 {
		t.Fatalf("清台账后登录应再发：letters=%d", len(st.Letters))
	}
}

// 首次登录（OnReady 单发）+ 直接入包 + GM 白名单属性；行为链预检不过整条不触发。
func TestTriggerFirstLoginGiveAndPrecheck(t *testing.T) {
	f := withTriggerHost(t, `<trigger>
  <trigger id="first_login" source="player:OnReady" desc="首次登录礼包">
    <behavior kind="mail" op="send" prop="欢迎" text="初入江湖"/>
    <behavior kind="item" op="give"><item id="book_a" num="2"/></behavior>
    <behavior kind="common" op="add" prop="money" value="500"/>
  </trigger>
  <trigger id="bad_item" source="player:OnReady">
    <behavior kind="item" op="give"><item id="no_such_item" num="1"/></behavior>
  </trigger>
</trigger>`)
	s, pl := f.s, f.pl
	st := &pl.roleState
	money := st.Money

	// 直接在总线上发 OnReady（clientReady 的就绪簇另有一批帧，接线在后面单测）：
	// 信件行 → 入包帧 → CapitalType1。
	s.firePlayerEvent(pl, eventOnReady, nil)
	frames := f.take()
	if len(st.Letters) != 1 || st.Letters[0].Title != "欢迎" || st.Letters[0].Appendix != "" {
		t.Fatalf("首登应发一封纯文本信：%+v", st.Letters)
	}
	if countBagItems(pl, "book_a") != 2 {
		t.Fatalf("首登应直接入包 book_a ×2：%+v", st.BagItems)
	}
	if st.Money != money+500 {
		t.Fatalf("common add money 应 +500：%d → %d", money, st.Money)
	}
	ops := opsOf(frames)
	if len(frames) < 4 || frames[0][0] != 0x11 || recordIndexOf(frames[0]) != entergen.RecordRecvLetter {
		t.Fatalf("首帧应是信件行 0x11 RecvLetter：%s", ops)
	}
	if !strings.HasPrefix(ops[2:], "1918") || !strings.HasSuffix(ops, "10") {
		t.Fatalf("随后应是入包帧、末帧是属性帧：%s", ops)
	}
	if want := playerPropFrame(t, "CapitalType1", entergen.Int64Value(st.Money)); !bytes.Equal(frames[len(frames)-1], want) {
		t.Errorf("末帧应是 CapitalType1：% x，want % x", frames[len(frames)-1], want)
	}
	// bad_item：预检不过（物品无目录条目）→ 整条不触发、不记台账。
	if strings.Join(st.TriggerFired, ",") != "first_login" {
		t.Fatalf("台账应只有 first_login：%v", st.TriggerFired)
	}
	// 再登录（走 clientReady 的就绪簇尾，OnReady 在整表重放之后发）：首登触发器
	// 单发闸拦下；bad_item 仍预检不过。
	s.clientReady(pl)
	f.take()
	if len(st.Letters) != 1 || countBagItems(pl, "book_a") != 2 || st.Money != money+500 {
		t.Fatalf("再登录不应重发：letters=%d bag=%d money=%d", len(st.Letters), countBagItems(pl, "book_a"), st.Money)
	}
}

// 配置文件：enabled="false" 的规则不收；文件解析失败即零触发器并报错——没有
// 内嵌回落，坏文件不会悄悄退回一份缺省规则。
func TestTriggerConfigFile(t *testing.T) {
	f := withTriggerHost(t, `<trigger>
  <trigger id="off" source="player:OnReady" enabled="false">
    <behavior kind="mail" op="send" prop="x" text="y"/>
  </trigger>
  <trigger id="qiao_on_jianghu" source="player:OnLearnNeiGong">
    <condition kind="book" text="id=ng_jh_201"/>
    <behavior kind="jingmai" op="open" text="jm_yinqiao"/>
  </trigger>
  <trigger id="extra_rule" source="player:OnReady">
    <behavior kind="mail" op="send" prop="x" text="y"/>
  </trigger>
</trigger>`)
	s, pl := f.s, f.pl
	s.installTriggers()
	var ids []string
	for _, tr := range s.triggerList() {
		ids = append(ids, tr.ID)
	}
	if strings.Join(ids, ",") != "qiao_on_jianghu,extra_rule" {
		t.Fatalf("登记序 = %v，want [qiao_on_jianghu extra_rule]（enabled=false 的不收）", ids)
	}
	// 只认 ng_jh_201、只开阴跷。
	s.firePlayerEvent(pl, eventOnLearnNeiGong, eventbus.VarList{"ng_jh_202"})
	if frames := f.take(); len(frames) != 0 || len(pl.roleState.JingMai) != 0 {
		t.Fatalf("只认 ng_jh_201：frames=%d", len(frames))
	}
	s.firePlayerEvent(pl, eventOnLearnNeiGong, eventbus.VarList{"ng_jh_201"})
	f.take()
	if jingmai.Row(&pl.roleState, "jm_yinqiao") == nil || jingmai.Row(&pl.roleState, "jm_yangqiao") != nil {
		t.Fatalf("应只开阴跷：%+v", pl.roleState.JingMai)
	}

	// 坏文件 → 零触发器 + 报错，不回落。
	bad := filepath.Join(t.TempDir(), "trigger.xml")
	if err := os.WriteFile(bad, []byte(`<trigger><trigger id="a" source="player:OnReady"><condition kind="prop" value="ten"/></trigger></trigger>`), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("NINEYIN_TRIGGER", bad)
	resetTriggerRules()
	if rules := triggerRules(); len(rules) != 0 {
		t.Fatalf("坏文件应零触发器（没有内嵌回落）：%+v", rules)
	}
	if _, err := triggerRulesInfo(); err == nil {
		t.Fatal("坏文件应留解析失败原因")
	}
	s.triggerReset()
	s.installTriggers()
	if len(s.triggerList()) != 0 {
		t.Fatalf("坏文件下登记面应为空：%d", len(s.triggerList()))
	}
}

// 配置缺档：数据根没有 ini/event/trigger_default.xml → 报错、零触发器、不回落；
// 事件照发（总线在听），但没有任何行为发生。
func TestTriggerConfigMissing(t *testing.T) {
	f := withTriggerHost(t, "")
	s, pl := f.s, f.pl
	st := &pl.roleState
	if err := os.Remove(filepath.Join(jingMaiRoots()[0], triggerRelPath)); err != nil {
		t.Fatal(err)
	}
	resetTriggerRules()
	if rules := triggerRules(); len(rules) != 0 {
		t.Fatalf("缺档应零触发器（没有内嵌回落）：%+v", rules)
	}
	_, err := triggerRulesInfo()
	if err == nil || !strings.Contains(err.Error(), "trigger_default.xml") {
		t.Fatalf("缺档应报出路径：err=%v", err)
	}
	s.triggerReset()
	s.installTriggers()
	if len(s.triggerList()) != 0 {
		t.Fatalf("缺档下登记面应为空：%d", len(s.triggerList()))
	}
	s.firePlayerEvent(pl, eventOnLearnNeiGong, eventbus.VarList{"ng_jh_201"})
	f.take()
	if len(st.JingMai) != 0 || len(st.TriggerFired) != 0 {
		t.Fatalf("缺档下学江湖内功不应有任何行为：jingmai=%d ledger=%v", len(st.JingMai), st.TriggerFired)
	}
}

// GM：list 读登记面与台账；fire 强制触发（不带事件上下文、成功即记账）；reset
// 清台账。
func TestTriggerGM(t *testing.T) {
	f := withTriggerHost(t, `<trigger>
  <trigger id="gift" source="player:OnReady">
    <behavior kind="mail" op="send" prop="礼包" text="GM 测试"/>
  </trigger>
  <trigger id="learn_only" source="player:OnLearnNeiGong">
    <condition kind="book" text="family=ng_jh"/>
    <behavior kind="jingmai" op="open" text="jm_yinqiao"/>
  </trigger>
</trigger>`)
	s, pl := f.s, f.pl
	st := &pl.roleState

	// 登记面就是这一份文件（没有内嵌缺省可合并）。
	out := gmTrigger(t, s, pl, "list")
	if !strings.Contains(out, "gift") || !strings.Contains(out, "learn_only") ||
		strings.Contains(out, "qiao_on_jianghu") || !strings.Contains(out, "台账 []") {
		t.Fatalf("list 输出：%s", out)
	}
	// book 类条件没有事件上下文 → 不触发。
	out = gmTrigger(t, s, pl, "fire", "learn_only")
	if !strings.Contains(out, "触发=false") || len(st.JingMai) != 0 {
		t.Fatalf("fire 不带事件上下文应不触发 book 条件：%s jingmai=%d", out, len(st.JingMai))
	}
	out = gmTrigger(t, s, pl, "fire", "gift")
	f.take()
	if !strings.Contains(out, "触发=true") || len(st.Letters) != 1 || !triggerFiredHas(st, "gift") {
		t.Fatalf("fire gift 应发信并记账：%s letters=%d ledger=%v", out, len(st.Letters), st.TriggerFired)
	}
	// 已记账：OnReady 不再发。
	s.clientReady(pl)
	f.take()
	if len(st.Letters) != 1 {
		t.Fatalf("已记账的 gift 登录不应再发：letters=%d", len(st.Letters))
	}
	out = gmTrigger(t, s, pl, "reset", "gift")
	if !strings.Contains(out, "台账 []") || triggerFiredHas(st, "gift") {
		t.Fatalf("reset 应清台账：%s %v", out, st.TriggerFired)
	}
	if out = gmTrigger(t, s, pl, "fire", "nope"); !strings.Contains(out, "没有触发器") {
		t.Fatalf("未知触发器应报错：%s", out)
	}
}

// neiGongEvents：点数四件没变不发 OnNeiGongPointsChanged；变了发（带四件）。
func TestTriggerPointsEventOnlyOnChange(t *testing.T) {
	f := withTriggerHost(t, `<trigger>
  <trigger id="p" source="player:OnNeiGongPointsChanged">
    <behavior kind="mail" op="send" prop="p" text="p"/>
  </trigger>
</trigger>`)
	s, pl := f.s, f.pl
	st := &pl.roleState
	synced := pl.jingMai.points

	// 点数没变：不发。
	s.neiGongEvents(pl, nil, synced)
	if len(st.Letters) != 0 || len(f.take()) != 0 {
		t.Fatal("点数没变不应发 OnNeiGongPointsChanged")
	}
	// 变了（同步缓存被改）：发，且台账落档。
	pl.jingMai.points = ngPoints{phase: synced.phase + 1, yin: synced.yin, yang: synced.yang, taiji: synced.taiji}
	s.neiGongEvents(pl, nil, synced)
	f.take()
	if len(st.Letters) != 1 || !triggerFiredHas(st, "p") {
		t.Fatalf("点数变了应发 OnNeiGongPointsChanged：letters=%d ledger=%v", len(st.Letters), st.TriggerFired)
	}
}

// fillBagView 把某分类页填满（不可堆叠的占位行，槽位按 FreeBagSlot 顺次取）。
func fillBagView(st *rolestate.RoleState, viewID int) {
	for {
		slot := st.FreeBagSlot(viewID)
		if slot == 0 {
			return
		}
		st.BagItems = append(st.BagItems, rolestate.BagItem{
			Slot: slot, ConfigID: fmt.Sprintf("filler_%d", slot), ViewID: viewID, Amount: 1, MaxAmount: 1, Seq: int64(slot),
		})
	}
}

// fillMailbox 塞 n 封占位信。
func fillMailbox(st *rolestate.RoleState, n int) {
	for i := 0; i < n; i++ {
		st.Letters = append(st.Letters, rolestate.Letter{Serial: fmt.Sprintf("fill_%d", i)})
	}
}

// 背包放不下 → 转邮件（这件物品一封）；行为链的资源账按顺序累计：邮箱兜不住
// 整条链就整条不触发、不记台账，腾出封位后再发——不会「前面发了、后面失败、
// 重试重复发」。
func TestTriggerGiveBagFullAndChainBudget(t *testing.T) {
	f := withTriggerHost(t, `<trigger>
  <trigger id="gift" source="player:OnReady">
    <behavior kind="mail" op="send" prop="礼包" text="两件">
      <item id="book_b" num="1"/>
      <item id="book_c" num="1"/>
    </behavior>
    <behavior kind="item" op="give"><item id="book_a" num="2"/></behavior>
  </trigger>
</trigger>`)
	s, pl := f.s, f.pl
	st := &pl.roleState
	fillBagView(st, 1) // book_* 都在分类页 1：give 必转邮件

	// 邮箱只剩 2 封位：mail 要 2、give 转邮件要 1 → 整条预检不过，一封不发。
	fillMailbox(st, mailBoxCap-2)
	s.firePlayerEvent(pl, eventOnReady, nil)
	if frames := f.take(); len(frames) != 0 || len(st.Letters) != mailBoxCap-2 || len(st.TriggerFired) != 0 {
		t.Fatalf("邮箱兜不住整条链应整条不触发：frames=%d letters=%d ledger=%v", len(frames), len(st.Letters), st.TriggerFired)
	}

	// 腾出 1 封位（剩 3）：触发——mail 两封（每件一封）+ give 转邮件一封。
	st.Letters = st.Letters[:mailBoxCap-3]
	s.firePlayerEvent(pl, eventOnReady, nil)
	frames := f.take()
	if len(st.Letters) != mailBoxCap || len(frames) != 3 || opsOf(frames) != "111111" {
		t.Fatalf("应发三封信、三帧 0x11：letters=%d ops=%s", len(st.Letters), opsOf(frames))
	}
	last := st.Letters[len(st.Letters)-1]
	if last.Title != triggerMailItemTag || !strings.Contains(last.Appendix, `Config="book_a"`) || !strings.Contains(last.Appendix, `Amount="2"`) {
		t.Fatalf("give 转邮件的信应带这件物品的附件：%+v", last)
	}
	if st.Letters[mailBoxCap-3].Title != "礼包" || st.Letters[mailBoxCap-2].Title != "礼包" {
		t.Fatalf("mail 行为应发两封「礼包」：%+v", st.Letters[mailBoxCap-3:])
	}
	if countBagItems(pl, "book_a") != 0 || !triggerFiredHas(st, "gift") {
		t.Fatalf("背包满不应入包；触发成功应记账：bag=%d ledger=%v", countBagItems(pl, "book_a"), st.TriggerFired)
	}
}

// 链内背包模拟：两个 give 共用一个空格时，预检就按顺序占位——第一件进背包、
// 第二件按「转邮件」订封位；邮箱没封位则整条不触发。
func TestTriggerChainBudgetBagSimulation(t *testing.T) {
	f := withTriggerHost(t, `<trigger>
  <trigger id="gift" source="player:OnReady">
    <behavior kind="item" op="give"><item id="book_a" num="2"/></behavior>
    <behavior kind="item" op="give"><item id="book_b" num="1"/></behavior>
  </trigger>
</trigger>`)
	s, pl := f.s, f.pl
	st := &pl.roleState
	fillBagView(st, 1)
	st.BagItems = st.BagItems[1:] // 只留槽位 1 一个空格

	// 邮箱满：第二件转不了邮件 → 整条预检不过（第一件也不发）。
	fillMailbox(st, mailBoxCap)
	s.firePlayerEvent(pl, eventOnReady, nil)
	if frames := f.take(); len(frames) != 0 || countBagItems(pl, "book_a") != 0 || len(st.TriggerFired) != 0 {
		t.Fatalf("邮箱满应整条不触发：frames=%d bag=%d ledger=%v", len(frames), countBagItems(pl, "book_a"), st.TriggerFired)
	}

	// 清空邮箱：第一件进背包占掉空格，第二件转邮件。
	st.Letters = nil
	s.firePlayerEvent(pl, eventOnReady, nil)
	f.take()
	if countBagItems(pl, "book_a") != 2 || len(st.Letters) != 1 ||
		!strings.Contains(st.Letters[0].Appendix, `Config="book_b"`) || !triggerFiredHas(st, "gift") {
		t.Fatalf("应 book_a 入包、book_b 转邮件：bag=%d letters=%+v ledger=%v", countBagItems(pl, "book_a"), st.Letters, st.TriggerFired)
	}
}

// rule 类条件：rule/condition.ini 的条件号（internal/condrule 求值，数据根同内功
// 书门槛）；取值面同 prop。
func TestTriggerRuleCondition(t *testing.T) {
	f := withTriggerHost(t, `<trigger>
  <trigger id="sex_is" source="player:OnReady">
    <condition kind="rule" prop="9001"/>
    <behavior kind="mail" op="send" prop="a" text="a"/>
  </trigger>
  <trigger id="sex_isnt" source="player:OnReady">
    <condition kind="rule" prop="9002"/>
    <behavior kind="mail" op="send" prop="b" text="b"/>
  </trigger>
</trigger>`)
	s, pl := f.s, f.pl
	st := &pl.roleState
	rule := filepath.Join(jingMaiRoots()[0], "share", "rule")
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(rule, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	raw, err := os.ReadFile(filepath.Join(rule, "condition.ini"))
	if err != nil {
		t.Fatal(err)
	}
	other := st.Sex + 1
	write("condition_formula.ini", "[0]\nComment=none\n")
	write("condition.ini", string(raw)+fmt.Sprintf(
		"[9001]\nType=1\nName=Sex\nPara1=<>\nmin=%d\nmax=%d\n[9002]\nType=1\nName=Sex\nPara1=<>\nmin=%d\nmax=%d\n",
		st.Sex, st.Sex, other, other))

	s.firePlayerEvent(pl, eventOnReady, nil)
	f.take()
	if len(st.Letters) != 1 || st.Letters[0].Title != "a" || !triggerFiredHas(st, "sex_is") || triggerFiredHas(st, "sex_isnt") {
		t.Fatalf("rule 9001 应满足、9002 不应：letters=%+v ledger=%v", st.Letters, st.TriggerFired)
	}
}

// common set：GM 白名单属性直设，属帧与 gm set 同形。
func TestTriggerCommonSet(t *testing.T) {
	f := withTriggerHost(t, `<trigger>
  <trigger id="setgold" source="player:OnReady">
    <behavior kind="common" op="set" prop="gold" value="777"/>
  </trigger>
</trigger>`)
	s, pl := f.s, f.pl
	s.firePlayerEvent(pl, eventOnReady, nil)
	frames := f.take()
	want, err := goldFrame(pl)
	if err != nil {
		t.Fatal(err)
	}
	if pl.roleState.Gold != 777 || len(frames) != 1 || !bytes.Equal(frames[0], want) {
		t.Fatalf("gold 应直设 777 并推属帧：gold=%d frames=% x want=% x", pl.roleState.Gold, frames, want)
	}
}

// triggerRegister（官方 Register 面）：登记即订阅；同 id 覆盖换了 Source 也要补订。
func TestTriggerRegisterAPI(t *testing.T) {
	f := withTriggerHost(t, "")
	s, pl := f.s, f.pl
	st := &pl.roleState
	mail := func(id, source string) *eventbus.StageTrigger {
		return &eventbus.StageTrigger{ID: id, Source: source, Once: true,
			Behaviors: []eventbus.StageBehavior{{Kind: "mail", Op: "send", Prop: id, Text: id}}}
	}
	s.triggerRegister(mail("api", "player:OnLearnNeiGong"))
	s.firePlayerEvent(pl, eventOnLearnNeiGong, eventbus.VarList{"ng_x"})
	f.take()
	if len(st.Letters) != 1 || st.Letters[0].Title != "api" {
		t.Fatalf("登记后事件应触发：%+v", st.Letters)
	}
	// 同 id 覆盖：Source 换成 OnReady；台账里已有 api → 单发闸拦下。
	s.triggerRegister(mail("api", "player:OnReady"))
	s.firePlayerEvent(pl, eventOnReady, nil)
	f.take()
	if len(st.Letters) != 1 {
		t.Fatalf("已记账的单发触发器不应再发：letters=%d", len(st.Letters))
	}
	triggerFiredRemove(st, "api")
	s.firePlayerEvent(pl, eventOnReady, nil)
	f.take()
	if len(st.Letters) != 2 {
		t.Fatalf("覆盖后的新 Source 应被订阅：letters=%d", len(st.Letters))
	}
	triggerFiredRemove(st, "api")
	s.firePlayerEvent(pl, eventOnLearnNeiGong, eventbus.VarList{"ng_x"})
	f.take()
	if len(st.Letters) != 2 {
		t.Fatalf("旧 Source 不应再命中：letters=%d", len(st.Letters))
	}
}

// OnEntry 静默：行为照常执行（改状态），帧丢弃——效果随随后的进场 / 就绪簇整推。
func TestTriggerEntryIsSilent(t *testing.T) {
	f := withTriggerHost(t, `<trigger>
  <trigger id="prep" source="player:OnEntry" once="false">
    <behavior kind="jingmai" op="open" text="jm_yinqiao"/>
    <behavior kind="item" op="give"><item id="book_a" num="1"/></behavior>
    <behavior kind="mail" op="send" prop="信" text="正文"/>
  </trigger>
</trigger>`)
	s, pl := f.s, f.pl
	st := &pl.roleState
	if n := s.firePlayerEntry(pl); n == 0 {
		t.Fatal("OnEntry 应有源触发器在听")
	}
	if frames := f.take(); len(frames) != 0 {
		t.Fatalf("OnEntry 不应发任何帧（视图未建）：ops=%s", opsOf(frames))
	}
	if jingmai.Row(st, "jm_yinqiao") == nil || countBagItems(pl, "book_a") != 1 || len(st.Letters) != 1 {
		t.Fatalf("OnEntry 的行为应照常改状态：jingmai=%d bag=%d letters=%d", len(st.JingMai), countBagItems(pl, "book_a"), len(st.Letters))
	}
}

// 条件 / 过滤纯函数的词汇面。
func TestTriggerCondHelpers(t *testing.T) {
	f := withTriggerHost(t, "")
	s, pl := f.s, f.pl
	cases := []struct {
		cur, op, want string
		ok            bool
	}{
		{"10", ">=", "10", true}, {"9", ">=", "10", false}, {"010", "=", "10", true},
		{"ng_jh", "=", "ng_mp|ng_jh", true}, {"ng_jh", "!=", "ng_mp|ng_jh", false}, {"ng_jh", "==", "ng_jh", true},
		{"abc", ">", "abd", false}, {"abc", "<", "abd", true}, {"x", "=>", "x", false},
	}
	for _, c := range cases {
		if got := condCompare(c.cur, c.op, c.want); got != c.ok {
			t.Errorf("condCompare(%q,%q,%q)=%v want %v", c.cur, c.op, c.want, got, c.ok)
		}
	}
	// bookFilter：family / belong / staticData 多属性 AND；空过滤串匹配任何书。
	if !s.bookFilter(pl, "ng_jh_201", "family=ng_jh,belong=ng_jh,staticData=2") {
		t.Error("ng_jh_201 应满足 family=ng_jh,belong=ng_jh,staticData=2")
	}
	if s.bookFilter(pl, "ng_jh_201", "family=ng_jh,id!=ng_jh_201") || s.bookFilter(pl, "ng_x", "staticData=2") {
		t.Error("不满足的过滤串不应通过")
	}
	if !s.bookFilter(pl, "ng_x", "") {
		t.Error("空过滤串应匹配任何书")
	}
	if bookFamily("ng_jh_201") != "ng_jh" || bookFamily("ng_x") != "ng" || bookFamily("plain") != "plain" {
		t.Error("bookFamily 前缀族错位")
	}
	if k, w, op := cutFilter(" id != ng_jh_001 "); k != "id" || w != "ng_jh_001" || op != "!=" {
		t.Errorf("cutFilter = %q %q %q", k, w, op)
	}
	if v, ok := eventArg(eventOnNeiGongPointsChanged, eventbus.VarList{int32(3), int32(1), int32(2), int32(3)}, "yang"); !ok || v != "2" {
		t.Errorf("eventArg yang = %q %v", v, ok)
	}
	if _, ok := eventArg(eventOnReady, nil, "points"); ok {
		t.Error("OnReady 没有 points 参数")
	}
	if v, ok := s.triggerProp(pl, "Sex"); !ok || v != fmt.Sprint(pl.roleState.Sex) {
		t.Errorf("triggerProp Sex = %q %v", v, ok)
	}
	if _, ok := s.triggerProp(pl, "Nope"); ok {
		t.Error("未知属性应取不到")
	}
	if ids := triggerIDs(" a, ,b "); strings.Join(ids, "|") != "a|b" {
		t.Errorf("triggerIDs = %v", ids)
	}
	if condValue(eventbus.StageCondition{Value: 7}) != "7" || condValue(eventbus.StageCondition{Value: 7, Text: "x"}) != "x" {
		t.Error("condValue 应 text 优先、否则 value")
	}
}
