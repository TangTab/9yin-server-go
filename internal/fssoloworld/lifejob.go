package fssoloworld

// lifejob.go 生活职业·拜师 / 升级 / 放弃（C2S 864、S2C 584；行帧 job_rec，属性 HasLearnJob /
// NewJob / Ene / MaxEne）。数据面在 internal/lifedata（job.ini / job_type.ini /
// lifejobstudycast.ini / lifelevelexp.ini / gatherfacultyprize.ini / lifejob_origin.ini）。
//
// 链路（客户端 custom_handler.lua on_job_msg + custom_sender.lua + form_job_main_new.lua）：
//
//	点师傅 NPC 的「生活职业」行（func 806000036，模板 Job 列＝职业）
//	  → 没学：关对话 → S2C 584 [584,1] → 客户端弹确认窗（ui_sh_xsbh_01「在学习此生活
//	     职业后将脱离新手保护…」）→ 确认 → C2S 864 [864,2] → 拜师：验上限、扣学费、
//	     发工具、建行、发属性，提示 11703 / 11710
//	  → 学过且熟练度已满（到瓶颈）：关对话 → S2C 584 [584,2] → 确认 → C2S 864 [864,3]
//	     → 升级：扣熟练度、等级 +1、下一级需求，到级身份 11744 ＋ S2C 584 [584,3,职业]
//	     （客户端 show_origin_form 开该职业的身份窗）、到级修为奖励
//	  → 学过且没满：只留痕（生活界面走主功能菜单开，不靠师傅）；满级提示 ui_sh_manji
//	放弃（生活界面 form_job_main_new「放弃」确认框）→ C2S 864 [864,1,职业] → 删行
//
// 提示一律用官服 systeminfo.idres 的编号文案（m1 [2,编号,串参…]）：串参给职业的名字键
//（ui_KuangGong…，客户端自己转字——form_job_main_new.lua 放弃确认框的 job_id → jobtext
// 对照）。
//
// 学费：lifejobstudycast.ini cast＝同组已学 N 门时的盘缠（60214「师傅，我身上这点盘缠
// 可不够交学费的」）——按碎银扣；cast 的「|后缀」含义未考（待裁决），本仓不读。同组学习
// 上限 studynumlimit（制造 2、文化 / 市井 1、采集 5）。
//
// 没接的：S2C 138（custom_get_a_new_lifejob，本客户端 show_notice 是空壳——照发无妨，
// 参考服同样处理）；升级收费（官服是否收、收什么没有依据）；放弃不回收工具；熟练度
// 每日上限（job_rec 第 6/7 列只下发，不计）。

import (
	"fmt"
	"net"
	"strconv"
	"strings"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/lifedata"
	"github.com/lizhanyin/9yin-server-go/internal/npcfeed"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// 消息号（client_custom_define.lua；参考服 life_job.go 同源）。
const (
	clientCustomJob  int32 = 864 // CLIENT_CUSTOMMSG_JOB：子令 1 放弃 / 2 拜师 / 3 升级
	serverJobMsg     int32 = 584 // on_job_msg：子令 1 拜师确认 / 2 升级确认 / 3 开身份窗
	serverNewLifeJob int32 = 138 // custom_get_a_new_lifejob
	jobSubGiveUp     int32 = 1
	jobSubStudy      int32 = 2
	jobSubUpgrade    int32 = 3
	// lifeFuncID 「生活职业」菜单行的回执 funcid（npcTalkFuncID(npcMarkJob)）。
	lifeFuncID int32 = 806000036
)

// 官服 systeminfo.idres 文案号。
const (
	jobTipAlready      = "11701" // 你已经是{name}了
	jobTipLearned      = "11703" // 您成功成为一名:{@0:名称}
	jobTipGiveUp       = "11704" // 您放弃了{@0:名称}职业！
	jobTipNoBag        = "11709" // 背包已满，无法给予工具，学习失败…
	jobTipItemGain     = "11710" // 获得[{@0:道具名}] × [{@1:数量}]
	jobTipNoTuition    = "60214" // 师傅，我身上这点盘缠可不够交学费的…
	jobTipLimitMake    = "60212" // 您的制造类技艺学习超出上限
	jobTipLimitCulture = "60215" // 文化类技艺最多只可学习一个
	jobTipLimitStreet  = "60216" // 市井类技艺最多只可学习一个
	jobTipLimitGather  = "ui_info_job_cai"
	jobTipUpgraded     = "11859"       // 您在您的师父处受益良多，生活技艺必能更进一步
	jobTipOrigin       = "11744"       // 恭喜您{job}的第{N}身份已经激活
	jobTipMaxLevel     = "ui_sh_manji" // 您{job}等级已达到满级
	jobTipNewLife      = "ui_notice_new_life"
)

// lifeSession 生活职业会话态（Player.life；事件循环上读写）。
type lifeSession struct {
	// offer / offerSub 拜师 / 升级确认窗在途的职业与它对应的 C2S 864 子令（S2C 584
	// 已发、等回执；空＝无）。回执取走即清。
	offer    string
	offerSub int32
	// mining / fishing 进行中的采集读条 / 钓鱼小游戏（lifegather.go / lifefishing.go）。
	mining  *miningSession
	fishing *fishingSession
	// effect 玩家身上挂着的生活工具特效名（309 通道，setLifeEffect 维护；空＝没挂）。
	effect string
}

// lifeCatalog 生活职业配置（数据根缺席回 nil——调用方逐处判空）。
func (s *Server) lifeCatalog() *lifedata.Catalog {
	return lifedata.Cached(npcfeed.ResolveRoot()) // 根缺席回 nil（测试面 Override 优先）
}

// handleLifeJobMenu 「生活职业」行被选中：拜师 / 升级要约。不是生活职业的 Job 列回
// false（调用方照旧留痕）。
func (s *Server) handleLifeJobMenu(pl *Player, svc npcService) bool {
	catalog := s.lifeCatalog()
	if catalog == nil || !pl.haveRoleState {
		return false
	}
	job, ok := catalog.Job(svc.value)
	if !ok {
		return false
	}
	s.closeNPCTalk(pl)
	s.clearNPCMenu(pl)
	st := &pl.roleState
	idx := st.LifeJobIndex(job.ID)
	if idx < 0 {
		pl.life.offer, pl.life.offerSub = job.ID, jobSubStudy
		s.sendLifeJobOffer(pl, jobSubStudy)
		s.trace("life job: %s 拜师要约 client=%d", job.ID, pl.Conn1)
		return true
	}
	row := st.Life.Jobs[idx]
	if ready, _ := s.lifeReadyUp(row); ready {
		pl.life.offer, pl.life.offerSub = job.ID, jobSubUpgrade
		s.sendLifeJobOffer(pl, jobSubUpgrade)
		s.trace("life job: %s 升级要约 client=%d", job.ID, pl.Conn1)
	} else if len(s.lifeCatalog().LevelNeed(row.ID)) <= int(row.Level-1) {
		s.lifeTip(pl, jobTipMaxLevel, job.NameText())
	} else {
		s.trace("life job: %s 熟练度 %d/%d 未到瓶颈 client=%d", job.ID, row.Exp, row.NextExp, pl.Conn1)
	}
	return true
}

// lifeReadyUp 这门职业能不能升级：表里有下一级、本级熟练度已攒满。第二返回值＝是否满级。
func (s *Server) lifeReadyUp(job rolestate.LifeJob) (bool, bool) {
	need := s.lifeCatalog().LevelNeed(job.ID)
	if int(job.Level)-1 >= len(need) {
		return false, true
	}
	return job.NextExp > 0 && job.Exp >= job.NextExp, false
}

// sendLifeJobOffer S2C 584 [584, 子令]：客户端 on_job_msg 弹 ui_sh_xsbh_01 确认窗，
// 确认后发 C2S 864（子令 1→2 拜师、2→3 升级）。
func (s *Server) sendLifeJobOffer(pl *Player, sub int32) {
	if frame, err := entergen.CustomMessageFrame(serverJobMsg, entergen.CustomInt(sub)); err == nil {
		s.sendToClient(pl, frame)
	} else {
		s.trace("life job: 要约帧编码失败 client=%d: %v", pl.Conn1, err)
	}
}

// handleJobCustom C2S 864 [864, 子令, 职业串?]。
func (s *Server) handleJobCustom(pl *Player, message entergen.CustomInbound) {
	if pl == nil || !pl.haveRoleState || len(message.Values) < 2 {
		return
	}
	sub, ok := message.Values[1].ExactInt32()
	if !ok {
		return
	}
	// 带参形优先（参考服同款）；否则取在途要约里的职业，子令对不上不认。
	job := ""
	if id, has := customStringAt(message, 2); has {
		job = id
	}
	if job == "" && pl.life.offer != "" && pl.life.offerSub == sub {
		job, pl.life.offer, pl.life.offerSub = pl.life.offer, "", 0
	}
	switch sub {
	case jobSubStudy:
		if job == "" {
			s.trace("life job: 拜师没有在途职业 client=%d", pl.Conn1)
			return
		}
		s.learnLifeJob(pl, job)
	case jobSubUpgrade:
		if job == "" {
			s.trace("life job: 升级没有在途职业 client=%d", pl.Conn1)
			return
		}
		s.upgradeLifeJob(pl, job)
	case jobSubGiveUp:
		if job == "" {
			return
		}
		s.giveUpLifeJob(pl, job)
	}
}

// learnLifeJob 拜师：验同组上限 → 验盘缠 → 发工具（放不下即整单失败、不收钱）→ 扣学费
// → 建行 → 发属性。
func (s *Server) learnLifeJob(pl *Player, jobID string) {
	st := &pl.roleState
	catalog := s.lifeCatalog()
	if catalog == nil {
		return
	}
	job, ok := catalog.Job(jobID)
	if !ok {
		s.trace("life job: 表外职业 %q client=%d", jobID, pl.Conn1)
		return
	}
	if st.LifeJobIndex(job.ID) >= 0 {
		s.lifeTip(pl, jobTipAlready, job.NameText())
		return
	}
	group, inGroup := catalog.StudyGroupOf(job.ID)
	learned, first := 0, ""
	for _, owned := range st.Life.Jobs {
		if g, same := catalog.StudyGroupOf(owned.ID); same && inGroup && g.Index == group.Index {
			learned++
			if first == "" {
				first = lifeNameText(catalog, owned.ID)
			}
		}
	}
	if inGroup && group.StudyNumLimit > 0 && learned >= int(group.StudyNumLimit) {
		jt, _ := catalog.JobTypeOf(job.ID)
		switch jt.Index {
		case 1:
			s.lifeTip(pl, jobTipLimitMake)
		case 2:
			s.lifeTip(pl, jobTipLimitCulture, first)
		case 3:
			s.lifeTip(pl, jobTipLimitStreet, first)
		default:
			s.lifeTip(pl, jobTipLimitGather)
		}
		s.trace("life job: %s 同组已学 %d 门达上限 client=%d", job.ID, learned, pl.Conn1)
		return
	}
	tuition := int64(0)
	if inGroup {
		tuition = group.Cost(learned)
	}
	if st.Money < tuition {
		s.lifeTip(pl, jobTipNoTuition)
		return
	}
	// 先发工具：放不下（或目录缺席）整单失败，分文不扣（11709 官服口径）。
	if job.Tool != "" && job.ToolNum > 0 {
		if !s.grantItemUnits(pl, job.Tool, int(job.ToolNum), "life job tool", func(item rolestate.BagItem, id string) {
			s.pushBagRow(pl, item, id)
			s.lifeTipPair(pl, jobTipItemGain, id, int64(item.Amount))
		}) {
			s.lifeTip(pl, jobTipNoBag)
			return
		}
	}
	st.Money -= tuition
	if tuition > 0 {
		s.pushCapitalFrame(pl, 1)
	}
	need := catalog.LevelNeed(job.ID)
	idx := st.AddLifeJob(job.ID, lifeFirstNeed(need), job.GivePoint)
	s.pushLifeJobRow(pl, idx)
	s.pushLifeJobProps(pl)
	if frame, err := entergen.CustomMessageFrame(serverNewLifeJob, entergen.CustomString(job.ID)); err == nil {
		s.sendToClient(pl, frame)
	}
	s.lifeTip(pl, jobTipLearned, job.NameText())
	s.lifeTip(pl, jobTipNewLife)
	s.syncFreshManProtect(pl) // 学第一门生活职业即脱离新手保护（ui_sh_xsbh_01）
	s.sendRoleSave(pl)
	s.trace("life job: %s 拜师 学费 %d 工具 %s×%d client=%d", job.ID, tuition, job.Tool, job.ToolNum, pl.Conn1)
}

// lifeFirstNeed 升级需求表的首项；表里没有给兜底值（1200＝官表各职业 1 级需求）。
func lifeFirstNeed(need []int32) int32 {
	if len(need) > 0 && need[0] > 0 {
		return need[0]
	}
	return 1200
}

// upgradeLifeJob 师傅处升级：本级熟练度扣掉、等级 +1、换下一级需求；到级身份与修为
// 奖励随行。
func (s *Server) upgradeLifeJob(pl *Player, jobID string) {
	st := &pl.roleState
	catalog := s.lifeCatalog()
	if catalog == nil {
		return
	}
	job, _ := catalog.Job(jobID)
	idx := st.LifeJobIndex(jobID)
	if idx < 0 {
		s.trace("life job: 升级 %q 没学过 client=%d", jobID, pl.Conn1)
		return
	}
	ready, maxed := s.lifeReadyUp(st.Life.Jobs[idx])
	if maxed {
		s.lifeTip(pl, jobTipMaxLevel, job.NameText())
		return
	}
	if !ready {
		s.trace("life job: 升级 %s 熟练度未满 client=%d", jobID, pl.Conn1)
		return
	}
	need := catalog.LevelNeed(jobID)
	row := &st.Life.Jobs[idx]
	row.Exp -= row.NextExp
	row.Level++
	if int(row.Level)-1 < len(need) {
		row.NextExp = need[row.Level-1]
	} else {
		row.NextExp = 0
	}
	ident := pl.wireIdent().orFixed()
	if frame, err := entergen.LifeJobRowUpdateFrame(ident.objectID, ident.ownerID, idx, *row); err == nil {
		s.sendToClient(pl, frame)
	}
	if prize, ok := catalog.LevelPrize(jobID, row.Level); ok && prize.Faculty > 0 {
		st.Faculty += prize.Faculty
		s.sendFacultyState(pl)
		s.lifeTip(pl, "1012", strconv.Itoa(int(prize.Faculty))) // 获得修为N点
	}
	s.lifeTip(pl, jobTipUpgraded)
	// 到级身份：lifejob_origin.ini 给了这一级的身份号才播报、开身份窗。
	if ids := catalog.Origins(jobID); int(row.Level) <= len(ids) {
		s.lifeTip(pl, jobTipOrigin, job.NameText(), strconv.Itoa(int(row.Level)))
		if frame, err := entergen.CustomMessageFrame(serverJobMsg, entergen.CustomInt(3), entergen.CustomString(jobID)); err == nil {
			s.sendToClient(pl, frame)
		}
	}
	s.sendRoleSave(pl)
	s.trace("life job: %s 升到 %d 级 client=%d", jobID, row.Level, pl.Conn1)
}

// giveUpLifeJob 放弃职业：删行；一门不剩时收回 HasLearnJob / NewJob。
func (s *Server) giveUpLifeJob(pl *Player, jobID string) {
	st := &pl.roleState
	catalog := s.lifeCatalog()
	if catalog == nil {
		return
	}
	name := jobID
	if job, ok := catalog.Job(jobID); ok {
		name = job.NameText()
	}
	idx := st.RemoveLifeJob(jobID)
	if idx < 0 {
		s.trace("life job: 放弃 %q 没学过 client=%d", jobID, pl.Conn1)
		return
	}
	ident := pl.wireIdent().orFixed()
	if frame, err := entergen.LifeJobRowDeleteFrame(ident.objectID, ident.ownerID, idx); err == nil {
		s.sendToClient(pl, frame)
	}
	if len(st.Life.Jobs) == 0 {
		s.pushLifeJobProps(pl)
	}
	s.lifeTip(pl, jobTipGiveUp, name)
	s.sendRoleSave(pl)
	s.trace("life job: %s 放弃 client=%d", jobID, pl.Conn1)
}

// pushLifeJobRow 拜师追加一行的 0x11 帧（行号＝已有行数−1，即新行下标）。
func (s *Server) pushLifeJobRow(pl *Player, idx int) {
	ident := pl.wireIdent().orFixed()
	frame, err := entergen.LifeJobRowFrame(ident.objectID, ident.ownerID, idx, pl.roleState.Life.Jobs[idx])
	if err != nil {
		s.trace("life job: 行帧编码失败 client=%d: %v", pl.Conn1, err)
		return
	}
	s.sendToClient(pl, frame)
}

// pushLifeJobProps 生活职业属性批：HasLearnJob / NewJob（学过＝1）、体力 Ene / MaxEne。
// 进场帧不发这几位（功能上线前的旧档），登录与学 / 弃时补推。
func (s *Server) pushLifeJobProps(pl *Player) {
	st := &pl.roleState
	learned := int32(0)
	if len(st.Life.Jobs) > 0 {
		learned = 1
	}
	if frame, err := playerPropertyFrame(pl,
		entergen.NamedProperty("HasLearnJob", entergen.Int32Value(learned)),
		entergen.NamedProperty("NewJob", entergen.Int32Value(learned)),
		entergen.NamedProperty("Ene", entergen.Int32Value(st.Life.Ene)),
		entergen.NamedProperty("MaxEne", entergen.Int32Value(rolestate.LifeEneMax)),
	); err == nil {
		s.sendToClient(pl, frame)
	} else {
		s.trace("life job: 属性批编码失败 client=%d: %v", pl.Conn1, err)
	}
}

// lifeEnterPush 登录进场 / 切图重入：学过职业的号补推属性批（行走 MountSequenceFrames
// 的 job_rec 行推）。返回帧数。
func (s *Server) lifeEnterPush(pl *Player) int {
	if !pl.haveRoleState || len(pl.roleState.Life.Jobs) == 0 {
		return 0
	}
	s.pushLifeJobProps(pl)
	return 1
}

// lifeTip 官服编号文案提示 m1 [2, 编号, 串参…]。
func (s *Server) lifeTip(pl *Player, code string, args ...string) {
	values := make([]entergen.CustomValue, 0, len(args))
	for _, arg := range args {
		values = append(values, entergen.CustomString(arg))
	}
	if frame, err := entergen.CustomMessageFrame(1, enterGenTipValues(code, values...)...); err == nil {
		s.sendToClient(pl, frame)
	}
}

// lifeNameText 职业的名字键（表外回原 ID）。
func lifeNameText(catalog *lifedata.Catalog, jobID string) string {
	if job, ok := catalog.Job(jobID); ok {
		return job.NameText()
	}
	return jobID
}

// ---- GM ----

// gmLifeCommand gm life <who> [status | learn <职业> | giveup <职业> | exp <职业> <熟练度> |
// level <职业> <等级> | ene <体力> | node <采集点ID> | near [米]]：真机验收用——直接
// 学 / 弃职业（不花钱、不看上限、不弹确认窗）、加熟练度、设等级、设体力、面前生成
// 采集点、列附近采集点；缺省读数。
func (s *Server) gmLifeCommand(nc net.Conn, pl *Player, who string, fields []string) {
	usage := fmt.Sprintf(">usage: gm life %s [status | learn <职业> | giveup <职业> | exp <职业> <熟练度> | level <职业> <等级> | ene <体力> | node <采集点ID> | near [米]]\r", who)
	if len(fields) < 3 {
		fmt.Fprint(nc, usage)
		return
	}
	if pl == nil || !pl.haveRoleState {
		fmt.Fprintf(nc, ">gm life: %s 没有角色状态\r", who)
		return
	}
	catalog := s.lifeCatalog()
	if catalog == nil {
		fmt.Fprint(nc, ">gm life: 生活职业表缺席（数据根）\r")
		return
	}
	st := &pl.roleState
	lower := strings.ToLower
	switch lower(fields[2]) {
	case "status":
		fmt.Fprintf(nc, ">gm life: %s 生活职业 %d 门，体力 %d/%d\r", pl.Name, len(st.Life.Jobs), st.Life.Ene, rolestate.LifeEneMax)
		for i, job := range st.Life.Jobs {
			fmt.Fprintf(nc, ">%d｜%s｜%d 级｜熟练度 %d/%d\r", i, job.ID, job.Level, job.Exp, job.NextExp)
		}
	case "learn", "giveup":
		if len(fields) < 4 {
			fmt.Fprint(nc, usage)
			return
		}
		job, ok := catalog.Job(fields[3])
		if !ok {
			fmt.Fprintf(nc, ">gm life: 没有职业 %s\r", fields[3])
			return
		}
		if lower(fields[2]) == "learn" {
			if st.LifeJobIndex(job.ID) >= 0 {
				fmt.Fprintf(nc, ">gm life: 已学过 %s\r", job.ID)
				return
			}
			idx := st.AddLifeJob(job.ID, lifeFirstNeed(catalog.LevelNeed(job.ID)), job.GivePoint)
			s.pushLifeJobRow(pl, idx)
			s.pushLifeJobProps(pl)
			s.syncFreshManProtect(pl)
			s.sendRoleSave(pl)
			fmt.Fprintf(nc, ">gm life: %s 已学会 %s（1 级）——工具用 gm item 发\r", pl.Name, job.ID)
			return
		}
		idx := st.RemoveLifeJob(job.ID)
		if idx < 0 {
			fmt.Fprintf(nc, ">gm life: 没学过 %s\r", job.ID)
			return
		}
		ident := pl.wireIdent().orFixed()
		if frame, err := entergen.LifeJobRowDeleteFrame(ident.objectID, ident.ownerID, idx); err == nil {
			s.sendToClient(pl, frame)
		}
		if len(st.Life.Jobs) == 0 {
			s.pushLifeJobProps(pl)
		}
		s.sendRoleSave(pl)
		fmt.Fprintf(nc, ">gm life: %s 已放弃 %s\r", pl.Name, job.ID)
	case "exp":
		if len(fields) < 5 {
			fmt.Fprint(nc, usage)
			return
		}
		idx := st.LifeJobIndex(fields[3])
		amount, err := strconv.Atoi(fields[4])
		if idx < 0 || err != nil {
			fmt.Fprintf(nc, ">gm life: 没学过 %s 或熟练度 %q 不是整数\r", fields[3], fields[4])
			return
		}
		row := &st.Life.Jobs[idx]
		row.Exp = max(row.Exp+int32(amount), 0)
		if row.NextExp > 0 && row.Exp > row.NextExp {
			row.Exp = row.NextExp
		}
		ident := pl.wireIdent().orFixed()
		if frame, ferr := entergen.LifeJobRowUpdateFrame(ident.objectID, ident.ownerID, idx, *row); ferr == nil {
			s.sendToClient(pl, frame)
		}
		s.sendRoleSave(pl)
		fmt.Fprintf(nc, ">gm life: %s 熟练度 %d/%d（%d 级）%s\r", row.ID, row.Exp, row.NextExp, row.Level,
			map[bool]string{true: "——到瓶颈，找师傅升级", false: ""}[row.NextExp > 0 && row.Exp >= row.NextExp])
	case "level":
		if len(fields) < 5 {
			fmt.Fprint(nc, usage)
			return
		}
		idx := st.LifeJobIndex(fields[3])
		level, err := strconv.Atoi(fields[4])
		if idx < 0 || err != nil || level < 1 {
			fmt.Fprintf(nc, ">gm life: 没学过 %s 或等级 %q 非法\r", fields[3], fields[4])
			return
		}
		need := catalog.LevelNeed(st.Life.Jobs[idx].ID)
		if level > len(need)+1 {
			fmt.Fprintf(nc, ">gm life: %s 最高 %d 级\r", fields[3], len(need)+1)
			return
		}
		row := &st.Life.Jobs[idx]
		row.Level, row.Exp = int32(level), 0
		if level-1 < len(need) {
			row.NextExp = need[level-1]
		} else {
			row.NextExp = 0
		}
		ident := pl.wireIdent().orFixed()
		if frame, ferr := entergen.LifeJobRowUpdateFrame(ident.objectID, ident.ownerID, idx, *row); ferr == nil {
			s.sendToClient(pl, frame)
		}
		s.sendRoleSave(pl)
		fmt.Fprintf(nc, ">gm life: %s 等级 → %d（下一级需求 %d）\r", row.ID, row.Level, row.NextExp)
	case "ene":
		if len(fields) < 4 {
			fmt.Fprint(nc, usage)
			return
		}
		ene, err := strconv.Atoi(fields[3])
		if err != nil || ene < 0 || int32(ene) > rolestate.LifeEneMax {
			fmt.Fprintf(nc, ">gm life: 体力 %q 越界（0..%d）\r", fields[3], rolestate.LifeEneMax)
			return
		}
		st.Life.Ene = int32(ene)
		s.pushLifeJobProps(pl)
		s.sendRoleSave(pl)
		fmt.Fprintf(nc, ">gm life: %s 体力 → %d\r", pl.Name, st.Life.Ene)
	case "node":
		configID := gatherGMNode
		if len(fields) >= 4 {
			configID = fields[3]
		}
		s.gmLifeNode(nc, pl, configID)
	case "near":
		radius := chestGMNearDefault
		if len(fields) >= 4 {
			v, err := strconv.ParseFloat(fields[3], 64)
			if err != nil || v <= 0 {
				fmt.Fprintf(nc, ">gm life near: 半径 %q 不是正数\r", fields[3])
				return
			}
			radius = v
		}
		s.gmLifeNear(nc, pl, radius)
	default:
		fmt.Fprint(nc, usage)
	}
}
