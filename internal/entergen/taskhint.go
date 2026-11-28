package entergen

// taskhint.go 新手引导提示 m371 的帧编码（提示表与下发位次见
// fssoloworld/taskhint.go）。
//
//	S2C m371 [帮助类型]            官服完整引导-女 #2738
//	    1e 02 00 02 73 01 00 00 06 14 00 00 00 "voice_xushijia_help\0"
//	S2C m371 [帮助类型, 配置 ID]   #2367
//	    1e 03 00 02 73 01 00 00 06 0b 00 00 00 "wuxue_help\0"
//	    06 13 00 00 00 "tbook_CS_jh_cqgf03\0"

import "fmt"

// serverCustomNewPlayerGuide 新手引导提示（客户端 handler 表两套同号：
// on_new_player_guid；372 是它的江湖变体 on_jianghu_guide）。
const serverCustomNewPlayerGuide int32 = 371

// TaskHintFrame m371 [帮助类型[, 配置 ID]]：configID 空＝无参。帮助类型是
// 客户端 ini\new_helper\player_helper.ini 的节名，配置 ID 是帮助窗定位控件
// 用的物品／武学 ID。
func TaskHintFrame(helper, configID string) ([]byte, error) {
	if helper == "" {
		return nil, fmt.Errorf("task hint: empty helper")
	}
	values := make([]CustomValue, 0, 2)
	values = append(values, CustomString(helper))
	if configID != "" {
		values = append(values, CustomString(configID))
	}
	return CustomMessageFrame(serverCustomNewPlayerGuide, values...)
}

// serverCustomJingmaiMsg 经脉／无籍消息（客户端 handler 表两套同号：
// custom_jingmai_msg；官服完整引导-女 #5187..#5203、#9897 起）。
const serverCustomJingmaiMsg int32 = 435

// jingmaiSubNewHelper custom_jingmai_msg 的 MSG_SERVER_NEW_HELPER（客户端常量
// = 9）：对当前帮助窗调 next_helper_form——推进一格，末格之后再推进即关窗；
// 没有帮助窗时什么都不做。
const jingmaiSubNewHelper int32 = 9

// TaskHelperNextFrame 帮助窗推进 m435 [9]：
//
//	S2C m435 [9]
//	    1e 02 00 02 b3 01 00 00 02 09 00 00 00
//
// 帮助窗只由客户端动作推进（点假按钮、右键格子、开功能窗…）；招式书
// （ItemType 23）右键走预览窗分支，开完窗直接返回、不推进，书用掉后
// 「右键点击行囊中的技能书学习」的箭头就一直留着（客户端 trace.log：
// bag log:021 之后玩家又对空格子右键——bag log:000）。官服在这一步不发本
// 帧，靠下一条 m371 把它顶掉；本服在提示指向的物品被使用时发它关窗。
func TaskHelperNextFrame() ([]byte, error) {
	return CustomMessageFrame(serverCustomJingmaiMsg, CustomInt(jingmaiSubNewHelper))
}

// serverCustomPlayAnimationForm 教学动画窗（客户端 handler 表两套同号：
// on_open_play_animation_form → form_life\form_job_animation）。
const serverCustomPlayAnimationForm int32 = 344

// TaskBorninfoFrame 引导屏幕横幅 m1 [2, 文案键]：键是客户端 systeminfo.idres 的
// Borninfo_<任务>_<步骤><序> 行（infosort 归 3/6 区，文案自带黄字）。官服在
// 引导链任务接取簇里发 _11 行（完整引导-女 #2848）：
//
//	S2C m1 [2, "Borninfo_1341_11"]
//	    1e 03 00 02 01 00 00 00 02 02 00 00 00 06 11 00 00 00 "Borninfo_1341_11\0"
func TaskBorninfoFrame(key string) ([]byte, error) {
	return CustomMessageFrame(1, CustomInt(2), CustomString(key))
}

// TaskPlayAnimationFrame 教学动画窗 m344 [动画, 自动停止秒数]：动画空串时
// 客户端放窗体自带的第一个动画（官服 1347 步骤 561 #2737 = ["", 5]）。
func TaskPlayAnimationFrame(animation string, autoStop int32) ([]byte, error) {
	return CustomMessageFrame(serverCustomPlayAnimationForm, CustomString(animation), CustomInt(autoStop))
}

// TaskPlaySkillAnimationFrame 教学动画窗 m344 [动画, "skill"]：放指定招式的
// 演示动画（官服 1343 接取簇 #5603 = ["normal_anqi_attack", "skill"]）。
func TaskPlaySkillAnimationFrame(animation string) ([]byte, error) {
	return CustomMessageFrame(serverCustomPlayAnimationForm, CustomString(animation), CustomString("skill"))
}
