package fssoloworld

// taskhint.go 新手引导提示 m371（2026-11-28 定版；帧编码 entergen/taskhint.go）。
//
// 现行客户端的「引导提示」是帮助窗：箭头动画指向控件＋提示文案（客户端
// ini\new_helper\player_helper.ini 的帮助类型 → helper_info.ini 节点：
// focus_control / ani_image / text=desc_xsyd_*，如 wuxue_help＝「右键点击行囊中
// 的技能书学习」指向行囊工具格）。开窗只认 S2C m371（handler 表两套同号：
// on_new_player_guid → 帮助类型，lua 延 0.5s 调
// form_main_helper_manager.open_helper_form(帮助类型, "1"[, 参数])；参数是
// 定位用的配置 ID，如背包里那一本书）。帮助类型 id 是服务端私有配置（客户端
// lua 与任务数据零引用），下面的表照官服「初始账号登陆-完整引导-女」的 23 条
// m371 逐条建成。
//
// 老机制在这个客户端已经死了：freshmanhelp.ini 的 tip/textinfo/tipTime/
// tipphoto/autoshow 键在全部 lua 字节码与引擎 dll 里零引用，
// freshman_help.auto_show_form 没有调用者——HelpStepID/m950 链只推进步骤号，
// 本身不出任何界面。
//
// 官服脚本与帧位（帧号＝完整引导-女 S2C 流内序号）：
//
//	步骤记满   入包帧 → m1 9645（逐件）→ 记录格 0x13×4 → m371 → m209 NPC
//	          标记 → m24 task_ok → m8          （#2362..#2377 / #2733..#2748）
//	  558/559/560  发书 → m371 [wuxue_help, 书]       #2367 / #2466 / #2619
//	  561          → m371 [voice_xushijia_help]      #2738
//	  562          m371 [add_item_yu_helper] 先于 m1 9645（#5080）→ 记录格
//	              → m371 [jh_tl_dztx_book_help, 书]（#5086）
//	  570 / 139    发书 → m371 [anqi_help_jq02_1 / anqi_help_jq02_3, 物品]
//	                                          （#5315 / #5516）
//	  564 / 566    发书 → m371 [yd_qinggong_help, 书]（#7561）/
//	              [miji_help, 内功书]（#8086）
//	  567 / 270 / 269  → m371 [gong_help_xiu_1]（#8822）/ [jingmai_help_two]
//	              （#9139）/ [jingmai_help_one]（#9378）
//	学会武学   … m141 → m1 9491 → m98 860 → m371 → 0x19 扣件
//	          招式书 → [skill_help, 武学]（#2451/#2540/#2676）；zs_default_01 →
//	          [jh_tl_dztx_skill_help]（#5149）；暗器书四连发里 hw_normal_fb 之后
//	          → [anqi_help_jq01_5, hw_normal_fb]（#5427）；轻功 qinggong_4 →
//	          [qinggong_help]（#7631）；内功 ng_jh_001 → [gong_help] 在 m141
//	          之前（#8154；再战江湖跳过簇同形，见 guide.go）
//	接取 1343  m371 [anqi_help_jq01_4] 在簇首（#5602，早于全部记录行）→
//	          m344 [normal_anqi_attack, skill]（#5603）→ m1 [2, Borninfo_1343_11]
//	          （#5604）→ NPC 标记
//	步骤 561   记录格×4 → m344 ["", 5]（#2737）→ m371 [voice_xushijia_help]
//	接取横幅  m1 [2, Borninfo_<任务>_11]：1341 #2848、1342 #4422、1343 #5604、
//	          1344 #7232——接取簇的记录行之后、NPC 标记之前
//
// 未接（官服触发条件不在任务数据里）：voice_zhaojia_help（#3878，1341 木桩
// 练习中）、voice_neigongtiao_help（#6289）/ voice_pofang_help（#6506，1343
// 破防练习）、voice_qizhen_help（#10704，任务 1597 对话 496 发 qizhen_0101）。

import (
	"fmt"
	"os"
	"strings"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/taskdata"
)

// taskHintsEnabled NINEYIN_TASK_HINTS=off 关停引导提示（真机 A/B）。
func taskHintsEnabled() bool {
	return strings.ToLower(strings.TrimSpace(os.Getenv("NINEYIN_TASK_HINTS"))) != "off"
}

// taskHint 一条引导提示：帮助类型＋定位参数（空＝无参）。
type taskHint struct {
	helper string
	param  string
}

func (h taskHint) frame() ([]byte, error) {
	return entergen.TaskHintFrame(h.helper, h.param)
}

func hintOf(helper, param string) taskHint { return taskHint{helper: helper, param: param} }

// taskHintItemHints 步骤奖励物品 → 帮助类型（m371 [帮助类型, 物品]）。
var taskHintItemHints = map[string]string{
	"tbook_CS_jh_cqgf03": "wuxue_help",
	"tbook_CS_jh_cqgf02": "wuxue_help",
	"tbook_CS_jh_cqgf05": "wuxue_help",
	"book_zs_default_01": "jh_tl_dztx_book_help",
	"book_hw_normal":     "anqi_help_jq02_1",
	"hw_fb_rw_01003":     "anqi_help_jq02_3",
	"book_qinggong_4":    "yd_qinggong_help",
	"ng_tbook_jh_001":    "miji_help",
}

// taskHintStepPre 对话步（DialogID 键）记满时、发放之前的提示。
var taskHintStepPre = map[string]string{
	"DialogID_562": "add_item_yu_helper",
}

// taskHintStepPost 对话步记满时、记录格之后的提示（步骤奖励物品不在
// taskHintItemHints 时才用）。
var taskHintStepPost = map[string]string{
	"DialogID_561": "voice_xushijia_help",
	"DialogID_567": "gong_help_xiu_1",
	"DialogID_270": "jingmai_help_two",
	"DialogID_269": "jingmai_help_one",
}

// taskHintAccept 引导链任务接取簇首的提示。
var taskHintAccept = map[int]string{
	1343: "anqi_help_jq01_4",
}

// taskHintAcceptAnim 接取簇首的教学动画窗 m344，在接取提示 m371 之后（官服
// 1343 接取：m371 anqi_help_jq01_4 → m344 [normal_anqi_attack, skill] → 横幅，
// #5602..#5604）。
var taskHintAcceptAnim = map[int]string{
	1343: "normal_anqi_attack",
}

// taskHintStepAnim 对话步记满时的教学动画窗 m344，在步骤提示 m371 之前（官服
// 1347 步骤 561：记录格×4 → m344 ["", 5] → m371 voice_xushijia_help，
// #2733..#2738）。
var taskHintStepAnim = map[string]taskPlayAnimation{
	"DialogID_561": {animation: "", autoStop: 5},
}

type taskPlayAnimation struct {
	animation string
	autoStop  int32
}

// taskHintBorninfo 引导链任务接取时的屏幕横幅 m1 [2, 键]：告诉玩家下一程去
// 哪、做什么（文案在客户端 systeminfo.idres，如 Borninfo_1342_11＝「去村门口
// (128,-86)和赵子亟会合」）。官服四个样本都在接取簇的记录行之后、NPC 标记
// 之前（完整引导-女 #2848 1341、#4422 1342、#5604 1343、#7232 1344）；1345／
// 1346 的 _11 行抓包没走到，按键名同规则收（文案在表里）。其余 _1N／_2N 行
// （村民逃出、头目出现、火势变小…）属于战斗场景脚本的事件，本服没有那些
// 场景，不发。
//
// 没有横幅时玩家的体感是「学完技能后没后续」：1341 的两个杀怪步占位即过、
// 1342 已接取并给 NPC 3032 打了标记，但没有任何一帧告诉玩家要去村门口找
// 赵子亟（2026-11-28 真机会话 59210）。
var taskHintBorninfo = map[int]string{
	1341: "Borninfo_1341_11",
	1342: "Borninfo_1342_11",
	1343: "Borninfo_1343_11",
	1344: "Borninfo_1344_11",
	1345: "Borninfo_1345_11",
	1346: "Borninfo_1346_11",
}

// taskHintLearned 学会武学后的提示（按武学 ID）。
var taskHintLearned = map[string]taskHint{
	"CS_jh_cqgf03":  hintOf("skill_help", "CS_jh_cqgf03"),
	"CS_jh_cqgf02":  hintOf("skill_help", "CS_jh_cqgf02"),
	"CS_jh_cqgf05":  hintOf("skill_help", "CS_jh_cqgf05"),
	"zs_default_01": hintOf("jh_tl_dztx_skill_help", "zs_default_01"),
	"hw_normal_fb":  hintOf("anqi_help_jq01_5", "hw_normal_fb"),
	"qinggong_4":    hintOf("qinggong_help", ""),
	"ng_jh_001":     hintOf("gong_help", ""),
}

// taskHintForStep 步骤记满时的提示（仅引导链任务）：步骤奖励实际发出的物品
// 优先（按发放顺序逐件查表），没有则查对话步表；都没有零值。granted 是
// npcTaskGrantItems 实际入包的清单（目录缺席/背包满的件不算）。
func taskHintForStep(step taskdata.Step, granted []taskdata.PrizeItem) taskHint {
	for _, item := range granted {
		if helper, ok := taskHintItemHints[item.ID]; ok {
			return hintOf(helper, item.ID)
		}
	}
	if helper, ok := taskHintStepPost[step.Scene]; ok {
		return hintOf(helper, "")
	}
	return taskHint{}
}

// addTaskHint 追加提示帧（零值不加）。
func addTaskHint(out *taskFrames, hint taskHint) {
	if hint.helper == "" {
		return
	}
	out.add(hint.frame())
}

// noteHint 记下一条提示对帮助窗的影响：物品提示（帮助类型与定位参数都在
// taskHintItemHints 里）把帮助窗指向那件物品；别的提示顶掉帮助窗，物品指向
// 清空。每条提示 hintSeq 加一。
func (s *Server) noteHint(pl *Player, hint taskHint) {
	item := ""
	if hint.helper != "" && taskHintItemHints[hint.param] == hint.helper {
		item = hint.param
	}
	pl.itemHintMu.Lock()
	pl.hintSeq++
	pl.itemHint = item
	pl.itemHintMu.Unlock()
}

// takeItemHint 用掉一件物品时取走「帮助窗正指向它」的记账：是指向的物品才
// 返回 true（并清空），同时给出当时的 hintSeq——之后没有别的提示顶过帮助窗
// （hintSeqOf 相等）才适合再推进一格。
func (s *Server) takeItemHint(pl *Player, configID string) (seq uint64, ok bool) {
	pl.itemHintMu.Lock()
	defer pl.itemHintMu.Unlock()
	if pl.itemHint == "" || pl.itemHint != configID {
		return 0, false
	}
	pl.itemHint = ""
	return pl.hintSeq, true
}

// hintSeqOf 当前提示序号。
func (s *Server) hintSeqOf(pl *Player) uint64 {
	pl.itemHintMu.Lock()
	defer pl.itemHintMu.Unlock()
	return pl.hintSeq
}

// npcTaskHintEmit 发一条引导提示并留痕（零值不发）。
func (s *Server) npcTaskHintEmit(pl *Player, out *taskFrames, hint taskHint, what string) {
	if hint.helper == "" {
		return
	}
	addTaskHint(out, hint)
	s.noteHint(pl, hint)
	s.trace("npc task hint: %s提示 %s（%s）client=%d", what, hint.helper, hint.param, pl.Conn1)
}

// npcTaskAcceptAnim 接取簇首的教学动画窗 m344（引导链任务、有表项才发）。调用
// 方持 taskMu。
func (s *Server) npcTaskAcceptAnim(pl *Player, out *taskFrames, task taskdata.Task) {
	if !task.IsGuide || !taskHintsEnabled() {
		return
	}
	if animation, ok := taskHintAcceptAnim[task.ID]; ok {
		out.add(entergen.TaskPlaySkillAnimationFrame(animation))
		s.trace("npc task hint: 接取动画 %s（任务 %d）client=%d", animation, task.ID, pl.Conn1)
	}
}

// npcTaskBorninfo 接取簇的屏幕横幅（引导链任务、有表项才发）。调用方持 taskMu。
func (s *Server) npcTaskBorninfo(pl *Player, out *taskFrames, task taskdata.Task) {
	if !task.IsGuide || !taskHintsEnabled() {
		return
	}
	if key, ok := taskHintBorninfo[task.ID]; ok {
		out.add(entergen.TaskBorninfoFrame(key))
		s.trace("npc task hint: 接取横幅 %s client=%d", key, pl.Conn1)
	}
}

// npcTaskStepHint 步骤记满后的引导提示：记录格之后、NPC 标记之前（官服
// #2367/#2738）；有表项时先开教学动画窗（官服 #2737 的 m344 在 m371 之前）。
// 非引导链任务不发。调用方持 taskMu。
func (s *Server) npcTaskStepHint(pl *Player, out *taskFrames, taskID int, step taskdata.Step, granted []taskdata.PrizeItem) {
	if !taskHintsEnabled() {
		return
	}
	if anim, ok := taskHintStepAnim[step.Scene]; ok {
		out.add(entergen.TaskPlayAnimationFrame(anim.animation, anim.autoStop))
		s.trace("npc task hint: 步骤动画 %q/%d（任务 %d 步骤 %s）client=%d", anim.animation, anim.autoStop, taskID, step.Scene, pl.Conn1)
	}
	hint := taskHintForStep(step, granted)
	if hint.helper == "" {
		return
	}
	s.npcTaskHintEmit(pl, out, hint, fmt.Sprintf("任务 %d 步骤 %s ", taskID, step.Scene))
}

// npcTaskLearnedHint 学会一件武学后的引导提示，紧跟学会簇（官服
// m141 → m1 9491 → m98 860 → m371 → 扣件，#2447..#2452）。内功 ng_jh_001
// 的 gong_help 在学会簇之前（#8154）——由调用方按 before 区分。只对选了
// 「初出茅庐」的角色发：再战江湖线由跳过簇自带，老玩家学书不弹。
func npcTaskLearnedHint(skillID string, single bool) (hint taskHint, before bool, ok bool) {
	if !single || !taskHintsEnabled() {
		return taskHint{}, false, false
	}
	hint, ok = taskHintLearned[skillID]
	before = ok && hint.helper == "gong_help"
	return hint, before, ok
}
