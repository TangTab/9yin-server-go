package fssoloworld

// C2S 自定义消息（GameVisual:CustomSend，0x1E/0x27 TVarList 或 0x0A
// 活动信封携带）接收链——fork 客户端本地不落盘，键位/快捷栏/个性配置
// 全靠「上传 → 落 roleState → 回推确认」闭环收敛。规则移植参考端
// cmd/protocol-probe custom_config.go/shortcut_records.go/custom_c2s.go：
//
//	107 个性配置整串上传（上传零应答——官服口径；ClientReady 之前的
//	    登录期转储不落库，下发走进场段 705：entergen.CustomizingFrame）；
//	195 键位方案上传 [195, scheme, str]（scheme 0=当前/1=方案一/2=方案二，
//	    同款首传闸）；
//	99 操作模式 [99, mode]（0=3D WASD/1=2.5D 点击）；
//	3 走/跑切换（会话级镜像，极性待真机定版，只记日志）；
//	199 内功栏绑定串 [199, "v;×25;"]（25 格=form_main_shortcut
//	    G_NG_GRID_COUNT）；
//	200/201 快捷栏设置/删除（按可见栏位索引；应答走整表重建方言：
//	    倒序 0x12 清空 + 0x11 整表重放——增量「旧行 DEL+尾行 ADD」在
//	    本客户端上行号口径会漂，真机实证拖出不移除/图标重叠）；
//	240 原生打坐切换 [240, 1 进/0·2 出]（LogicState=102 + dazuo_old 动作帧，
//	    每秒回复结算；sitcross.go）；
//	292 Z 拔刀 / 收刀（零参）：翻 LogicState 0↔2，单属性帧应答（warning.go）；
//	291 切攻击模式 [291, 1 和平|2 江湖]（落档；本人 0x10、旁观者 0x2D、克隆人跟着切；pkmode.go）；
//	293 攻击保护 [293, 项, 勾]（落档；本人 0x10 IsProtect*，不广播；pkmode.go）；
//	305 返回选择角色 [305, 1 预检|0 确认]（预检不应答；确认＝角色离场＋0x04
//	    角色清单，连接不断；selectreturn.go）；
//	972 单机引导步骤 [972, 4|5]（新手副本黑幕窗点选：初出茅庐／再战江湖，
//	    guide.go）；
//	950 新手帮助步骤完成 [950, 0, "<下一步>"]（回写 HelpStepID，guide.go）；
//	943 兵录修改 [943, sub, item_id, "<兵器名>", num]（子消息 0 扩充上限，
//	    binglu.go）；
//	924 对时请求 [924, 客户端毫秒] → m294（客户端每秒一条；MessageDelay 的服务器时间
//	    只靠它对表，游戏时钟每秒取它算年月日时分）。
//
// 帧下发与内存态优先于持久化：写 roleState 后尽力 sendRoleSave
//（store 0x04），失败仅告警不断会话。

import (
	"strconv"
	"strings"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// C2S 自定义消息号（shortcut_game.lua/customizing_manager 直读口径）。
const (
	clientCustomSaveCustomizing int32 = 107
	clientCustomSetOperateMode  int32 = 99
	clientCustomChangeMoveType  int32 = 3
	clientCustomNeiGongBind     int32 = 199
	clientCustomKeybindUpload   int32 = 195
	clientCustomSetShortcut     int32 = 200
	clientCustomRemoveShortcut  int32 = 201
	clientCustomSitCross        int32 = 240
	clientCustomMsgDelay        int32 = 924 // 对时请求（CLIENT_CUSTOMMSG_MSG_DELAY）
	clientCustomMoveItem        int32 = 30
	clientCustomUseItem         int32 = 31
	clientCustomDeleteItem      int32 = 34
	clientCustomArrangeItem     int32 = 36 // 整理背包 [36, 页视图号, begin, end]（itemarrange.go）
	clientCustomSingleStep      int32 = 972
	clientCustomHelpStep        int32 = 950
	clientCustomUseNeiGong      int32 = 215
	clientCustomTersure         int32 = 688
	clientCustomItemExchange    int32 = 111
	clientCustomNewRide         int32 = 266 // 新坐骑（激活/勾选/宝箱/上马，mount.go）
	clientCustomRideSkill       int32 = 961 // 骑术技能（坐骑快捷栏，mount.go）
	clientCustomCheckedSelect   int32 = 305 // 返回选择角色 [305, 1 预检|0 确认]（selectreturn.go）
)

// 梳妆阁（attire.go / attirecollect.go / attirecopy.go）：保存形象 / 显示档位 / 右键图纸
// 收藏 / 拓印。
const (
	clientCustomAttireEquipBlend  int32 = 692
	clientCustomShowEquipType     int32 = 61
	clientCustomBeginCollectEquip int32 = 685
	clientCustomAttireEquipCopy   int32 = 689
)

// 风物志 / 身份装（card.go / fashion.go）：卡牌穿脱、保存形象、卡牌技能；时装穿脱、激活。
const (
	clientCustomCard        int32 = 180
	clientCustomFashion     int32 = 19
	clientCustomCardSkill   int32 = 2  // 180 子令：施放风物志技能
	clientCustomCardSave    int32 = 11 // 180 子令：保存形象
	clientCustomFashionWear int32 = 1  // 19 子令：穿戴
	clientCustomFashionOff  int32 = 2  // 19 子令：卸下
	clientCustomFashionUse  int32 = 3  // 19 子令：激活（购买位；全解锁免费）
)

// customizingConfigLimit / keybindValueLimit 引擎侧串宽上限（Java
// handleKeybindUpload 校验同口径）。
const (
	customizingConfigLimit = 65535
	keybindValueLimit      = 4096
)

// neiGongBindSlotCount 内功栏绑定串固定格数（get_svr_ng_bind 按拆段数
// 校验，不是 26 段就整串回落全零）。串形 = 25 个 "v;" + 尾分号。
const neiGongBindSlotCount = 25

// clientCustom op0x1E 自定义消息入口（frame 含 opcode 字节）。
// 解析失败静默忽略（畸形流量不断会话）；无 roleState 的会话（未进场/
// 旧档回退）拒收编辑但保留日志。
func (s *Server) clientCustom(pl *Player, frame []byte) bool {
	message, err := entergen.ParseCustomMessage(frame)
	if err != nil {
		s.trace("custom message parse failed client=%d: %v", pl.Conn1, err)
		return true
	}
	s.dispatchCustom(pl, message)
	return true
}

// clientActivity op0x0A 活动信封入口：67B 位移包先走位置收编（NPC AOI
// 视口对账 + roleState.Position 写回）；21B 头 + TVarList 形态才消费，
// 其余活动流量原样放行（返回 false 交默认分支簿记）。
func (s *Server) clientActivity(pl *Player, frame []byte) bool {
	// 退到选角后的连接（selectreturn.go）：角色已离场，活动消息一概不受理（官服离场簇
	// 开始后这条连接上的对时 / 位移都没有应答）。闸设在入口——67B 位移包不走下面的
	// dispatchCustom，在途的起跳 / 腾空上报会落到新的选角对象上，空中态 / 朝向镜像与
	// 视口位置被带进重选后的会话。
	if pl.atSelect {
		opcode, length := byte(0), 0
		if len(frame) > 0 {
			opcode, length = frame[0], len(frame)
		}
		s.trace("activity ignored at role select client=%d opcode=0x%02X len=%d", pl.Conn1, opcode, length)
		return true
	}
	// NPC 物化就绪屏障：ClientReady 后首条上行活动消息（含 67B 位移包）
	// =stage_main lua 已在跑，触发挂账的物化（幂等）。
	s.npcMaterializeOnActivity(pl)
	if x, y, z, orient, ok := parseMotionPosition(frame); ok {
		pos := [4]float64{float64(x), float64(y), float64(z), float64(orient)}
		rooted := s.playerRooted(pl) // 定身 / 击晕 / 击倒中：行走上报不收编（control.go）
		if !rooted {
			s.absorbPlayerPosition(pl, pos)
		}
		// 67B 位移包＝停步 / 原地转向上报（state 4）：看得到我的人收一条停止记录（presence.go）；
		// 别的态不转（腾空各态官服另有记录方言）。位移镜像照记（档位判落地 / 走动中；心跳与 m15
		// 同样不改空中态与走动中）；本人回显只对 m15 上报发（技能包里没有 67B 包，无样本）。被定
		// 在原地时位置没收编，朝向镜像也不跟着报文走——不然放开了会朝着一个没走过的方向。
		switch state := motionPacketState(frame); state {
		case moveStateStop:
			if rooted {
				pl.move.noteMoveState(moveStateStop, false) // 只记停步：位置没收编，朝向不跟着报文走
			} else {
				s.notePlayerStop(pl, pos)
			}
			s.relayPlayerStop(pl, pos)
		case moveStateTakeoff, moveStateAir, moveStateMove, moveStateIdle:
			s.notePlayerMotion(pl, state)
		}
		s.itemReadInterruptOnMotion(pl) // 读条中途走动 / 腾空：打断（itemuse.go；被定在原地时只记了停步，不会触发）
		// 绑票：携带被绑者走到买家身边自动成交（offlineabduct.go）。
		s.offlineAbductSaleCheck(pl)
		return true
	}
	message, ok, err := entergen.ParseActivityCustomMessage(frame)
	if err != nil || !ok {
		return true
	}
	s.dispatchCustom(pl, message)
	return true
}

// dispatchCustom 首值消息号分发（Type!=int 的畸形首值忽略）。
func (s *Server) dispatchCustom(pl *Player, message entergen.CustomInbound) {
	if len(message.Values) == 0 || message.Values[0].Type != 2 {
		return
	}
	id := message.Values[0].Int32
	if pl.atSelect {
		// 退到选角后的连接（selectreturn.go）：角色已离场。op0x0A 路径在 clientActivity
		// 入口已经拦过，这里管的是 op0x1E（自定义配置上传之类）与直接调进来的。
		s.trace("custom %d ignored at role select client=%d", id, pl.Conn1)
		return
	}
	switch id {
	case clientCustomMsgDelay:
		// 对时不要 roleState：官服离场（选角）前每条必答，缺了客户端的游戏时钟停在 0。
		s.handleMsgDelay(pl, message)
	case clientCustomSaveCustomizing:
		s.handleCustomizingUpload(pl, message)
	case clientCustomKeybindUpload:
		s.handleKeybindUpload(pl, message)
	case clientCustomSetOperateMode:
		s.handleOperateMode(pl, message)
	case clientCustomNeiGongBind:
		s.handleNeiGongBind(pl, message)
	case clientCustomSetShortcut:
		s.handleShortcutSet(pl, message)
	case clientCustomRemoveShortcut:
		s.handleShortcutRemove(pl, message)
	case clientCustomChangeMoveType:
		s.handleMoveType(pl, message)
	case clientCustomSitCross:
		s.handleSitcross(pl, message)
	case clientCustomMoveItem:
		// msg30 移动物品/穿脱：装备 ↔ 背包互移 + op10 身体模型单推
		//（equip.go，官服穿/脱真机方言）。
		if s.requireRoleState(pl, id) {
			s.handleMoveItem(pl, message)
		}
	case clientCustomUseItem:
		// msg31 使用道具：读条流 → 效果（武学书学习/钱袋）→ 扣件
		//（itemuse.go，官服抓包逐帧方言）。
		if s.requireRoleState(pl, id) {
			s.handleUseItem(pl, message)
		}
	case clientCustomDeleteItem:
		// msg34 丢弃/删除道具：校验 → 扣件帧（itemdrop.go，2433 线
		// handleDeleteItemCustom 同源）。
		if s.requireRoleState(pl, id) {
			s.handleDeleteItem(pl, message)
		}
	case clientCustomArrangeItem:
		// msg36 整理背包：页内并堆 + 压紧，0x2B 行交换落位（itemarrange.go，
		// 官服 资料\队伍.pcapng 逐帧方言）。
		if s.requireRoleState(pl, id) {
			s.handleArrangeItem(pl, message)
		}
	case clientCustomPickupDropItem:
		// msg380 怪物掉落箱单格拾取（全部拾取由客户端倒序发 m380，loot.go）。
		if s.requireRoleState(pl, id) {
			s.handlePickupDropItem(pl, message)
		}
	case clientCustomCloseDropBox:
		// msg382 手动关闭怪物掉落箱（loot.go）。
		s.handleCloseDropBox(pl)
	case clientCustomTersure:
		// msg688 异宝火浣台（CLIENT_CUSTOMMSG_TERSURE）：重制/洗炼/锁定/精炼/
		// 技能洗炼/套路指定/副套路（treasure.go）。
		if s.requireRoleState(pl, id) {
			s.handleTersureCustom(pl, message)
		}
	case clientCustomBeginQiangHua:
		// msg861 装备开光（CLIENT_CUSTOMMSG_BEGIN_QIANGHUA，form_enhance →
		// form_enhance_reduce）：[861, view, index, jobid, itemreduce]（equipbuild.go）。
		if s.requireRoleState(pl, id) {
			s.handleBuildCustom(pl, message)
		}
	case clientCustomItemExchange:
		// msg111 火浣台兑换窗（form_huohuan_duihuan → custom_item_exchange）：
		// item_exchange.ini 比例扣件发件（treasureentry.go）。
		if s.requireRoleState(pl, id) {
			s.handleItemExchange(pl, message)
		}
	case clientCustomAttireEquipBlend:
		// msg692 梳妆阁保存形象（form_attire_save → custom_attire_equip_blend）：
		// 图纸绑实例 + 重推行 / 外观 + 377 文案（attire.go）。
		if s.requireRoleState(pl, id) {
			s.handleAttireEquipBlend(pl, message)
		}
	case clientCustomShowEquipType:
		// msg61 显示档位 门派装 / 时装 / 江湖装（form_rp_arm → custom_showequip_type）：
		// 落档 + 外观 0x10（attire.go）。
		if s.requireRoleState(pl, id) {
			s.handleShowEquipType(pl, message)
		}
	case clientCustomBeginCollectEquip:
		// msg685 右键换装图纸收藏进梳妆阁（form_bag_func do_equipblend_collect →
		// custom_equipblend_collect）：校验图纸 + 扣件 + 记账 + 提示（attirecollect.go）。
		if s.requireRoleState(pl, id) {
			s.handleAttireCollectBlueprint(pl, message)
		}
	case clientCustomAttireEquipCopy:
		// msg689 梳妆阁拓印（form_attire_copy → custom_attire_equip_copy_msg）：装备外观
		// 印成图纸道具，扣官银 / 拓印凭证（attirecopy.go）。
		if s.requireRoleState(pl, id) {
			s.handleAttireEquipCopy(pl, message)
		}
	case clientCustomCard:
		// msg180 风物志卡牌（form_card_* → custom_card）：穿 / 脱 / 保存形象 /
		// 卡牌技能施放（card.go）。
		if s.requireRoleState(pl, id) {
			s.handleCard(pl, message)
		}
	case clientCustomFashion:
		// msg19 时装 / 身份装（form_new_rp_arm → custom_fashion_suit）：穿戴 /
		// 右键卸下 / 激活（fashion.go）。
		if s.requireRoleState(pl, id) {
			s.handleFashionSuit(pl, message)
		}
	case clientCustomMovementUpload:
		s.handleMovementUpload(pl, message)
	case clientCustomQingGongAction:
		// msg216 大轻功链动作开始 / 结束上报（qinggonglink.go）。
		if s.requireRoleState(pl, id) {
			s.handleQingGongAction(pl, message)
		}
	case clientCustomQingGongOp:
		// msg217 大轻功激活 / 关闭 / 遗忘 / 空中冲刺（qinggong.go / qinggonglink.go）。
		if s.requireRoleState(pl, id) {
			s.handleQingGongOp(pl, message)
		}
	case clientCustomYufengCharge:
		// msg249 御风蓄力完成（yufeng.go）。
		if s.requireRoleState(pl, id) {
			s.handleYufengCharge(pl)
		}
	case clientCustomRemoveBuff:
		// msg1021 移除 buff（御风结束 / 滑翔补删；yufeng.go）。
		if s.requireRoleState(pl, id) {
			s.handleRemoveBuffCustom(pl, message)
		}
	case clientCustomNewRide:
		// msg266 新坐骑：1 确认激活 / 2 勾选 / 3 宝箱 / 4 上马（mount.go）。
		if s.requireRoleState(pl, id) {
			s.handleNewRide(pl, message)
		}
	case clientCustomRideSkill:
		// msg961 骑术技能 [961, 技能名]（mount.go）。
		if s.requireRoleState(pl, id) {
			s.handleRideSkillUse(pl, message)
		}
	case clientCustomSetPKMode:
		// msg291 切攻击模式 [291, 1 和平|2 江湖]：落档 + 本人 0x10 + 旁观者 0x2D、
		// 克隆人跟着切（pkmode.go）。
		if s.requireRoleState(pl, id) {
			s.handleSetPKMode(pl, message)
		}
	case clientCustomSetPKProtect:
		// msg293 攻击保护 [293, 项, 勾]：落档 + 本人 0x10 IsProtect*（pkmode.go）。
		if s.requireRoleState(pl, id) {
			s.handleSetPKProtect(pl, message)
		}
	case clientCustomCheckedSelect:
		// msg305 返回选择角色 [305, 1 预检|0 确认]（selectreturn.go）：预检不应答
		// （官服口径，客户端等满 10 秒自行确认）；确认＝角色离场 + 0x04 角色清单。
		s.handleCheckedSelectRole(pl, message)
	case clientCustomUseSkill:
		// msg211 技能施放：受理/超距/冷却/MP 闸门与帧簇（skill.go）。
		s.handleSkillCast(pl, message)
	case clientCustomItemSkill:
		// msg270 技能道具施放（任务技能）：与 m211 同一条受理链（skill.go）。
		s.handleItemSkillCast(pl, message)
	case clientCustomRushApproach:
		// msg220 冲锋接近上报：位置收编 + 进带授予 c61（skillrush.go）。
		s.handleRushApproach(pl, message)
	case clientCustomDashLanding:
		// msg212 冲锋到位申报：落地释放簇（skillrush.go）。
		s.handleDashLanding(pl, message)
	case clientCustomZhaoshiEnd:
		// msg914 招式位移结束位置回报：位置收编 + 0x21 成对停帧（skillflash.go）。
		s.handleZhaoshiEnd(pl, message)
	case clientCustomTaskMsg:
		s.handleTaskMsg(pl, message)
	case clientCustomAskOpenDaily:
		// msg819 退出时问离线江湖（offline.go）：当场应答 111——不应答的话
		// 客户端白等 2 秒才走兜底确认框（真机线路 28/75 会话实证）。
		s.handleAskOpenDaily(pl)
	case clientCustomGetOfflinePrize:
		// msg824 领离线奖励 [prizeID]（offlineprize.go）。
		if s.requireRoleState(pl, id) {
			s.handleOfflinePrize(pl, message)
		}
	case clientCustomOfflineDailyPrize:
		// msg818 领当日奖励（offlineprize.go）。
		if s.requireRoleState(pl, id) {
			s.handleOfflineDailyPrize(pl)
		}
	case clientCustomOfflineInteract:
		// msg816 打赏 [目标名, 档, 名义]（offlinefee.go）→ 117 回礼窗。
		if s.requireRoleState(pl, id) {
			s.handleOfflineInteract(pl, message)
		}
	case clientCustomOfflineFeePrize:
		// msg817 兑现打赏回礼（offlinefee.go）。
		if s.requireRoleState(pl, id) {
			s.handleOfflineFeePrize(pl)
		}
	case clientCustomStartOfflineTrustee:
		// msg811 设离线修炼 [小时, 每小时费用]（offlinetrustee.go）。
		if s.requireRoleState(pl, id) {
			s.handleStartTrustee(pl, message)
		}
	case clientCustomEndOfflineTrustee:
		// msg812 撤销未起算的离线修炼（offlinetrustee.go）。
		if s.requireRoleState(pl, id) {
			s.handleEndTrustee(pl)
		}
	case clientCustomOfflineSetFree:
		// msg821 赎身 [类型, 目标名]（offlineabduct.go）。
		if s.requireRoleState(pl, id) {
			s.handleOfflineSetFree(pl, message)
		}
	case clientCustomGiveupAbduct:
		// msg822 放弃绑架（offlineabduct.go）。
		if s.requireRoleState(pl, id) {
			s.handleGiveupAbduct(pl)
		}
	case clientCustomBeforeEndMovie, clientCustomEndMovie, clientCustomAgreeMovie:
		// 影像消息（m805 将结束/m806 结束/m807 同意播放）：接取影像是一场
		// 客户端剧情副本，m806 结束上报触发收尾簇（taskmovie.go）。
		s.handleMovieMsg(pl, message, id)
	case clientCustomSingleStep:
		// m972 单机引导步骤：黑幕窗点选 [4] 初出茅庐 / [5] 再战江湖（guide.go）。
		s.handleGuideChoice(pl, message)
	case clientCustomHelpStep:
		// m950 新手帮助步骤完成：回写 HelpStepID（guide.go）。
		s.handleHelpStep(pl, message)
	case clientCustomPostRead:
		s.handleReadLetter(pl, message)
	case clientCustomPostGetAppendix:
		s.handleGetAppendix(pl, message)
	case clientCustomSetTitle:
		// m295 佩戴/卸下称号（title.go；0=卸下，佩戴须已拥有）。
		s.handleSetTitleCustom(pl, message)
	case clientCustomActiveOrigin:
		// m700 激活身份（origin.go）。
		s.handleOriginActiveCustom(pl, message)
	case clientCustomSetShowOrigin:
		// m701 设置展示身份（origin.go）。
		s.handleOriginSetShowCustom(pl, message)
	case clientCustomGetOriginPrize:
		// m702 领取身份奖励（origin.go；物品→称号→声望，PrizeGranted 去重）。
		s.handleOriginGetPrizeCustom(pl, message)
	case clientCustomGetOrigin:
		// m705 领取身份（origin.go；不发奖，发奖只走 702）。
		s.handleOriginGetCustom(pl, message)
	case clientCustomRequireNotifyOrigin:
		// m706 [身份号] 请求通知可领取的身份／不带号＝打开身份界面（origin.go）。
		s.handleOriginRequireNotifyCustom(pl, message)
	case clientCustomGuideAddSchool:
		// m973 子命令 2＝离开门派确认窗的确认 [2, 方式] → 承接离开指引任务（school.go）。
		s.handleGuideAddSchool(pl, message)
	case clientCustomLuanDou:
		// m784 乱斗门：sub=10 开身份界面 → 回数字路由 640（origin.go）。
		s.handleLuanDouCustom(pl, message)
	case clientCustomPostOpenBox, clientCustomPostSelect, clientCustomPostCloseReadBox,
		clientCustomPostSelectSend, clientCustomPostCancel, clientCustomPostSend:
		// 邮件族零动作面：开箱/勾选/关窗/写信族（列表=data_binder 绑
		// 记录行；玩家发信 352 未实现）——trace 簿记。
		s.handlePostTrace(pl, id)
	case clientCustomShopBuy:
		// msg70 商店购买：货架序货位匹配 → 按币种验资扣款 → 叠堆/新行入包 →
		// 回帧（npcshop.go，fork shop_buy.go 复刻；带兑换号的货位不论币种只认
		// msg79，标价 ≤ 0 不白给）。
		if s.requireRoleState(pl, id) {
			s.handleShopBuy(pl, message)
		}
	case clientCustomShopSell:
		// msg71 商店出售：背包扣件 → 碎银入账（单价拿商店最低售价封顶）→ 回帧
		// （npcshop.go）。
		if s.requireRoleState(pl, id) {
			s.handleShopSell(pl, message)
		}
	case clientCustomRequestShopExchangeForm:
		// msg64 兑换窗：View61 兑换位 → S2C 557 配置串（npcexchange.go）。
		if s.requireRoleState(pl, id) {
			s.handleShopExchangeForm(pl, message)
		}
	case clientCustomRequestConditionShop:
		// msg69 兑换条件明细 → S2C 508 三元组（npcexchange.go）。
		if s.requireRoleState(pl, id) {
			s.handleShopConditionDetails(pl, message)
		}
	case clientCustomJiuYinzhiGetInfo:
		// msg770 九阴志信息查询：章节数 / 某一章 / 详情 / 当前阶段（jiuyinzhi.go）；
		// 人物面板那一路（子令 6）兼作小体格的 BodyScale 补推（bodysize.go）。
		if s.requireRoleState(pl, id) {
			s.handleJiuYinzhiQuery(pl, message)
		}
	case clientCustomExchangeFromShop:
		// msg79 兑换成交：核料 → 扣料 → 发货（npcexchange.go）。
		if s.requireRoleState(pl, id) {
			s.handleShopExchange(pl, message)
		}
	case clientCustomSelectTarget:
		// msg431 选中目标（点击 NPC/对象）：LastObject/AutoSelectObject
		// 双帧 + m25 选靶授权（2433 selection.go 定版）。
		s.handleNPCSelectTarget(pl, message)
	case clientCustomParryState:
		// msg54 手动格挡（含非战斗态）：三属性权威帧，不碰 LogicState
		//（parry.go；2026-11-24 官服抓包逐帧复核）。
		s.handleParryState(pl, message)
	case clientCustomChangeWarning:
		// m292 Z 拔刀 / 收刀（零参）：翻 LogicState 0↔2，单属性帧应答
		//（warning.go；官服「切换武器与招架」定版）。
		s.handleChangeWarning(pl, message)
	case clientCustomUseNeiGong:
		// msg215 运行内功切换：MaxSP 专帧 → 资源批 → 战斗面板 → m169
		// 新书 buff（neigonguse.go，2433 线定版）。
		s.handleUseNeiGong(pl, message)
	case clientCustomJingMaiCultivate:
		// msg150 经脉修炼：设 / 停修炼（子令 1）、刷新真气（子令 2）——
		// jingmai.go；子令 21–28 是武技面板——wuji.go。
		if s.requireRoleState(pl, id) {
			s.handleJingMaiCultivate(pl, message)
		}
	case clientCustomJingMaiActive:
		// msg161 经脉激活 / 取消激活（active_jingmai_rec 行）——jingmai.go。
		if s.requireRoleState(pl, id) {
			s.handleJingMaiActive(pl, message)
		}
	case clientCustomTonicUse:
		// msg160 服用珍宝：扣药引钱与道具 → 随机效果 → plug_record
		//（jingmai.go，官服抓包逐帧方言）。
		if s.requireRoleState(pl, id) {
			s.handleUseTonic(pl, message)
		}
	case clientCustomFaculty:
		// msg1006 修炼族：选书/普通内修/演武/选卡/重开脉冲 + 行级增量帧
		//（faculty.go，2433 线状态机定版）。
		s.handleFaculty(pl, message)
	case clientCustomLivepoint:
		// msg235 潜能赎回：询价/黄金赎回（faculty.go 历练层）。
		s.handleLivepoint(pl, message)
	case clientCustomModifyBinglu:
		// msg943 兵录修改：子消息 0 扩充上限（binglu.go；1 提灌加级 / 2 回收未接）。
		if s.requireRoleState(pl, id) {
			s.handleModifyBinglu(pl, message)
		}
	case clientCustomEntryClone:
		// msg112 副本入口选档（form_clone_talk → custom_entry_clone；NPC 对象
		// 是授权边界）——cloneentry.go。
		if s.requireRoleState(pl, id) {
			s.handleEntryClone(pl, message)
		}
	case clientCustomRandomClone:
		// msg84 副本列表进入 / 离开（form_clone_info → custom_random_clone
		// 子令 4/5）——cloneentry.go。
		if s.requireRoleState(pl, id) {
			s.handleRandomClone(pl, message)
		}
	case clientCustomResetSaveClone:
		// msg131 重置检查点（form_clone_guide → reset_save_clone）——
		// clonerecord.go。
		if s.requireRoleState(pl, id) {
			s.handleCloneReset(pl, message)
		}
	case clientCustomCaptainReset:
		// msg134 队长重置（单人一期无队长，未做）。
		s.trace("custom message unhandled client=%d id=134 (captain reset)", pl.Conn1)
	case clientCustomTeamTypeSet, clientCustomTeamCreate, clientCustomTeamLeave,
		clientCustomTeamSetPickQual, clientCustomTeamSetPickMode, clientCustomTeamDestroy,
		clientCustomTeamInvite, clientCustomTeamKickout:
		// msg309/310/312/314/315/444 组队六命令（team.go；资料\队伍.pcapng 定版）＋
		// msg445/311 邀请 / 踢出（只认江湖伙伴，companionteam.go）。
		s.handleTeamCommand(pl, id, message)
	case clientCustomTiguan, clientCustomTiguanRoll:
		// msg865 踢馆 [865,子令,…] / msg868 [868,1] 压轮盘（tiguan.go；参考服自推口径）。
		s.handleTiguanCommand(pl, id, message)
	case clientCustomGetCloneLeaveMsg:
		// msg140 form_clone_guide 打开刷新（GET_LEAVE_TIME_CLONE）——
		// clonerecord.go。
		if s.requireRoleState(pl, id) {
			s.handleCloneGuideRefresh(pl)
		}
	case clientCustomChat:
		// msg1 聊天（chat.go；参考服 chat_player.go）：同场景投 0x1A 说话帧。
		s.handleChat(pl, message)
	case clientCustomJob:
		// msg864 生活职业：子令 1 放弃 / 2 拜师 / 3 升级（lifejob.go；S2C 584
		// 确认窗之后的回执）。
		if s.requireRoleState(pl, id) {
			s.handleJobCustom(pl, message)
		}
	case clientCustomOpFishing:
		// msg851 右键钓鱼钮：拉线 / 放线期失误（lifefishing.go）。
		if s.requireRoleState(pl, id) {
			s.handleFishingOp(pl)
		}
	default:
		s.trace("custom message unhandled client=%d id=%d values=%d", pl.Conn1, id, len(message.Values))
	}
}

// requireRoleState 编辑类消息的前置：无 roleState（未进场/旧档 replay
// 会话）无法归属持久化，拒收。
func (s *Server) requireRoleState(pl *Player, id int32) bool {
	if pl.haveRoleState {
		return true
	}
	s.trace("reject custom %d before role state ready client=%d", id, pl.Conn1)
	return false
}

// pushKeybindScheme 键位域 0x10 单属性帧（198/199/200，串 = 值 + " "
// 尾空格——与 0x0D 档内嵌无尾空格形态不可混用）。
func (s *Server) pushKeybindScheme(pl *Player, scheme int32, value string) error {
	name := map[int32]string{0: "ShortcutKey", 1: "ShortcutKey1", 2: "ShortcutKey2"}[scheme]
	if name == "" {
		return strconv.ErrRange
	}
	frame, err := playerPropertyFrame(pl,
		entergen.NamedProperty(name, entergen.StringValue(value+" ")))
	if err != nil {
		return err
	}
	s.sendToClient(pl, frame)
	return nil
}

// pushNeiGongBind 0x10 属性 201（同键位域尾空格方言）。
func (s *Server) pushNeiGongBind(pl *Player, value string) error {
	frame, err := playerPropertyFrame(pl, entergen.NamedProperty("NeiGongBind", entergen.StringValue(value+" ")))
	if err != nil {
		return err
	}
	s.sendToClient(pl, frame)
	return nil
}

// pushOperateMode 0x10 属性 223（int32）。
func (s *Server) pushOperateMode(pl *Player, mode int32) error {
	frame, err := playerPropertyFrame(pl, entergen.NamedProperty("OperateMode", entergen.Int32Value(mode)))
	if err != nil {
		return err
	}
	s.sendToClient(pl, frame)
	return nil
}

// handleCustomizingUpload C2S 107 [107, string]：上传零应答（官服口径——
// 2026-11-24 抓包全程 107 零回应，存档只在下次进场的 705 里下发；回声
// 会触发 on_parser_customizing 控制对象重置链 → 震荡卡顿）。
//
// 落库闸按进场划分：客户端每次完整进场都在 0x09 之前转储 2–3 份 107
// （本地态 / 应用 705 过程中的中间态，含被 0x0D 键位方案顶掉
// operate_control_mode 之后的值——61 会话抓包实证，见
// docs/official/非战斗格挡开关与705个性配置字段表.md），不是玩家编辑。
// 有档时 ClientReady 之前的转储一律不落库（旧实现只挡首份，第 2/3 份
// 把存档冲回旧值 = 「重登丢配置」根因之一）；无档时照收作基线（官服
// 新号空档同义）。0x09 之后才是编辑提交，落库即生效于下次进场。
func (s *Server) handleCustomizingUpload(pl *Player, message entergen.CustomInbound) {
	if !s.requireRoleState(pl, clientCustomSaveCustomizing) {
		return
	}
	if len(message.Values) != 2 || message.Values[1].Type != 6 {
		s.trace("customizing expects (107, string), got %d values client=%d", len(message.Values), pl.Conn1)
		return
	}
	config := message.Values[1].Text
	if config == "" {
		return
	}
	if len(config) > customizingConfigLimit {
		s.trace("customizing config length %d exceeds %d client=%d", len(config), customizingConfigLimit, pl.Conn1)
		return
	}
	if !pl.entryReady && pl.roleState.Customizing != "" {
		s.trace("ignored login-time customizing dump (%d bytes; saved %d bytes) client=%d",
			len(config), len(pl.roleState.Customizing), pl.Conn1)
		return
	}
	// 客户端本地配置若被历史坏串污染（画面配置错位后它照常转储），上传
	// 里原样带着 U+FFFD——拒收，防坏值固化进存档后再回推。
	if !rolestate.ValidCustomizing(config) {
		s.trace("rejected poisoned customizing dump (%d bytes) client=%d", len(config), pl.Conn1)
		return
	}
	pl.roleState.Customizing = rolestate.BinaryString(config)
	s.sendRoleSave(pl)
	s.trace("saved customizing config %d bytes client=%d", len(config), pl.Conn1)
}

// printableKeybindValue 键位串限可打印 ASCII（0x20-0x7E）——真机引擎会
// 发 649B 形态串，自旧 [0-9,;]+ 白名单放宽（Java 同口径）。
func printableKeybindValue(value string) bool {
	for index := 0; index < len(value); index++ {
		if value[index] < 0x20 || value[index] > 0x7E {
			return false
		}
	}
	return true
}

// handleKeybindUpload C2S 195 [195, scheme, string]。首传闸同 107：
// 登录转储不覆盖存档（「重登丢改键」根因——真机日志实证转储 658B 把
// 已入库的编辑覆盖回默认）；非法 scheme/串静默拒（零帧）。
func (s *Server) handleKeybindUpload(pl *Player, message entergen.CustomInbound) {
	if !s.requireRoleState(pl, clientCustomKeybindUpload) {
		return
	}
	if len(message.Values) < 3 {
		s.trace("keybind expects (195, scheme, string), got %d values client=%d", len(message.Values), pl.Conn1)
		return
	}
	scheme, ok := message.Values[1].ExactInt32()
	bind := message.Values[2].Text
	if !ok || message.Values[2].Type != 6 {
		s.trace("keybind scheme/string mismatch client=%d", pl.Conn1)
		return
	}
	if scheme < 0 || scheme > 2 || bind == "" || len(bind) > keybindValueLimit || !printableKeybindValue(bind) {
		s.trace("ignore invalid keybind upload scheme=%d len=%d client=%d", scheme, len(bind), pl.Conn1)
		return
	}
	saved := map[int32]string{
		0: pl.roleState.Keybind, 1: pl.roleState.Keybind1, 2: pl.roleState.Keybind2,
	}[scheme]
	first := !pl.keybindSeen
	pl.keybindSeen = true
	if first && scheme == 0 && saved != "" {
		if err := s.pushKeybindScheme(pl, 0, saved); err != nil {
			s.trace("re-assert keybind failed client=%d: %v", pl.Conn1, err)
			return
		}
		s.trace("skipped login keybind dump (%d bytes), re-asserted saved %d bytes client=%d", len(bind), len(saved), pl.Conn1)
		return
	}
	if err := s.pushKeybindScheme(pl, scheme, bind); err != nil {
		s.trace("echo keybind failed client=%d: %v", pl.Conn1, err)
		return
	}
	switch scheme {
	case 0:
		pl.roleState.Keybind = bind
	case 1:
		pl.roleState.Keybind1 = bind
	case 2:
		pl.roleState.Keybind2 = bind
	}
	s.sendRoleSave(pl)
	s.trace("keybind scheme %d uploaded (%d bytes)%s client=%d", scheme, len(bind),
		map[bool]string{true: " (first)", false: ""}[first], pl.Conn1)
}

// handleOperateMode C2S 99 [99, mode]：回推 0x10 属性 223 同步客户端
// 属性缓存（跨服重连 lua 直接 QueryProp），再落库。非法值静默拒。
func (s *Server) handleOperateMode(pl *Player, message entergen.CustomInbound) {
	if !s.requireRoleState(pl, clientCustomSetOperateMode) {
		return
	}
	if len(message.Values) < 2 {
		s.trace("operate mode expects (99, mode), got %d values client=%d", len(message.Values), pl.Conn1)
		return
	}
	mode, ok := message.Values[1].ExactInt32()
	if !ok || (mode != 0 && mode != 1) {
		s.trace("ignore unknown operate mode client=%d", pl.Conn1)
		return
	}
	if err := s.pushOperateMode(pl, mode); err != nil {
		s.trace("send operate mode failed client=%d: %v", pl.Conn1, err)
		return
	}
	pl.roleState.OperateMode, pl.roleState.OperateModeSet = mode, true
	s.sendRoleSave(pl)
	s.trace("operate mode set %d (%s) client=%d", mode,
		map[bool]string{true: "2.5D click", false: "3D WASD"}[mode == 1], pl.Conn1)
}

// validNeiGongBind 校验内功栏绑定串：恰好 25 个值加尾分号（拆 26 段、
// 末段空），各值 0..99（绑定框 DataSource 序号，0=清除绑定）。不符
// 整串拒收（零帧），防脏串落库把客户端档位校验打回全零。
func validNeiGongBind(value string) bool {
	if !strings.HasSuffix(value, ";") {
		return false
	}
	fields := strings.Split(value, ";")
	if len(fields) != neiGongBindSlotCount+1 || fields[neiGongBindSlotCount] != "" {
		return false
	}
	for _, field := range fields[:neiGongBindSlotCount] {
		if field == "" || len(field) > 2 {
			return false
		}
		number, err := strconv.Atoi(field)
		if err != nil || number < 0 || number > 99 {
			return false
		}
	}
	return true
}

// handleNeiGongBind C2S 199 [199, string]：校验 → 回推 0x10 属性 201 →
// 落库。update_to_srv 靠与属性缓存比对决定是否再上传——不回推则两端
// 永不收敛（表象：内功栏绑定序号重登全零）。
func (s *Server) handleNeiGongBind(pl *Player, message entergen.CustomInbound) {
	if !s.requireRoleState(pl, clientCustomNeiGongBind) {
		return
	}
	if len(message.Values) != 2 || message.Values[1].Type != 6 {
		s.trace("neigong bind expects (199, string), got %d values client=%d", len(message.Values), pl.Conn1)
		return
	}
	value := message.Values[1].Text
	if !validNeiGongBind(value) {
		s.trace("ignore invalid neigong bind len=%d client=%d", len(value), pl.Conn1)
		return
	}
	if err := s.pushNeiGongBind(pl, value); err != nil {
		s.trace("echo neigong bind failed client=%d: %v", pl.Conn1, err)
		return
	}
	pl.roleState.NeiGongBind = value
	s.sendRoleSave(pl)
	bound := 0
	for _, field := range strings.Split(strings.TrimSuffix(value, ";"), ";") {
		if field != "0" {
			bound++
		}
	}
	s.trace("neigong bind uploaded (%d/%d slots bound) client=%d", bound, neiGongBindSlotCount, pl.Conn1)
}

// materializeShortcutBaseline 首次编辑时把基线标记为已编辑——此后内存表
// 是唯一事实源（删除即删除，不复活任何合成条目）。
func materializeShortcutBaseline(pl *Player) {
	pl.roleState.ShortcutsSet = true
}

// rebuildShortcutRecord 快捷栏编辑应答方言：先把 shortcut_rec 从尾行
// 到 0 倒序清空，再按内存序整表重建（倒序删行使行号重编号永不参与；
// 帧序构造见 entergen.ShortcutRebuildFrames）。
func (s *Server) rebuildShortcutRecord(pl *Player, oldRows int) error {
	id := pl.wireIdent()
	frames, err := entergen.ShortcutRebuildFrames(id.objectID, id.ownerID, oldRows, pl.roleState.Shortcuts)
	if err != nil {
		return err
	}
	for _, frame := range frames {
		s.sendToClient(pl, frame)
	}
	return nil
}

// handleShortcutSet C2S 200 [200, int index, string kind, string id]：
// 目标槽位为权威设置；变更后整表重建应答 + 落库。
func (s *Server) handleShortcutSet(pl *Player, message entergen.CustomInbound) {
	if !s.requireRoleState(pl, clientCustomSetShortcut) {
		return
	}
	if len(message.Values) != 4 ||
		message.Values[1].Type != 2 || message.Values[2].Type != 6 || message.Values[3].Type != 6 {
		s.trace("set shortcut expects (200, int, string, string), got %d values client=%d", len(message.Values), pl.Conn1)
		return
	}
	index := message.Values[1].Int32
	kind, id := message.Values[2].Text, message.Values[3].Text
	if index < 0 || index > 4096 {
		s.trace("shortcut index %d out of range client=%d", index, pl.Conn1)
		return
	}
	if kind == "" || id == "" || len(kind) > 64 || len(id) > 256 {
		s.trace("invalid shortcut kind/id lengths %d/%d client=%d", len(kind), len(id), pl.Conn1)
		return
	}
	materializeShortcutBaseline(pl)
	oldRows := len(pl.roleState.Shortcuts)
	replaced := false
	for i, row := range pl.roleState.Shortcuts {
		if row.Index != index {
			continue
		}
		if row.Kind == kind && row.ID == id {
			s.trace("shortcut unchanged index=%d client=%d", index, pl.Conn1)
			return
		}
		pl.roleState.Shortcuts[i] = rolestate.ShortcutRow{Index: index, Kind: kind, ID: id}
		replaced = true
		break
	}
	if !replaced {
		pl.roleState.Shortcuts = append(pl.roleState.Shortcuts, rolestate.ShortcutRow{Index: index, Kind: kind, ID: id})
	}
	if err := s.rebuildShortcutRecord(pl, oldRows); err != nil {
		s.trace("rebuild after set index %d failed client=%d: %v", index, pl.Conn1, err)
		return
	}
	s.sendRoleSave(pl)
	s.trace("shortcut set index=%d kind=%s id=%s replaced=%t client=%d", index, kind, id, replaced, pl.Conn1)
}

// handleShortcutRemove C2S 201 [201, int index]：shortcut_game.lua
// remove_shortcut 全部调用点传可见栏位索引（非记录行号）。删除即删除
// ——starter 条目被删也不复活（基线已物化）。
func (s *Server) handleShortcutRemove(pl *Player, message entergen.CustomInbound) {
	if !s.requireRoleState(pl, clientCustomRemoveShortcut) {
		return
	}
	if len(message.Values) != 2 || message.Values[1].Type != 2 {
		s.trace("remove shortcut expects (201, int), got %d values client=%d", len(message.Values), pl.Conn1)
		return
	}
	index := message.Values[1].Int32
	if index < 0 || index > 4096 {
		s.trace("shortcut index %d out of range client=%d", index, pl.Conn1)
		return
	}
	materializeShortcutBaseline(pl)
	oldRows := len(pl.roleState.Shortcuts)
	for i, row := range pl.roleState.Shortcuts {
		if row.Index != index {
			continue
		}
		pl.roleState.Shortcuts = append(pl.roleState.Shortcuts[:i], pl.roleState.Shortcuts[i+1:]...)
		if err := s.rebuildShortcutRecord(pl, oldRows); err != nil {
			s.trace("rebuild after remove index %d failed client=%d: %v", index, pl.Conn1, err)
			return
		}
		s.sendRoleSave(pl)
		s.trace("shortcut removed index=%d client=%d", index, pl.Conn1)
		return
	}
	s.trace("ignore missing shortcut index=%d client=%d", index, pl.Conn1)
}

// handleMoveType C2S 3 走/跑切换（fxgamelogic 切换键与点击移动都会发）：
// 客户端本地权威，服务端只记录（IsRun 回显曾疑似构成「切换→回显→
// 翻回」回路，2026-11-15 参考端 A/B 撤回）。
func (s *Server) handleMoveType(pl *Player, message entergen.CustomInbound) {
	if len(message.Values) < 2 {
		return
	}
	mode, ok := message.Values[1].ExactInt32()
	if !ok {
		return
	}
	s.trace("move type change -> %d client=%d (walk/run toggle; polarity pending)", mode, pl.Conn1)
}

// handleMsgDelay m924 对时请求 [924, 客户端毫秒] → m294 应答（entergen.TimeSyncReplyFrame）。
// 官服每条必答（30 毫秒内）；本服此前一条不应答，客户端 MessageDelay 的服务器时间一直是 0，
// 游戏时钟每秒算出「0 秒」就原样返回——界面的游戏时间卡在 00:00。
func (s *Server) handleMsgDelay(pl *Player, message entergen.CustomInbound) {
	var clientMs int64
	if len(message.Values) > 1 {
		switch message.Values[1].Type {
		case 2:
			clientMs = int64(message.Values[1].Int32)
		case 3:
			clientMs = message.Values[1].Int64
		}
	}
	frame, err := entergen.TimeSyncReplyFrame(clientMs, time.Now())
	if err != nil {
		s.trace("time sync reply failed client=%d: %v", pl.Conn1, err)
		return
	}
	s.sendToClient(pl, frame)
}
