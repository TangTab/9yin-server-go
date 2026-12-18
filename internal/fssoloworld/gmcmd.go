package fssoloworld

import (
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// gmPropWhiteList gm set 白名单：字段名 → roleState 落点 + 热发属性
// （与 entergen.basePropertyFrames 同名同型；货币三币 money/official/
// gold 对拍 2433 线 CapitalType1/2/0）。HP/MP 同时刷新 Max 语义
// （0x10 两属性一帧）。
type gmPropSpec struct {
	apply func(pl *Player, v int64)
	frame func(pl *Player) ([]byte, error)
	// after 改到面板输入的项（五维 / 招架上限 / 血蓝白板）发完自己的帧之后要跟的
	// 面板帧（gmPanelFollowUp）；nil＝不涉及面板（货币）。
	after func(s *Server, pl *Player) [][]byte
}

var gmPropWhiteList = map[string]gmPropSpec{
	"str":      {apply: func(pl *Player, v int64) { pl.roleState.Str = int(v) }, frame: propFrameInt32("Str", func(pl *Player) int32 { return int32(pl.roleState.Str) }), after: gmPanelFollowUp},
	"dex":      {apply: func(pl *Player, v int64) { pl.roleState.Dex = int(v) }, frame: propFrameInt32("Dex", func(pl *Player) int32 { return int32(pl.roleState.Dex) }), after: gmPanelFollowUp},
	"ing":      {apply: func(pl *Player, v int64) { pl.roleState.Ing = int(v) }, frame: propFrameInt32("Ing", func(pl *Player) int32 { return int32(pl.roleState.Ing) }), after: gmPanelFollowUp},
	"spi":      {apply: func(pl *Player, v int64) { pl.roleState.Spi = int(v) }, frame: propFrameInt32("Spi", func(pl *Player) int32 { return int32(pl.roleState.Spi) }), after: gmPanelFollowUp},
	"sta":      {apply: func(pl *Player, v int64) { pl.roleState.Sta = int(v) }, frame: propFrameInt32("Sta", func(pl *Player) int32 { return int32(pl.roleState.Sta) }), after: gmPanelFollowUp},
	"parry":    {apply: func(pl *Player, v int64) { pl.roleState.Parry = int(v) }, frame: propFrameInt32("MaxParry", func(pl *Player) int32 { return int32(pl.roleState.Parry) }), after: gmPanelFollowUp},
	"money":    {apply: func(pl *Player, v int64) { pl.roleState.Money = v }, frame: moneyFrame},
	"official": {apply: func(pl *Player, v int64) { pl.roleState.OfficialSilver = v }, frame: officialSilverFrame},
	"gold":     {apply: func(pl *Player, v int64) { pl.roleState.Gold = v }, frame: goldFrame},
}

// gmPanelFollowUp gm set 改了面板输入之后跟的面板帧：当前血蓝（钳进新上限，保留不
// 回满）→ 相对客户端认定面板变化的位（MaxHP / 威力 / 命中 / 闪避……这些推导位随五维
// 总量变；换书、书升级同一套 paneldelta）。战斗侧的面板缓存一并作废（playerPanel
// 下次按当前面板重建）——此前 gm set str 之后伤害公式读的还是旧面板。
func gmPanelFollowUp(s *Server, pl *Player) [][]byte {
	return append(s.syncVitals(pl), s.panelDeltaFrames(pl, false)...)
}

// hp/mp：值与 Max 同步（0x10 一帧两属性）。怒气（sp）不在这里：它是会话值
// （combatState.live.sp，不落 roleState），设怒气走 gm rage（gmdebug.go）——
// 旧的白名单项只写存档字段、却把客户端 SP 与 MaxSP 一并改成所填值，而
// 服务端的怒气没变。
func init() {
	for name, both := range map[string][2]string{
		"hp": {"HP", "MaxHP"}, "mp": {"MP", "MaxMP"},
	} {
		cur, max := both[0], both[1]
		field := map[string]func(pl *Player) *int{
			"hp": func(pl *Player) *int { return &pl.roleState.HP },
			"mp": func(pl *Player) *int { return &pl.roleState.MP },
		}[name]
		gmPropWhiteList[name] = gmPropSpec{
			apply: func(pl *Player, v int64) { *field(pl) = int(v) },
			frame: func(pl *Player) ([]byte, error) {
				return entergen.ObjectPropertyFrame(1, 1, 0, []entergen.IndexedProperty{
					entergen.NamedProperty(cur, entergen.Int32Value(int32(*field(pl)))),
					entergen.NamedProperty(max, entergen.Int32Value(int32(*field(pl)))),
				})
			},
			after: gmPanelFollowUp,
		}
	}
}

func propFrameInt32(name string, get func(*Player) int32) func(*Player) ([]byte, error) {
	return func(pl *Player) ([]byte, error) {
		return entergen.ObjectPropertyFrame(1, 1, 0, []entergen.IndexedProperty{
			entergen.NamedProperty(name, entergen.Int32Value(get(pl))),
		})
	}
}

func moneyFrame(pl *Player) ([]byte, error) {
	return entergen.ObjectPropertyFrame(1, 1, 0, []entergen.IndexedProperty{
		entergen.NamedProperty("CapitalType1", entergen.Int64Value(pl.roleState.Money)),
	})
}

// gmCommand 面板 GM 测试命令族（echo `gm ` 前缀；who 解析与 kick 同权：
// FindByName 先、FindByAccount 兜底）。无 roleState（未进场/旧档）回错。
// 返回行沿用 plist 方言：逐行 `>…` + `>end` 收尾。
func (e *EchoConsole) gmCommand(nc net.Conn, fields []string) {
	s := e.srv
	// gm ratio / gm loot 是全服热值（无目标玩家）：分流在长度校验与目标解析之前。
	if len(fields) >= 1 && fields[0] == "ratio" {
		e.gmRatioCommand(nc, fields)
		return
	}
	if len(fields) >= 1 && fields[0] == "loot" {
		e.gmLootCommand(nc, fields)
		return
	}
	// gm ngbooks 是内功点数计算器的全目录（纯目录查询，无目标玩家；只有一个
	// 词，分流须在长度校验之前；gmngbooks.go）。
	if len(fields) >= 1 && fields[0] == "ngbooks" {
		s.gmNeiGongBooksCommand(nc)
		return
	}
	// gm switch 是全服的活动开关（无目标玩家；gmtask.go）：同样在长度校验之前分流。
	if len(fields) >= 1 && fields[0] == "switch" {
		s.gmSwitchCommand(nc, fields)
		return
	}
	if len(fields) < 2 {
		fmt.Fprint(nc, ">usage: gm <state|set|money|tp|msg|view|flush|item|bag|equiptmpl|build|treasure|mail|dummy|bot|scene|guide|rage|move|livepoint|faculty|holdfaculty|livespeed|place|actratio|five|pk|jingmai|title|origin|ngpoint|neigong|binglu|trigger|vip|relive|weather|chat|shop|body|chest|life|jyz|wuji|companion|tiguan|task|school|save> <who> [args]\r>gm ratio [key [倍率|reset]] / gm loot [normal|always|off|reset] / gm items <query> [viewID] [limit] / gm taolu <type> / gm ngbooks / gm switch list|open|close <号> / gm bot taolus：无目标玩家\r>end\r")
		return
	}
	sub, who := fields[0], fields[1]
	// gm bot taolus：AI 玩家的套路预设清单（纯目录查询，无目标玩家；botconfig.go）。
	if sub == "bot" && len(fields) == 2 && strings.EqualFold(who, "taolus") {
		s.gmBotTaolus(nc)
		return
	}
	// gm items 是纯目录查询（无目标玩家）：分流在目标解析之前。
	if sub == "items" {
		e.gmItemsCommand(nc, fields)
		return
	}
	// gm taolu <type>：定制武器招式词条的套路清单（纯目录查询，无目标玩家；
	// equiptaolu.go）。
	if sub == "taolu" {
		s.gmTaoluList(nc, fields)
		return
	}
	// gm clone 的无目标面（list / insts / anchor 族）：目标解析之前分流——
	// 配置清单 / 实例表 / 补位表不需要在线玩家（anchor set 站位采样除外，
	// 那里要求目标在场自己校验）。
	if sub == "clone" && len(fields) >= 3 {
		if action := fields[2]; action == "list" || action == "insts" || action == "anchor" {
			s.gmCloneCommand(nc, nil, who, fields)
			return
		}
	}
	// gm offline：目标可以只查在场化身（玩家本人不在线），目标解析之前分流。
	if sub == "offline" {
		s.gmOfflineCommand(nc, nil, who, fields)
		return
	}
	pl := s.players.FindByName(who)
	if pl == nil {
		pl = s.players.FindByAccount(who)
	}
	if pl == nil {
		// gm mail 离线投递：目标不在线 → who=角色名走 store name-only
		// 查档往返（LoadRole→补信→SaveRole，重启不丢）。
		if sub == "mail" && len(fields) >= 4 {
			letter, problem := parseGMMailLetter(fields)
			if problem != "" {
				fmt.Fprintf(nc, ">%s\r>end\r", problem)
				return
			}
			if s.dispatchOfflineMail(who, letter) {
				fmt.Fprintf(nc, ">gm mail %s: player offline, letter %q dispatched to store\r>end\r", who, letter.Serial)
			} else {
				fmt.Fprint(nc, ">gm mail: store not connected, offline delivery failed\r>end\r")
			}
			return
		}
		fmt.Fprintf(nc, ">gm %s: player %q not found\r>end\r", sub, who)
		return
	}
	if !pl.haveRoleState && sub != "state" {
		fmt.Fprintf(nc, ">gm %s: player %q has no role state (not entered)\r>end\r", sub, who)
		return
	}
	// AI 玩家：档是克隆的、不落库，别的 GM 命令对它没有意义（切图类还会让它的
	// 位移上报停摆）——只放行只读的 state 与它自己的 bot 命令族。
	if pl.bot != nil && sub != "bot" && sub != "state" && sub != "relive" {
		fmt.Fprintf(nc, ">gm %s: %q 是 AI 玩家（克隆档、不落库）——只支持 gm bot / gm state / gm relive\r>end\r", sub, who)
		return
	}
	send := func(frame []byte, err error) bool {
		if err != nil {
			fmt.Fprintf(nc, ">frame error: %v\r", err)
			return false
		}
		s.sendToClient(pl, frame)
		return true
	}
	defer fmt.Fprint(nc, ">end\r")
	switch sub {
	case "state":
		// 内存里此刻生效的值（统一面板的总量、会话态的当前血蓝 / 怒气），不是存档
		// 白板——gmstate.go。
		s.gmStateCommand(nc, pl)
	case "set":
		if len(fields) < 4 {
			fmt.Fprint(nc, ">usage: gm set <who> <prop> <value>\r")
			return
		}
		prop := strings.ToLower(fields[2])
		spec, ok := gmPropWhiteList[prop]
		if !ok {
			fmt.Fprintf(nc, ">gm set: unknown prop %q (whitelist: str dex ing spi sta hp mp parry money official gold)\r", fields[2])
			return
		}
		v, err := strconv.ParseInt(fields[3], 10, 64)
		if err != nil || v < 0 {
			fmt.Fprintf(nc, ">gm set: bad value %q\r", fields[3])
			return
		}
		if spec.after != nil {
			s.ensurePanelBaseline(pl) // 面板 diff 要有基线：以改动前的面板为基线
		}
		spec.apply(pl, v)
		if frame, ferr := spec.frame(pl); ferr != nil {
			fmt.Fprintf(nc, ">frame error: %v\r", ferr)
		} else {
			s.sendToClient(pl, frame)
		}
		if spec.after != nil {
			s.sendFrames(pl, spec.after(s, pl))
		}
		fmt.Fprintf(nc, ">gm set %s %s=%d sent (0x10)\r", who, prop, v)
	case "money":
		if len(fields) < 3 {
			fmt.Fprint(nc, ">usage: gm money <who> <value>\r")
			return
		}
		v, err := strconv.ParseInt(fields[2], 10, 64)
		if err != nil || v < 0 {
			fmt.Fprintf(nc, ">gm money: bad value %q\r", fields[2])
			return
		}
		pl.roleState.Money = v
		send(moneyFrame(pl))
		fmt.Fprintf(nc, ">gm money %s=%d sent (CapitalType1)\r", who, v)
	case "tp":
		if len(fields) < 5 {
			fmt.Fprint(nc, ">usage: gm tp <who> <x> <y> <z> [orient]\r")
			return
		}
		var v [4]float64
		for i := 0; i < 3; i++ {
			f, err := strconv.ParseFloat(fields[2+i], 64)
			if err != nil {
				fmt.Fprintf(nc, ">gm tp: bad coord %q\r", fields[2+i])
				return
			}
			v[i] = f
		}
		v[3] = 1
		if len(fields) >= 6 {
			if f, err := strconv.ParseFloat(fields[5], 64); err == nil {
				v[3] = f
			}
		}
		s.closeCorpseLootBox(pl, true)
		pl.roleState.Position = v
		pl.portalArmed = true // 传送门迟滞不拦 GM：tp 到触发圆里当场能触发（portals.go）
		s.sendToClient(pl, entergen.LocationFrame(1, 1, float32(v[0]), float32(v[1]), float32(v[2]), float32(v[3])))
		s.presenceRelocate(pl, v) // 看得到他的人先收 0x1F 再收落位处的停止记录（presence.go）
		fmt.Fprintf(nc, ">gm tp %s → %.3f,%.3f,%.3f,%.3f sent (0x1F)\r", who, v[0], v[1], v[2], v[3])
	case "msg":
		if len(fields) < 4 {
			fmt.Fprint(nc, ">usage: gm msg <who> <msgId> [intArgs...]\r")
			return
		}
		id, err := strconv.ParseInt(fields[2], 10, 32)
		if err != nil || id < 256 || id > 100000 {
			fmt.Fprintf(nc, ">gm msg: bad msgId %q\r", fields[2])
			return
		}
		var vals []entergen.CustomValue
		for _, a := range fields[3:] {
			iv, err := strconv.ParseInt(a, 10, 32)
			if err != nil {
				fmt.Fprintf(nc, ">gm msg: bad int arg %q\r", a)
				return
			}
			vals = append(vals, entergen.CustomInt(int32(iv)))
		}
		if ok := send(entergen.CustomMessageFrame(int32(id), vals...)); ok {
			fmt.Fprintf(nc, ">gm msg %d(%d args) sent\r", id, len(vals))
		}
	case "view":
		if len(fields) < 3 || (fields[2] != "40" && fields[2] != "41" && fields[2] != "43" && fields[2] != "46") {
			fmt.Fprint(nc, ">usage: gm view <who> <40|41|43|46> (40=武学 41=普攻 43=内功 46=轻功)\r")
			return
		}
		st := pl.roleState
		var frames [][]byte
		var err error
		switch fields[2] {
		case "40":
			s.skillCatalog() // 行的数据面随目录首次装载登记（skillrows.go）
			frames, err = entergen.SkillViewFrames(st)
		case "41":
			s.skillCatalog() // 普攻容器的数据面同在目录首次装载里登记（normalattack.go）
			frames, err = entergen.NormalAttackViewFrames(st)
		case "43":
			frames, err = entergen.NeiGongViewFrames(st)
		default:
			frames, err = entergen.QingGongViewFrames(st)
		}
		if err != nil {
			fmt.Fprintf(nc, ">view frames error: %v\r", err)
			return
		}
		for _, f := range frames {
			s.sendToClient(pl, f)
		}
		if fields[2] == "41" {
			pl.normalCanUseSynced = s.normalAttackCanUseRows(&pl.roleState) // 行里的 CanUse 即客户端认定值
		}
		fmt.Fprintf(nc, ">gm view %s: view %s rebuilt (%d frames)\r", who, fields[2], len(frames))
	case "skill":
		// gm skill <who> <list|cap <configID> <n>|learn <套路> [层]>：招式修炼上限读数
		// 与直设（页 / 篇书抬的同一个值）、整套学套路（gmskill.go / gmskilllearn.go）。
		s.gmSkillCommand(nc, pl, who, fields)
	case "flush":
		// 重放 ReadyFrames（登录信息簇+位置，0x0B 进场帧不含——对拍/
		// 客户端卡死恢复用）。Sequence 自增防与原进场序撞号。
		// 梳妆阁图纸表（blend_collect_rec）随就绪簇重放会再插一遍：先把上次的
		// 行倒序删掉（attire.go；其余记录表的重复是既有的调试口径，这里不动）。
		s.attireRepushPreclear(pl)
		frames, err := entergen.ReadyFrames(s.enterContext(pl, false), time.Now())
		if err != nil {
			fmt.Fprintf(nc, ">flush error: %v\r", err)
			return
		}
		for _, f := range frames {
			s.sendToClient(pl, f)
		}
		fmt.Fprintf(nc, ">gm flush %s: ready frames replayed (%d)\r", who, len(frames))
	case "item":
		// 发放入包：gm item <who> <configID> [amount] [viewID]——槽位/行号
		// 自动分配（FreeBagSlot/NextItemSeq），0x19+0x18 成对推送后落档。
		if len(fields) < 3 {
			fmt.Fprint(nc, ">usage: gm item <who> <configID> [amount] [viewID 1-4]\r")
			return
		}
		configID := fields[2]
		amount, viewID := 1, 1
		if len(fields) >= 4 {
			if v, err := strconv.Atoi(fields[3]); err == nil && v > 0 && v <= 9999 {
				amount = v
			}
		}
		if len(fields) >= 5 {
			if v, err := strconv.Atoi(fields[4]); err == nil && v >= 1 && v <= 4 {
				viewID = v
			}
		} else if entry, ok := s.itemCatalogOf().Lookup(configID); ok {
			viewID = entry.ViewID // 未指定页：落模板行自己的分类页
		}
		hair := s.watchCardHairItem(pl, configID) // 服饰卡牌道具跟着发头发图纸（cardhair.go）：回执里报发到哪了
		item, push, err := s.grantBagItem(pl, configID, amount, viewID)
		if err != nil {
			if errors.Is(err, errBagPageFull) {
				fmt.Fprintf(nc, ">gm item: bag page %d full\r", viewID)
			} else {
				fmt.Fprintf(nc, ">gm item frame error: %v\r", err)
			}
			return
		}
		for _, f := range push {
			s.sendToClient(pl, f)
		}
		s.sendRoleSave(pl)
		fmt.Fprintf(nc, ">gm item %s: %s x%d → view %d slot %d (0x19+0x18, saved)%s\r",
			who, configID, amount, viewID, item.Slot, hair.suffix(pl))
	case "bag":
		// gm bag <who>：列背包（分类页行 + 扩展包）；gm bag <who> del <view>
		// <slot> [count]：删一格，走客户端丢弃同一条扣件链（gmbag.go）。
		s.gmBagCommand(nc, pl, who, fields)
	case "equiptmpl":
		// GM 定制（模板）装备生成：60501 家族＋词条（weapon 厨师/铁匠、
		// armor 八部位固定红词条、wrist 徒手/暗器招式口径）。
		s.gmEquipTemplate(pl, nc, fields)
	case "build":
		// 装备开光：看行 / 定链头 / 清开光 / 列可选链头（equipbuild.go）。
		s.gmBuild(pl, nc, fields)
	case "treasure":
		// 异宝：发放宝物（入包掷词条）/ 开火浣台窗 / 发火浣台 / 看行 / 重掷
		//（treasure.go）。
		s.gmTreasure(pl, nc, fields)
	case "attire":
		// 梳妆阁图纸：看件上的图纸 / 手工收藏 / 全收藏 / 手工绑定解绑（attire.go）。
		s.gmAttire(pl, nc, fields)
	case "card":
		// 风物志卡牌：收集 / 穿戴 / 一键全开 / 发卡牌道具 / 重推记录表（card.go）。
		s.gmCard(pl, nc, fields)
	case "fashion":
		// 身份装 / 时装：栏位与激活集 / 一键全激活 / 手工穿脱（fashion.go）。
		s.gmFashion(pl, nc, fields)
	case "mail":
		// gm mail <who> <title> <content> [itemConfig[:amount]]——下划线转
		// 空格；在线直推+落档（离线分支在玩家查找失败处）。
		if len(fields) < 4 {
			fmt.Fprint(nc, ">usage: gm mail <who> <title> <content> [itemConfig[:amount]] (title/content 下划线转空格)\r")
			return
		}
		letter, problem := parseGMMailLetter(fields)
		if problem != "" {
			fmt.Fprintf(nc, ">%s\r", problem)
			return
		}
		if err := s.deliverLetterOnline(pl, letter); err != nil {
			fmt.Fprintf(nc, ">gm mail: %v\r", err)
			return
		}
		fmt.Fprintf(nc, ">gm mail %s: letter %q delivered (0x11, saved)\r", who, letter.Serial)
	case "dummy":
		// gm dummy <who> [血量|clear] [数量]：面前生成训练木桩 / 清除（gmdummy.go）。
		s.gmDummyCommand(nc, pl, who, fields)
	case "bot":
		// gm bot <who> [spawn|clear|list|follow|assist|dismiss] …：AI 玩家
		//（玩家档案对象＋行为树＋消息通道，bot.go / botlogin.go）。
		s.gmBotCommand(nc, pl, who, fields)
	case "scene":
		s.gmSceneCommand(nc, pl, who, fields)
	case "clone":
		// gm clone <enter|leave|destroy|info|list> …：副本实例生命周期
		//（clonescene.go）。
		s.gmCloneCommand(nc, pl, who, fields)
	case "guide":
		// gm guide <who> <start|skip>：不等客户端黑幕窗，直接走初出茅庐 /
		// 再战江湖（guide.go）。
		s.gmGuideCommand(nc, pl, who, fields)
	case "rage":
		// gm rage <who> [怒气|max [自动回复/秒]] | regen <自动回复/秒>：设置
		// 怒气与怒气自动回复（gmdebug.go）。
		s.gmRageCommand(nc, pl, who, fields)
	case "move":
		// gm move <who> [speed|gravity <值> | reset]：移动速度 / 下落重力
		//（gmdebug.go）。
		s.gmMoveCommand(nc, pl, who, fields)
	case "livepoint":
		// gm livepoint <who> [points 1-999]：发 N 点历练／读五槽状态
		//（faculty.go；2433 GM add_livepoint 对应物）。
		s.gmLivepointCommand(nc, pl, who, fields)
	case "faculty":
		// gm faculty <who> [amount]：加 N 点修为／读修为与潜能（faculty.go）。
		s.gmFacultyCommand(nc, pl, who, fields)
	case "offline":
		// gm offline [status | <who> info|settle|start|stop]：离线江湖运维面
		//（gmoffline.go）。
		s.gmOfflineCommand(nc, pl, who, fields)
	case "holdfaculty":
		// gm holdfaculty <who> <值>：潜能修为直设（faculty.go）。
		s.gmHoldFacultyCommand(nc, pl, who, fields)
	case "livespeed":
		// gm livespeed <who> <0-1000>：历练转化速度加成 %（faculty.go）。
		s.gmLiveSpeedCommand(nc, pl, who, fields)
	case "place":
		// gm place <who> [0-6|auto]：读所处风水宝地 / 钉住（place.go）。
		s.gmPlaceCommand(nc, pl, who, fields)
	case "actratio":
		// gm actratio <who> [倍率|reset]：演武收益倍率读/设（全服热值，
		// facultyact.go）。
		s.gmActRatioCommand(nc, who, fields)
	case "five":
		// gm five <who>：读五维四来源分量（jingmai.go）。
		s.gmFiveCommand(nc, pl, who)
	case "pk":
		// gm pk <who> [和平|江湖|1|2]：读 / 设攻击模式（pkmode.go；客户端面板
		// 的江湖钮新手点不了，GM 不设这道门）。
		s.gmPKCommand(nc, pl, who, fields)
	case "relive":
		// gm relive <who>：倒地（重伤 / 休克）的玩家直接起身（pvp.go）。
		s.gmReliveCommand(nc, pl, who)
	case "jingmai":
		// gm jingmai <who> …：经脉系统的读数与测试动作（开通/修炼/激活/
		// 开穴/设层/条数/珍宝/真气/复位，jingmai.go）。
		s.gmJingMaiCommand(nc, pl, who, fields)
	case "title":
		// gm title <who> <grant|wear|unwear|remove|list|clear> [id
		// [分钟]]：头衔授予/佩戴/卸下/删行/列举/清空（title.go）。
		s.gmTitleCommand(nc, pl, who, fields)
	case "task":
		// gm task <who> why <任务号>|npc <NPC>|offerable [条数]|accept|done|reset
		// <任务号>：任务两道闸的排查面与测试动作（gmtask.go）。
		s.gmTaskCommand(nc, pl, who, fields)
	case "origin":
		// gm origin <who> <list|prize|get|show|why> [id]：身份读数与领奖/
		// 领取测试动作（origin.go）。
		s.gmOriginCommand(nc, pl, who, fields)
	case "school":
		// gm school <who> [join <代码>|leave [1|2|3]|guide [方式]|mark <n>|rule <n>]：
		// 门派读数与拜师 / 离开的测试动作（school.go）。
		s.gmSchoolCommand(nc, pl, who, fields)
	case "ngpoint":
		// gm ngpoint <who> [configID [level]]：内功点数计算器（逐书＋总
		// 点数＋分阵营聚合；单门可查未学书，neigonguse.go）。
		s.gmNeiGongPointCommand(nc, pl, who, fields)
	case "neigong":
		// gm neigong <who> <list | learn <configID|书名> [层数|max]>：已学内功
		// 读数与赋予内功（gmneigong.go）。
		s.gmNeiGongCommand(nc, pl, who, fields)
	case "binglu":
		// gm binglu <who> <list|set <行|名> <等级> <进度> [上限]|max [行|名]>：
		// 兵录读数与测试设置（binglu.go）。
		s.gmBingluCommand(nc, pl, who, fields)
	case "trigger":
		// gm trigger <who> list|fire <触发器号>|reset <触发器号|*>：触发器登记面
		// 与单发台账读数、强制触发、清台账（trigger.go）。
		s.gmTriggerCommand(nc, pl, who, fields)
	case "qinggong":
		// gm qinggong <who> <learn|active|forget|info>：大轻功读数与测试动作
		//（gmqinggong.go）。
		s.gmQingGongCommand(nc, pl, who, fields)
	case "yufeng":
		// gm yufeng <who> <on|off>：御风两段流起跑 / 清御风（yufeng.go）。
		s.gmYufengCommand(nc, pl, who, fields)
	case "mount":
		// gm mount <who> <list|give|select|ride|dismount|forget>：新坐骑读数与
		// 测试动作（gmmount.go）。
		s.gmMountCommand(nc, pl, who, fields)
	case "vip":
		// gm vip <who> [mingjun|jingxiu] [days|off]：名俊 / 精修读数与开关（vip.go）。
		s.gmVipCommand(nc, pl, who, fields)
	case "weather":
		// gm weather <who> <key|set <key>|roll|list|status|auto [秒|off]>：场景天气
		// 读数、切换与随机轮换开关（weather.go）。
		s.gmWeatherCommand(nc, pl, who, fields)
	case "chat":
		// gm chat <who> [say [频道] <文本…>|mute [分钟|off]|range [米]]：聊天
		// 读数、代说、禁言与附近频道可视半径（chat.go）。
		s.gmChatCommand(nc, pl, who, fields)
	case "shop":
		// gm shop <who> <open <shopID>|info <shopID>|find <configID 子串>|exchange
		// <兑换号>>：开任意店铺窗、看货架、找店、看兑换节（npcexchange.go）。
		s.gmShopCommand(nc, pl, who, fields)
	case "body":
		// gm body <who> [status|set <体型 1-6> [体型值]|size <-100..0>|reset|list]：
		// 小体格读数与测试动作（bodysize.go）。
		s.gmBodyCommand(nc, pl, who, fields)
	case "chest":
		// gm chest <who> [spawn [模板ID]|near [米]]：面前生成一只宝箱 / 列出
		// 附近的宝箱（worldchest.go）。
		s.gmChestCommand(nc, pl, who, fields)
	case "life":
		// gm life <who> [status|learn <职业>|giveup <职业>|exp <职业> <熟练度>|
		// level <职业> <等级>|ene <体力>]：生活职业读数与测试动作（lifejob.go）。
		s.gmLifeCommand(nc, pl, who, fields)
	case "jyz":
		// gm jyz <who> [status|stage <阶段>|active <章>]：九阴志全服阶段的读数与
		// 测试动作（jiuyinzhi.go）。
		s.gmJyzCommand(nc, pl, who, fields)
	case "wuji":
		// gm wuji <who> [status|learn <武技号>|open [栏 [格数]]|reset]：武技面板读数
		// 与测试动作（wuji.go）。
		s.gmWuJiCommand(nc, pl, who, fields)
	case "companion":
		// gm companion <who> [status|follow|stop|home]：江湖伙伴的读数与测试动作
		//（companionteam.go）。
		s.gmCompanionCommand(nc, pl, who, fields)
	case "tiguan":
		// gm tiguan <who> [status|list|start <馆ID>|roll|stop|kill <ConfigID>|settle|leave]：
		// 踢馆的读数与测试动作（tiguan.go）。
		s.gmTiguanCommand(nc, pl, who, fields)
	case "save":
		if !s.sendRoleSave(pl) {
			fmt.Fprint(nc, ">gm save: store not connected, save not sent\r")
			return
		}
		fmt.Fprintf(nc, ">gm save %s: 0x04 sent to store\r", who)
	default:
		fmt.Fprintf(nc, ">gm: unknown subcommand %q\r", sub)
	}
}

// parseGMMailLetter gm mail 参数解析（在线/离线两分支共用）：
// fields[2]=title/fields[3]=content（下划线转空格）/fields[4]=itemConfig
// [:amount]（"-"=纯文本）。problem 非空=用法错误行（echo 方言）。
func parseGMMailLetter(fields []string) (letter rolestate.Letter, problem string) {
	title := strings.ReplaceAll(fields[2], "_", " ")
	content := strings.ReplaceAll(fields[3], "_", " ")
	if len([]rune(title)) > mailTitleLimit || len([]rune(content)) > mailContentLimit {
		return letter, fmt.Sprintf("gm mail: title/content over limit (%d/%d)", mailTitleLimit, mailContentLimit)
	}
	appendix := ""
	if len(fields) >= 5 && fields[4] != "-" {
		configID, amount := fields[4], 1
		if i := strings.IndexByte(configID, ':'); i > 0 {
			if v, err := strconv.Atoi(configID[i+1:]); err == nil && v > 0 && v <= 9999 {
				amount = v
				configID = configID[:i]
			}
		}
		appendix = entergen.AppendixXML(configID, amount)
	}
	return NewGMLetter(title, content, appendix), ""
}

// gmItemsCommand 物品目录检索：gm items <query> [viewID 0-4] [limit
// 1-300]——面板「货币与物品」子页的发放搜索共用（无目标玩家，分流在
// gmCommand 目标解析之前）。行协议 `>configID|name|view|equipType|
// maxAmount`（参考 2433 线 /api/items 行形态裁剪），末行回执命中数；
// query `-` = 全量前 limit 行（echo 行 token 不能为空——面板初始装载用）。
func (e *EchoConsole) gmItemsCommand(nc net.Conn, fields []string) {
	query := fields[1]
	if query == "-" {
		query = ""
	}
	viewID, limit := 0, 50
	if len(fields) >= 3 {
		if v, err := strconv.Atoi(fields[2]); err == nil && v >= 0 && v <= 4 {
			viewID = v
		}
	}
	if len(fields) >= 4 {
		if v, err := strconv.Atoi(fields[3]); err == nil && v > 0 && v <= 300 {
			limit = v
		}
	}
	index := e.srv.gmItemSearchIndex()
	rows := gmItemSearch(index, query, viewID, limit)
	for _, row := range rows {
		fmt.Fprintf(nc, ">%s|%s|%d|%s|%d\r", row.ConfigID, row.Name, row.ViewID, row.EquipType, row.MaxAmount)
	}
	if len(index) == 0 {
		fmt.Fprintf(nc, ">gm items: 目录空（数据根缺 share/item——world 控制台应有 gm item search catalog unavailable 留痕）\r>end\r")
		return
	}
	fmt.Fprintf(nc, ">gm items: %d 行（query=%q view=%d limit=%d；发放走 gm item <who> <configID> [amount]）\r>end\r",
		len(rows), query, viewID, limit)
}
