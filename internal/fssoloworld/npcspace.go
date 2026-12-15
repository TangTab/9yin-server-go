package fssoloworld

// npcspace.go NPC 属性容器（设计书 docs/combat/临时属性系统设计书.md §4.8）：
// 将 NPC 战斗行直列（npctemplate）、实力包（proppack_fornpcinit）与 NPC 身上的
// buff 统一接入 internal/attrspace，取代手写静态 map。

import (
	"math"
	"strconv"
	"strings"

	"github.com/lizhanyin/9yin-server-go/internal/attrdef"
	"github.com/lizhanyin/9yin-server-go/internal/attrspace"
	"github.com/lizhanyin/9yin-server-go/internal/modifypack"
	"github.com/lizhanyin/9yin-server-go/internal/npcfeed"
)

// newNPCSpace 为 NPC 建属性容器：战斗行直列作白板，Template["PropModifyPack"]
// 指向的 proppack_fornpcinit 档作 KindNpcPack 来源。
func newNPCSpace(spawn npcfeed.Spawn, eval *attrspace.EvalContext) *attrspace.Space {
	base := func(visit func(name string, value float64)) {
		visit("MaxHP", npcCombatMaxHP(spawn))
		if spawn.Combat == nil {
			return
		}
		row := spawn.Combat
		number := func(names ...string) float64 {
			for _, name := range names {
				if f, err := strconv.ParseFloat(strings.TrimSpace(row.Attrs[name]), 64); err == nil {
					return f
				}
			}
			return 0
		}
		baseDmg, spread := number("MeleeWeaponDamageBase"), number("MeleeWeaponDamageRand")
		visit("MinMeleeDamage", baseDmg)
		visit("MaxMeleeDamage", baseDmg+spread)
		rbase, rspread := number("RangeWeaponDamageBase"), number("RangeWeaponDamageRand")
		visit("MinShotDamage", rbase)
		visit("MaxShotDamage", rbase+rspread)
		visit("Level", number("Level"))
		visit("Dodge", math.Max(number("Dodge"), 3))
		visit("PhyHit", math.Max(number("PhysicsAttackHit"), 3))
		visit("MagicHit", number("SolarMagicHit"))
		visit("PhyVa", math.Max(number("PhysicsCriticalStrike"), 3))
		visit("MagicVa", number("SolarCriticalStrike"))
		visit("PhyDef", number("PhysicsShieldBase"))
		visit("MagicDef", number("SolarMagicDefence"))
	}

	space := attrspace.New(base)
	if eval != nil {
		space.SetEval(eval)
	}
	if packID := strings.TrimSpace(spawn.Template["PropModifyPack"]); packID != "" && packID != "0" {
		space.Set(attrspace.NewFuncSource(
			attrspace.SourceID{Kind: attrspace.KindNpcPack, Key: packID},
			func(out *attrspace.Mutations) {
				packs := modifypack.Default()
				if packs == nil {
					return
				}
				if pack, ok := packs.Pack(modifypack.NpcInit, packID); ok {
					for _, row := range pack.Rows {
						out.Row(row)
					}
				}
			},
		))
	}
	return space
}

// npcBuffSource 为 NPC 身上的通用 buff 建属性容器来源：定义层 + 等级层
// @PropModifyPackRec 按包号去重后查 modifypack.Prop，与玩家 buffSource 同口径（叠层 buff 每层各算
// 一份，entergen/panel.go buffSource）；引擎补的合成属性行（受控的种类要、载体 buff 自己没带的位，
// control.go）按直加行一并给。
func (s *Server) npcBuffSource(buff combatBuff) attrspace.Source {
	return attrspace.NewFuncSource(
		attrspace.SourceID{Kind: attrspace.KindBuff, Key: buff.id},
		func(out *attrspace.Mutations) {
			catalog := s.buffCatalogOf()
			packs := modifypack.Default()
			if catalog == nil || packs == nil {
				return
			}
			for _, row := range buff.scriptRows {
				if row.Prop != "" && row.Value != 0 {
					out.Row(modifypack.Row{Target: buff.id, Prop: row.Prop, Value: row.Value, Mode: modifypack.ModeAdd})
				}
			}
			defPacks, lvlPacks, ok := catalog.Packs(buff.id, buff.level)
			if !ok {
				return
			}
			seen := map[string]bool{}
			for _, group := range [2][]string{defPacks, lvlPacks} {
				for _, pid := range group {
					if pid == "" || seen[pid] {
						continue
					}
					seen[pid] = true
					if pack, found := packs.Prop(pid); found {
						for i := 0; i < max(buff.stacks, 1); i++ {
							for _, row := range pack.Rows {
								out.Row(row)
							}
						}
					}
				}
			}
		},
	)
}

// npcSnapshotProps 将 NPC 容器快照转为战斗结算消费的平面属性表。
// 所有槽（含 X 位与 XAdd 位）一并导出；MaxHP 汇总为 X+XAdd（至少 1）。
// 战斗行的通用内防 SolarMagicDefence 记入 MagicDef（attrdef 中 MagicDef 仍在
// 待证实候选表、不占协议槽，战斗结算 applyDamageSchool 在 NPC 无分系内防时回落读它）。
func npcSnapshotProps(snap *attrspace.Snapshot, spawn npcfeed.Spawn) map[string]float64 {
	props := map[string]float64{}
	if snap == nil {
		props["MaxHP"] = 1
		return props
	}
	snap.Each(func(def *attrdef.Def, value float64) {
		props[def.Name] = value
	})
	snap.EachInternal(func(def *attrdef.Def, value float64) {
		props[def.Name] = value
	})
	if props["MagicDef"] == 0 && spawn.Combat != nil {
		if v, err := strconv.ParseFloat(strings.TrimSpace(spawn.Combat.Attrs["SolarMagicDefence"]), 64); err == nil && v != 0 {
			props["MagicDef"] = v
		}
	}
	maxHP := snap.Total("MaxHP")
	if maxHP < 1 {
		maxHP = 1
	}
	props["MaxHP"] = maxHP
	return props
}

// snapshotLocked 取 NPC 当前属性快照；调用方须已持有 f.mu（或对象尚未对外可见）。
func (f *npcFighter) snapshotLocked() *attrspace.Snapshot {
	if f.space == nil {
		f.space = newNPCSpace(f.spawn, nil)
	}
	return f.space.Snapshot()
}

// combatProps 取 NPC 战斗面板（快照全部槽）；内部持 f.mu 防止与 buff 增删竞态。
func (f *npcFighter) combatProps() map[string]float64 {
	f.mu.Lock()
	snap := f.snapshotLocked()
	spawn := f.spawn
	f.mu.Unlock()
	return npcSnapshotProps(snap, spawn)
}

// maxHPLocked 取 NPC 当前最大气血（Total("MaxHP")，至少 1）；调用方须已持有 f.mu。
func (f *npcFighter) maxHPLocked() int {
	v := int(math.Round(f.snapshotLocked().Total("MaxHP")))
	if v < 1 {
		return 1
	}
	return v
}

// propValueLocked 查询 NPC 单项属性（Lua npcObject.Query 用）；调用方须已持有 f.mu。
func (f *npcFighter) propValueLocked(name string) (float64, bool) {
	snap := f.snapshotLocked()
	if name == "MaxHP" {
		v := snap.Total("MaxHP")
		if v < 1 {
			v = 1
		}
		return v, true
	}
	if name == "MagicDef" {
		if v := snap.Slot("MagicDef"); v != 0 {
			return v, true
		}
		if f.spawn.Combat != nil {
			if v, err := strconv.ParseFloat(strings.TrimSpace(f.spawn.Combat.Attrs["SolarMagicDefence"]), 64); err == nil {
				return v, true
			}
		}
		return 0, true
	}
	if ref, ok := attrdef.Resolve(name); ok && ref.Def != nil {
		return snap.Slot(ref.Def.Name), true
	}
	return 0, false
}

// syncNPCBuffAttach 挂 buff 后更新 NPC 容器来源并按新上限钳制当前血量。
func (s *Server) syncNPCBuffAttach(f *npcFighter, buff combatBuff) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.space == nil {
		f.space = newNPCSpace(f.spawn, &attrspace.EvalContext{Expr: true, Formula: s.attrFormulaEval})
	}
	f.space.Set(s.npcBuffSource(buff))
	if maxHP := f.maxHPLocked(); f.hp > maxHP {
		f.hp = maxHP
	}
}

// syncNPCBuffDetach 摘 buff 后从 NPC 容器移除对应来源并按新上限钳制当前血量。
func (s *Server) syncNPCBuffDetach(f *npcFighter, buffID string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.space == nil {
		return
	}
	f.space.Remove(attrspace.SourceID{Kind: attrspace.KindBuff, Key: buffID})
	if maxHP := f.maxHPLocked(); f.hp > maxHP {
		f.hp = maxHP
	}
}

// clearBuffSourcesLocked 清空 NPC 容器中全部 buff 来源（归位 / 重生时在持 f.mu 下调用）。
func (f *npcFighter) clearBuffSourcesLocked() {
	if f.space == nil {
		return
	}
	for _, id := range f.space.SourceIDs() {
		if id.Kind == attrspace.KindBuff {
			f.space.Remove(id)
		}
	}
}
