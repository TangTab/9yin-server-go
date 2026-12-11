package fssoloworld

// triggerext.go 触发器扩展行为（2026-12-01）：再战江湖整簇从 guide.go 的
// 写死流程搬成「事件 → 触发器配置 → 行为链」。guide.go 只留流程（待选校验 →
// 发 player:OnGuideChoice{step} → 看回传报告 → 置阶段 / 切出生地）；簇里的
// 每一步是一个行为，配置在数据根 ini/event/trigger_default.xml 的 guide_skip：
//
//	task accept      text=任务号,…          后续任务接取簇（npcTaskAcceptFrames）
//	task done        text=任务号,…          引导链逐个置完成位；prop=置位后插 m543 的任务号
//	relive set       text=键|birthplace     复活点（birthplace＝出生地属地复活点，缺席保底
//	                                       guideSkipRelive）
//	item give        （trigger.go 主干；record="true" 加 GiveItemRec 行、text=提示键）
//	livepoint groove prop=槽 value=量      按槽加历练（LiveGrooveGainFrames）
//	repute add       prop=声望 value=数 text=flag   声望加行 / 写格 + 功能开启提示簇
//	neigong learn    text=书号              学书簇（官服引导簇形状；目前只有坐忘功样本）
//	jingmai open     prop=guide             按 rolestate.GuideMeridians 官服 16 行开通（含 m98 860）
//	skill learn      text=技能号 prop=silent  授予技能行（silent＝簇内不发帧，随 0x0B 重建）
//	guide enterworld                        HelpStepID 按出生地 + PowerLevel≥1 + 入江湖帧 + 解锁
//
// 结果回传：firePlayerEventReported 在 Server.trigger.reports 上压一份报告，
// fireTrigger 把每个触发器的结果记进去（triggerRecord）；guideSkip 据此决定
// 是否置阶段——预检没过（背包邮箱都满…）就不置位、不切图，玩家可再点。
// 行为里的帧走 taskFrameSink → sendTaskFrames（与原簇同一对汇集 / 下发），
// 行为序即帧序。

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/eventbus"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// ---- 结果回传 ----

// triggerResult 一个触发器在一次带报告触发里的结果。
type triggerResult struct {
	ID  string
	Err string // 空＝触发成功
}

// triggerReport 一次带报告触发（firePlayerEventReported）的结果集。
type triggerReport struct {
	pl      *Player
	results []triggerResult
}

// fired 触发器本次是否触发成功。
func (r *triggerReport) fired(id string) bool {
	for _, res := range r.results {
		if res.ID == id {
			return res.Err == ""
		}
	}
	return false
}

// failure 触发器本次的失败原因（没触发 / 成功都空）。
func (r *triggerReport) failure(id string) string {
	for _, res := range r.results {
		if res.ID == id {
			return res.Err
		}
	}
	return ""
}

// attempted 触发器是否进过 Fire（单发闸 / 条件没过＝没进）。
func (r *triggerReport) attempted(id string) bool {
	for _, res := range r.results {
		if res.ID == id {
			return true
		}
	}
	return false
}

// firePlayerEventReported 在 player 类上触发事件并带回触发器结果（栈：行为里
// 再发事件时各自的报告互不串）。只在事件循环上调用。
func (s *Server) firePlayerEventReported(pl *Player, event string, args eventbus.VarList) *triggerReport {
	r := &triggerReport{pl: pl}
	s.trigger.mu.Lock()
	s.trigger.reports = append(s.trigger.reports, r)
	s.trigger.mu.Unlock()
	defer func() {
		s.trigger.mu.Lock()
		for i := len(s.trigger.reports) - 1; i >= 0; i-- {
			if s.trigger.reports[i] == r {
				s.trigger.reports = append(s.trigger.reports[:i], s.trigger.reports[i+1:]...)
				break
			}
		}
		s.trigger.mu.Unlock()
	}()
	s.firePlayerEvent(pl, event, args)
	return r
}

// ---- 预检 / 执行扩展 ----

// triggerInts text 的逗号整数清单（空项跳过；非整数报错）。
func triggerInts(what, text string) ([]int, error) {
	var out []int
	for _, raw := range triggerIDs(text) {
		n, err := strconv.Atoi(raw)
		if err != nil {
			return nil, fmt.Errorf("%s 的任务号 %q 不是整数", what, raw)
		}
		out = append(out, n)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%s 没写任务号", what)
	}
	return out, nil
}

// stageCheckExt 主干（trigger.go stageCheck）不认识的行为在这里预检。
func (s *Server) stageCheckExt(pl *Player, b *eventbus.StageBehavior, plan *triggerPlan) error {
	switch b.Kind {
	case "task":
		switch b.Op {
		case "accept", "done":
			ids, err := triggerInts("task "+b.Op, b.Text)
			if err != nil {
				return err
			}
			if b.Op == "accept" {
				catalog := s.npcTaskCatalogOf()
				for _, id := range ids {
					if _, ok := catalog.TaskByID(id); !ok {
						return fmt.Errorf("任务 %d 不在目录", id)
					}
				}
			}
			if b.Prop != "" {
				if _, err := strconv.Atoi(b.Prop); err != nil {
					return fmt.Errorf("task done 的 prop %q 不是任务号", b.Prop)
				}
			}
			return nil
		}
		return fmt.Errorf("task 不认识 op %q（accept / done）", b.Op)
	case "relive":
		if b.Op != "set" {
			return fmt.Errorf("relive 不认识 op %q（只有 set）", b.Op)
		}
		if triggerIDs(b.Text) == nil {
			return errors.New("relive set 没写复活点")
		}
		return nil
	case "repute":
		if b.Op != "add" {
			return fmt.Errorf("repute 不认识 op %q（只有 add）", b.Op)
		}
		if strings.TrimSpace(b.Prop) == "" || b.Value <= 0 {
			return errors.New("repute add 要写 prop=声望 与 value>0")
		}
		return nil
	case "neigong":
		if b.Op != "learn" {
			return fmt.Errorf("neigong 不认识 op %q（只有 learn）", b.Op)
		}
		// 学书簇的帧形只有坐忘功的官服样本（建号-04 #455..#459 ＋ 修炼资源批）；
		// 别的书走 itemuse 的读条链，这里不替官服猜形状。
		if !strings.EqualFold(strings.TrimSpace(b.Text), guideZuoWangGong) {
			return fmt.Errorf("neigong learn 目前只支持 %s（官服引导簇样本），不是 %q", guideZuoWangGong, b.Text)
		}
		return nil
	case "skill":
		if b.Op != "learn" {
			return fmt.Errorf("skill 不认识 op %q（只有 learn）", b.Op)
		}
		if triggerIDs(b.Text) == nil {
			return errors.New("skill learn 没写技能号")
		}
		return nil
	case "livepoint":
		if b.Op != "groove" {
			return fmt.Errorf("livepoint 不认识 op %q（add / groove）", b.Op)
		}
		slot, ok := triggerGrooveSlot(b.Prop)
		if !ok || slot >= len(pl.roleState.LiveGrooves) {
			return fmt.Errorf("livepoint groove 的槽 %q 不在 1..%d", b.Prop, len(pl.roleState.LiveGrooves)-1)
		}
		if b.Value <= 0 {
			return errors.New("livepoint groove 的值必须为正")
		}
		return nil
	case "guide":
		if b.Op != "enterworld" {
			return fmt.Errorf("guide 不认识 op %q（只有 enterworld）", b.Op)
		}
		return nil
	}
	return fmt.Errorf("不认识的行为 kind %q", b.Kind)
}

// stageExecuteExt 主干不认识的行为在这里执行（预检已过）。
func (s *Server) stageExecuteExt(pl *Player, triggerID string, b *eventbus.StageBehavior) (bool, error) {
	switch b.Kind {
	case "task":
		ids, _ := triggerInts("task "+b.Op, b.Text)
		out := s.taskFrameSink(pl)
		changed := false
		var accepted []int
		if b.Op == "accept" {
			for _, id := range ids {
				if s.npcTaskAcceptFrames(pl, out, id) {
					changed = true
					accepted = append(accepted, id)
				}
			}
		} else {
			changed = s.triggerTaskDone(pl, out, ids, b.Prop)
		}
		s.sendTaskFrames(pl, out)
		for _, id := range accepted {
			s.taskLuaAfterAccept(pl, entergen.Identity{}, id)
		}
		return changed, nil
	case "relive":
		relive := s.triggerRelive(pl, b.Text)
		pl.roleState.RelivePositon = relive
		id := pl.entergenIdentity()
		if frame, err := entergen.ReliveFrame(id, relive); err == nil {
			s.sendToClient(pl, frame)
		} else {
			s.trace("trigger %s: 复活点帧编码失败: %v", triggerID, err)
		}
		return true, nil
	case "repute":
		changed := s.triggerReputeAdd(pl, b.Prop, b.Value, b.Text)
		return changed, nil
	case "neigong":
		out := s.taskFrameSink(pl)
		id := pl.entergenIdentity()
		synced := pl.jingMai.points
		learned := s.guideLearnZuoWangGong(pl, out, id)
		s.sendTaskFrames(pl, out)
		if learned {
			s.neiGongEvents(pl, []string{b.Text}, synced)
		}
		return true, nil
	case "skill":
		return s.triggerSkillLearn(pl, b.Text, b.Prop == "silent"), nil
	case "livepoint":
		slot, _ := triggerGrooveSlot(b.Prop)
		total, _ := pl.roleState.AddLiveGroove(slot, b.Value)
		if frames, err := entergen.LiveGrooveGainFrames(pl.entergenIdentity(), slot, b.Value, total); err == nil {
			s.sendFrames(pl, frames)
		} else {
			s.trace("trigger: LiveGroove_%d 帧编码失败: %v", slot, err)
		}
		return true, nil
	case "guide":
		return s.triggerGuideEnterWorld(pl), nil
	}
	return false, fmt.Errorf("不认识的行为 kind %q", b.Kind)
}

// ---- 行为实现 ----

// triggerGrooveSlot livepoint groove 的槽号（prop 是一位数字）。
func triggerGrooveSlot(prop string) (int, bool) {
	if len(prop) != 1 || prop[0] < '1' || prop[0] > '9' {
		return 0, false
	}
	return int(prop[0] - '0'), true
}

// triggerTaskDone 引导链逐个置完成位（官服 #1674..#1694：逐位写序）；markID
// 非 0 时在它之后、下一位置位之前插一帧 m543（官服 1346 置位后的单帧；1346
// 已置位过也照插——与原簇同序）。返回是否有新置位。
func (s *Server) triggerTaskDone(pl *Player, out *taskFrames, ids []int, markID string) bool {
	id := pl.entergenIdentity()
	completed := append([]uint32(nil), pl.roleState.TaskCompleted...)
	mark, _ := strconv.Atoi(markID)
	changed := false
	for n, taskID := range ids {
		if mark != 0 && n > 0 && ids[n-1] == mark {
			out.add(entergen.SingleStepMarkFrame())
		}
		if pl.taskCompletedContains(uint32(taskID)) {
			continue
		}
		out.addAll(entergen.TaskCompletedSetFrames(id.ObjectID, id.OwnerID, uint32(taskID), completed))
		pl.roleState.TaskCompleted = append(pl.roleState.TaskCompleted, uint32(taskID))
		completed = append(completed, uint32(taskID))
		changed = true
	}
	if mark != 0 && len(ids) > 0 && ids[len(ids)-1] == mark {
		out.add(entergen.SingleStepMarkFrame())
	}
	return changed
}

// triggerRelive 复活点串：text=birthplace 取出生地属地复活点（rolestate.
// ReliveOfScene，缺席保底男号抓包值）；否则就是复活点键本身。
func (s *Server) triggerRelive(pl *Player, text string) string {
	key := strings.TrimSpace(text)
	if key != "birthplace" {
		return key
	}
	if place := s.guideBirthplace(pl); place.Scene != "" {
		if r, ok := rolestate.ReliveOfScene(place.Scene); ok {
			return r
		}
	}
	return guideSkipRelive
}

// triggerReputeAdd 声望加行 / 写格（行操作驱动）+ 功能开启提示簇（官服 #1720..
// #1727：Repute 行 → m98 177 → m1 9693 → 生活帮助解锁）。flag 缺省 2（再战
// 江湖奖励行；任务完成奖励是 1）。返回是否改了档。
func (s *Server) triggerReputeAdd(pl *Player, name string, count int32, flagText string) bool {
	flag := guideSkipReputeFlag
	if flagText != "" {
		if n, err := strconv.Atoi(flagText); err == nil {
			flag = int32(n)
		}
	}
	_, _, _, ops, err := pl.roleState.ReputeAdd(name, count, flag)
	if err != nil {
		s.trace("trigger repute add failed client=%d: %v", pl.Conn1, err)
		return false
	}
	id := pl.entergenIdentity()
	out := s.taskFrameSink(pl)
	out.addAll(entergen.RecordOpsFrames(0, id.ObjectID, id.OwnerID, entergen.RecordRepute, ops))
	out.add(entergen.FunctionOpenNoticeFrame(177))
	out.add(entergen.TaskReputeNotice(name, count))
	out.addAll(entergen.LifeHelpUnlockFrames())
	s.sendTaskFrames(pl, out)
	return true
}

// triggerSkillLearn 授予技能行：silent＝簇内不发帧（官服引导簇形状，随 0x0B
// 整批重建携带）；否则发技能行簇（View40 行 → MaxLevel → CanUse → m141 → m1，
// applyItemUse 同形）。打坐调息走 guideGrantSitcross（StarterSkill 行是手工
// 定版的）；其余按技能目录取行。返回是否新学。
func (s *Server) triggerSkillLearn(pl *Player, text string, silent bool) bool {
	st := &pl.roleState
	learned := false
	for _, configID := range triggerIDs(text) {
		known := false
		for _, have := range st.Skills {
			if have.ConfigID == configID {
				known = true
				break
			}
		}
		if known {
			continue
		}
		if configID == guideSitcrossSkill.ConfigID {
			s.guideGrantSitcross(pl)
			learned = true
			continue
		}
		catalog := s.skillCatalog()
		if catalog == nil {
			s.trace("trigger skill learn: 没有技能目录，%s 未授予 client=%d", configID, pl.Conn1)
			continue
		}
		def, err := catalog.Definition(configID, 1)
		if err != nil {
			s.trace("trigger skill learn: 技能 %s 不在目录 client=%d", configID, pl.Conn1)
			continue
		}
		// 修炼上限＝可修炼满层（wuxuelevelinfo 行数＋1；没曲线节的目录逐级行数——skillmax.go）。
		row := rolestate.StarterSkill{ConfigID: def.ID, StaticData: def.StaticData, ItemType: def.ItemType,
			Level: 1, MaxLevel: s.skillTrainMaxOf(def.ID, def.Levels), PauseTime: float64(def.PauseTimeMS)}
		index := len(st.Skills)
		// 行帧编不出来（下标越界一类）的不落档。
		if _, err := entergen.SkillRowFrame(pl.roleState, index, row); err != nil {
			s.trace("trigger skill learn: 技能行帧编码失败 %s: %v", configID, err)
			continue
		}
		st.Skills = append(st.Skills, row)
		learned = true
		if silent {
			grantSkillVariants(st, catalog, configID, row.MaxLevel)
			continue
		}
		s.sendSkillLearned(pl, index, row)
		// 伴生形态行（技能目录里有这一招 <招式>_hide* / _sky 的；与学书同规则，skillhide.go）。
		for _, form := range grantSkillVariants(st, catalog, configID, row.MaxLevel) {
			s.sendSkillLearned(pl, form, st.Skills[form])
		}
	}
	if learned {
		s.trace("trigger: 授予技能 %s client=%d", text, pl.Conn1)
	}
	return learned
}

// sendSkillLearned 学会一招的下发簇（triggerSkillLearn 的非静默路径；applyItemUse 同形）：
// View40 行 → MaxLevel → CanUse → 参数帧 → m141 → m1 → 九阴志来历行 → m98 860（官服
// 引导授予 #18..#21 同序，wuxuenote.go）。
func (s *Server) sendSkillLearned(pl *Player, index int, row rolestate.StarterSkill) {
	frame, err := entergen.SkillRowFrame(pl.roleState, index, row)
	if err != nil {
		s.trace("trigger skill learn: 技能行帧编码失败 %s: %v", row.ConfigID, err)
		return
	}
	s.sendToClient(pl, frame)
	// MaxLevel → CanUse（可用才发；applyItemUse 同位，skillrows.go）。
	s.sendFrames(pl, s.learnedSkillRowFrames(pl, index, row, row.MaxLevel))
	// 这一行有招式加成时跟参数帧（skillparam.go；applyItemUse 同位）。
	s.sendFrames(pl, s.learnedSkillParamFrames(pl, index))
	if frame, err := entergen.CustomMessageFrame(141, entergen.CustomString(row.ConfigID), entergen.CustomString("Skill")); err == nil {
		s.sendToClient(pl, frame)
	}
	if frame, err := entergen.CustomMessageFrame(1, entergen.CustomInt(2), entergen.CustomString(tipsLearnedSkill),
		entergen.CustomString(row.ConfigID)); err == nil {
		s.sendToClient(pl, frame)
	}
	s.sendWuxueNote(pl, wuxueNoteSkill, row.ConfigID)
}

// triggerGuideEnterWorld 入江湖（官服 #1946..#1948）：帮助链切到出生地对应
// freshmanhelp 链 → PowerLevel≥1（YinLevel 帧随 EnterWorldFrames）→ 解锁输入。
// 返回是否改了档。
func (s *Server) triggerGuideEnterWorld(pl *Player) bool {
	place := s.guideBirthplace(pl)
	step := guideHelpStepOf(place.Resource)
	pl.roleState.HelpStepID = step
	id := pl.entergenIdentity()
	if pl.roleState.JingMaiState.PowerLevel < 1 {
		pl.roleState.JingMaiState.PowerLevel = 1
	}
	out := s.taskFrameSink(pl)
	out.add(entergen.HelpStepFrame(id, step))
	out.addAll(entergen.EnterWorldFrames(id))
	out.add(entergen.InputLockFrame(id, false))
	s.sendTaskFrames(pl, out)
	return true
}

// ---- item give 的可选件（主干 case "item" 前后各调一次） ----
//
//	item give  prop="record"   每件入包前发 GiveItemRec 行（官服 #1695）
//	           text="9645"    每件入包后发 m1 [1,"9645",物品,件数]（TaskItemGainNotice）

// triggerItemPre 入包前：prop=record 的 GiveItemRec 行。
func (s *Server) triggerItemPre(pl *Player, b *eventbus.StageBehavior, id string, num int32) {
	if !strings.EqualFold(strings.TrimSpace(b.Prop), "record") {
		return
	}
	ident := pl.entergenIdentity()
	if frame, err := entergen.GiveItemRowFrame(ident.ObjectID, ident.OwnerID, 0, id, num); err == nil {
		s.sendToClient(pl, frame)
	} else {
		s.trace("trigger: GiveItemRec 行帧编码失败 client=%d: %v", pl.Conn1, err)
	}
}

// triggerItemPost 入包后：text=提示键的 m1 [1,键,物品,件数]。
func (s *Server) triggerItemPost(pl *Player, b *eventbus.StageBehavior, id string, num int32) {
	if strings.TrimSpace(b.Text) == "" {
		return
	}
	if frame, err := entergen.TaskItemGainNotice(id, int(num)); err == nil {
		s.sendToClient(pl, frame)
	} else {
		s.trace("trigger: m1 物品提示帧编码失败 client=%d: %v", pl.Conn1, err)
	}
}
