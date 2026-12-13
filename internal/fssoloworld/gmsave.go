package fssoloworld

import (
	"encoding/binary"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// roleSaveObserver 存档载荷观测缝（测试断言「落库瞬间的角色态」用；nil 不
// 触发——与 clientSendObserver 同款）。
var roleSaveObserver func(payload []byte)

// sendRoleSave 0x04 存档（gm save 命令 / 下线 entryClientClosed / 位置
// 2s 节流三源）：roleState 内存态（GM 热改后的权威）Marshal 成 RST1 json
// 发 store。store 端 merge 库内 meta 后落 nx_roles（role_state_json 覆盖）。
// V1 不做 PlSaving 状态流转与周期 ticker（手动+下线先行）。
// 存档前把战斗会话态当前血/蓝写回存档（syncLiveVitals——调用方均不持
// combatState.mu）；身上的 buff 只存 OffLineClear=0 的（跨登录保留，裁决 Q3；
// buffpanel.go persistedBuffs）。
func (s *Server) sendRoleSave(pl *Player) bool {
	if pl.bot != nil {
		// AI 玩家永不存档（botlogin.go 红线 R3）：档是克隆来的，落库即覆盖
		// 真人。全仓 159 处调用点（位移收编的 2s 节流也在内）在此一并挡住。
		return true
	}
	if pl.retired.Load() {
		// 角色已退到选角（selectreturn.go）：离场那一刻存过档了，旧对象上在途
		// 定时器的补存只会拿旧会话的档盖掉重进后的新档。
		return true
	}
	if pl.roleSaveHeld > 0 {
		// 连续使用期间压住（itemusebatch.go withHeldRoleSave）：批末统一补存一次。
		pl.roleSaveMissed = true
		return true
	}
	s.syncLiveVitals(pl)
	state := pl.roleState
	state.Buffs = persistedBuffs(pl.roleState.Buffs, combatNow())
	// 按小时计时的扩容包：档里存折算后的剩余（离线不计时，读档重新起算）。
	state.BagAnchors = rolestate.FoldBagAnchorsForSave(state.BagAnchors, time.Now().Unix())
	// 存档锚点（clonescene.go §6.4）：进本期间 roleState 照常反映副本场景，
	// 落库换成进本前位置——重登不回副本。state 是拷贝，改它不碰运行期权威态。
	savePos := state.Position
	if inst := pl.cloneInst; inst != nil {
		state.Scene, state.Resource = inst.anchor.scene, inst.anchor.resource
		state.Position = inst.anchor.position
		savePos = inst.anchor.position
	}
	rst1, err := rolestate.MarshalRoleState(state)
	if err != nil {
		s.trace("gm save marshal failed client=%d: %v", pl.Conn1, err)
		return false
	}
	payload := buildSaveStore(pl.Conn1, pl.Conn2, pl.Account, pl.Name, savePos, []byte(rst1))
	if roleSaveObserver != nil {
		roleSaveObserver(payload)
	}
	return s.inner.SendToStore(0, 0, 0x04, payload)
}

// syncLiveVitals 战斗会话态当前血/蓝写回存档（重登持久化的写侧）：live.hp
// → CurHP、st.mp → CurMP。未进战斗/未用蓝＝会话态未建，保持存档原值
// （首次进战斗 ensureLiveLocked/ensureVitals 又从存档取，闭环）。零值不写
// （0 在读侧语义是「未持久化按满值」）。
func (s *Server) syncLiveVitals(pl *Player) {
	if !pl.haveRoleState {
		return
	}
	st := &pl.combat
	st.mu.Lock()
	hp, hpReady := st.live.hp, st.live.ready
	mp, mpReady := st.mp, st.mpReady
	st.mu.Unlock()
	if hpReady && hp > 0 {
		pl.roleState.CurHP = hp
	}
	if mpReady && mp > 0 {
		pl.roleState.CurMP = mp
	}
}

// storeSaveReply 0x03 回执 {client_id, serial, result}（官方
// MessageSave → 0x03 0x58B）：簿记面，trace 即可（玩家可能已离线）。
func (s *Server) storeSaveReply(id1 uint32, p []byte) bool {
	if len(p) < 12 {
		return false
	}
	clientID := binary.LittleEndian.Uint32(p[0:])
	result := binary.LittleEndian.Uint32(p[8:])
	s.trace("(SoloWorld::StoreMsgSave)save reply client=%d result=%d", clientID, result)
	return true
}
