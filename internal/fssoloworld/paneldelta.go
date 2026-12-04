package fssoloworld

// paneldelta.go 运行时的面板推送：相对「客户端当前认定的面板」只推变化的位。
//
// 客户端认定的面板记在 pl.panelSynced：登录整推（enter.go storeLoadEnter）、
// 切图重入（sceneswitch.go）之后置为当时的快照；此后 215 换书 / 书升级 / 经脉
// 激活只推两次快照之间变化的位，推完更新。官服就是这么推的——运行内功后推
// CurNeiGong、MaxSP、变化的 XAdd 位与受推导影响的 X 位（取证文档 §7.2）。此前
// 本服在这些场合整族重推（加成位 8 帧＋推导位 12 帧，超集）。
//
// 帧序保持原整族的次序，只去掉没变的位：215 换书 / 书升级是加成位段在前、
// 推导位段在后；经脉激活反之。MaxSP 专帧、当前血蓝怒、资源批、m169 不在面板
// 快照里，各处照旧。

import (
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
)

// markPanelSynced 整推之后调用：客户端认定的面板＝当前快照；View40 技能行参数同位
// 建基线（skillparam.go）。
func (s *Server) markPanelSynced(pl *Player) {
	pl.panelSynced = currentPanelSnapshot(pl)
	s.markSkillParamsSynced(pl)
}

// currentPanelSnapshot 玩家当前的面板快照（统一面板背后的容器快照）。
func currentPanelSnapshot(pl *Player) *entergen.PanelSnapshot {
	return entergen.PanelOf(pl.roleState, derefBookOrZero(runningBookOf(&pl.roleState))).Snapshot()
}

// panelDeltaFrames 相对客户端认定的面板，变化的位的单属性帧，并把基线更新成
// 当前快照（调用方随后把帧发出去；事件循环单协程，生成与发送之间不会有别的
// 修改）。derivedFirst＝推导位段在前（经脉激活的帧序），否则加成位段在前
// （215 换书 / 书升级）。没有变化的位返回 nil。
//
// 面板变了（穿脱装备、buff 挂摘、换书…），战斗侧的面板视图（pl.panel）随之作废：
// 下次 playerPanel 按当前帧重建。此前它只在换书 / 升级 / 经脉激活时作废，穿脱装备、
// buff 挂摘后伤害公式读到的还是旧面板。
func (s *Server) panelDeltaFrames(pl *Player, derivedFirst bool) [][]byte {
	pl.panel = nil
	cur := currentPanelSnapshot(pl)
	adds, derived, skipped := entergen.PanelDeltaDetail(pl.panelSynced, cur)
	s.tracePanelSkipped(skipped)
	pl.panelSynced = cur
	encode := func(values []entergen.PanelChange) [][]byte {
		frames := make([][]byte, 0, len(values))
		for _, spec := range values {
			if spec.Name == "RunSpeedAdd" {
				// 官服格挡帧：RunSpeedAdd 变化的同一簇里推合速度 MoveSpeed＝RunSpeed＋
				// RunSpeedAdd，且在 RunSpeedAdd 之前（按下 3.9 → 1.17、松开回 3.9）。
				// 骑乘中 MoveSpeed 是坐骑速度（mount.go 覆盖层）——按坐骑值推，
				// 不让格挡 / buff 的面板位把骑乘移速打回步行值。
				move := cur.X("RunSpeed") + spec.Value
				if s.playerRiding(pl) {
					if mount, ok := s.mountCatalogOf().Lookup(pl.ride.artPack); ok {
						move = float64(mount.Speed)
					}
				}
				if frame, err := playerPropertyFrame(pl,
					entergen.NamedProperty("MoveSpeed", entergen.Float32Value(float32(move)))); err == nil {
					frames = append(frames, frame)
				}
			}
			if frame, err := playerPropertyFrame(pl,
				entergen.NamedProperty(spec.Name, entergen.ChangeProperty(spec.Name, spec.Value))); err == nil {
				frames = append(frames, frame)
			} else {
				s.trace("panel delta: %s 帧编码失败: %v", spec.Name, err)
			}
		}
		return frames
	}
	first, second := encode(adds), encode(derived)
	if derivedFirst {
		first, second = second, first
	}
	if first == nil {
		return second
	}
	return append(first, second...)
}
