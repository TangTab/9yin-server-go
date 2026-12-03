package fssoloworld

// normalattack.go 基础普攻：View41 的 zs_normal 行集与换装时的 CanUse 差分。
//
// 客户端怎么挑普攻（fxgamelogic.dll 反汇编，2026-12-03）：
//   - 武器普攻 GetNormalAttackSkillID 只看玩家对象的 ActionSet：取动作集数字 n，
//     0..8 → zs_normal_0n、22..30 → zs_normal_(n-13)，空串 / 其它回落 zs_normal_00；
//     再到 View41 找这一行，行不在或 CanUse≠1 就没有普攻。
//   - 暗器普攻 GetNormalAnqiAttackSkillID 读装备视图 1 槽 23（暗器槽）那一行的
//     ItemType：111 针类 zl / 112 弹丸 dw / 113 飞刀 fd / 114 飞镖 fb / 115 机括 jk
//     → hw_normal_xx（View40 的已学招式，UseLimit 11 / 26… 按手持成立才可用）。
//
// 此前本服 View41 是空容器（只建了 cap=20 的空视图），客户端手里根本没有
// zs_normal_02 这一行——穿剑后引擎挑到了剑普攻却无处可用；空手还推 ActionSet=1h
// （引擎挑 zs_normal_01、没刀不可用）。官服行集与换装帧序见 entergen/views.go
// View41 段。

import (
	"sort"
	"strings"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// normalAttackSkills 普攻容器的行序（官服 view41 idx 1..16：zs_normal_00..14,16——
// 没有 15）。用户 2026-12-03 的对照表：00 空手 / 01 刀 / 02 剑 / 03 刺 / 04 双刀 /
// 05 双剑 / 06 双刺 / 07 长棍 / 08 短棍 / 09 重剑 / 10 拳刃 / 11 笔 / 12 扇子 / 13 琴 /
// 14 弓箭 / 16 长斧；目录里没有的招式不列。
var normalAttackSkills = []string{
	"zs_normal_00", "zs_normal_01", "zs_normal_02", "zs_normal_03",
	"zs_normal_04", "zs_normal_05", "zs_normal_06", "zs_normal_07",
	"zs_normal_08", "zs_normal_09", "zs_normal_10", "zs_normal_11",
	"zs_normal_12", "zs_normal_13", "zs_normal_14", "zs_normal_16",
}

// normalAttackRowIDs 普攻容器的行集（entergen.NormalAttackRowSource）：按官服序列
// 目录里有的招式——不按玩家「学会」，普攻人人都有，能不能用看 CanUse（使用限制包
// 按手持兵器成立）。没有目录给空（只建空容器）。
func (s *Server) normalAttackRowIDs(state rolestate.RoleState) []string {
	catalog := s.skillCatalog()
	if catalog == nil {
		return nil
	}
	out := make([]string, 0, len(normalAttackSkills))
	for _, id := range normalAttackSkills {
		if _, err := catalog.RowDefinition(id, 1); err != nil {
			continue
		}
		out = append(out, id)
	}
	return out
}

// normalAttackCanUseRows 普攻容器每一行此刻的 CanUse（1 基行号 → 可用；空手只有
// zs_normal_00、持剑多出 zs_normal_02…）。与 View40 行同一口径（skillRowUsable）。
func (s *Server) normalAttackCanUseRows(state *rolestate.RoleState) map[int]bool {
	out := map[int]bool{}
	for index, id := range s.normalAttackRowIDs(*state) {
		out[index+1] = s.skillRowUsable(*state, rolestate.StarterSkill{ConfigID: id, Level: 1})
	}
	return out
}

// normalAttackCanUseDeltaFrames 相对客户端认定的 View41 CanUse（登录整推 / 切图重入
// 建的基线），变化的行各推一帧 CanUse=1 / 0，按行号升序；推完更新基线。没有基线
// （没经过整推的会话）就以此刻建基线、不推——客户端还没有行。
//
// 官服位序（资料\建号-05-轻功2.pcapng）：穿单刀 #894..#901 View40 受限招式 CanUse=1
// → #902 v=41 idx=2 CanUse=1 → #903 ActionSet='1h' → #904 Weapon；脱下 #7148..#7155
// View40 CanUse=0 → #7156 v=41 idx=2 CanUse=0 → #7157 ActionSet 推空串。即本帧组在
// View40 的差分之后、外观帧之前。
func (s *Server) normalAttackCanUseDeltaFrames(pl *Player) [][]byte {
	cur := s.normalAttackCanUseRows(&pl.roleState)
	if pl.normalCanUseSynced == nil {
		pl.normalCanUseSynced = cur
		return nil
	}
	var rows []int
	for row, usable := range cur {
		if prev, ok := pl.normalCanUseSynced[row]; !ok || prev != usable {
			rows = append(rows, row)
		}
	}
	for row := range pl.normalCanUseSynced {
		if _, ok := cur[row]; !ok { // 行集只会缩不会乱序；防御
			rows = append(rows, row)
		}
	}
	pl.normalCanUseSynced = cur
	if len(rows) == 0 {
		return nil
	}
	sort.Ints(rows)
	out := make([][]byte, 0, len(rows))
	for _, row := range rows {
		frame, err := entergen.NormalAttackRowCanUseFrame(row, cur[row])
		if err != nil {
			s.trace("normal attack: CanUse 帧编码失败 行 %d: %v", row, err)
			continue
		}
		out = append(out, frame)
	}
	return out
}

// pushEquipCanUse 穿 / 脱 / 换装后技能行可用性的差分：View40 受限招式 → View41 普攻
// （官服序）。必须在外观帧（ActionSet）之前推——引擎按 ActionSet 挑到普攻行时要能
// 用；反过来的话推 ActionSet 那一刻行还是 CanUse=0。
func (s *Server) pushEquipCanUse(pl *Player) {
	s.sendFrames(pl, s.skillCanUseDeltaFrames(pl))
	s.sendFrames(pl, s.normalAttackCanUseDeltaFrames(pl))
}

// normalAttackLoginPrepare 登录自愈（存量档，静默、帧由随后的进场簇带出）：
//   - 快捷栏里绑死成某一招普攻的条目（建号基线曾记 skill,zs_normal_00）改成
//     func,normal_attack——官服新号首格的口径，普攻才随手持兵器换；
//   - 暗器此前错穿在武器槽 22：挪到暗器槽 23（槽 23 空着才挪），引擎的暗器普攻
//     与 CanUse 才认得出它。
func (s *Server) normalAttackLoginPrepare(pl *Player) {
	st := &pl.roleState
	if n := rolestate.NormalizeNormalAttackShortcuts(st.Shortcuts); n > 0 {
		s.trace("normal attack: 快捷栏 %d 格改记 func/normal_attack", n)
	}
	shotTaken := false
	for i := range st.Equips {
		if st.Equips[i].Slot == entergen.EquipSlotShotWeapon {
			shotTaken = true
		}
	}
	if shotTaken {
		return
	}
	for i := range st.Equips {
		equip := &st.Equips[i]
		if equip.Slot != entergen.EquipSlotWeapon || equip.ConfigID == "" {
			continue
		}
		if !strings.EqualFold(s.equipTypeOfItem(equip.ItemType, 0, equip.EquipType, equip.ConfigID), "ShotWeapon") {
			continue
		}
		equip.Slot = entergen.EquipSlotShotWeapon
		s.trace("normal attack: 暗器 %s 从武器槽 22 挪到暗器槽 23", equip.ConfigID)
	}
}
