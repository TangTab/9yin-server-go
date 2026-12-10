package entergen

// MountPlan 官方登录挂载计划（enter_golden.bin 0x14 帧提取，
// tools/gen_mount_plan.py 生成——顺序/sub/记录名与官方抓包一致；
// idx 运行时按当前方言表名解析）。sub：0=玩家域（obj/own=玩家），
// 2=全局域（obj/own=0）。
//
// ActiveQGSkillRec 是后补的一项：golden 那份抓包还没有大轻功表，位取自
// 2026-12 官服大号登录（资料\大号登陆.pcapng #427 0x14 rec116 → #428
// QingGongRec 行 → #429 0x14 rec117 → #430 ActiveQGSkillRec 行）——紧跟
// QingGongRec、在 data_record 之前。
//
// NewRideRec 同为后补：官服场景重入（资料\初始账号登陆-任务-入门 489.247）
// 在 0x0D 后单独发整行，登录记录海里的位置无样本——按尾项追加（0x14 挂载
// 帧已不发，行推次序对客户端无语义）。

var MountPlan = []MountSpec{
	{Name: "WeatherRec", Sub: 2},
	{Name: "Time_Limit_Form_Rec", Sub: 2},
	{Name: "scene_stall_rec", Sub: 2},
	{Name: "prep_show_npc_rec", Sub: 2},
	{Name: "TiGuanRec", Sub: 0},
	{Name: "Task_Accepted", Sub: 0},
	{Name: "Task_Record", Sub: 0},
	{Name: "Task_Completed", Sub: 0},
	{Name: "SanHillRec", Sub: 0},
	{Name: "DailyLPRec", Sub: 0},
	{Name: "vip_info_rec", Sub: 0},
	{Name: "DramaRec", Sub: 0},
	{Name: "Repute_Record", Sub: 0},
	{Name: "Origin_Active", Sub: 0},
	{Name: "Origin_Notify", Sub: 0},
	{Name: "Origin_Completed", Sub: 0},
	{Name: "Origin_Prized", Sub: 0},
	{Name: "OpenMapRec", Sub: 0},
	{Name: "ShiJiaJiangLi", Sub: 0},
	{Name: "CharacterValueRec", Sub: 0},
	{Name: "shortcut_rec", Sub: 0},
	{Name: "title_rec", Sub: 0},
	{Name: "InteractTraceRec", Sub: 0},
	{Name: "consum_capital_limit", Sub: 0},
	{Name: "cooldown_rec", Sub: 0},
	{Name: "QingGongRec", Sub: 0},
	{Name: "ActiveQGSkillRec", Sub: 0},
	{Name: "data_record", Sub: 0},
	{Name: "force_activity_record", Sub: 0},
	{Name: "ActionShowRec", Sub: 0},
	{Name: "HomePointList", Sub: 0},
	{Name: "Origin_Kapai", Sub: 0},
	{Name: "active_jingmai_rec", Sub: 0},
	{Name: "note_wuxue_rec", Sub: 0},
	{Name: "new_note_rec", Sub: 0},
	{Name: "HuaShanPointRec", Sub: 0},
	{Name: "binglu_rank_rec", Sub: 0},
	// blend_collect_suit 是后补：官服首登记录行（资料\初始账号登陆-完整引导-女
	// 17.713）兵录行之后紧跟它、再是 vip_info_rec——按样本紧跟兵录。
	{Name: "blend_collect_suit", Sub: 0},
	{Name: "MatchRankBase", Sub: 0},
	{Name: "GrowGiftRec", Sub: 0},
	{Name: "AssistantCompleteRec", Sub: 0},
	{Name: "SchoolIntegralInfoRec", Sub: 0},
	{Name: "ActiveWWZJRec", Sub: 0},
	{Name: "ActiveSLHJRec", Sub: 0},
	{Name: "ActiveJGTBRec", Sub: 0},
	{Name: "RecvLetterRec", Sub: 0},
	{Name: "CardRec", Sub: 0},
	{Name: "ForceRec", Sub: 0},
	{Name: "OffLineJob", Sub: 0},
	{Name: "OffLineJob_Log", Sub: 0},
	{Name: "NewRideRec", Sub: 0},
	// 副本战绩两表（官方 148/149）：官服登录样本未覆盖其位，按尾项追加
	//（行推次序对客户端无语义）。clone_rec_save（147）不挂载——官服进本
	// 全量记录不含它，只在存档点推行（暮色抓包 §三/§五；2026-12-08）。
	{Name: "clone_challenge_success_rec", Sub: 0},
	{Name: "clone_success_level_rec", Sub: 0},
	// job_rec 生活职业同为后补（2026-12-09）：官服登录样本里没有学过生活职业的号，
	// 位置无据——按尾项追加（0x14 挂载帧已不发，行推次序对客户端无语义）。
	{Name: "job_rec", Sub: 0},
	// SecondWearWuJiRec 武技第二栏穿戴记录（官方 196）同为后补（2026-12-09）：官服
	// 登录样本里没有穿过武技的号，位置无据——按尾项追加（行推次序对客户端无语义）。
	{Name: "SecondWearWuJiRec", Sub: 0},
}
