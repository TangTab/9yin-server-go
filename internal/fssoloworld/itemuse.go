package fssoloworld

// itemuse.go C2S msg31 使用道具受理链（官服抓包逐帧定版：资料\初始账号
// 登陆-完整引导-女.pcapng 8032 线 14 次 m31，tools/pcapitem 解码）。
//
// 上行（0x0A 活动信封）：[31, view, slot, count]，恰 4 值；view 是线缆
// 视图号（2 道具/121 装备/123 材料/125 任务）。count＝连续使用的件数：客户端批量
// 使用时输入次数，**只发这一条**、后面的件不自动补发（2026-12-06 本服线路抓取
// logs\capture 127-0-0-1-52930：count＝48 / 5 / 3 各一条，之后没有补发的 m31）——
// 连用由服务端驱动，替玩家逐件「再右键一次」（itemusebatch.go）。官服抓包里 count
// 全是 1，连用的帧序没有官服样本，按单件受理逐件重复是本服口径。
//
// 受理帧序（官服 #1~#4/#7/#9/#10 逐帧）：
//
//	m25[PrepareTime,"flow_prepare","useitem_flow"]   读条流（时长/动作取自
//	    item_func_static[FuncPack]；书类 118=1500ms life_ss_01）
//	0x10 视图对象(view, slot): LockStatus=1          使用中的行上锁
//	0x10 玩家: State="stand" → State=<PrepareAction>
//	… PrepareTime …
//	m26                                             流结束（官服多数样本带）
//	0x10 玩家: State="" ；0x10 视图对象: LockStatus=0
//	效果帧（按模板行数据分派）
//	0x19(view, slot)                                 扣 1 件；行有余量再推 0x18
//
// 拒绝方言：读条进行中/出招锁定中/冷却中/不可使用 → 零应答（官服 659.368
// 走动中连点无任何下行）；打坐中 → m1[2,"9402"]（「正在打坐，不能执行该
// 操作。」，sitcross.go 态机）；移动中 / 空中使用带读条的物品 → 零应答
//（瞬时物品与不读条的专属方言分支不受限；御风道具 2026-12-17 起同受此限）；
// 读条中途走动 / 腾空 → 打断：只补收尾三帧（m26 → State="" → 行解锁），效果不落。
//
// 读条：m25 的时长就是功能包的 PrepareTime，0＝瞬时、不读条（官服
// 初始账号登陆-任务-入门 +1241.207：1w修为丹 m31 → 紧跟 m1[1,"1012",10000]，
// 没有 m25）。礼包（BoxItem，功能包 103）500ms interact041，开出来的修为丹
// （功能包 101）不读条。
//
// 落定时机：瞬时使用在受理时同步落定（学会/入账/扣件/冷却行），效果帧即发；带读条的
// **读完才落定**——受理时只发 m25 / 行锁 / State，效果 / 使用绑定 / 冷却 / 扣件全在
// 读条结束段（finishItemUse，投回事件循环跑）。所以读条中途走动 / 腾空打断
//（interruptItemUse）时整次作废、无物可回滚（2026-12-17 用户裁决「打断」）。效果面
// 预检不通过则不读条、不扣件——无「白吃」。
//
// 效果面（internal/itemdata 取值面）：
//
//	武学书   LearnSkillPack → item_learn_skill_static.TragetID → 招式
//	         （SkillNormal/SkillLock）：未学 → View40 追加行 + MaxLevel（书的生效
//	         上限：页 SkillMaxLevel / 概率表，夹到目录满层；声明不了才发满层）
//	         + CanUse + m141[技能,"Skill"] + m1[2,"9491",技能] + note_wuxue_rec
//	         行 + m98[860]（九阴志来历，wuxuenote.go；技能目录里有 <技能>_hide 的
//	         随之学会，skillhide.go）；已学 → 页 /
//	         篇抬修炼上限（行级增量 MaxLevel；官服新学给 3＝tbook 表值 1=3）。
//	         顺序＝SkillContainer 门槛 / 页序 / 篇序（itembook.go、bookorder.go）。
//	内功书   同一学习包的目标落在内功目录（neigong.ini QName）：未学 → 建书
//	         （View43 追加行 → m141[内功,"NeiGong"] → m1）；已学 → 抬修炼
//	         上限（行级增量）。门槛与帧序见 itembook.go。
//	         目标全已学 / 已至上限、都不是招式或内功（轻功/阵法…）→ 拒。
//	钱袋     script=CapitalItem 且 CapitalType=1（碎银）：CapitalValue 入账
//	         + 碎银帧；其余币种未建模 → 拒。
//	礼盒     Box 族（BoxItem 的 DropID / CompensateItem 的 ref）：按
//	         internal/itembox 配置开包发物（箱内容对照 → 权重包 → 缺包兜底
//	         阶梯），整单容量预检；见 itembox.go。
//	穴位道具 script=XueWeiItem（灵枢遗策·<穴名> / 穴位-<穴名>N）：扣修为 CostFac
//	         → 打通穴位（View44 追加行 + 武技点）或升融汇重（[View44,行]
//	         RonghuiLevel）→ m1；见 itemxuewei.go。
//	风物志卡牌 script=CardItem：收进收集集（CardRec 位图重建）→ 扣件。官方文案
//	         desc_card_item_normal「右击可以使用，获得对应风物志」；card.go。
//	名俊卡   PointItem（CardType 0/2/3）/ VipItem（VipAddDays）：江湖名俊续期 N 天
//	         （vip_info_rec 改格 → VipStatus 属性位）；vip.go。
//	buff 物品 行上带 AddBufferList / BufferID / Bufferid 的消耗品（菜肴 / 药丸 / 酒…）：
//	         挂对应 buff（itembuff.go）；带读条的在读条结束才挂。显式 buff 列是
//	         叠加面：别的效果面已成立（礼盒开包）时并进那份计划（mergeItemBuffs）。
//	其余     回血药等只带 UseSkillPack 的药品（技能的事件效果包不在客户端树里）、带
//	         LuaScript 的官服物品脚本（脚本本体缺失）等效果面未接 → 拒 + trace。

import (
	"slices"
	"strings"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/eventbus"
	"github.com/lizhanyin/9yin-server-go/internal/itembox"
	"github.com/lizhanyin/9yin-server-go/internal/itemdata"
	"github.com/lizhanyin/9yin-server-go/internal/jingmai"
	"github.com/lizhanyin/9yin-server-go/internal/qinggong"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
	"github.com/lizhanyin/9yin-server-go/internal/skilldata"
)

const (
	// useItemFlowName / prepareFlowName 官服读条流名与流类型（m25 第二、三值）。
	prepareFlowName = "flow_prepare"
	useItemFlowName = "useitem_flow"
	// tipsLearnedSkill 系统提示文案键：「你学会了{@0:某项技能}！」（参数是
	// 技能 ConfigID，客户端按名取技能显示名）。
	tipsLearnedSkill = "9491"
	// tipsSitting 系统提示文案键：「正在打坐，不能执行该操作。」。
	tipsSitting = "9402"
	// capitalTypeSilver 碎银币种（roleState.Money；0/2 未建模）。
	capitalTypeSilver = 1
	// scriptCapitalItem 钱袋逻辑类（CapitalType/CapitalValue 入账）。
	scriptCapitalItem = "CapitalItem"
	// scriptXueWeiItem 穴位道具逻辑类（XueweiID/CostFac/ModifyType/ModifyLevel；
	// itemxuewei.go）。
	scriptXueWeiItem = "XueWeiItem"
)

// skillRaise 已学招式的一次抬修炼上限（msg31 学书预检产物）。
type skillRaise struct {
	index    int // 在 roleState.Skills 里的 0 基下标
	configID string
	cap      int // 本次落定的修炼上限
}

// itemUseFlow 进行中的一次使用读条（连接生命周期，不落库）。
type itemUseFlow struct {
	configID string
	view     int32 // 客户端上报的线缆视图号（回帧原样用）
	slot     int32
	// done 读条收尾三帧：m26 → State="" → 行解锁。读条正常结束排在效果段之前；读条被打断
	//（移动中 / 腾空，interruptItemUse）只发这三帧。
	done [][]byte
	// hintSeq 受理时发过帮助窗推进帧（m435 [9]）的话，当时的提示序号；0＝没发。
	// 读条结束提示序号没变（没有别的提示顶过帮助窗）才再推进一格。
	hintSeq uint64
	// atFinish 读条结束段：读条物品的全部落定都在这里（读完才落定）——受理时只发 m25 / 行锁 /
	// State，效果 / 使用绑定 / 冷却 / 扣件 / 学会事件全挪到读条结束，在 finishItemUse 里跑
	//（投回事件循环；nil＝瞬时使用、受理时已落定）。脚本物品见 itemuselua.go
	// luaItemUseAtFinish，其余效果面见 itemUseAtFinish。读条被打断时这一段不跑：整次作废，
	// 无物可回滚。
	atFinish func() [][]byte
	// chain 连续使用（C2S 31 的 count > 1；itemusebatch.go）：这一件之后还要连用几件、
	// 受理时行的 Seq 与件数。读条结束这一件扣了件就接着用下一件（finishItemUse）。
	chain useChain
	// itemBox 礼盒两段式开出来的掉落箱（itemboxopen.go）：读条结束把开箱帧发出去
	// 的同时挂到玩家身上；nil＝这次使用不是开箱。
	itemBox *npcLootBox
}

// itemUsePlan 一次使用的效果预检产物。
type itemUsePlan struct {
	learn      []rolestate.StarterSkill // 学会的招式（View40 追加行）
	skillTicks []skillRaise             // 已学招式抬修炼上限（页 / 篇；View40 行级增量）
	books      []bookLearn              // 生效的内功书目标（View43 追加行 / 抬上限）
	qinggong   []qingGongLearn          // 习得的轻功（类别落 QingGongRec 行；实例落 View46 行、上限按书）
	qgTicks    []skillRaise             // 已学轻功实例抬修炼上限（页书；View46 行级增量；index＝已学实例下标）
	bagExpand  int                      // 扩容包落的背包页（锚点行；0=无）
	capital    int64                    // 入账碎银（钱袋）
	grants     []itembox.Grant          // 开包直接落账的行（特殊行；Box 族礼盒 / 补偿包，itembox.go）
	boxRows    []itembox.Grant          // 两段式开箱的道具行（出到掉落箱视图、逐格拾取；itemboxopen.go）
	deny       string                   // 门槛不过时的文案键（官服 m1[1, Desc]；空＝零应答）
	denyArgs   []entergen.CustomValue   // deny 文案键后面的参数（带穴位名 / 重数的提示）
	skipUse    bool                     // 落锚失败：效果没落定，整次使用作废（不读条、不扣件）
	// lua 物品脚本路径（itemuselua.go）：Go 没有效果面的物品按功能包 LuaScript 跑
	// on_use；luaConsumed＝脚本自己扣了件，宿主不再扣。
	lua         string
	luaConsumed bool
	// xueWei 穴位道具的预检结果（开穴 / 升融汇重 / 修为消耗；itemxuewei.go）。
	xueWei *jingmai.XueWeiItemUse
	// cardCollect 风物志卡牌道具激活的卡号（0＝不是；card.go）。
	cardCollect int32
	// vip 名俊卡 / VIP 道具加的名俊天数（vip.go）。
	vip vipUse
	// buffs 物品行显式 buff 列要挂的 buff（itembuff.go）。
	buffs []itemBuff
	// body 体型药（小体格）的预检结果（bodysize.go）。
	body *bodyItemUse
}

// handleUseItem C2S 31 [31, view, slot, count]：一次右键的受理（useItemOnce）；count > 1
// 是连续使用，第 1 件办完接着用后面的（itemusebatch.go useItemChain）。
func (s *Server) handleUseItem(pl *Player, message entergen.CustomInbound) {
	// 一批（count > 1）办完统一存一次档，不是每件存一次（itemusebatch.go）。
	s.withHeldRoleSave(pl, func() {
		var chain useChain
		s.useItemOnce(pl, message, &chain)
		if chain.done && !chain.readBar {
			s.useItemChain(pl, chain) // 瞬时的：同一拍里逐件接着办；带读条的等 finishItemUse
		}
	})
}

// useItemOnce 一次右键的受理：gate（读条进行中 / 出招 / 打坐 / 冷却 / 移动中或空中带读条）→
// 专属分支 → 效果预检 → 受理。链 chain 记连续使用要用的几样（受理成立填 accepted，这一件
// 办成填 done）；nil＝不关心。
func (s *Server) useItemOnce(pl *Player, message entergen.CustomInbound, chain *useChain) {
	if len(message.Values) != 4 {
		s.trace("item use: 畸形 values=%d client=%d", len(message.Values), pl.Conn1)
		return
	}
	view, okView := message.Values[1].ExactInt32()
	slot, okSlot := message.Values[2].ExactInt32()
	count, okCount := message.Values[3].ExactInt32()
	if !okView || !okSlot || !okCount || slot < 1 || slot > 90 || count < 1 {
		s.trace("item use: 越界 view=%d slot=%d count=%d client=%d", view, slot, count, pl.Conn1)
		return
	}
	page := bagViewIDOfWire(view)
	if page == 0 {
		s.trace("item use: 未知背包页 view=%d client=%d", view, pl.Conn1)
		return
	}
	// 读条进行中：静默（官服连点零应答）。
	pl.itemUseMu.Lock()
	busy := pl.itemUse != nil
	pl.itemUseMu.Unlock()
	if busy {
		s.trace("item use: 读条进行中忽略 view=%d slot=%d client=%d", view, slot, pl.Conn1)
		return
	}
	// 受控中封道具（击晕 / 击倒……）：静默（control.go）。
	if s.itemControlled(pl) {
		s.trace("item use: 受控中忽略 view=%d slot=%d client=%d", view, slot, pl.Conn1)
		return
	}
	st := &pl.roleState
	index := bagRowIndex(st, page, int(slot))
	if index < 0 {
		s.trace("item use: 无行 view=%d slot=%d client=%d", view, slot, pl.Conn1)
		return
	}
	item := st.BagItems[index]
	// count（连续使用的件数）按行余量夹。专属分支（绑架迷药 / 新式坐骑 / 御风）各有各的
	// 受理，只认 1 件（chain.accepted 不置位，不连用）。
	uses := int(count)
	if uses > item.Amount {
		uses = item.Amount
	}
	// 绑架迷药（offitem_miyao01..10，ItemType 91）：选靶离线化身专用分支
	//（offlineabduct.go；不读条不进功能包面）。出招 / 打坐闸门与主链同款。
	if tier := miyaoTier(item.ConfigID); tier > 0 {
		pl.combat.mu.Lock()
		casting := pl.combat.curSkill != "" || pl.combat.locked
		pl.combat.mu.Unlock()
		if casting || pl.sitting() {
			return
		}
		s.handleAbductItemUse(pl, index, view, slot, tier)
		return
	}
	def, ok := s.itemCatalogOf().Definition(item.ConfigID)
	if !ok {
		s.trace("item use: %s 无模板行（物品目录为设计态 ini 回退或未知物品）client=%d", item.ConfigID, pl.Conn1)
		return
	}
	// 出招/锁定中：静默。
	pl.combat.mu.Lock()
	casting := pl.combat.curSkill != "" || pl.combat.locked
	pl.combat.mu.Unlock()
	if casting {
		s.trace("item use: %s 出招进行中忽略 client=%d", item.ConfigID, pl.Conn1)
		return
	}
	// 打坐中：m1[2,"9402"]，坐姿不动。
	if pl.sitting() {
		b := newFrameBuilder(pl)
		b.custom(1, entergen.CustomInt(2), entergen.CustomString(tipsSitting))
		s.sendFrames(pl, b.frames)
		s.trace("item use: %s 打坐中拒绝 client=%d", item.ConfigID, pl.Conn1)
		return
	}
	// 换装图纸（新背包右键没有收藏确认那一步，直接走通用使用；旧背包走 C2S 685）：图纸
	// 没有功能包，在「无功能包不受理」之前分流——按收藏受理，不读条，count 件一起收
	//（attirecollect.go）。
	if attireCollectible(s.attireCatalogOf(), st.Sex, item.ConfigID) {
		s.attireCollectCommit(pl, index, view, slot, uses)
		return
	}
	funcPack, hasPack := def.FuncPack()
	// 新式坐骑道具（mount.go）无功能包也受理：右击只回 m240 弹确认窗，不读条
	// 不扣件——官服 438.060 / 444.929 两次右击都只此一帧，且不受 20 秒冷却闸
	//（冷却在确认激活那步才起）。
	if mountItemOf(def) != nil {
		s.handleMountItemUse(pl, index, view, slot, def)
		return
	}
	// 扩容包（script=Bag）无功能包也受理：右击使用是 desc 官方口径
	//（「右击或者拖入空闲扩展格中使用」），瞬时生效不读条。VIP 道具（script=VipItem，
	// VipAddDays）同样没有功能包：右键瞬时续名俊天数（vip.go）。
	expand := s.bagPackBoostOf(def) > 0
	vipDays := vipItemDays(def)
	if !hasPack && !expand && vipDays <= 0 {
		s.trace("item use: %s 不可使用（无功能包）client=%d", item.ConfigID, pl.Conn1)
		return
	}
	// 冷却闸：行携 CoolDownCategory/CoolDownTime 且冷却表该类别有未过期行
	// → 静默（技能链同款）。
	nowMS := filetimeMS(combatNow())
	category, coolDownMS := def.Int("CoolDownCategory"), def.Int("CoolDownTime")
	pl.combat.mu.Lock()
	cooling := category > 0 && coolDownMS > 0 && cooldownLive(pl.combat.cooldowns, uint32(category), nowMS)
	pl.combat.mu.Unlock()
	if cooling {
		s.trace("item use: %s 冷却中忽略 client=%d", item.ConfigID, pl.Conn1)
		return
	}
	// 移动中 / 空中不能使用带读条的物品（m25 进度条起跑前拦下，效果 / 扣件 / 冷却都不落）。
	// 官服 初始账号登陆-完整引导-女 659.368：地面走上报 1.3s 后右键 [2,7,1] 零应答，1.2s 后
	// 又是一条走上报。走动中 / 空中态取位移镜像（moveecho.go playerInMotion）。瞬时物品（功能包
	// 无 PrepareTime）与不读条的专属方言分支（坐骑确认窗 / 扩容包 / VIP）不受限。
	// 御风道具同受此限：它的道具使用也是 2s 读条（yufeng.go；读条动作 interact035 是站姿，
	// 之后靠移动蓄力）——此前按「空中激活正是御风的用法」豁免，那是推定、没有官服样本；
	// 2026-12-17 用户口径「移动和在空中不能使用任何需要走进度的物品」。静默零应答，与出招 /
	// 冷却闸同方言。排在骑乘下马之前：被拦下的使用不下马。
	if (hasPack && funcPack.PrepareTimeMS > 0 || yufengItemOf(def) != nil) && s.playerInMotion(pl) {
		s.trace("item use: %s 移动中 / 空中忽略 client=%d", item.ConfigID, pl.Conn1)
		return
	}
	// 骑乘中使用道具：先发下马帧组再走受理（官服 716.764 m31 → 716.802 下马
	// 组 → m25 读条，同拍产出；mount.go）。
	if s.playerRiding(pl) {
		s.rideForceDismount(pl, "使用道具")
	}
	// 御风道具分流（yufeng.go）：六道前置检查与读条 / 蓄力 / 冷却帧都是专属
	// 方言，不走通用效果面。
	if yufengItemOf(def) != nil {
		s.handleYufengItem(pl, index, view, slot, def)
		return
	}
	// 效果预检：不成立不读条不扣件。
	plan, ok := s.planItemUse(pl, item, def)
	if !ok {
		if plan.deny != "" {
			// 门槛不过（官服建号-05-轻功2.pcapng +219.266：没学 qinggong_4 时用
			// book_qinggong_5）：单帧 m1[1, "desc_condition_6422"]，不读条不扣件。
			s.sendFrames(pl, s.itemUseDenyFrames(pl, &plan))
		}
		s.trace("item use: %s（script=%s FuncPack=%d 类=%s）效果面未接或无可生效目标 client=%d",
			item.ConfigID, def.Script(), funcPack.ID, classPath(def.Script()), pl.Conn1)
		return
	}

	// ---- 受理 ----
	// 瞬时使用（功能包无 PrepareTime）：效果 / 使用绑定 / 冷却 / 扣件同步落定，效果帧即发。
	// 带读条：**读完才落定**——受理时只发 m25 / 行锁 / State，以上全部挪到读条结束段
	//（flow.atFinish，finishItemUse 里跑；2026-12-17 用户裁决「读条中途走动要打断」）。这样读条
	// 中途走动 / 腾空打断（interruptItemUse）时整次作废、无物可回滚。脚本物品见 itemuselua.go
	// luaItemUseAtFinish，其余效果面见 itemUseAtFinish。
	if len(plan.boxRows) > 0 {
		chain = nil // 礼盒两段式开箱只认 1 件：箱子在拾空 / 关箱才扣，连不上下一件（itemboxopen.go）
	}
	if chain != nil {
		*chain = useChain{seq: item.Seq, remain: uses - 1, amount: item.Amount, accepted: true}
	}
	tail := newFrameBuilder(pl)
	readBar := hasPack && funcPack.PrepareTimeMS > 0
	deferred := s.luaItemUseAtFinish(pl, item, &plan, readBar, category, coolDownMS, nowMS)
	var flow *itemUseFlow
	var boxOpen *npcLootBox
	if deferred == nil && readBar {
		deferred = s.itemUseAtFinish(pl, item, def, &plan, view, category, coolDownMS, nowMS,
			func(box *npcLootBox) { flow.itemBox = box })
	}
	if deferred == nil {
		s.applyItemUse(pl, item, def, &plan, tail)
		if plan.skipUse {
			return // 落锚失败已回滚：什么都不发、不扣件
		}
		// 礼盒两段式：道具行出成掉落箱，开箱帧（行 OpenBox=1 → 建视图 80 → 行）接在特殊行
		// 之后；箱子在拾空 / 关箱才扣（itemboxopen.go）。
		if len(plan.boxRows) > 0 {
			boxOpen = s.newItemBoxSession(pl, item, view, plan.boxRows)
			tail.frames = append(tail.frames, s.itemBoxOpenFrames(boxOpen)...)
		}
		// 使用绑定（逻辑包 BindType=3，itembind.go）：效果落定即绑。余量行的扣件帧自带
		// BindStatus=1；行同步帧补在扣件帧之前（脚本自扣过件的余量行是在置位前发出的，
		// 靠这张帧把客户端行刷到 1）——客户端 form_itembind_use 点「确定」后不再问。
		tail.frames = append(tail.frames, s.bindUseCommitted(pl, index, view, slot)...)
		if category > 0 && coolDownMS > 0 {
			tail.frames = append(tail.frames, s.startItemCooldown(pl, category, coolDownMS, nowMS)...)
		}
		if !plan.luaConsumed && boxOpen == nil { // 物品脚本自己扣了件的不再扣（itemuselua.go）；开箱的扣在拾空 / 关箱
			tail.frames = append(tail.frames, s.consumeItemFrame(pl, index, view, slot)...)
		}
		if kind, id, ok := plan.learnedWuXue(); ok {
			// 学会一本武学书：发事件（顿悟等奖励挂在触发器上，trigger.go）。帧排在扣件之后
			// ——官服顿悟帧在扣件 0x19 之后（建号-05-轻功 +114.663）。
			tail.frames = append(tail.frames, s.collectFrames(pl, func() {
				s.firePlayerEvent(pl, eventOnLearnWuXue, eventbus.VarList{kind, id})
			})...)
		}
		s.sendRoleSave(pl)
	}
	if chain != nil {
		chain.done = true // 这一件办成了：效果落定（读条的在读条结束落定）、会扣件
	}
	prepareMS := 0
	if hasPack {
		prepareMS = funcPack.PrepareTimeMS
	}
	s.trace("item use: %s（%s）读条 %dms 学会 %d 件/招式抬上限 %d 行/内功 %d 本/轻功 %d 项/轻功抬上限 %d 行/入账 %d/开包 %d 件/穴位 %v/风物志卡 %d/名俊 %d 天/buff %d 个/连用申报 %d client=%d", item.ConfigID, def.Str("Name"),
		prepareMS, len(plan.learn), len(plan.skillTicks), len(plan.books), len(plan.qinggong), len(plan.qgTicks), plan.capital, len(plan.grants)+len(plan.boxRows), xueWeiSummary(plan.xueWei),
		plan.cardCollect, plan.vip.days, len(plan.buffs), count, pl.Conn1)

	// 帮助窗正指向这件物品（玩家照着「右键点击…」的提示用了它）：推进一格
	// 关窗。现行客户端技能书右键走预览窗分支，开完窗不推进，书用掉后箭头
	// 一直留着（官服靠下一条 m371 顶掉；taskhint.go）。
	var advance []byte
	var flowHintSeq uint64
	if seq, ok := s.takeItemHint(pl, item.ConfigID); ok {
		if frame, err := entergen.TaskHelperNextFrame(); err != nil {
			s.trace("item use: 帮助窗推进帧编码失败: %v", err)
		} else {
			advance, flowHintSeq = frame, seq
			s.trace("npc task hint: %s 照提示使用，推进帮助窗 client=%d", item.ConfigID, pl.Conn1)
		}
	}

	if !hasPack || funcPack.PrepareTimeMS <= 0 {
		// 瞬时使用（功能包无 PrepareTime）：无读条流，效果帧即发。推进帧排在
		// 最前——要先于同批的学会提示起跑，才推进的是旧帮助窗。
		if advance != nil {
			tail.frames = append([][]byte{advance}, tail.frames...)
		}
		if boxOpen != nil {
			s.attachItemBox(pl, boxOpen) // 箱先挂上，客户端的 m380 到时已经在
		}
		s.sendFrames(pl, tail.frames)
		s.taskUseItemProgress(pl, item.ConfigID) // 用物步记进度：排在这一件的效果 / 扣件帧之后（taskobjective.go）
		return
	}
	b := newFrameBuilder(pl)
	b.custom(25, entergen.CustomInt(int32(funcPack.PrepareTimeMS)),
		entergen.CustomString(prepareFlowName), entergen.CustomString(useItemFlowName))
	lock, err := useItemLockFrame(view, slot, 1)
	if err != nil {
		// 读条起不来＝这次使用不办：效果都还没落定（读完才落定），什么都不用回滚。
		s.trace("item use: 锁帧编码失败: %v", err)
		return
	}
	b.frames = append(b.frames, lock)
	b.prop("State", entergen.StringValue("stand"))
	if funcPack.PrepareAction != "" {
		b.prop("State", entergen.StringValue(funcPack.PrepareAction))
	}
	if advance != nil {
		b.frames = append(b.frames, advance)
	}
	s.sendFrames(pl, b.frames)

	flow = &itemUseFlow{configID: item.ConfigID, view: view, slot: slot, hintSeq: flowHintSeq, atFinish: deferred, itemBox: boxOpen}
	if chain != nil {
		// 带读条：后面的件等这一条读条结束再接（finishItemUse）。
		chain.readBar = true
		flow.chain = *chain
	}
	// 读条收尾三帧（官服读条结束帧序的开头）：m26 → State="" → 行解锁；效果 → 冷却 → 扣件
	// 由读条结束段（flow.atFinish）接在这三帧之后。打断时只发这三帧。
	done := newFrameBuilder(pl)
	done.custom(26)
	done.prop("State", entergen.StringValue(""))
	unlock, err := useItemLockFrame(view, slot, 0)
	if err == nil {
		done.frames = append(done.frames, unlock)
	}
	flow.done = done.frames
	pl.itemUseMu.Lock()
	pl.itemUse = flow
	pl.itemUseMu.Unlock()
	// 定时器协程上不碰玩家状态（读条结束段落效果、脚本物品的 on_use 更要回事件循环跑）：投回
	// 事件循环（serialize.go；事件循环没在跑时就地执行）。
	s.afterReal(time.Duration(funcPack.PrepareTimeMS)*time.Millisecond, func() {
		s.onEventLoop(func() { s.finishItemUse(pl, flow) })
	})
}

// itemUseAtFinish 读条物品的读条结束段（脚本物品之外的全部效果面）：读完才落定。按 Seq 重定位
// 行（读条期间行下标可能变了：任务奖励入包、GM 发物都会挪行），行已不在＝作废（不落效果、
// 不起冷却、不扣件）。帧序同官服效果段：效果 → 礼盒开箱帧 → 行绑定同步 → 冷却 → 扣件 →
// 学会武学的事件帧（官服顿悟帧在扣件 0x19 之后，建号-05-轻功 +114.663）。
//
// 修为 / 真气面是直发帧（sendFacultyState / jingMaiAccrue）：收进这一批，排在读条收尾帧
// （m26 → 清态 → 解锁）之后。带读条的 buff 物品在这里才挂：酒 10 秒饮态＋酒劲 45 秒，受理即挂
// 会白掉读条那一段时长（itembuff.go）。礼盒两段式：箱子是拾空 / 关箱才扣，特殊行 / buff 列在
// 这里才落账，和开箱帧同一拍（itemboxopen.go）；开出来的箱经 setItemBox 交给 finishItemUse
// 在发帧前挂到玩家身上。
func (s *Server) itemUseAtFinish(pl *Player, item rolestate.BagItem, def *itemdata.Definition, plan *itemUsePlan,
	view int32, category, coolDownMS int, nowMS int64, setItemBox func(*npcLootBox)) func() [][]byte {
	coolDown := category > 0 && coolDownMS > 0
	return func() [][]byte {
		cur := bagRowBySeq(&pl.roleState, item.Seq)
		if cur < 0 {
			s.trace("item use: %s 读条结束时行（seq=%d）已不在背包，本次使用作废 client=%d",
				item.ConfigID, item.Seq, pl.Conn1)
			return nil
		}
		row := pl.roleState.BagItems[cur]
		if !s.boxGrantsStillFit(pl, plan.grants) {
			// 带读条的箱：受理时整单容量预检过了，读条期间背包可能被别的东西占满——落定前按此刻的
			// 背包再过一遍，放不下＝作废（不部分发放、不扣箱；itembox.go 的容量纪律）。
			s.trace("item use: %s 读条结束时背包放不下开出物，本次使用作废（不扣箱）client=%d",
				item.ConfigID, pl.Conn1)
			return nil
		}
		b := newFrameBuilder(pl)
		frames := s.collectFrames(pl, func() { s.applyItemUse(pl, row, def, plan, b) })
		if plan.skipUse {
			s.trace("item use: %s 读条结束时效果没落定，本次使用作废（不扣件）client=%d", item.ConfigID, pl.Conn1)
			return nil
		}
		frames = append(frames, b.frames...)
		var box *npcLootBox
		if len(plan.boxRows) > 0 {
			box = s.newItemBoxSession(pl, row, view, plan.boxRows)
			frames = append(frames, s.itemBoxOpenFrames(box)...)
			setItemBox(box)
		}
		frames = append(frames, s.bindUseCommittedBySeq(pl, item.Seq)...)
		if coolDown {
			frames = append(frames, s.startItemCooldown(pl, category, coolDownMS, nowMS)...)
		}
		if !plan.luaConsumed && box == nil { // 开箱的扣在拾空 / 关箱
			frames = append(frames, s.consumeItemBySeq(pl, item.Seq)...)
		}
		if kind, id, ok := plan.learnedWuXue(); ok {
			frames = append(frames, s.collectFrames(pl, func() {
				s.firePlayerEvent(pl, eventOnLearnWuXue, eventbus.VarList{kind, id})
			})...)
		}
		s.sendRoleSave(pl)
		return frames
	}
}

// boxGrantsStillFit 带读条的箱落定前的容量复核（boxGrantsFit 纯读，itembox.go）：受理时整单预检
// 过了，读条期间背包可能被别的东西占满。只看道具行——特殊行（名俊 / 修为 / 真气 / 碎银）不占
// 包位；两段式开箱的道具行出到掉落箱视图、拾取时逐格判容量，不在 plan.grants 里。
func (s *Server) boxGrantsStillFit(pl *Player, grants []itembox.Grant) bool {
	var items []itembox.Grant
	for _, grant := range grants {
		if grant.Kind == "" {
			items = append(items, grant)
		}
	}
	return len(items) == 0 || boxGrantsFit(&pl.roleState, s.itemCatalogOf(), items)
}

// interruptItemUse 使用读条被打断（读条中途走动 / 腾空，itemReadInterruptOnMotion）：清读条态、
// 只补发收尾三帧（m26 → State="" → 行解锁），读条结束段不跑——效果 / 使用绑定 / 冷却 / 扣件
// 都还没落定（读完才落定），整次作废、无物可回滚；连用的后几件随之不作，用物步不记进度。
// 官服没有读条被打断的样本（8032 线三份包 34 条读条中途都没有位移），收尾帧按正常结束同形。
// 流已被清掉 / 替换（定时器先到、测试直接驱动过）则空转。
func (s *Server) interruptItemUse(pl *Player, flow *itemUseFlow) {
	pl.itemUseMu.Lock()
	if pl.itemUse != flow {
		pl.itemUseMu.Unlock()
		return
	}
	pl.itemUse = nil
	pl.itemUseMu.Unlock()
	s.trace("item use: %s 读条被移动打断，本次使用作废 client=%d", flow.configID, pl.Conn1)
	if pl.State != PlOnline {
		return
	}
	s.sendFrames(pl, flow.done)
}

// itemReadInterruptOnMotion 位移镜像更新之后调（m15 上报与 67B 位移包两条入口）：人在走动 /
// 腾空，而读条进行中——通用的物品使用（useItemOnce）与御风（yufeng.go）各读各的条——打断。
// 停步 / 静止心跳 / 位置没被收编的上报（定身 / 切图在途 / 剧情在播）调到这里时镜像不在动，
// 什么都不做。
func (s *Server) itemReadInterruptOnMotion(pl *Player) {
	if !s.playerInMotion(pl) {
		return
	}
	pl.itemUseMu.Lock()
	flow := pl.itemUse
	pl.itemUseMu.Unlock()
	if flow != nil {
		s.interruptItemUse(pl, flow)
	}
	if pl.yufeng.reading {
		s.interruptYufengRead(pl)
	}
}

// itemUseDenyFrames 预检不过的提示帧：m1[1, 文案键]，denyArgs 接在文案键后面（穴位
// 道具的「X穴还未开通」带穴位名）。单件受理直接发；批量的第 2..N 件并进尾段，排在
// 前面几件的效果帧之后（itemusebatch.go）。
func (s *Server) itemUseDenyFrames(pl *Player, plan *itemUsePlan) [][]byte {
	b := newFrameBuilder(pl)
	b.custom(1, append([]entergen.CustomValue{entergen.CustomInt(1), entergen.CustomString(plan.deny)}, plan.denyArgs...)...)
	return b.frames
}

// finishItemUse 读条结束：清读条态，发收尾三帧 + 读条结束段（效果 / 使用绑定 / 冷却 / 扣件
// 在这一段落定）。流已被清掉 / 替换（被移动打断过、测试直接驱动过、或会话重入）则空转——
// 真实时钟的定时器晚到也无害。
func (s *Server) finishItemUse(pl *Player, flow *itemUseFlow) {
	pl.itemUseMu.Lock()
	if pl.itemUse != flow {
		pl.itemUseMu.Unlock()
		return
	}
	pl.itemUse = nil
	pl.itemUseMu.Unlock()
	if pl.State != PlOnline {
		return // 离线：帧经 entry 丢弃，读条结束段也不跑（读完才落定：什么都没落，无物可回滚）
	}
	frames := flow.done
	if flow.hintSeq != 0 && s.hintSeqOf(pl) == flow.hintSeq {
		// 读条期间没有别的提示顶过帮助窗：再推进一格，兜住「用的时候帮助窗
		// 还停在第一格」（第一格→第二格→关窗）。正常情况帮助窗已关，客户端
		// 什么都不做。排在尾段最前，先于同批的学会提示起跑。
		if frame, err := entergen.TaskHelperNextFrame(); err == nil {
			frames = append([][]byte{frame}, frames...)
		}
	}
	if flow.atFinish != nil {
		// 读条结束段：m26 → State="" → 行解锁 之后才跑（脚本物品的 on_use：效果 →
		// 冷却 → 扣件，itemuselua.go；带读条的 buff 物品：挂 buff → 冷却 → 扣件）。
		frames = append(frames, flow.atFinish()...)
	}
	if flow.itemBox != nil {
		// 礼盒两段式：箱先挂上（之前开着掉的箱先关、帧在前），开箱帧在 frames 的尾段里
		//（itemboxopen.go）。
		s.attachItemBox(pl, flow.itemBox)
	}
	s.sendFrames(pl, frames)
	s.taskUseItemProgress(pl, flow.configID) // 用物步记进度：读条收尾之后才记，读条断了的不记（taskobjective.go）
	// 连续使用：这一件扣了件、后面还有 → 紧接着用下一件（itemusebatch.go）。没扣件的
	// （读条期间复核不过 / on_use 没生效）就停，和玩家手动再点一次被拦下一样。
	if flow.chain.remain > 0 && s.luaItemAmount(pl, flow.chain.seq) < flow.chain.amount {
		s.withHeldRoleSave(pl, func() { s.useItemChain(pl, flow.chain) })
	}
}

// learnedWuXue 这次使用学会的武学（发 OnLearnWuXue 用）：kind 与官服 m141
// 第二值同名（Skill / NeiGong / QingGong），id＝学会的第一个；没学会 = 不发。
func (p *itemUsePlan) learnedWuXue() (kind, id string, ok bool) {
	switch {
	case len(p.learn) > 0:
		return "Skill", p.learn[0].ConfigID, true
	case len(p.books) > 0:
		return "NeiGong", p.books[0].configID, true
	case len(p.qinggong) > 0:
		return "QingGong", p.qinggong[0].configID, true
	}
	return "", "", false
}

// bagRowBySeq 背包里 Seq 为 seq 的行下标（没有 -1）。读条结束段按 Seq 重定位行用：
// 受理时记的下标不能用到读条结束（任务奖励入包、GM 发物都会挪行）。
func bagRowBySeq(st *rolestate.RoleState, seq int64) int {
	for i := range st.BagItems {
		if st.BagItems[i].Seq == seq {
			return i
		}
	}
	return -1
}

// planItemUse 效果预检：按逻辑类分派（itemclass.go）——类树在、族齐、script 已
// 登记时沿继承链取族上挂的预检（武学书 / 钱袋 / 扩容包），族上没挂＝效果面
// 未接；类树缺席、缺族或 script 未登记 → 整套按模板行数据形态判定。
func (s *Server) planItemUse(pl *Player, item rolestate.BagItem, def *itemdata.Definition) (itemUsePlan, bool) {
	// 体型药（小体格）先认：share/rule/body_item.ini 里有这一号的道具就走它的效果
	// 面（bodysize.go）；不是 / 做不了（skipUse）再往下分派。
	if plan, ok := s.planBodyItemUse(pl, def); ok || plan.skipUse {
		return plan, ok
	}
	reg := itemUseRegistry()
	s.traceItemUseMiss()
	if reg == nil || !reg.Tree().Has(def.Script()) {
		plan, ok := s.planItemUseByData(pl, def)
		if ok || plan.deny != "" {
			return plan, ok // 门槛不过：带着文案键拒收，不落到物品脚本
		}
		return s.planLuaItemUse(pl, item, def) // Go 没有效果面：看物品脚本（itemuselua.go）
	}
	planner, class, ok := reg.Resolve(def.Script())
	if !ok {
		return s.planBuffOrLua(pl, item, def)
	}
	plan, ok := planner(s, pl, def)
	if ok && plan.lua != "" {
		// 族预检把效果面让给了物品脚本（Box 族的条件开包：planBoxItems 见到
		// item/box/<箱号> 脚本就只报脚本键）。
		return s.planLuaItemUse(pl, item, def)
	}
	if !ok {
		if plan.deny == "" && slices.Contains(itemUsePartialFaceClasses, class) {
			// 这几族的预检只管族里的一种物品（金券不是名俊卡、对不上卡号的卡牌道具）：
			// 预检不成立＝这一族没有别的 Go 效果面，接着看显式 buff 列与物品脚本——与
			// 没挂预检的族同一条路（挂预检之前这几类就走这条路）。门槛不过的保持拒收提示。
			return s.planBuffOrLua(pl, item, def)
		}
		return plan, false
	}
	s.mergeItemBuffs(pl, def, &plan) // 显式 buff 列是叠加面（礼盒开包另送 buff；itembuff.go）
	return plan, true
}

// planBuffOrLua 这一族没有别的 Go 效果面：先看物品行的显式 buff 列（Go 效果面优先，
// itembuff.go），再看物品脚本。buff 列的门槛不过时带着文案键拒收，不落到脚本。
func (s *Server) planBuffOrLua(pl *Player, item rolestate.BagItem, def *itemdata.Definition) (itemUsePlan, bool) {
	plan, ok := s.planBuffItems(pl, def)
	if ok || plan.deny != "" {
		return plan, ok
	}
	return s.planLuaItemUse(pl, item, def)
}

// planLearnSkill 武学书预检：学习包目标里挑出「招式且未学／已学可抬上限」者、
// 「内功且未学/可抬上限」者（内功门槛与生效条件见 itembook.go）与「轻功类别且
// 未习得」者。招式的上限与顺序（SkillContainer 门槛 → 页序 / 篇序）走
// bookTargetCap；没有技能目录时无从解析，按不可生效跳过（内功/轻功目标不依赖
// 它）。轻功目标是类目号 qinggong_*（技能目录无此对象，客户端按自身
// QGDefine/QGSkill 解析：习得＝QingGongRec 记录行（官服建号-05-轻功.pcapng：学时
// 不发 View46 行），不进 View40）。
func (s *Server) planLearnSkill(pl *Player, def *itemdata.Definition, targets []string) (itemUsePlan, bool) {
	catalog := s.skillCatalog()
	neiGong := s.neiGongCatalogOf()
	var plan itemUsePlan
	for _, id := range targets {
		if _, isBook := neiGong.BookMetaOf(id); isBook {
			if learn, ok := s.planBookLearn(pl, def, id); ok {
				plan.books = append(plan.books, learn)
			}
			continue
		}
		if strings.HasPrefix(id, qingGongIDPrefix) {
			// 轻功类别书目标（book_qinggong_*）：落 QingGongRec 行，带 m98/m141["QingGong"]/
			// m1（applyQingGongLearn）。已习得跳过；否则先过门槛（Type 4 QingGongRec：须已
			// 学会某类别——条件号在学习包行上），不过记下文案键由受理处回 m1[1, Desc]。
			if qingGongKnown(&pl.roleState, id) {
				continue
			}
			if pass, desc := s.bookGateCheck(pl, def, id); !pass {
				if plan.deny == "" {
					plan.deny = desc
				}
				continue
			}
			plan.qinggong = append(plan.qinggong, qingGongLearn{configID: id})
			continue
		}
		if strings.HasPrefix(id, qingGongInstancePrefix) {
			// 轻功实例（book_QG_* → QG_*）：页书定修炼上限（skillmax.go planQingGongBook）。
			s.planQingGongBook(pl, def, id, &plan)
			continue
		}
		if catalog == nil {
			continue
		}
		skill, err := catalog.Definition(id, 1)
		if err != nil || skill.Script != skilldata.ScriptNormal && skill.Script != skilldata.ScriptLock {
			continue // 阵法等其余非招式目标：对应容器未接
		}
		known, current := -1, 0
		for i := range pl.roleState.Skills {
			if pl.roleState.Skills[i].ConfigID == id {
				known, current = i, pl.roleState.Skills[i].MaxLevel
				break
			}
		}
		// 可修炼满层＝wuxuelevelinfo 行数＋1（配置；没曲线节的取目录逐级行数）：书的上限
		// 夹到它。
		full := s.skillTrainMaxOf(id, skill.Levels)
		cap, deny, ok := s.bookTargetCap(pl, def, id, full, current)
		if !ok {
			if plan.deny == "" {
				plan.deny = deny
			}
			continue
		}
		if known >= 0 {
			// 已学：页 / 篇抬修炼上限（声明不了上限的书无生效目标）；已学的形态
			// 行（<招式>_hide* / _sky）抬到同一上限（skillhide.go）。
			if cap > 0 {
				plan.skillTicks = append(plan.skillTicks, skillRaise{index: known, configID: id, cap: cap})
				planVariantRaise(&pl.roleState, catalog, &plan, id, cap)
			}
			continue
		}
		if cap <= 0 {
			cap = full // 声明不了上限（无字段、概率表也没有）：可修炼满层
		}
		plan.learn = append(plan.learn, rolestate.StarterSkill{
			ConfigID:   skill.ID,
			StaticData: skill.StaticData,
			ItemType:   skill.ItemType,
			Level:      1,
			MaxLevel:   cap,
			PauseTime:  float64(skill.PauseTimeMS),
		})
		// 技能目录里有这一招形态行（<招式>_hide* / _sky）的随之学会（官服学书帧序，skillhide.go）。
		s.planVariantLearn(pl, catalog, &plan, id, cap)
	}
	return plan, len(plan.learn) > 0 || len(plan.skillTicks) > 0 || len(plan.books) > 0 || len(plan.qinggong) > 0 || len(plan.qgTicks) > 0
}

// qingGongIDPrefix 轻功类目号前缀（qinggong_1..17/26..29/qinggong_gaojie；
// 2433 starterQingGongIDs 同族）；qingGongInstancePrefix 轻功实例号前缀
// （QG_JH_06_001、QG_WD_005…——学技能表里 54 行的目标）。
const (
	qingGongIDPrefix       = "qinggong_"
	qingGongInstancePrefix = "QG_"
)

// qingGongHelperCategory 学会后要弹帮助窗的轻功类别 → 帮助类型（官服
// 建号-05-轻功2.pcapng +223.383：学会 qinggong_4 后 m371["qinggong_help"]；
// 客户端 ini/new_helper/player_helper.ini [qinggong_help]）。只有这一个样本。
var qingGongHelper = map[string]string{"qinggong_4": "qinggong_help"}

// qingGongKnown 轻功类别是否已习得（类别集=QingGongRec 种子+习得、
// 实例集=View46 行；两处都查——种子/习得可能只落一边）。
func qingGongKnown(st *rolestate.RoleState, id string) bool {
	for _, have := range st.QingGongCategories {
		if have == id {
			return true
		}
	}
	for _, have := range st.QingGongSkills {
		if have == id {
			return true
		}
	}
	return false
}

// applyItemUse 效果落账 + 效果帧（官服武学书帧序：View40 追加行 →
// MaxLevel → CanUse → m141 → m1）。引导链武学学完紧跟引导提示
// m98 860 → m371（官服 #2447..#2452；内功的 gong_help 在学会簇之前，
// taskhint.go）。
func (s *Server) applyItemUse(pl *Player, item rolestate.BagItem, def *itemdata.Definition, plan *itemUsePlan, b *frameBuilder) {
	st := &pl.roleState
	single := pl.haveRoleState && pl.roleState.GameStep == guideStepSingle
	if plan.lua != "" {
		// 物品脚本 on_use：效果帧收进本批、排在扣件帧之前（itemuselua.go）。
		s.applyLuaItemUse(pl, item, plan, b)
		return
	}
	if plan.body != nil {
		// 体型药：体型落定 → 装备对齐 → 体型帧（bodysize.go）；扣件由通用尾段办。
		s.applyBodyItemUse(pl, plan.body, b)
		return
	}
	for _, skill := range plan.learn {
		hint, before, hinted := npcTaskLearnedHint(skill.ConfigID, single)
		if hinted && before {
			if frame, err := hint.frame(); err == nil {
				b.frames = append(b.frames, frame)
			}
		}
		index := len(st.Skills)
		row, err := entergen.SkillRowFrame(pl.roleState, index, skill)
		if err != nil {
			s.trace("item use: 武学行帧编码失败 %s: %v", skill.ConfigID, err)
			continue
		}
		st.Skills = append(st.Skills, skill)
		b.frames = append(b.frames, row)
		// MaxLevel → CanUse（可用才发；官服新号抓包：没暗器时学会的五个暗器招式只有 MaxLevel
		// 帧，换上飞镖后才补 #5551 行 16 CanUse=1——skillrows.go）。
		b.frames = append(b.frames, s.learnedSkillRowFrames(pl, index, skill, skill.MaxLevel)...)
		// 这一行有招式加成（宝物每击 / 装备与 buff 的招式威力）时跟参数帧（skillparam.go）。
		b.frames = append(b.frames, s.learnedSkillParamFrames(pl, index)...)
		b.custom(141, entergen.CustomString(skill.ConfigID), entergen.CustomString("Skill"))
		b.custom(1, entergen.CustomInt(2), entergen.CustomString(tipsLearnedSkill), entergen.CustomString(skill.ConfigID))
		// 九阴志来历行 → m98 860（每次学会都有；wuxuenote.go）。
		s.noteWuxueLearned(pl, wuxueNoteSkill, skill.ConfigID, b)
		if hinted && !before {
			b.add(hint.frame())
			s.trace("npc task hint: 学会 %s 提示 %s（%s）client=%d", skill.ConfigID, hint.helper, hint.param, pl.Conn1)
		}
	}
	for _, raise := range plan.skillTicks {
		// 已学招式抬修炼上限（页 / 篇）：只推 MaxLevel 行级增量，层数不动，无学会通知。
		if raise.index >= len(st.Skills) || st.Skills[raise.index].ConfigID != raise.configID {
			continue
		}
		st.Skills[raise.index].MaxLevel = raise.cap
		if frame, err := skillMaxLevelFrame(raise.index+1, raise.cap); err != nil {
			s.trace("item use: 武学 %s 上限帧编码失败: %v", raise.configID, err)
			continue
		} else {
			b.frames = append(b.frames, frame)
		}
		s.trace("item use: 武学 %s 修炼上限 → %d client=%d", raise.configID, raise.cap, pl.Conn1)
	}
	if plan.capital > 0 {
		st.Money += plan.capital
		b.prop("CapitalType1", entergen.Int64Value(st.Money))
	}
	if len(plan.grants) > 0 {
		s.applyBoxGrants(pl, def.ID(), plan.grants, b)
	}
	for _, learn := range plan.books {
		s.applyBookLearn(pl, learn, b)
	}
	for _, raise := range plan.qgTicks {
		// 已学轻功实例抬修炼上限（页书）：只推 MaxLevel 行级增量，层不动，无学会通知。
		if raise.index >= len(st.QingGongSkills) || st.QingGongSkills[raise.index] != raise.configID {
			continue
		}
		setQingGongMax(st, raise.configID, int32(raise.cap))
		if frame, err := entergen.QingGongMaxLevelFrame(raise.index+1, int32(raise.cap)); err != nil {
			s.trace("item use: 轻功 %s 上限帧编码失败: %v", raise.configID, err)
			continue
		} else {
			b.frames = append(b.frames, frame)
		}
		s.trace("item use: 轻功 %s 修炼上限 → %d client=%d", raise.configID, raise.cap, pl.Conn1)
	}
	for _, learn := range plan.qinggong {
		// 实例页书的修炼上限先记档再建行（View46 追加行带的就是这个上限）。
		s.recordQingGongBookCap(st, learn.configID, learn.cap)
		s.applyQingGongLearn(pl, learn.configID, b)
	}
	if plan.bagExpand > 0 {
		// 扩容包落锚（可行性已在预检 bagAnchorFeasible 把关：扩展格满不受理
		// 不扣件；每个包各占一个空格，不叠加）。applyBagAnchor 只改内存态，
		// 存档随受理 / 读条结束段（itemUseAtFinish）统一做。
		frames, ok := s.applyBagAnchor(pl, item, def, plan.bagExpand, 0)
		if !ok {
			plan.skipUse = true // 效果没落定：调用处据此作废，不扣件
			return
		}
		b.frames = append(b.frames, frames...)
	}
	if plan.xueWei != nil {
		s.applyXueWeiItem(pl, plan, b)
	}
	if plan.cardCollect > 0 {
		// 风物志卡牌道具：收进收集集 → CardRec 位图重建帧（card.go）。
		s.applyCardItemUse(pl, plan.cardCollect, b)
	}
	if plan.vip.days > 0 {
		// 名俊卡 / VIP 道具：续期落账 → vip_info_rec 改格 + VipStatus 属性位（vip.go）。
		if _, frames := s.vipApply(pl, plan.vip.vipType, plan.vip.days); len(frames) > 0 {
			b.frames = append(b.frames, frames...)
		}
	}
	if len(plan.buffs) > 0 {
		// buff 物品挂 buff（属性位 → 槽串 → m169）：带读条的到读条结束段才挂——受理即挂
		// 会白掉读条那一段时长（itembuff.go）。
		s.applyItemBuffs(pl, item.ConfigID, plan.buffs, b)
	}
	if len(plan.books) > 0 {
		// 新书的 varprop 点数改三才等级/实力点数（并可能满足开穴规则）：状态在这一段
		// 落定（瞬时＝受理时；带读条＝读条结束段），帧并入本批——排在书行/学会提示之后。
		// 新学的书随后发 player:OnLearnNeiGong / 点数变了发
		// OnNeiGongPointsChanged（触发器管线挂在总线上，events.go）。
		var learned []string
		for _, learn := range plan.books {
			if !learn.raised {
				learned = append(learned, learn.configID)
			}
		}
		b.frames = append(b.frames, s.collectFrames(pl, func() {
			s.neiGongChangedEvents(pl, learned)
		})...)
	}
}

// applyQingGongLearn 轻功书习得落账 + 帧。两种目标：
//
// 类别（book_qinggong_* → qinggong_N；官服 2026-12-01 建号-05-轻功.pcapng +114.663：
// book_qinggong_7_fc → qinggong_7，读条结束后的效果段）：
//
//	0x11 QingGongRec 行 [c0]="qinggong_7"    ← 只记类别号；插在类别行末尾（行号＝
//	                                        已有类别数——官服 建号-05-轻功2 依次插在
//	                                        行 1 / 2 / 3，0x11 的行号是插入位）
//	（note_wuxue_rec 行——九阴志来历行，wuxuenote.go）
//	m98 [860]
//	（new_note_rec 行——未接）
//	m141 [id, "QingGong"]                   ← 类别是 QingGong（技能书是 "Skill"）
//	m1   [2, "9491", id]                     ← 「你学会了」
//	随后扣件 0x19。
//
// **不发 View46 行**：View46 是技能实例行（ItemType=1005、StaticData/VarPropNo/Level…），
// 学类别书只落 QingGongRec。
//
// 实例（book_QG_* → QG_xxx）：走 qgLearnSkill（qinggong.go）——View46 追加行、
// 被动技能追加 ActiveQGSkillRec 行、第一个高阶补 QingGongRec 六行；
// **QingGongRec 不记实例**（官服大号登录态 #428 / #430 / #2067..#2071：QingGongRec
// 只有类别行，实例只在 View46；此前「照 qinggong 接入」把实例记成类别行，客户端
// 轻功页找不到 View46 行＝学会了也不显示）。通知帧与类别同形。
//
// 实例的修炼上限（页书：通天步法 01 学会＝上限 1）由调用方先记档再调（recordQingGongBookCap，
// skillmax.go）——View46 追加行带的就是这个上限。
func (s *Server) applyQingGongLearn(pl *Player, id string, b *frameBuilder) {
	st := &pl.roleState
	record := clientdata.MustRecordIndexByName("QingGongRec")
	if strings.HasPrefix(id, qingGongInstancePrefix) {
		// 技能实例：目录里有 → 完整行形 / 被动行 / 六行补推；没有 → 已学实例＋ConfigID 单列行。
		var skill qinggong.Skill
		known := false
		if s.qingGongCatalogOf() != nil {
			skill, known = qingGongCatalogSet.Skill(id)
		}
		b.frames = append(b.frames, s.qgLearnSkill(pl, id, skill, known)...)
		s.trace("item use: 轻功实例习得 %s（已学 %d 项，目录=%t）client=%d", id, len(st.QingGongSkills), known, pl.Conn1)
		s.qingGongLearnNotify(pl, id, b)
		return
	}
	// 类别：qinggong_gaojie 是页名不是动作（qgdefine 里是空节），学会它＝补 qinggong_20..25。
	targets := []string{id}
	if id == qinggong.HighCategoryID {
		targets = qinggong.HighRecordIDs
	}
	for _, category := range targets {
		if qingGongCategoryKnown(st, category) {
			continue
		}
		// 高阶六行已经以「本体带来的记录行」在客户端表里（先学了实例、再学页书）：
		// 只落状态不发帧，否则六行在客户端翻倍。序与登录整块 QingGongCategoryIDs
		// 一致（类别在前、六行在后）。
		if qingGongHighLearned(*st) && qingGongIsHighRecordID(category) {
			st.QingGongCategories = append(st.QingGongCategories, category)
			continue
		}
		// 行号＝已有类别数：类别行在前、高阶六行在后（登录整推 QingGongCategoryIDs
		// 同序），新类别插在高阶六行之前——遗忘按状态序号删行才对得上。
		b.add(entergen.RecordAddRowFrame(b.ident.objectID, b.ident.ownerID, record,
			uint16(len(st.QingGongCategories)), []entergen.RecordCell{entergen.RecordString(category)}))
		st.QingGongCategories = append(st.QingGongCategories, category)
	}
	s.trace("item use: 轻功习得 %s（类别 %d 项）client=%d", id, len(st.QingGongCategories), pl.Conn1)
	s.qingGongLearnNotify(pl, id, b)
}

// qingGongIsHighRecordID 是不是高阶六行 qinggong_20..25 之一。
func qingGongIsHighRecordID(id string) bool {
	for _, high := range qinggong.HighRecordIDs {
		if high == id {
			return true
		}
	}
	return false
}

// qingGongLearnNotify 学会轻功的通知帧（note_wuxue_rec 行 → m98 → m141["QingGong"] →
// m1，类别书官服帧序；qinggong_4 另有帮助窗 m371——官服在 m1 之后、扣件之前）。
func (s *Server) qingGongLearnNotify(pl *Player, id string, b *frameBuilder) {
	// 九阴志来历行 → m98 860（官服轻功簇里排在 m141 之前；wuxuenote.go）。
	s.noteWuxueLearned(pl, wuxueNoteQingGong, id, b)
	b.custom(141, entergen.CustomString(id), entergen.CustomString("QingGong"))
	b.custom(1, entergen.CustomInt(2), entergen.CustomString(tipsLearnedSkill), entergen.CustomString(id))
	if helper := qingGongHelper[id]; helper != "" {
		b.add(entergen.TaskHintFrame(helper, ""))
	}
}

// collectFrames 在下行暂存下跑 fn：fn 期间本玩家的下行帧收进返回值而不落
// 线路（状态钩子「状态＋帧」一体时，把帧并入调用方的帧序）。调用方在事件
// 循环上（收包协程）——fn 里的状态写与受理同拍落定，不经定时器。
func (s *Server) collectFrames(pl *Player, fn func()) [][]byte {
	prev := pl.outSink
	var sink [][]byte
	pl.outSink = &sink
	fn()
	pl.outSink = prev
	return sink
}

// startItemCooldown 冷却表追加一行个人冷却（类别 = 行 CoolDownCategory，
// 时长 = 行 CoolDownTime；技能链个人行同形）。调用方在收包协程。
func (s *Server) startItemCooldown(pl *Player, category, coolDownMS int, nowMS int64) [][]byte {
	pl.combat.mu.Lock()
	defer pl.combat.mu.Unlock()
	ident := pl.wireIdent()
	w := &cooldownRowWriter{
		objectID: ident.objectID, ownerID: ident.ownerID,
		record: clientdata.MustRecordIndexByName("cooldown_rec"),
		rows:   pl.combat.cooldowns,
	}
	if err := w.insert(cooldownRow{category: uint32(category), start: nowMS,
		end: nowMS + int64(coolDownMS), team: cooldownTeamNone}); err != nil {
		return nil
	}
	pl.combat.cooldowns = w.rows
	return w.frames
}

// consumeItemFrame 扣 1 件并给出扣件帧（msg31 / 珍宝服用；单件面，
// consumeItemCountFrame）。
func (s *Server) consumeItemFrame(pl *Player, index int, view, slot int32) [][]byte {
	return s.consumeItemCountFrame(pl, index, view, slot, 1)
}

// consumeItemCountFrame 扣 count 件并给出扣件帧（msg34 丢弃按数量用）：行
// 有余量 → 入包三元组（0x19 预清 + 0x18 减堆行 + 0x19 镜像清位，购销同
// 方言）；删净 → 删行对（0x19 + 镜像 0x19；官服书类单件样本：`19 02 00
// 05 00`）。count ≤ 0 或行号越界不动状态。
func (s *Server) consumeItemCountFrame(pl *Player, index int, view, slot int32, count int) [][]byte {
	st := &pl.roleState
	if index < 0 || index >= len(st.BagItems) || count <= 0 {
		return nil
	}
	wire := uint16(view)
	remove := entergen.BagRowRemoveFrames(wire, uint16(slot))
	if st.BagItems[index].Amount > count {
		st.BagItems[index].Amount -= count
		push, err := entergen.BagItemPushFrames(st.BagItems[index])
		if err != nil {
			return remove
		}
		return push // 三元组自带预清，无需再前缀删行对
	}
	st.BagItems = append(st.BagItems[:index], st.BagItems[index+1:]...)
	return remove
}

// consumeItemByConfigID 从背包扣 count 个 configID（分类页 / 道具页都算，拼写大小写不敏感）：
// 从尾行往前扣——删行不影响更小下标。不足时一个都不扣，返回 false（珍宝的火浣台、开光
// 的材料与减免券共用）。
func (s *Server) consumeItemByConfigID(pl *Player, configID string, count int) bool {
	if count <= 0 {
		return true
	}
	st := &pl.roleState
	var rows []int
	total := 0
	for i := range st.BagItems {
		if strings.EqualFold(st.BagItems[i].ConfigID, configID) {
			total += st.BagItems[i].Amount
			rows = append(rows, i)
		}
	}
	if total < count {
		return false
	}
	left := count
	for i := len(rows) - 1; i >= 0 && left > 0; i-- {
		index := rows[i]
		take := min(st.BagItems[index].Amount, left)
		wire := int32(entergen.BagViewOf(st.BagItems[index].ViewID))
		s.sendFrames(pl, s.consumeItemCountFrame(pl, index, wire, int32(st.BagItems[index].Slot), take))
		left -= take
	}
	return true
}

// useItemLockFrame 使用中的行上锁/解锁：0x10 视图对象帧（isViewObject=1，
// obj=线缆视图号，own=行号），LockStatus=1/0（官服 `10 01 02 00 00 00
// 05 00 00 00 01 00 72 07 01 00 00 00`）。
func useItemLockFrame(view, slot, status int32) ([]byte, error) {
	return entergen.ObjectPropertyFrame(uint32(view), uint32(slot), 1,
		[]entergen.IndexedProperty{entergen.NamedProperty("LockStatus", entergen.Int32Value(status))})
}
