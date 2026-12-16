// botlogin.go AI 玩家的诞生与消失（docs/combat/AI玩家设计书.md §4.3 / §4.4）。
//
// 机器人＝没有连接、但完整登录了的一个玩家对象：合成连接键进玩家总表，
// 档＝生成者 roleState 的深拷贝（序列化再反序列化，与查档回执里会有的那份
// 同构），进场走与真人同一条 storeLoadEnter → clientReady → 首条活动消息
// （NPC 物化＋互见建档）链——只是不经过 TCP 登录握手。
//
// 红线（设计书 §4.4）：机器人永不存档（sendRoleSave 入口闸）、合成账号与
// 唯一名不顶真人索引、下线不登记离线化身、不占在线名额、断连类消息不发。
// bot 标记在 storeLoadEnter 之前挂上——进场帧从第一帧起就要走机器人出口
// （botmirror.go），落到 entry 会把帧发给一个不存在的客户端。**标记在下场后
// 保留**（只置 retired）：在途的收招 / 命中定时器还会往这个玩家对象发帧，
// 标记一摘这些帧就走真人出口。
package fssoloworld

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"strconv"

	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// botSynthClientBase 机器人合成连接键段：entry 客户端号段、离线化身 / 离线
// 邮件的 0x7E000000 段（mail.go）之外。
const botSynthClientBase uint32 = 0x7F00_0000

// botClientCounter 合成键发号器（进程级，只在事件循环上自增；不回绕——
// 下场后的键不复用，残留的挂账 / 定时器不会认到新机器人）。
var botClientCounter uint32

// botLive 在场机器人（挂脑且未下场）。
func (pl *Player) botLive() bool { return pl != nil && pl.bot != nil && !pl.bot.retired }

// botSpawn 给 owner 生成一只模式 mode 的机器人（克隆档原样，不带设置）。
func (s *Server) botSpawn(owner *Player, mode botMode, name string, ahead, angle float64) (*Player, error) {
	return s.botSpawnConfigured(owner, botConfig{mode: mode, name: name}, nil, ahead, angle)
}

// botSpawnConfigured 给 owner 生成一只机器人：深拷贝档 → 套上 AI 玩家设置（profile
// nil＝不设）→ 无连接登录 → 挂脑。落位＝生成者面朝方向偏 angle 再前进 ahead 米。
// 调用方须在事件循环上（GM 命令体已投回）。
func (s *Server) botSpawnConfigured(owner *Player, cfg botConfig, profile *botProfile, ahead, angle float64) (*Player, error) {
	if !owner.haveRoleState {
		return nil, errors.New("生成者没有角色档（未进场）")
	}
	if owner.bot != nil {
		return nil, errors.New("生成者不能是机器人")
	}
	if owner.cloneInst != nil {
		// 进场自愈（cloneLoginGuard）会把副本场景的档回落到出生点——克隆进本
		// 里的档，机器人会挂在出生场景回不来。机器人进本在 M3。
		return nil, errors.New("生成者在副本实例内：机器人随队进本未支持（M3），请出本后再生成")
	}
	if s.botCount() >= botMax() {
		return nil, fmt.Errorf("全服机器人上限 %d", botMax())
	}
	ownerKey := persistKey(owner.Conn1, owner.Conn2)
	if s.botCountOf(ownerKey) >= botPerPlayerMax {
		return nil, fmt.Errorf("单人机器人上限 %d", botPerPlayerMax)
	}

	// 深拷贝档：得到的就是查档回执里会有的那份，不与生成者共享任何 map/slice。
	rst1, err := rolestate.MarshalRoleState(owner.roleState)
	if err != nil {
		return nil, fmt.Errorf("克隆档案失败: %w", err)
	}
	state, err := rolestate.UnmarshalRoleState(rst1)
	if err != nil {
		return nil, fmt.Errorf("克隆档案失败: %w", err)
	}
	state.SP = 0 // 怒气是会话值（storeLoadEnter 同口径）
	// 登场满血满蓝：克隆档带着生成者此刻的 CurHP / CurMP，不归零就带着伤上场（ensureLiveLocked /
	// ensureVitals 按存档持久值起算，0＝未持久化按满值）。
	state.CurHP, state.CurMP = 0, 0
	// AI 玩家设置（套路 / 招式 / 内功 / 血量）落在克隆档上、进场之前生效（botconfig.go）。
	// 性别不做设置项：克隆人性别与生成者一致（2026-12-08 用户裁决）。它在别人眼里的性别由
	// 旁观者建档的 Sex 位表达（entergen/bystander.go：女号带 Sex=1，取的就是这份克隆档的 Sex）。
	if profile != nil {
		s.botProfileApply(profile, &state)
	}
	// 落位：生成者面朝方向偏 angle 再前进 ahead 米。
	orient := owner.roleState.Position[3] + angle
	state.Position = [4]float64{
		owner.roleState.Position[0] + math.Sin(orient)*ahead,
		owner.roleState.Position[1],
		owner.roleState.Position[2] + math.Cos(orient)*ahead,
		orient,
	}
	rst1, err = rolestate.MarshalRoleState(state)
	if err != nil {
		return nil, fmt.Errorf("克隆档案失败: %w", err)
	}

	// 合成键 / 账号 / 唯一名（红线 R2：不能顶掉真人的 byKey / byAcc / byName
	// 索引）。账号带 '#'：真人账号取不到这个形态，按账号查不会串到机器人。
	var key uint32
	var account string
	for i := 0; i < 8 && key == 0; i++ {
		botClientCounter++
		if botClientCounter > botSynthClientSpan {
			return nil, errors.New("合成连接键耗尽")
		}
		cand, acc := botSynthClientBase+botClientCounter, fmt.Sprintf("#bot%08x", botClientCounter)
		if s.players.FindByConnect(cand, 0) == nil && s.players.FindByAccount(acc) == nil {
			key, account = cand, acc
		}
	}
	if key == 0 {
		return nil, errors.New("合成连接键耗尽")
	}
	name := cfg.name
	if name == "" {
		name = owner.Name + "的假人"
	}
	// 撞名加序号（加在原名上）：在线玩家的名（玩家总表）＋ 名册里未删除角色的名
	// ——离线的同名真人也要避开：他随后上线会顶掉机器人的名字索引。
	taken := func(name string) bool {
		return s.players.FindByName(name) != nil ||
			s.names != nil && s.names.FindName(name) && !s.names.GetDeleted(name)
	}
	for base, n := name, 2; taken(name); n++ {
		name = base + strconv.Itoa(n)
	}

	// 标记先于任何下行帧（R1：进场帧从第一帧起走机器人出口）。
	bot := s.players.AddPlayer(key, 0, account)
	bot.bot = &botState{owner: ownerKey, leader: ownerKey, mode: cfg.mode, style: cfg.style}
	if profile != nil { // 出招范围 / 套路 / 每击伤害（档的那一面已落在克隆档上）
		bot.bot.skillSet, bot.bot.taolu, bot.bot.dmg = profile.use, profile.taolu, profile.dmg
	}
	s.players.SetupPlayerName(key, 0, name)
	fail := func(err error) (*Player, error) {
		s.botRetire(bot)
		return nil, err
	}

	// 无连接登录：合成 0x02 查档回执 → 与真人同一条进场链。
	if !s.storeLoadEnter(key, botLoadReply(key, rst1, account)) {
		return fail(errors.New("进场失败（storeLoadEnter 拒收）"))
	}
	s.clientReady(bot)
	// 虚拟客户端首条活动消息（67B 站定位移包）：触发 NPC 物化与互见建档
	// （npcMaterializeOnActivity → presenceEnter，与真人首条 0x0A 同链）。
	pos := bot.roleState.Position
	s.clientActivity(bot, botMotionPacket(float32(pos[0]), float32(pos[1]), float32(pos[2]), float32(pos[3])))
	// 进场链可能降级（档解析失败 → golden 回放：没有 roleState、没物化）——
	// 那是一个挂着在线状态、谁也看不见的空壳，当场收回。
	bot.npcMu.Lock()
	scene := bot.npcScene
	bot.npcMu.Unlock()
	if !bot.haveRoleState || scene == "" {
		return fail(errors.New("进场失败（档未落地或未物化）"))
	}

	b := bot.bot
	b.mirror = map[string]string{}
	b.tree = botBuildTree(cfg.mode)
	s.botMirrorProps(bot, false) // 记属性基线：建档帧已带过血蓝比值，首拍不该原样重推
	s.after(botFirstTick, func() { s.botTick(bot) })
	s.trace("bot: %s 登场 client=%#x 模式=%s 场景=%s", bot.Name, key, b.mode, bot.roleState.Resource)
	return bot, nil
}

// botSynthClientSpan 合成键发号上限：0x7F000000 起的这一段宽度（16M），用满
// 即报错，不越进别的号段。
const botSynthClientSpan = 0x0100_0000 - 1

// botLoadReply 合成 store 0x02 Load 回执：[client u32][serial u32][ok u32]
// ＋ para 宽串占位 ＋ [RST1][len][json] ＋ [ACC1][len][账号]。布局与
// offlineavatar_test 的构造器同源（parseRST1 / parseACC1 从尾段扫描）。
func botLoadReply(clientID uint32, rst1, account string) []byte {
	buf := make([]byte, 12, 24+len(rst1)+len(account))
	binary.LittleEndian.PutUint32(buf[0:], clientID)
	binary.LittleEndian.PutUint32(buf[4:], 0)               // serial
	binary.LittleEndian.PutUint32(buf[8:], 1)               // ok
	buf = append(buf, 0, 0)                                 // para 宽串占位（内容不被读）
	buf = binary.LittleEndian.AppendUint32(buf, 0x31545352) // 'RST1'
	buf = binary.LittleEndian.AppendUint32(buf, uint32(len(rst1)))
	buf = append(buf, rst1...)
	buf = binary.LittleEndian.AppendUint32(buf, 0x31434341) // 'ACC1'
	buf = binary.LittleEndian.AppendUint32(buf, uint32(len(account)))
	buf = append(buf, account...)
	return buf
}

// botRetire 机器人下场。标记保留、只置 retired（见文件头）；先置非在线——
// 在途的命中定时器（resolveSkillHit）见非在线即返回——再走与真人同一条离场
// 链 playerLeave（战斗会话收束 / Lua 会话态 / 物化挂账 / 互见 0x0E / 移出
// 玩家总表；其中的 offlineSchedule 对机器人跳过）。幂等。事件循环上调用。
func (s *Server) botRetire(bot *Player) {
	if bot == nil || bot.bot == nil || bot.bot.retired {
		return
	}
	name, key := bot.Name, bot.Conn1
	bot.bot.retired = true
	s.players.SetPlayerState(bot, PlOffline)
	s.playerLeave(bot)
	s.trace("bot: %s 下场 client=%#x", name, key)
}

// releasePlayerBots 生成者离场 / 下线 / 切场景：其机器人一并清除
// （playerLeave 与 sceneNPCEnter 落点，同 releasePlayerDummies）。
func (s *Server) releasePlayerBots(owner *Player) {
	key := persistKey(owner.Conn1, owner.Conn2)
	for _, bot := range s.players.Snapshot() {
		if bot.botLive() && bot.bot.owner == key {
			s.botRetire(bot)
		}
	}
}

// botCount / botCountOf 在场机器人计数（上限用；已下场的从总表移除，不计）。
func (s *Server) botCount() int {
	n := 0
	for _, pl := range s.players.Snapshot() {
		if pl.botLive() {
			n++
		}
	}
	return n
}

func (s *Server) botCountOf(owner uint64) int {
	n := 0
	for _, pl := range s.players.Snapshot() {
		if pl.botLive() && pl.bot.owner == owner {
			n++
		}
	}
	return n
}

// botOwner 机器人击杀 / 拾取归属的真人：生成者。M1 口径——机器人自己不拾取、
// 不存档，它补刀的掉落、副本进度、击杀记录都算生成者的（afterNpcDeath /
// generateNpcLoot 的 killer 归一）。生成者已不在＝nil。
func (s *Server) botOwner(bot *Player) *Player {
	if bot == nil || bot.bot == nil {
		return bot
	}
	owner := s.playerByKey(bot.bot.owner)
	if owner == nil || owner.bot != nil { // 生成者不在（生成者不会是机器人）
		return nil
	}
	return owner
}
