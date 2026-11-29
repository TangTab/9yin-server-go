package fssoloworld

// neigongpoints.go 内功点数的宿主接线：
//
//   - 内功等级（玩家属性 PhaseNeiGongLevel，协议 901 int32）＝Σ 已学内功单门
//     点数，官方单倍口径（docs/combat/内功点数计算.md）。
//   - 分阵营点数（跷脉 / 隐脉经脉公式 1218 / 1219 的 YinLevel / YangLevel /
//     TaijiLevel）：按内功自身 nWuXing 归阵，江湖内功按开关翻倍——
//     NINEYIN_JIANGHU_DOUBLE=major（缺省：十大江湖＋葵花）| all（全部 ng_jh
//     族）| none。

import (
	"os"
	"sync"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/jingmai"
	"github.com/lizhanyin/9yin-server-go/internal/neigongdata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// jianghuDoubleModeEnv 江湖内功分阵营点数翻倍范围的开关环境变量。
const jianghuDoubleModeEnv = "NINEYIN_JIANGHU_DOUBLE"

var (
	jianghuDoubleMu   sync.Mutex
	jianghuDoubleMode neigongdata.JianghuDouble
	jianghuDoubleRead bool
)

// jianghuDouble 读开关（进程内缓存；测试可 setJianghuDouble 覆盖后复原）。
func jianghuDouble() neigongdata.JianghuDouble {
	jianghuDoubleMu.Lock()
	defer jianghuDoubleMu.Unlock()
	if !jianghuDoubleRead {
		jianghuDoubleMode = neigongdata.ParseJianghuDouble(os.Getenv(jianghuDoubleModeEnv))
		jianghuDoubleRead = true
	}
	return jianghuDoubleMode
}

// setJianghuDouble 测试缝：固定开关值；restore 恢复读 env。
func setJianghuDouble(mode neigongdata.JianghuDouble) (restore func()) {
	jianghuDoubleMu.Lock()
	prevMode, prevRead := jianghuDoubleMode, jianghuDoubleRead
	jianghuDoubleMode, jianghuDoubleRead = mode, true
	jianghuDoubleMu.Unlock()
	return func() {
		jianghuDoubleMu.Lock()
		jianghuDoubleMode, jianghuDoubleRead = prevMode, prevRead
		jianghuDoubleMu.Unlock()
	}
}

// ngPoints 内功点数的缓存形态（jingMaiSession.points；不引 entergen 以免
// player.go 依赖帧层）。phase＝内功等级（PhaseNeiGongLevel，服务端算、不下发
// ——官服 0x0D 不带），三才等级三项与 entergen.NeiGongPoints 同源。
type ngPoints struct {
	phase, yin, yang, taiji int32
}

// learnedOf 存档里已学内功 → 点数输入。
func learnedOf(st *rolestate.RoleState) []neigongdata.Learned {
	if st == nil || len(st.NeiGong) == 0 {
		return nil
	}
	out := make([]neigongdata.Learned, 0, len(st.NeiGong))
	for i := range st.NeiGong {
		b := &st.NeiGong[i]
		out = append(out, neigongdata.Learned{ConfigID: b.ConfigID, StaticData: int32(b.StaticData), Level: int32(b.Level)})
	}
	return out
}

// campPointsProvider 经脉系统的分阵营点数提供者（接内功目录）。
func (s *Server) campPointsProvider() jingmai.PointsProvider {
	return func(st *rolestate.RoleState) jingmai.CampPoints {
		c := s.neiGongCatalogOf()
		if c == nil {
			return jingmai.CampPoints{}
		}
		p := c.AggregatePoints(learnedOf(st), jianghuDouble())
		return jingmai.CampPoints{Yin: float64(p.Yin), Yang: float64(p.Yang), Taiji: float64(p.Taiji)}
	}
}

// NeiGongPointsOf 玩家的内功点数聚合（内功等级＝Total；没有内功目录零值）。
func (s *Server) NeiGongPointsOf(st *rolestate.RoleState) neigongdata.Points {
	c := s.neiGongCatalogOf()
	if c == nil {
		return neigongdata.Points{}
	}
	return c.AggregatePoints(learnedOf(st), jianghuDouble())
}

// attachNeiGongPoints 给经脉系统挂分阵营点数提供者（jingMaiSystemOf 装载
// 成功后调用）。
func (s *Server) attachNeiGongPoints(sys *jingmai.System) {
	if sys == nil {
		return
	}
	sys.SetPointsProvider(s.campPointsProvider())
}

// ngPointsOf 内功点数四件（缓存形态）。
func (s *Server) ngPointsOf(st *rolestate.RoleState) ngPoints {
	p := s.NeiGongPointsOf(st)
	return ngPoints{phase: p.Total, yin: p.Yin, yang: p.Yang, taiji: p.Taiji}
}

func (p ngPoints) frame() entergen.NeiGongPoints {
	return entergen.NeiGongPoints{Yin: p.yin, Yang: p.yang, Taiji: p.taiji}
}

// neiGongPointsOf 进场 0x0D 用的内功点数四件。
func (s *Server) neiGongPointsOf(st *rolestate.RoleState) entergen.NeiGongPoints {
	return s.ngPointsOf(st).frame()
}

// onNeiGongPointsChanged 内功层数变化后：四件逐项单帧推；分阵营点数变了，
// 已激活跷脉 / 隐脉的公式加成位（威力三项、MaxHPAdd）按新点数重算重推
// （oldNames 取变化前有加成的属性，归零的也带上）。即使经脉系统缺席也推四件。
func (s *Server) onNeiGongPointsChanged(pl *Player, oldNames []string) {
	st := &pl.roleState
	id := pl.entergenIdentity()
	for _, prop := range entergen.NeiGongPointProps(s.ngPointsOf(st).frame()) {
		frame, err := entergen.ObjectPropertyFrame(id.ObjectID, id.OwnerID, 0, []entergen.IndexedProperty{prop})
		if err != nil {
			s.trace("neigongpoints: 属性帧编码失败 %s: %v", prop.Name, err)
			continue
		}
		s.sendToClient(pl, frame)
	}
	s.jingMaiBonusChanged(pl, oldNames)
}
