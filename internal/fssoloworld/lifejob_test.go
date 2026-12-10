package fssoloworld

// lifejob_test.go 生活职业（lifejob.go / lifegather.go / lifefishing.go）：拜师要约与回执、
// 学费 / 同组上限 / 盘缠不够的拒收、师傅处升级、放弃；采集的门槛、读条帧序、到点发
// 采集物与熟练度、位移打断、次数与采空回场；钓鱼的门槛、小游戏状态机与鱼获；GM life。
// 配置面用 lifedata.Override 钉一张合成目录。

import (
	"encoding/binary"
	"math/rand"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/lifedata"
	"github.com/lizhanyin/9yin-server-go/internal/npcfeed"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// lifeTables 合成生活职业表（经进程级 lifedata.Override 生效，收尾还原）：五个职业、两个
// 拜师组（采集组上限 2、学费 10/2000/10000；制造组上限 1、学费 500）、升级需求
// 1200/2880/5760、矿工 2 级奖修为 1200、到级身份 1201–1203；钓鱼 0 档；铁矿 3 次（非名俊
// 1 次）、铜矿（要 3 级）、白鲟群 4 次（非名俊 2 次）。樵夫的工具是目录里没有的一件
// （tool_qf_nope_99——验「放不下工具整单失败」）。随机源定种、感叹关掉。
func lifeTables(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{
		lifedata.JobFile: strings.Join([]string{
			"//生活职业相关属性", "[config]", "GetExpPercent=2", "",
			"[sh_kg]", "min=1", "max=300", "tool=tool_kg_01", "toolnum=1", "Origin=sta_kg0101", "GivePoint=20", "",
			"[sh_yf]", "min=1", "max=300", "tool=tool_yf_01", "toolnum=1", "Origin=sta_yf0101", "GivePoint=20", "",
			"[sh_qf]", "min=1", "max=300", "tool=tool_qf_nope_99", "toolnum=1", "GivePoint=20", "",
			"[sh_tj]", "min=1", "max=300", "tool=tool_tj_01", "toolnum=1", "GivePoint=20", "",
			"[sh_cf]", "min=1", "max=300", "tool=tool_cf_01", "toolnum=1", "GivePoint=20", "",
		}, "\n"),
		lifedata.JobTypeFile: strings.Join([]string{
			"[0]", "TypeName=采集类", "JobType=0", "r=sh_kg,505", "r=sh_yf,511", "r=sh_qf,512", "",
			"[1]", "TypeName=制造类", "JobType=6", "r=sh_tj,509", "r=sh_cf,510", "",
		}, "\n"),
		lifedata.StudyCastFile: strings.Join([]string{
			"[1]", "cast=10|0,2000|0,10000|0", "jobname=sh_kg,sh_yf,sh_qf", "needlevel=0", "studynumlimit=2", "",
			"[2]", "cast=500|0,200000|1", "jobname=sh_tj,sh_cf", "studynumlimit=1", "",
		}, "\n"),
		lifedata.LevelExpFile: strings.Join([]string{
			"[sh_kg]", "r=1200,,2753-2753,,11865,", "r=4080,,2754-2754,,11865,", "r=9840,,2755-2755,,11865,", "",
			"[sh_yf]", "r=1200,,2761-2761,,11865,", "r=4080,,2762-2762,,11865,", "",
		}, "\n"),
		lifedata.FacultyPrizeFile: "[1]\nFacultyID=1000\nJob=sh_kg\nLevel=1\n\n[19]\nFacultyID=1200\nJob=sh_kg\nLevel=2\n",
		lifedata.OriginFile:       "[origin_id]\nsh_kg=1201;1202;1203\n",
		lifedata.FishingFile: strings.Join([]string{
			"[0]", "BeginValue=10", "MaxValue=20", "Error=3", "MinBeginTime=1", "MaxBeginTime=6",
			"MinPullTime=2", "MaxPullTime=5", "MinFreeTime=1", "MaxFreeTime=3", "PullRatio=80", "FishPower=1", "",
		}, "\n"),
		lifedata.GatherDropFile: "[fishnpc10076]\nCommonDrop=fish_10190\nSepcialDrop=fish_10197\n",
		lifedata.GatherNodeFile: strings.Join([]string{
			"NPC编号\t对象类型\t名称\tNPC类型\t采集范围\t采集动作名\t刷新时间（ms）\t读条时间(ms)\t采集类型\t参数1\t参数2\t钓鱼难度\t掉落\t掉落物品\t最多可采集次数\t非vip采集次数\t体力\t消耗工具耐久\t工具限制ID（不填写表示没有限制）",
			"kuangshi_1001npc01\tMineNpc\t铁矿\t142\t2.5\tinteract006\t20000\t5000\t2\tsh_kg\t\t\t\t\t3\t1\t1\t10\t208",
			"kuangshi_1002npc01\tMineNpc\t铜矿\t142\t2.5\tinteract006\t20000\t5000\t2\tsh_kg\t3\t\t\t\t1\t1\t1\t10\t208",
			"fishnpc10076\tMineNpc\t白鲟群\t141\t20\tinteract006\t20000\t5000\t2\tsh_yf\t\t1\tfishnpc10076\t\"fish_10190,fish_10197\"\t4\t2\t1\t100\t207",
			"jh_sh_gathernpc_1010\tMineNpc\t岩石矿\t142\t2.5\tinteract006\t20000\t5000\t2\t\t\t\t\t\t3\t1\t1\t10\t",
			"",
		}, "\n"),
	}
	for name, text := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	catalog := lifedata.LoadRoot(dir)
	if catalog.Len() != 5 || catalog.LevelNeed("sh_kg") == nil || len(catalog.Origins("sh_kg")) != 3 {
		t.Fatalf("合成生活职业表没装载：%+v", catalog)
	}
	lifedata.Override(catalog)
	prevRand, prevFlavor := lifeRand, lifeFlavorChance
	lifeRand = rand.New(rand.NewSource(7))
	lifeFlavorChance = 0
	t.Cleanup(func() {
		lifedata.Override(nil)
		lifeRand, lifeFlavorChance = prevRand, prevFlavor
	})
}

// ---- 帧读数 ----

// lifeTake 取走捕获帧并清空。
func lifeTake(out *[][]byte) [][]byte {
	frames := *out
	*out = nil
	return frames
}

// lifeCustom 一张 0x1E 自定义帧：消息号与参数（不含消息号）。
type lifeCustom struct {
	id   int32
	args []entergen.CustomInboundValue
}

// lifeCustoms 0x1E 帧序列（按帧序）。
func lifeCustoms(frames [][]byte) []lifeCustom {
	var out []lifeCustom
	for _, fr := range frames {
		if len(fr) == 0 || fr[0] != 0x1E {
			continue
		}
		if msg, err := entergen.ParseCustomMessage(fr); err == nil && len(msg.Values) > 0 {
			out = append(out, lifeCustom{id: msg.Values[0].Int32, args: msg.Values[1:]})
		}
	}
	return out
}

// lifeCustomIDs 0x1E 帧的消息号序列。
func lifeCustomIDs(frames [][]byte) []int32 {
	customs := lifeCustoms(frames)
	out := make([]int32, 0, len(customs))
	for _, c := range customs {
		out = append(out, c.id)
	}
	return out
}

// lifeCustomOf 首条该号 0x1E 帧。
func lifeCustomOf(frames [][]byte, id int32) (lifeCustom, bool) {
	for _, c := range lifeCustoms(frames) {
		if c.id == id {
			return c, true
		}
	}
	return lifeCustom{}, false
}

// lifeTips m1 [2, 编号, 参数…] 的（编号, 参数串）序列：参数按序竖线拼接，整型也转字。
func lifeTips(frames [][]byte) [][2]string {
	var out [][2]string
	for _, c := range lifeCustoms(frames) {
		if c.id != 1 || len(c.args) < 2 || c.args[0].Int32 != 2 {
			continue
		}
		var params []string
		for _, v := range c.args[2:] {
			if v.Type == 6 {
				params = append(params, v.Text)
			} else if v.Type == 2 {
				params = append(params, strconv.Itoa(int(v.Int32)))
			}
		}
		out = append(out, [2]string{c.args[1].Text, strings.Join(params, "|")})
	}
	return out
}

// lifeTipCodes m1 [2, 编号, …] 的编号序列。
func lifeTipCodes(frames [][]byte) []string {
	var out []string
	for _, tip := range lifeTips(frames) {
		out = append(out, tip[0])
	}
	return out
}

func joinTips(frames [][]byte) string { return strings.Join(lifeTipCodes(frames), ",") }

// lifeRecordOps job_rec 的记录族帧 (op, 行号) 序列——0x11 加行 / 0x12 删行 / 0x13 逐格改。
func lifeRecordOps(frames [][]byte) [][2]int {
	var out [][2]int
	for _, f := range frames {
		if len(f) < 14 || binary.LittleEndian.Uint16(f[10:12]) != entergen.RecordJobRec() {
			continue
		}
		switch f[0] {
		case 0x12: // 删行帧 14 字节
			out = append(out, [2]int{0x12, int(binary.LittleEndian.Uint16(f[12:14]))})
		case 0x11:
			if len(f) < 16 {
				continue
			}
			out = append(out, [2]int{0x11, int(binary.LittleEndian.Uint16(f[12:14]))})
		case 0x13:
			out = append(out, [2]int{0x13, int(binary.LittleEndian.Uint16(f[14:16]))})
		}
	}
	return out
}

// lifeGridCells 首张 0x13 逐格改帧的 列 → 值。
func lifeGridCells(frames [][]byte) map[int]uint32 {
	for _, f := range frames {
		if len(f) < 16 || f[0] != 0x13 || binary.LittleEndian.Uint16(f[10:12]) != entergen.RecordJobRec() {
			continue
		}
		out := map[int]uint32{}
		body := f[16:]
		for range int(binary.LittleEndian.Uint16(f[12:14])) {
			out[int(body[0])] = binary.LittleEndian.Uint32(body[1:])
			body = body[5:]
		}
		return out
	}
	return nil
}

// lifeStrings 帧里玩家 0x10 属性帧按名汇总成串（后者覆盖前者；State 这类串属性也收）。
func lifeStrings(t *testing.T, frames [][]byte) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, f := range frames {
		if len(f) >= 12 && f[0] == 0x10 {
			for name, value := range decodePropBlock(t, f, 10, 12) {
				out[name] = value
			}
		}
	}
	return out
}

// lifeStateFrames 帧里带 State 属性的 0x10 帧的 State 值序列。
func lifeStateFrames(t *testing.T, frames [][]byte) []string {
	t.Helper()
	var out []string
	for _, f := range frames {
		if len(f) >= 12 && f[0] == 0x10 {
			if state, has := decodePropBlock(t, f, 10, 12)["State"]; has {
				out = append(out, state)
			}
		}
	}
	return out
}

// lifeMenu 给玩家挂一个「生活职业」行的活动菜单（objectID=7）。
func lifeMenu(pl *Player, job string) {
	npcMenuMu.Lock()
	npcMenuState[pl.Conn1] = &npcActiveMenu{objectID: 7, ownerID: 1, services: []npcService{{mark: npcMarkJob, label: "生活职业", value: job}}}
	npcMenuMu.Unlock()
}

func lifeBagCount(st *rolestate.RoleState, configID string) int {
	n := 0
	for i := range st.BagItems {
		if strings.EqualFold(st.BagItems[i].ConfigID, configID) {
			n += st.BagItems[i].Amount
		}
	}
	return n
}

func containsInt(list []int32, want int32) bool {
	for _, v := range list {
		if v == want {
			return true
		}
	}
	return false
}

func containsStr(list []string, want string) bool {
	for _, v := range list {
		if v == want {
			return true
		}
	}
	return false
}

// ---- 拜师 ----

// TestLifeJobLearnFlow 拜师：菜单行 → 关对话 → S2C 584[1] → C2S 864[2] → 扣学费、建行、
// 发属性、脱离新手保护；已学 / 盘缠不够 / 同组上限 / 制造类上限的拒收；到瓶颈后
// 584[2] → 864[3] 升级；放弃删行。
func TestLifeJobLearnFlow(t *testing.T) {
	lifeTables(t)
	s, pl := newCustomTestServer(t)
	out := captureFrames(t)
	st := &pl.roleState
	st.Money, st.Faculty, st.FreshManSettled = 100, 500, true // 新手保护中（没有达标的内功）
	pl.freshManProtect = 1

	// 没学过：关对话 m8×2 → 584[1]；在途职业记下。
	lifeMenu(pl, "sh_kg")
	s.handleNPCObjectRequest(pl, npcObjectRequest{ObjectID: 7, OwnerID: 1, FuncID: lifeFuncID})
	got := lifeTake(out)
	if ids := lifeCustomIDs(got); len(ids) != 3 || ids[0] != 8 || ids[1] != 8 || ids[2] != serverJobMsg {
		t.Fatalf("菜单行应答 = %v", ids)
	}
	if offer, _ := lifeCustomOf(got, serverJobMsg); len(offer.args) != 1 || offer.args[0].Int32 != jobSubStudy {
		t.Fatalf("584 参数异常: %+v", offer.args)
	}
	if pl.life.offer != "sh_kg" || pl.life.offerSub != jobSubStudy {
		t.Fatalf("在途职业 = %q/%d", pl.life.offer, pl.life.offerSub)
	}
	// 不是生活职业的 Job 列（my_home 之类）：照旧只关对话，不开要约。
	lifeMenu(pl, "my_home")
	s.handleNPCObjectRequest(pl, npcObjectRequest{ObjectID: 7, OwnerID: 1, FuncID: lifeFuncID})
	got = lifeTake(out)
	if ids := lifeCustomIDs(got); len(ids) != 2 || ids[0] != 8 {
		t.Fatalf("非生活职业不该发要约：%v", ids)
	}
	// 确认：C2S 864[2]（不带职业，取在途）。
	lifeMenu(pl, "sh_kg")
	s.handleNPCObjectRequest(pl, npcObjectRequest{ObjectID: 7, OwnerID: 1, FuncID: lifeFuncID})
	lifeTake(out)
	s.dispatchCustom(pl, customMsg(864, customInt(2)))
	got = lifeTake(out)
	// 提示：工具到货（11710，真目录在位时）→ 11703 成为矿工 → ui_notice_new_life。
	tips := lifeTips(got)
	if arg, gained := lifeTipArgOf(got, jobTipItemGain); gained && arg != "tool_kg_01|1" {
		t.Fatalf("工具到货提示 = %q", arg)
	}
	var want [][2]string
	for _, tip := range tips {
		if tip[0] != jobTipItemGain {
			want = append(want, tip)
		}
	}
	if len(want) != 2 || want[0] != ([2]string{"11703", "ui_KuangGong"}) || want[1][0] != jobTipNewLife {
		t.Fatalf("拜师提示 = %v", tips)
	}
	if ops := lifeRecordOps(got); len(ops) != 1 || ops[0] != ([2]int{0x11, 0}) {
		t.Fatalf("应追加 job_rec 第 0 行: %v", ops)
	}
	if props := lifeStrings(t, got); props["HasLearnJob"] != "1" || props["NewJob"] != "1" || props["Ene"] != "100" ||
		props["MaxEne"] != "100" || props["FreshManProtect"] != "0" {
		t.Fatalf("拜师后的属性帧 = %v", props)
	}
	if !containsInt(lifeCustomIDs(got), serverNewLifeJob) {
		t.Fatalf("应发 S2C 138：%v", lifeCustomIDs(got))
	}
	if len(st.Life.Jobs) != 1 || st.Life.Jobs[0].ID != "sh_kg" || st.Life.Jobs[0].Level != 1 || st.Life.Jobs[0].NextExp != 1200 ||
		st.Life.Jobs[0].Daily != 20 || st.Money != 90 || pl.freshManProtect != 0 || pl.life.offer != "" {
		t.Fatalf("拜师后状态: life=%+v money=%d protect=%d offer=%q", st.Life, st.Money, pl.freshManProtect, pl.life.offer)
	}
	// 已学：11701。
	s.dispatchCustom(pl, customMsg(864, customInt(2), customStr("sh_kg")))
	got = lifeTake(out)
	if tips := lifeTips(got); len(got) != 1 || len(tips) != 1 || tips[0][0] != jobTipAlready {
		t.Fatalf("已学应只回 11701：%v（帧 %d）", tips, len(got))
	}
	// 盘缠不够（同组第 2 门 2000 > 90）：60214，什么都不动。
	s.dispatchCustom(pl, customMsg(864, customInt(2), customStr("sh_yf")))
	got = lifeTake(out)
	if tips := lifeTips(got); len(got) != 1 || len(tips) != 1 || tips[0][0] != jobTipNoTuition {
		t.Fatalf("盘缠不够应只回 60214：%v", tips)
	}
	// 凑够盘缠学第二门：学费 2000。
	st.Money = 5000
	s.dispatchCustom(pl, customMsg(864, customInt(2), customStr("sh_yf")))
	got = lifeTake(out)
	if arg, _ := lifeTipArgOf(got, "11703"); arg != "ui_YuFu" || len(st.Life.Jobs) != 2 || st.Money != 3000 {
		t.Fatalf("第二门: tips=%v jobs=%d money=%d", lifeTips(got), len(st.Life.Jobs), st.Money)
	}
	// 同组上限 2：第三门拒（采集系文案）。
	s.dispatchCustom(pl, customMsg(864, customInt(2), customStr("sh_qf")))
	got = lifeTake(out)
	if tips := lifeTipCodes(got); len(tips) != 1 || tips[0] != jobTipLimitGather {
		t.Fatalf("同组上限应只回 %s：%v", jobTipLimitGather, tips)
	}
	// 制造类上限 1：第一门 500，第二门 60212。
	s.dispatchCustom(pl, customMsg(864, customInt(2), customStr("sh_tj")))
	lifeTake(out)
	s.dispatchCustom(pl, customMsg(864, customInt(2), customStr("sh_cf")))
	got = lifeTake(out)
	if tips := lifeTipCodes(got); len(tips) != 1 || tips[0] != jobTipLimitMake {
		t.Fatalf("制造类上限应只回 %s：%v", jobTipLimitMake, tips)
	}
	if len(st.Life.Jobs) != 3 || st.Money != 2500 {
		t.Fatalf("铁匠后: jobs=%d money=%d", len(st.Life.Jobs), st.Money)
	}

	// 没到瓶颈：864[3] 无应答；菜单行只关对话。
	s.dispatchCustom(pl, customMsg(864, customInt(3), customStr("sh_kg")))
	got = lifeTake(out)
	if len(got) != 0 {
		t.Fatalf("没到瓶颈的升级不该有帧：%d", len(got))
	}
	lifeMenu(pl, "sh_kg")
	s.handleNPCObjectRequest(pl, npcObjectRequest{ObjectID: 7, OwnerID: 1, FuncID: lifeFuncID})
	got = lifeTake(out)
	if ids := lifeCustomIDs(got); len(ids) != 2 {
		t.Fatalf("没到瓶颈点菜单行应只关对话：%v", ids)
	}
	// 到瓶颈：菜单行 → 584[2] → 864[3] 升级。
	st.Life.Jobs[0].Exp = 1200
	lifeMenu(pl, "sh_kg")
	s.handleNPCObjectRequest(pl, npcObjectRequest{ObjectID: 7, OwnerID: 1, FuncID: lifeFuncID})
	got = lifeTake(out)
	if offer, _ := lifeCustomOf(got, serverJobMsg); len(offer.args) != 1 || offer.args[0].Int32 != jobSubUpgrade || pl.life.offer != "sh_kg" {
		t.Fatalf("升级要约异常: %+v offer=%q", offer.args, pl.life.offer)
	}
	s.dispatchCustom(pl, customMsg(864, customInt(3)))
	got = lifeTake(out)
	if tips := lifeTips(got); len(tips) != 3 || tips[0][0] != "1012" || tips[1][0] != jobTipUpgraded ||
		tips[2] != ([2]string{jobTipOrigin, "ui_KuangGong|2"}) {
		t.Fatalf("升级提示 = %v", tips)
	}
	if cells := lifeGridCells(got); cells[1] != 2 || cells[2] != 0 || cells[3] != 2880 {
		t.Fatalf("升级逐格改 = %v", cells)
	}
	if ops := lifeRecordOps(got); len(ops) != 1 || ops[0] != ([2]int{0x13, 0}) {
		t.Fatalf("应只改第 0 行: %v", ops)
	}
	if v, _ := lifeCustomOf(got, serverJobMsg); len(v.args) != 2 || v.args[0].Int32 != 3 || v.args[1].Text != "sh_kg" {
		t.Fatalf("应发 584[3,职业] 开身份窗：%+v", v.args)
	}
	if job := st.Life.Jobs[0]; job.Level != 2 || job.Exp != 0 || job.NextExp != 2880 || st.Faculty != 1700 || pl.life.offer != "" {
		t.Fatalf("升级后: job=%+v faculty=%d offer=%q", job, st.Faculty, pl.life.offer)
	}
	// 满级（sh_yf 表里两级需求 → 3 级即满）：菜单行回 ui_sh_manji。
	st.Life.Jobs[1].Level = 3
	lifeMenu(pl, "sh_yf")
	s.handleNPCObjectRequest(pl, npcObjectRequest{ObjectID: 7, OwnerID: 1, FuncID: lifeFuncID})
	got = lifeTake(out)
	if tips := lifeTips(got); len(tips) != 1 || tips[0][0] != jobTipMaxLevel || !strings.HasPrefix(tips[0][1], "ui_YuFu") {
		t.Fatalf("满级应回 %s：%v", jobTipMaxLevel, tips)
	}

	// 放弃：删行 + 11704；弃到一门不剩收回 HasLearnJob / NewJob。
	s.dispatchCustom(pl, customMsg(864, customInt(1), customStr("sh_yf")))
	got = lifeTake(out)
	if tips := lifeTips(got); len(tips) != 1 || tips[0] != ([2]string{jobTipGiveUp, "ui_YuFu"}) {
		t.Fatalf("放弃提示 = %v", tips)
	}
	if ops := lifeRecordOps(got); len(ops) != 1 || ops[0] != ([2]int{0x12, 1}) {
		t.Fatalf("应删第 1 行: %v", ops)
	}
	if len(st.Life.Jobs) != 2 || st.Life.Jobs[1].ID != "sh_tj" {
		t.Fatalf("放弃后行序: %+v", st.Life.Jobs)
	}
	s.dispatchCustom(pl, customMsg(864, customInt(1), customStr("sh_kg")))
	s.dispatchCustom(pl, customMsg(864, customInt(1), customStr("sh_tj")))
	got = lifeTake(out)
	if props := lifeStrings(t, got); props["HasLearnJob"] != "0" || props["NewJob"] != "0" || len(st.Life.Jobs) != 0 {
		t.Fatalf("全弃后属性 = %v jobs=%d", props, len(st.Life.Jobs))
	}
	// 放弃没学过的、没有在途要约的拜师：都无帧。
	s.dispatchCustom(pl, customMsg(864, customInt(1), customStr("sh_kg")))
	s.dispatchCustom(pl, customMsg(864, customInt(2)))
	got = lifeTake(out)
	if len(got) != 0 {
		t.Fatalf("无效应答不该有帧：%d", len(got))
	}
}

// TestLifeJobToolGrant 学会发工具：背包多一件、提示 11710；工具不在物品目录（放不下）
// 时整单失败、不收学费（11709）。
func TestLifeJobToolGrant(t *testing.T) {
	lifeTables(t)
	s, pl := newCustomTestServer(t)
	out := captureFrames(t)
	st := &pl.roleState
	st.Money = 1000
	// 樵夫的工具目录里没有：11709，分文不扣、不建行。
	s.dispatchCustom(pl, customMsg(864, customInt(2), customStr("sh_qf")))
	got := lifeTake(out)
	if tips := lifeTipCodes(got); len(got) != 1 || len(tips) != 1 || tips[0] != jobTipNoBag || st.Money != 1000 || len(st.Life.Jobs) != 0 {
		t.Fatalf("工具放不下 = %v money=%d jobs=%d", tips, st.Money, len(st.Life.Jobs))
	}
	if _, ok := s.itemCatalogOf().Definition("tool_kg_01"); !ok {
		t.Skip("真物品目录（testdata/ini/Item 构建产物）不在位：工具没有模板行")
	}
	s.dispatchCustom(pl, customMsg(864, customInt(2), customStr("sh_kg")))
	got = lifeTake(out)
	if lifeBagCount(st, "tool_kg_01") != 1 || st.Money != 990 || len(st.Life.Jobs) != 1 {
		t.Fatalf("工具=%d money=%d jobs=%d", lifeBagCount(st, "tool_kg_01"), st.Money, len(st.Life.Jobs))
	}
	if tips := lifeTips(got); !containsStr(lifeTipCodes(got), jobTipItemGain) {
		t.Fatalf("应提示获得工具：%v", tips)
	} else if tip, _ := lifeTipArgOf(got, jobTipItemGain); tip != "tool_kg_01|1" {
		t.Fatalf("获得工具提示参数 = %q", tip)
	}
}

// lifeTipArgOf 某编号 m1 的参数串。
func lifeTipArgOf(frames [][]byte, code string) (string, bool) {
	for _, tip := range lifeTips(frames) {
		if tip[0] == code {
			return tip[1], true
		}
	}
	return "", false
}

// TestLifeJobEnterPush 登录补推：学过职业推 HasLearnJob / Ene 属性批；没学过零帧。
func TestLifeJobEnterPush(t *testing.T) {
	lifeTables(t)
	s, pl := newCustomTestServer(t)
	out := captureFrames(t)
	if got := s.lifeEnterPush(pl); got != 0 || len(*out) != 0 {
		t.Fatalf("没学过不该推：%d 帧 %d", got, len(*out))
	}
	pl.roleState.AddLifeJob("sh_kg", 1200, 20)
	if got := s.lifeEnterPush(pl); got != 1 || len(*out) != 1 {
		t.Fatalf("学过该推一帧：%d 帧 %d", got, len(*out))
	}
	if props := lifeStrings(t, lifeTake(out)); props["HasLearnJob"] != "1" || props["Ene"] != "100" || props["MaxEne"] != "100" {
		t.Fatalf("补推属性 = %v", props)
	}
}

// ---- 采集 ----

// newGatherFixture 掉落夹具那只怪改造成采集点（configID / npcType 决定是矿还是鱼群）：
// 玩家站它西边 1 米。
func newGatherFixture(t *testing.T, configID, npcType string) *combatFixture {
	t.Helper()
	f := newLootFixture(t, "5", nil, false, false)
	spawn := &f.monster.spawn
	spawn.ConfigID = configID
	spawn.Script, spawn.Gather, spawn.Monster, spawn.Refresh = "MineNpc", true, false, 20*time.Second
	spawn.Template = map[string]string{"Resource": `npc\cj_102005`, "Name": "采集点", "NpcType": npcType, "ID": configID}
	f.monster.mu.Lock()
	f.monster.spawn = *spawn
	f.monster.mu.Unlock()
	catalog := f.s.sceneNPCCatalog(f.scene)
	catalog.combatMu.Lock()
	for i := range catalog.spawns {
		if catalog.spawns[i].ObjectID == spawn.ObjectID {
			catalog.spawns[i] = *spawn
		}
	}
	catalog.combatMu.Unlock()
	return f
}

// setNodeConfig 把采集点换成另一个 configID（目录行与战斗体同步）。
func setNodeConfig(f *combatFixture, configID string) {
	f.monster.mu.Lock()
	f.monster.spawn.ConfigID = configID
	f.monster.mu.Unlock()
	catalog := f.s.sceneNPCCatalog(f.scene)
	catalog.combatMu.Lock()
	for i := range catalog.spawns {
		if catalog.spawns[i].ObjectID == f.monster.spawn.ObjectID {
			catalog.spawns[i].ConfigID = configID
		}
	}
	catalog.combatMu.Unlock()
}

// lifeLearn 直接给玩家学一门职业（绕过拜师）并放一件工具进包。
func lifeLearn(pl *Player, job, tool string) {
	st := &pl.roleState
	st.AddLifeJob(job, 1200, 20)
	if tool != "" {
		st.BagItems = append(st.BagItems, rolestate.BagItem{Slot: len(st.BagItems) + 1, ConfigID: tool, ItemType: 74, ViewID: 1, Amount: 1, MaxAmount: 1})
	}
}

func (f *combatFixture) clickNode() {
	f.s.handleNPCObjectRequest(f.pl, npcObjectRequest{ObjectID: f.monster.spawn.ObjectID, OwnerID: f.monster.spawn.OwnerID})
}

// lifeNodeLeft 采集点本轮剩余次数（没簿记＝没动过）。
func lifeNodeLeft(f *combatFixture) (int, bool) {
	f.monster.mu.Lock()
	defer f.monster.mu.Unlock()
	if f.monster.gather == nil {
		return 0, false
	}
	return f.monster.gather.left, true
}

// lifeNeedItems 真物品目录里要有这几件，否则跳过（采集物没有模板行入不了包）。
func lifeNeedItems(t *testing.T, s *Server, ids ...string) {
	t.Helper()
	for _, id := range ids {
		if _, ok := s.itemCatalogOf().Definition(id); !ok {
			t.Skipf("真物品目录（testdata/ini/Item 构建产物）不在位：物品 %s 没有模板行", id)
		}
	}
}

// TestLifeGatherYields 采集物 → 道具的通式。
func TestLifeGatherYields(t *testing.T) {
	lifeTables(t)
	cat := lifedata.Cached("")
	mine, _ := cat.Node("kuangshi_1001npc01")
	fish, _ := cat.Node("fishnpc10076")
	rock, _ := cat.Node("jh_sh_gathernpc_1010")
	if got := lifeGatherYields(cat, mine); strings.Join(got, ",") != "kuangshi_1_1001,ore_1001" {
		t.Errorf("铁矿 = %v", got)
	}
	if got := lifeGatherYields(cat, fish); strings.Join(got, ",") != "fish_10190" {
		t.Errorf("白鲟群 = %v", got)
	}
	if got := lifeGatherYields(cat, rock); got != nil {
		t.Errorf("没有规则的采集点应回空：%v", got)
	}
	for range 20 {
		if sp := lifeGatherSpecial(cat, fish); sp != "" && sp != "fish_10197" {
			t.Fatalf("稀有鱼 = %q", sp)
		}
	}
	if sp := lifeGatherSpecial(cat, mine); sp != "" {
		t.Errorf("铁矿不该有稀有物：%q", sp)
	}
}

// TestLifeGatherFlow 采集：门槛（没学职业 / 没工具 / 太远 / 等级不够）→ 读条帧序（选中
// 双帧、翻找态、采集动作、矿镐挂件、m25 读条）→ 到点发矿石、攒熟练度、扣体力 → 单人
// 次数用尽后再点静默。
func TestLifeGatherFlow(t *testing.T) {
	resetLootTestGlobals(t)
	lifeTables(t)
	f := newGatherFixture(t, "kuangshi_1001npc01", "142")
	pl, st := f.pl, &f.pl.roleState
	lifeNeedItems(t, f.s, "kuangshi_1_1001", "ore_1001")

	// 没学矿工：11717，不开读条。
	f.clickNode()
	if got := f.take(); len(got) != 1 || joinTips(got) != "11717" {
		t.Fatalf("没学职业应只回 11717：%v（帧 %d）", lifeTips(got), len(got))
	}
	// 没有可采规则的采集点（岩石矿）：静默。
	setNodeConfig(f, "jh_sh_gathernpc_1010")
	f.clickNode()
	if got := f.take(); len(got) != 0 {
		t.Fatalf("没有规则的采集点不该有帧：%d", len(got))
	}
	setNodeConfig(f, "kuangshi_1001npc01")
	lifeLearn(pl, "sh_kg", "")
	// 学了没矿镐：1144。
	f.clickNode()
	if got := f.take(); len(got) != 1 || joinTips(got) != "1144" {
		t.Fatalf("没工具应只回 1144：%v", lifeTips(got))
	}
	st.BagItems = append(st.BagItems, rolestate.BagItem{Slot: 1, ConfigID: "tool_kg_01", ItemType: 74, ViewID: 1, Amount: 1, MaxAmount: 1})
	// 太远：8932。
	pl.roleState.Position[0] -= 5
	f.clickNode()
	if got := f.take(); len(got) != 1 || joinTips(got) != gatherTipTooFar {
		t.Fatalf("太远应只回 8932：%v", lifeTips(got))
	}
	pl.roleState.Position = [4]float64{100, 5, 200, 1.571}
	// 等级不够（铜矿要 3 级）：11723。
	setNodeConfig(f, "kuangshi_1002npc01")
	f.clickNode()
	if got := f.take(); len(got) != 1 || joinTips(got) != "11723" {
		t.Fatalf("等级不够应只回 11723：%v", lifeTips(got))
	}
	// 体力不够：1145。
	st.Life.Ene = 0
	setNodeConfig(f, "kuangshi_1001npc01")
	f.clickNode()
	if got := f.take(); len(got) != 1 || joinTips(got) != "1145" {
		t.Fatalf("体力不够应只回 1145：%v", lifeTips(got))
	}
	st.Life.Ene = 100

	// 开读条：选中双帧 → LogicState=104 → State=interact006 → 矿镐挂件 → m25 读条。
	f.clickNode()
	frames := f.take()
	if ops := opOf(frames); string(ops) != string([]byte{0x10, 0x10, 0x10, 0x10, 0x1E, 0x1E}) {
		t.Fatalf("开读条帧序异常: % x", ops)
	}
	if states := lifeStateFrames(t, frames); len(states) != 1 || states[0] != "interact006" {
		t.Fatalf("采集动作帧 = %q", states)
	}
	if props := lifeStrings(t, frames); props["LogicState"] != "104" {
		t.Fatalf("开读条属性 = %v", props)
	}
	spy, _ := lifeCustomOf(frames, serverSpyMsg)
	if len(spy.args) != 4 || spy.args[0].Int32 != 1 || spy.args[2].Text != "life_kg_01" || spy.args[3].Int32 != 1 ||
		pl.life.effect != "life_kg_01" || pl.life.mining == nil {
		t.Fatalf("矿镐挂件 = %+v effect=%q mining=%v", spy.args, pl.life.effect, pl.life.mining)
	}
	if curse, _ := lifeCustomOf(frames, serverBeginCurse); len(curse.args) != 3 || curse.args[0].Float32 != 5 {
		t.Fatalf("读条帧 = %+v", curse.args)
	}
	if left, _ := lifeNodeLeft(f); left != 2 {
		t.Fatalf("开读条应占一次：剩 %d", left)
	}
	// 读条中再点：静默。
	f.clickNode()
	if again := f.take(); len(again) != 0 {
		t.Fatalf("读条中再点不该有帧：%d", len(again))
	}
	// 没到点：没有采集物。
	f.advance(3 * time.Second)
	f.s.CombatPump()
	if got := f.take(); len(got) != 0 || lifeBagCount(st, "kuangshi_1_1001") != 0 {
		t.Fatalf("读条没走完不该发东西：%d 帧", len(got))
	}
	// 到点：摘挂件 → 收动作 → m26 → 扣体力、获得、心得。
	f.advance(2 * time.Second)
	f.s.CombatPump()
	got := f.take()
	if spy, _ = lifeCustomOf(got, serverSpyMsg); len(spy.args) != 4 || spy.args[3].Int32 != 0 || pl.life.effect != "" || pl.life.mining != nil {
		t.Fatalf("到点应摘挂件: %+v effect=%q mining=%v", spy.args, pl.life.effect, pl.life.mining)
	}
	if states := lifeStateFrames(t, got); len(states) != 1 || states[0] != "" {
		t.Fatalf("到点应收动作：%q", states)
	}
	tips := lifeTips(got)
	codes := lifeTipCodes(got)
	if !containsStr(codes, "11712") || !containsStr(codes, jobTipItemGain) || !containsStr(codes, "11707") || !containsInt(lifeCustomIDs(got), serverEndCurse) {
		t.Fatalf("到点提示 = %v 自定义帧 %v", tips, lifeCustomIDs(got))
	}
	if arg, _ := lifeTipArgOf(got, "11707"); arg != "ui_KuangGong|24" {
		t.Fatalf("心得提示参数 = %q", arg)
	}
	if ore, _ := lifeTipArgOf(got, jobTipItemGain); ore != "kuangshi_1_1001|1" {
		t.Fatalf("获得提示参数 = %q", ore)
	}
	if lifeBagCount(st, "kuangshi_1_1001") != 1 || lifeBagCount(st, "ore_1001") != 1 || st.Life.Jobs[0].Exp != 24 || st.Life.Ene != 99 {
		t.Fatalf("采集结果: 矿=%d 石=%d exp=%d ene=%d", lifeBagCount(st, "kuangshi_1_1001"), lifeBagCount(st, "ore_1001"), st.Life.Jobs[0].Exp, st.Life.Ene)
	}
	// 非名俊一轮只能采一次（还剩 2 次也不是他的）：再点静默。
	f.clickNode()
	if again := f.take(); len(again) != 0 {
		t.Fatalf("单人次数用尽再点不该有帧：%d", len(again))
	}
}

// TestLifeGatherCancelMove 位移打断：首条位移是锚点，偏离 0.5 米以上打断——收动作、摘挂件、
// 关读条，不发东西，次数退还。
func TestLifeGatherCancelMove(t *testing.T) {
	resetLootTestGlobals(t)
	lifeTables(t)
	f := newGatherFixture(t, "kuangshi_1001npc01", "142")
	pl, st := f.pl, &f.pl.roleState
	lifeNeedItems(t, f.s, "kuangshi_1_1001", "ore_1001")
	lifeLearn(pl, "sh_kg", "tool_kg_01")
	f.clickNode()
	f.take()
	f.s.absorbPlayerPosition(pl, [4]float64{100, 5, 200, 1.571})   // 锚点
	f.s.absorbPlayerPosition(pl, [4]float64{100.3, 5, 200, 1.571}) // 0.3 米
	if pl.life.mining == nil {
		t.Fatal("0.3 米不该打断")
	}
	f.s.absorbPlayerPosition(pl, [4]float64{101, 5, 200.3, 1.571}) // 1.04 米
	got := f.take()
	if pl.life.mining != nil || pl.life.effect != "" || lifeBagCount(st, "kuangshi_1_1001") != 0 {
		t.Fatalf("打断后: mining=%v effect=%q 矿=%d", pl.life.mining, pl.life.effect, lifeBagCount(st, "kuangshi_1_1001"))
	}
	if states := lifeStateFrames(t, got); len(states) != 1 || states[0] != "" || !containsInt(lifeCustomIDs(got), serverEndCurse) {
		t.Fatalf("打断应收动作、关读条：%q %v", states, lifeCustomIDs(got))
	}
	if left, _ := lifeNodeLeft(f); left != 3 {
		t.Fatalf("打断应退还次数：剩 %d", left)
	}
	// 退还后能再采；到点用掉后不能再采。
	f.s.absorbPlayerPosition(pl, [4]float64{100, 5, 200, 1.571})
	f.clickNode()
	f.take()
	if pl.life.mining == nil {
		t.Fatal("打断后次数应退还")
	}
	f.advance(5 * time.Second)
	f.s.CombatPump()
	f.take()
	f.clickNode()
	if again := f.take(); len(again) != 0 {
		t.Fatalf("用掉后不该再采：%d", len(again))
	}
}

// TestLifeGatherExhaustRespawn 采空（名俊采满 3 次）：到点后 1 秒发 0x0E 撤掉、进死亡态；
// 隔刷新间隔回场（0x28）、次数簿记重来。
func TestLifeGatherExhaustRespawn(t *testing.T) {
	resetLootTestGlobals(t)
	lifeTables(t)
	f := newGatherFixture(t, "kuangshi_1001npc01", "142")
	pl, st := f.pl, &f.pl.roleState
	lifeNeedItems(t, f.s, "kuangshi_1_1001", "ore_1001")
	lifeLearn(pl, "sh_kg", "tool_kg_01")
	obj := f.monster.spawn.ObjectID
	st.VipAddDays(rolestate.VipTypeNormal, 1, time.Now().Unix())
	for i := range 3 {
		f.clickNode()
		f.take()
		if pl.life.mining == nil {
			left, _ := lifeNodeLeft(f)
			t.Fatalf("第 %d 次没能开读条（剩 %d）", i+1, left)
		}
		f.advance(5 * time.Second)
		f.s.CombatPump()
		f.take()
	}
	if !f.monster.isDead() || !f.s.sceneNPCCatalog(f.scene).isDead(obj) {
		t.Fatalf("采空应进死亡态: dead=%t", f.monster.isDead())
	}
	if n := lifeBagCount(st, "kuangshi_1_1001"); n != 3 || st.Life.Ene != 97 {
		t.Fatalf("名俊应采到 3 块铁矿：%d 体力 %d", n, st.Life.Ene)
	}
	f.advance(time.Second)
	f.s.CombatPump()
	if removed := f.take(); len(findOpFrames(removed, 0x0E)) != 1 || pl.npcVisible == nil || pl.npcVisible[obj] {
		t.Fatal("采空 1 秒后应发 0x0E 撤掉")
	}
	f.advance(18 * time.Second) // 撤掉已用 1 秒：距采空 19 秒
	f.s.CombatPump()
	if early := f.take(); !f.monster.isDead() || len(findOpFrames(early, 0x28)) != 0 {
		t.Fatal("刷新间隔没到不该回场")
	}
	f.advance(2 * time.Second)
	f.s.CombatPump()
	back := f.take()
	if len(findOpFrames(back, 0x28)) != 1 || f.monster.isDead() || pl.npcVisible == nil || !pl.npcVisible[obj] {
		t.Fatal("采集点应回场")
	}
	if _, has := lifeNodeLeft(f); has {
		t.Fatal("回场后不该带旧簿记")
	}
	// 回场后簿记重建：采一次剩 2。
	f.clickNode()
	f.take()
	if left, has := lifeNodeLeft(f); !has || left != 2 {
		t.Fatalf("回场后首次点击应重建簿记（3−1=2）：有=%t 剩 %d", has, left)
	}
}

// ---- 钓鱼 ----

// TestLifeFishingGates 钓鱼门槛：没学渔夫 12203 / 没鱼竿 12202 / 太远 11736 / 体力不够
// 12205 / 采空的鱼群 12207；开钓帧序（S2C 271 → 等鱼态属性 → 等鱼竿型）；钓鱼中再点静默。
func TestLifeFishingGates(t *testing.T) {
	resetLootTestGlobals(t)
	lifeTables(t)
	f := newGatherFixture(t, "fishnpc10076", "141")
	pl, st := f.pl, &f.pl.roleState
	f.clickNode()
	if got := f.take(); len(got) != 1 || joinTips(got) != "12203" {
		t.Fatalf("没学渔夫应只回 12203：%v", lifeTips(got))
	}
	lifeLearn(pl, "sh_yf", "")
	f.clickNode()
	if got := f.take(); len(got) != 1 || joinTips(got) != "12202" {
		t.Fatalf("没鱼竿应只回 12202：%v", lifeTips(got))
	}
	st.BagItems = append(st.BagItems, rolestate.BagItem{Slot: 1, ConfigID: "tool_yf_01", ItemType: 74, ViewID: 1, Amount: 1, MaxAmount: 1})
	pl.roleState.Position = [4]float64{100, 5, 225, 0}
	f.clickNode()
	if got := f.take(); len(got) != 1 || joinTips(got) != fishingTipTooFar {
		t.Fatalf("太远应只回 11736：%v", lifeTips(got))
	}
	pl.roleState.Position = [4]float64{100, 5, 200, 0}
	st.Life.Ene = 0
	f.clickNode()
	if got := f.take(); len(got) != 1 || joinTips(got) != "12205" {
		t.Fatalf("体力不够应只回 12205：%v", lifeTips(got))
	}
	st.Life.Ene = 100
	f.monster.gather = &gatherNodeState{left: 0, takers: map[uint64]int{}}
	f.clickNode()
	if got := f.take(); len(got) != 1 || joinTips(got) != "12207" {
		t.Fatalf("采空的鱼群应只回 12207：%v", lifeTips(got))
	}
	f.monster.gather = nil
	// 开钓：m271 → 等鱼态属性 → 等鱼竿型。
	f.clickNode()
	frames := f.take()
	if ops := opOf(frames); string(ops) != string([]byte{0x1E, 0x10, 0x1E}) {
		t.Fatalf("开钓帧序异常: % x", ops)
	}
	if ids := lifeCustomIDs(frames); ids[0] != serverFishingForm || ids[1] != serverSpyMsg {
		t.Fatalf("开钓自定义帧 = %v", ids)
	}
	if props := lifeStrings(t, frames); props["FishingState"] != "1" || props["FishingValue"] != "0" || props["ErrorTimes"] != "0" || props["FishingRusult"] != "0" {
		t.Fatalf("等鱼态属性 = %v", props)
	}
	if pl.life.fishing == nil || pl.life.effect != fishingRodWait {
		t.Fatalf("会话 / 挂件: fishing=%v effect=%q", pl.life.fishing, pl.life.effect)
	}
	if left, _ := lifeNodeLeft(f); left != 3 {
		t.Fatalf("开钓应占一次：剩 %d", left)
	}
	f.clickNode()
	if again := f.take(); len(again) != 0 {
		t.Fatalf("钓鱼中再点不该有帧：%d", len(again))
	}
	// 没咬饵前右键：不理。
	f.s.dispatchCustom(pl, customMsg(851))
	if got := f.take(); len(got) != 0 {
		t.Fatalf("等鱼期右键不该有帧：%d", len(got))
	}
}

// TestLifeFishingGame 钓鱼小游戏：咬饵进拉线（遛鱼竿型）→ 连续右键收线钓到（鱼入包、
// 12208、体力 −1、熟练度 +24）→ 收尾竿型 4 秒后摘。
func TestLifeFishingGame(t *testing.T) {
	resetLootTestGlobals(t)
	lifeTables(t)
	f := newGatherFixture(t, "fishnpc10076", "141")
	pl, st := f.pl, &f.pl.roleState
	lifeNeedItems(t, f.s, "fish_10190")
	lifeLearn(pl, "sh_yf", "tool_yf_01")
	f.clickNode()
	f.take()
	// 咬饵（最长 6 秒）：拉线态、进度 10、遛鱼竿型。
	f.advance(7 * time.Second)
	f.s.CombatPump()
	got := f.take()
	if props := lifeStrings(t, got); props["FishingState"] != "2" || props["FishingValue"] != "10" {
		t.Fatalf("咬饵属性 = %v", props)
	}
	if pl.life.effect != fishingRodReel || pl.life.fishing == nil {
		t.Fatalf("咬饵后: effect=%q fishing=%v", pl.life.effect, pl.life.fishing)
	}
	// 连续右键收线：每拍 +2，10 → 20 钓到。
	for range 8 {
		f.s.dispatchCustom(pl, customMsg(851))
		f.advance(350 * time.Millisecond)
		f.s.CombatPump()
		if pl.life.fishing == nil {
			break
		}
	}
	if pl.life.fishing != nil {
		t.Fatalf("连续收线应钓到: %+v", pl.life.fishing)
	}
	got = f.take()
	if props := lifeStrings(t, got); props["FishingState"] != "0" || props["FishingRusult"] != "1" || props["Ene"] != "99" {
		t.Fatalf("收尾属性 = %v", props)
	}
	if tips := lifeTipCodes(got); !containsStr(tips, fishingTipWin) || !containsStr(tips, "11707") {
		t.Fatalf("收尾提示 = %v", tips)
	}
	if lifeBagCount(st, "fish_10190") != 1 || st.Life.Jobs[0].Exp != 24 || pl.life.effect != fishingRodEnd {
		t.Fatalf("鱼获: 鱼=%d exp=%d effect=%q", lifeBagCount(st, "fish_10190"), st.Life.Jobs[0].Exp, pl.life.effect)
	}
	if left, _ := lifeNodeLeft(f); left != 3 {
		t.Fatalf("钓到应消耗一次：剩 %d", left)
	}
	// 4 秒后摘竿。
	f.advance(4 * time.Second)
	f.s.CombatPump()
	if spy, _ := lifeCustomOf(f.take(), serverSpyMsg); pl.life.effect != "" || len(spy.args) != 4 || spy.args[3].Int32 != 0 {
		t.Fatalf("收尾竿型 4 秒后应摘：effect=%q %+v", pl.life.effect, spy.args)
	}
}

// TestLifeFishingLose 不收线跑鱼：进度被拖到 0 → state=0 / result=0、12209、跑鱼竿型、
// 次数退还；离岸 3 米以上同样收竿。
func TestLifeFishingLose(t *testing.T) {
	resetLootTestGlobals(t)
	lifeTables(t)
	f := newGatherFixture(t, "fishnpc10076", "141")
	pl := f.pl
	lifeLearn(pl, "sh_yf", "tool_yf_01")
	f.clickNode()
	f.take()
	var last [][]byte
	for i := 0; i < 400 && pl.life.fishing != nil; i++ {
		f.advance(350 * time.Millisecond)
		f.s.CombatPump()
		last = f.take()
	}
	if pl.life.fishing != nil {
		t.Fatalf("不收线应在超时前跑鱼: %+v", pl.life.fishing)
	}
	if props := lifeStrings(t, last); props["FishingState"] != "0" || props["FishingRusult"] != "0" {
		t.Fatalf("跑鱼收尾属性 = %v", props)
	}
	if tips := lifeTipCodes(last); !containsStr(tips, fishingTipLose) || containsStr(tips, fishingTipWin) || pl.life.effect != fishingRodFail {
		t.Fatalf("跑鱼提示 = %v effect=%q", tips, pl.life.effect)
	}
	if left, has := lifeNodeLeft(f); !has || left != 4 {
		t.Fatalf("跑鱼应退还次数：有=%t 剩 %d", has, left)
	}
	f.advance(4 * time.Second)
	f.s.CombatPump()
	f.take()
	// 离岸：首条位移是锚点，4 米外收竿。
	pl.roleState.Position = [4]float64{100, 5, 200, 0}
	f.clickNode()
	f.take()
	if pl.life.fishing == nil {
		t.Fatal("应能再开钓")
	}
	f.s.absorbPlayerPosition(pl, [4]float64{100, 5, 200, 0})
	f.s.absorbPlayerPosition(pl, [4]float64{104, 5, 200, 0})
	if pl.life.fishing != nil || !containsStr(lifeTipCodes(f.take()), fishingTipLose) {
		t.Fatalf("离岸 4 米应收竿：fishing=%v", pl.life.fishing)
	}
}

// ---- GM ----

// TestLifeGM gm life：读数 / 直接学会 / 放弃 / 加熟练度 / 设等级 / 设体力 / 生成采集点 /
// 列附近采集点。
func TestLifeGM(t *testing.T) {
	lifeTables(t)
	_, pl, frames, gm := newGmDebugFixture(t)
	root := npcfeed.ResolveRoot()
	if root == "" {
		t.Skip("NPC 数据根缺席")
	}
	templates, _, err := npcfeed.LoadStore(root)
	if err != nil {
		t.Skipf("NPC 模板树缺席: %v", err)
	}
	if _, ok := templates[gatherGMNode]; !ok {
		t.Skipf("模板 %s 不在树里", gatherGMNode)
	}
	pl.npcMu.Lock()
	pl.npcScene = "life_gm_test"
	pl.npcVisible = map[uint32]bool{}
	pl.npcMu.Unlock()
	pl.roleState.Position = [4]float64{100, 5, 200, 0}

	if out := gm("life", "acct"); !strings.Contains(out, "usage") {
		t.Fatalf("裸命令 = %q", out)
	}
	if out := gm("life", "acct", "status"); !strings.Contains(out, "0 门") {
		t.Fatalf("status = %q", out)
	}
	if out := gm("life", "acct", "learn", "sh_kg"); !strings.Contains(out, "已学会 sh_kg") || len(pl.roleState.Life.Jobs) != 1 {
		t.Fatalf("learn = %q", out)
	}
	if len(lifeRecordOps(lifeTake(frames))) != 1 {
		t.Fatal("learn 应发 job_rec 行")
	}
	if out := gm("life", "acct", "learn", "sh_kg"); !strings.Contains(out, "已学过") {
		t.Fatalf("再学 = %q", out)
	}
	if out := gm("life", "acct", "learn", "nope"); !strings.Contains(out, "没有职业") {
		t.Fatalf("表外职业 = %q", out)
	}
	if out := gm("life", "acct", "exp", "sh_kg", "500"); !strings.Contains(out, "500/1200") || pl.roleState.Life.Jobs[0].Exp != 500 {
		t.Fatalf("exp = %q", out)
	}
	if out := gm("life", "acct", "exp", "sh_kg", "99999"); !strings.Contains(out, "1200/1200") || !strings.Contains(out, "到瓶颈") {
		t.Fatalf("exp 封顶 = %q", out)
	}
	if out := gm("life", "acct", "level", "sh_kg", "3"); !strings.Contains(out, "等级 → 3") || !strings.Contains(out, "下一级需求 5760") {
		t.Fatalf("level = %q", out)
	}
	if out := gm("life", "acct", "level", "sh_kg", "99"); !strings.Contains(out, "最高 4 级") {
		t.Fatalf("level 越界 = %q", out)
	}
	if out := gm("life", "acct", "ene", "0"); !strings.Contains(out, "体力 → 0") || pl.roleState.Life.Ene != 0 {
		t.Fatalf("ene = %q", out)
	}
	if out := gm("life", "acct", "ene", "999"); !strings.Contains(out, "越界") {
		t.Fatalf("ene 越界 = %q", out)
	}
	if out := gm("life", "acct", "status"); !strings.Contains(out, "3 级") || !strings.Contains(out, "体力 0/100") {
		t.Fatalf("status 读数 = %q", out)
	}
	lifeTake(frames)
	out := gm("life", "acct", "node")
	if !strings.Contains(out, "已生成在面前") || !strings.Contains(out, gatherGMNode) || len(findOpFrames(*frames, 0x28)) != 1 {
		t.Fatalf("node = %q", out)
	}
	if out := gm("life", "acct", "node", "JobQianDZ001"); !strings.Contains(out, "不是采集物") {
		if _, isCommon := templates["JobQianDZ001"]; isCommon {
			t.Fatalf("非采集物模板 = %q", out)
		}
	}
	out = gm("life", "acct", "near")
	if !strings.Contains(out, "1 个采集点") || !strings.Contains(out, gatherGMNode) {
		t.Fatalf("near = %q", out)
	}
	if out := gm("life", "acct", "near", "abc"); !strings.Contains(out, "不是正数") {
		t.Fatalf("near 半径非法 = %q", out)
	}
	if out := gm("life", "acct", "giveup", "sh_kg"); !strings.Contains(out, "已放弃") || len(pl.roleState.Life.Jobs) != 0 {
		t.Fatalf("giveup = %q", out)
	}
	if out := gm("life", "acct", "giveup", "sh_kg"); !strings.Contains(out, "没学过") {
		t.Fatalf("再弃 = %q", out)
	}
	if out := gm("life", "acct", "nope"); !strings.Contains(out, "usage") {
		t.Fatalf("未知子动作 = %q", out)
	}
}
